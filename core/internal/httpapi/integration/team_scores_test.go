package integration_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/scoring"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/people"
)

// scoreRow is the union of the contributor, repository and team row fields the tests read.
type scoreRow struct {
	ID    int64   `json:"userId"`
	Name  string  `json:"repoName"`
	Slug  string  `json:"teamSlug"`
	Count int     `json:"memberCount"`
	Score float64 `json:"score"`
}

type scoreBoard struct {
	Data []scoreRow `json:"data"`
	Page struct {
		TotalItems int64 `json:"total_items"`
	} `json:"page"`
	Totals struct {
		Contributors int64 `json:"contributors"`
		Repositories int64 `json:"repositories"`
		Teams        int64 `json:"teams"`
	} `json:"totals"`
}

type numericalBoards struct {
	Contributors, Repositories, Teams []scoreRow
}

// fetchBoards reads each board's single 100-row page of the default snapshot.
func fetchBoards(t *testing.T, h *harness, session string) (numericalBoards, *httptest.ResponseRecorder) {
	t.Helper()
	var boards numericalBoards
	var last *httptest.ResponseRecorder
	for view, target := range map[string]*[]scoreRow{"contributors": &boards.Contributors, "repositories": &boards.Repositories, "teams": &boards.Teams} {
		last = h.do("GET", "/v1/organizations/acme/scores?per_page=100&view="+view, session, nil, nil)
		if last.Code != http.StatusOK {
			t.Fatalf("scores %s = %d %s", view, last.Code, last.Body)
		}
		board := decode[scoreBoard](t, last)
		if int64(len(board.Data)) != board.Page.TotalItems {
			t.Fatalf("%s page = %s", view, last.Body)
		}
		*target = board.Data
	}
	return boards, last
}

func TestCompleteTeamScoresAndMembershipOnlyRescore(t *testing.T) {
	h := newHarness(t)
	session := h.seedTenant(1, "acme", 100, 10, "api", "other")
	ctx := t.Context()
	end := time.Date(2026, 10, 2, 0, 0, 0, 0, time.UTC)
	at := end.Add(-time.Hour)
	run, err := contributions.BeginContributionRun(ctx, h.pool, 10, end)
	if err != nil {
		t.Fatal(err)
	}
	for _, repo := range []int64{10000, 10001} {
		if _, err := contributions.ClaimRunRepository(ctx, h.pool, run, repo); err != nil {
			t.Fatal(err)
		}
	}
	events := []models.Contribution{
		{EventID: "commit", UserID: 1, Login: "alice", Kind: "commit", SourceScope: "commits"},
		{EventID: "open", UserID: 1, Login: "alice", Kind: "pr_open", SourceScope: "pull:1"},
		{EventID: "merge", UserID: 1, Login: "alice", Kind: "pr_merge", SourceScope: "pull:1"},
		{EventID: "review", UserID: 2, Login: "bob", Kind: "review", SourceScope: "pull:1", Metadata: models.ContributionMetadata{State: "approved"}},
		{EventID: "issue", UserID: 2, Login: "bob", Kind: "issue_open", SourceScope: "issue:2"},
		{EventID: "close", UserID: 2, Login: "bob", Kind: "issue_close", SourceScope: "issue:2"},
		{EventID: "bot-merge", UserID: 5, Login: "fixture-bot", Kind: "pr_merge", SourceScope: "pull:3", IsBot: true},
		{EventID: "self-review", UserID: 1, Login: "alice", Kind: "review", SourceScope: "pull:1", Metadata: models.ContributionMetadata{State: "approved", IsSelfReview: true}},
	}
	for i := range events {
		events[i].RepositoryID = 10000
		events[i].OccurredAt = at
	}
	var generation int64
	err = pgx.BeginFunc(ctx, h.pool, func(tx pgx.Tx) error {
		if err := contributions.StageContributionPage(ctx, tx, run.ID, 10000, models.ContributionPage{Events: events, Next: models.ContributionCursor{Phase: models.PhaseDone}}); err != nil {
			return err
		}
		if err := contributions.StageContributionPage(ctx, tx, run.ID, 10001, models.ContributionPage{Next: models.ContributionCursor{Phase: models.PhaseDone}}); err != nil {
			return err
		}
		var err error
		generation, err = contributions.PublishContributionRun(ctx, tx, run.ID, 10)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	// Directory fixtures contain only real stable GitHub identities; empty teams
	// have definitions, not synthetic members.
	h.exec(`INSERT INTO teams(installation_id,github_id,slug,name,privacy) VALUES
		(10,50,'engineering','Engineering','closed'),(10,51,'other-repo','Other repo','closed'),
		(10,52,'no-repos','No repositories','closed'),(10,53,'empty','Empty','closed');
		INSERT INTO organization_members(installation_id,github_user_id,login,role) VALUES
		(10,1,'alice','admin'),(10,2,'bob','member');
		INSERT INTO team_memberships(installation_id,team_id,github_user_id,login,role)
		SELECT 10,t,u,CASE WHEN u=1 THEN 'alice' ELSE 'bob' END,'member' FROM unnest(ARRAY[50,51,52]::bigint[])t CROSS JOIN unnest(ARRAY[1,2]::bigint[])u;
		INSERT INTO team_repositories(installation_id,team_id,repository_id) VALUES(10,50,10000),(10,51,10001),(10,53,10000);`)
	worker := &scoring.Worker{Pool: h.worker, Scorer: testScorer()}
	if err := worker.Work(ctx, &river.Job[queue.ScoreOrganization]{Args: queue.ScoreOrganization{InstallationID: 10, Generation: generation}}); err != nil {
		t.Fatal(err)
	}
	got, rec := fetchBoards(t, h, session)
	users := map[int64]float64{}
	for _, row := range got.Contributors {
		users[row.ID] = row.Score
	}
	if users[1] != 9 || users[2] != 6 || users[5] != 0 || len(got.Repositories) != 1 || got.Repositories[0].Name != "acme/api" || got.Repositories[0].Score != 15 {
		t.Fatalf("numerical totals = %s", rec.Body)
	}
	want := map[string]struct {
		score float64
		count int
	}{"engineering": {15, 2}, "other-repo": {0, 2}, "no-repos": {0, 2}, "empty": {0, 0}}
	if len(got.Teams) != len(want) {
		t.Fatalf("team definitions missing: %s", rec.Body)
	}
	for _, row := range got.Teams {
		expected, ok := want[row.Slug]
		if !ok || row.Score != expected.score || row.Count != expected.count {
			t.Fatalf("team restriction/count mismatch: %s", rec.Body)
		}
	}
	// Republish only the directory: Bob leaves engineering. Contributor inputs and
	// full-history coverage remain unchanged while the team generation advances.
	directory, err := people.StartRun(ctx, h.pool, 10, end.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	h.exec(`UPDATE people_sync_runs SET cursor='{"resource":"complete"}' WHERE id=$1`, directory.ID)
	pages := []struct {
		resource string
		parent   int64
		rows     any
	}{
		{"teams", 0, []people.Team{{ID: 50, Slug: "engineering", Name: "Engineering", Privacy: "closed"}, {ID: 51, Slug: "other-repo", Name: "Other repo", Privacy: "closed"}, {ID: 52, Slug: "no-repos", Name: "No repositories", Privacy: "closed"}, {ID: 53, Slug: "empty", Name: "Empty", Privacy: "closed"}}},
		{"members", 0, []people.Member{{ID: 1, Login: "alice", Role: "admin"}, {ID: 2, Login: "bob", Role: "member"}}},
		{"owners", 0, []people.Member{{ID: 1, Login: "alice", Role: "admin"}}},
		{"team_members", 50, []people.Member{{ID: 1, Login: "alice", Role: "member"}}},
		{"team_members", 51, []people.Member{{ID: 1, Login: "alice", Role: "member"}, {ID: 2, Login: "bob", Role: "member"}}},
		{"team_members", 52, []people.Member{{ID: 1, Login: "alice", Role: "member"}, {ID: 2, Login: "bob", Role: "member"}}},
		{"team_repositories", 50, []people.Repository{{ID: 10000}}}, {"team_repositories", 51, []people.Repository{{ID: 10001}}}, {"team_repositories", 53, []people.Repository{{ID: 10000}}},
	}
	for _, page := range pages {
		raw, err := json.Marshal(page.rows)
		if err != nil {
			t.Fatal(err)
		}
		h.exec(`INSERT INTO people_sync_pages(run_id,resource,parent_id,page_number,rows) VALUES($1,$2,$3,1,$4)`, directory.ID, page.resource, page.parent, raw)
	}
	err = pgx.BeginFunc(ctx, h.pool, func(tx pgx.Tx) error {
		var err error
		generation, err = people.Publish(ctx, tx, 10, directory.ID, end.Add(time.Hour))
		if err != nil {
			return err
		}
		client, err := queue.NewInsertClient(h.pool)
		if err != nil {
			return err
		}
		_, err = client.InsertTx(ctx, tx, queue.ScoreOrganization{InstallationID: 10, Generation: generation}, nil)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := worker.Work(ctx, &river.Job[queue.ScoreOrganization]{Args: queue.ScoreOrganization{InstallationID: 10, Generation: generation}}); err != nil {
		t.Fatal(err)
	}
	changed, after := fetchBoards(t, h, session)
	if len(changed.Contributors) != len(users) || len(changed.Teams) != len(want) {
		t.Fatalf("membership-only publication lost rows: %s", after.Body)
	}
	for _, row := range changed.Contributors {
		score, ok := users[row.ID]
		if !ok || row.Score != score {
			t.Fatalf("membership-only change modified contributor: %s", after.Body)
		}
	}
	found := false
	for _, row := range changed.Teams {
		if row.Slug == "engineering" {
			found = true
			if row.Score != 9 || row.Count != 1 {
				t.Fatalf("membership-only rescore = %s", after.Body)
			}
		}
	}
	if !found {
		t.Fatalf("engineering team disappeared: %s", after.Body)
	}
	var coverage time.Time
	if err := h.pool.QueryRow(ctx, `SELECT last_ingested_at FROM scoring_state WHERE installation_id=10`).Scan(&coverage); err != nil {
		t.Fatal(err)
	}
	if !coverage.Equal(end) {
		t.Fatalf("directory changed full coverage: %s", coverage)
	}
}
