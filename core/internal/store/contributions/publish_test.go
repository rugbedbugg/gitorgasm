package contributions_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

var sourceTime = time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)

type fixture struct {
	pool   *pgxpool.Pool
	worker *pgxpool.Pool
	userID int64
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	f := fixture{pool: testdb.New(t)}
	f.worker = testdb.Worker(t, f.pool)
	f.exec(t, `INSERT INTO accounts (github_id, login, type) VALUES (1, 'acme', 'Organization'), (2, 'other', 'Organization');
		INSERT INTO installations (github_id, account_id, repository_selection) VALUES (11, 1, 'all'), (22, 2, 'all');
		INSERT INTO repositories (github_id, installation_id, owner_id, name, full_name, private, fork, archived, synced_at)
		VALUES (101, 11, 1, 'repo', 'acme/repo', false, false, false, now()),
		(102, 11, 1, 'second', 'acme/second', false, false, false, now()),
		(202, 22, 2, 'repo', 'other/repo', false, false, false, now())`)
	if err := f.pool.QueryRow(t.Context(), `INSERT INTO users (github_id, login) VALUES (9, 'owner') RETURNING id`).Scan(&f.userID); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `INSERT INTO user_installations (user_id, installation_id) VALUES ($1, 11)`, f.userID)
	return f
}

func (f fixture) exec(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := f.pool.Exec(t.Context(), query, args...); err != nil {
		t.Fatal(err)
	}
}

func (f fixture) begin(t *testing.T, end time.Time) *contributions.ContributionRun {
	t.Helper()
	var run *contributions.ContributionRun
	err := store.WithWorker(t.Context(), f.worker, 11, func(tx pgx.Tx) error {
		var err error
		run, err = contributions.BeginContributionRun(t.Context(), tx, 11, end)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return run
}

func (f fixture) open(ctx context.Context, at time.Time) (*contributions.ContributionRun, error) {
	var run *contributions.ContributionRun
	err := store.WithWorker(ctx, f.worker, 11, func(tx pgx.Tx) error {
		var err error
		run, err = contributions.OpenContributionRun(ctx, tx, 11, at)
		return err
	})
	return run, err
}

func (f fixture) claim(t *testing.T, run *contributions.ContributionRun, repositoryID int64) contributions.RunRepository {
	t.Helper()
	var progress contributions.RunRepository
	err := store.WithWorker(t.Context(), f.worker, 11, func(tx pgx.Tx) error {
		var err error
		progress, err = contributions.ClaimRunRepository(t.Context(), tx, run, repositoryID)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return progress
}

func (f fixture) stage(t *testing.T, runID, repositoryID int64, page models.ContributionPage) {
	t.Helper()
	if err := store.WithWorker(t.Context(), f.worker, 11, func(tx pgx.Tx) error {
		return contributions.StageContributionPage(t.Context(), tx, runID, repositoryID, page)
	}); err != nil {
		t.Fatal(err)
	}
}

func (f fixture) publish(t *testing.T, runID int64) int64 {
	t.Helper()
	var generation int64
	if err := store.WithWorker(t.Context(), f.worker, 11, func(tx pgx.Tx) error {
		var err error
		generation, err = contributions.PublishContributionRun(t.Context(), tx, runID, 11)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return generation
}

func contribution(id, kind, scope string, at time.Time) models.Contribution {
	return models.Contribution{EventID: id, RepositoryID: 101, UserID: 1001, Login: "alice", Kind: kind, SourceScope: scope, OccurredAt: at}
}

func (f fixture) ids(t *testing.T) []string {
	t.Helper()
	rows, err := f.pool.Query(t.Context(), `SELECT event_id FROM contribution_events WHERE installation_id = 11 ORDER BY event_id`)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return ids
}

func TestVersionZeroSameDayBackfillsAndSkipsPreserveHistory(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	f.exec(t, `INSERT INTO scoring_state (installation_id, generation, input_version, last_ingested_at, data_as_of)
		VALUES (11, 3, 0, $1, $1)`, sourceTime)
	f.exec(t, `INSERT INTO repository_ingest_state (repository_id, ingested_until) VALUES (101, $1), (102, $1)`, sourceTime)
	f.exec(t, `INSERT INTO contribution_events (installation_id, repository_id, event_id, user_id, user_login, kind, occurred_at, is_bot)
		VALUES (11, 101, 'obsolete', 1001, 'alice', 'commit', $1, false), (11, 102, 'retained', 1002, 'bob', 'review', $1, false)`, sourceTime.AddDate(-1, 0, 0))
	f.exec(t, `INSERT INTO contribution_runs (installation_id, window_end) VALUES (11, $1)`, sourceTime)
	f.exec(t, `INSERT INTO staged_contributions (run_id, repository_id, event_id, user_id, user_login, kind, occurred_at, is_bot)
		SELECT id, 101, 'abandoned', 1001, 'alice', 'commit', $1, false FROM contribution_runs WHERE installation_id = 11`, sourceTime)
	open, err := f.open(ctx, sourceTime)
	if err != nil || open != nil {
		t.Fatalf("incompatible run survived: run=%+v err=%v", open, err)
	}
	if got := f.ids(t); !reflect.DeepEqual(got, []string{"obsolete", "retained"}) {
		t.Fatalf("discarding staging changed published history: %v", got)
	}
	run := f.begin(t, sourceTime.Add(time.Hour))
	if !run.FullHistory || run.InputVersion != contributions.InputVersion {
		t.Fatalf("old version did not force historical pass: %+v", run)
	}
	progress := f.claim(t, run, 101)
	start := time.Date(2008, 1, 1, 0, 0, 0, 0, time.UTC)
	if !progress.Window.CommitsSince.Equal(start) || !progress.Window.ActivitySince.Equal(start) {
		t.Fatalf("same-day watermark truncated backfill: %+v", progress.Window)
	}
	f.claim(t, run, 102)
	f.stage(t, run.ID, 101, models.ContributionPage{Events: []models.Contribution{contribution("new", "issue_open", "issue:1", sourceTime.AddDate(-2, 0, 0))}, Next: models.ContributionCursor{Phase: models.PhaseDone}})
	if err := store.WithWorker(ctx, f.worker, 11, func(tx pgx.Tx) error {
		return contributions.SkipRunRepository(ctx, tx, run.ID, 102)
	}); err != nil {
		t.Fatal(err)
	}
	if generation := f.publish(t, run.ID); generation != 4 {
		t.Fatalf("generation = %d", generation)
	}
	if got := f.ids(t); !reflect.DeepEqual(got, []string{"new", "retained"}) {
		t.Fatalf("full replacement deleted skipped repository or retained obsolete events: %v", got)
	}
	var version int
	var covered time.Time
	if err := f.pool.QueryRow(ctx, `SELECT input_version, last_ingested_at FROM scoring_state WHERE installation_id = 11`).Scan(&version, &covered); err != nil {
		t.Fatal(err)
	}
	if version != 0 || !covered.Equal(sourceTime) {
		t.Fatalf("partial backfill advertised complete coverage: version=%d covered=%s", version, covered)
	}
	run = f.begin(t, sourceTime.Add(2*time.Hour))
	for _, id := range []int64{101, 102} {
		f.claim(t, run, id)
		f.stage(t, run.ID, id, models.ContributionPage{Next: models.ContributionCursor{Phase: models.PhaseDone}})
	}
	f.publish(t, run.ID)
	version, err = contributions.IngestionInputVersion(ctx, f.pool, 11)
	if err != nil || version != contributions.InputVersion {
		t.Fatalf("complete coverage version=%d err=%v", version, err)
	}
}

func TestNestedCheckpointEventsAndCommitFactsAreAtomic(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	run := f.begin(t, sourceTime)
	f.claim(t, run, 101)
	cursor := models.ContributionCursor{Phase: models.PhasePulls, Next: "https://api.github.com/repos/acme/repo/pulls?page=2", ItemID: "7", NestedStep: "timeline", NestedURL: "https://api.github.com/repos/acme/repo/issues/7/timeline?page=3", NestedState: json.RawMessage(`{"hasLinkedIssue":true}`)}
	page := models.ContributionPage{Events: []models.Contribution{contribution("open", "pr_open", "pull:7", sourceTime.Add(-time.Hour))},
		Next: cursor, CommitDetails: []models.ContributionCommitDetail{{SHA: "abc", Additions: 8, Deletions: 3}}}
	rollback := errors.New("interrupt transaction")
	err := store.WithWorker(ctx, f.worker, 11, func(tx pgx.Tx) error {
		if err := contributions.StageContributionPage(ctx, tx, run.ID, 101, page); err != nil {
			return err
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
	if _, found, err := contributions.CommitDetail(ctx, f.pool, 11, 101, "abc"); err != nil || found {
		t.Fatalf("rolled-back commit facts survived: found=%t err=%v", found, err)
	}
	f.stage(t, run.ID, 101, page)
	f.stage(t, run.ID, 101, page)
	resumed, err := f.open(ctx, sourceTime)
	if err != nil || resumed == nil || resumed.ID != run.ID {
		t.Fatalf("resume=%+v err=%v", resumed, err)
	}
	got := f.claim(t, resumed, 101)
	if got.Cursor.Phase != cursor.Phase || got.Cursor.ItemID != cursor.ItemID || got.Cursor.NestedURL != cursor.NestedURL || got.Cursor.Next != cursor.Next {
		t.Fatalf("nested checkpoint lost: %+v", got.Cursor)
	}
	var state map[string]bool
	if err := json.Unmarshal(got.Cursor.NestedState, &state); err != nil || !state["hasLinkedIssue"] {
		t.Fatalf("accumulator lost: %s err=%v", got.Cursor.NestedState, err)
	}
	detail, found, err := contributions.CommitDetail(ctx, f.pool, 11, 101, "abc")
	if err != nil || !found || detail.Additions != 8 || detail.Deletions != 3 {
		t.Fatalf("successful immutable facts missing: %+v %t %v", detail, found, err)
	}
	var count int
	if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM staged_contributions WHERE run_id = $1`, run.ID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("page replay duplicated events: count=%d err=%v", count, err)
	}
	if _, found, err := contributions.CommitDetail(ctx, f.pool, 22, 101, "abc"); err != nil || found {
		t.Fatalf("foreign cache visible: %t %v", found, err)
	}
}

func TestCompleteKindsMetadataOrderingAndRollupRemoval(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	f.exec(t, `INSERT INTO scoring_state (installation_id, generation, input_version, last_ingested_at, data_as_of) VALUES (11, 1, $2, $1, $1)`, sourceTime, contributions.InputVersion)
	f.exec(t, `INSERT INTO contribution_events (installation_id, repository_id, event_id, user_id, user_login, kind, occurred_at, is_bot, source_scope)
		VALUES (11, 101, 'deleted-comment', 1001, 'alice', 'comment', $1, false, 'comment:9'),
		(11, 101, 'dismissed', 1001, 'alice', 'review', $1, false, 'pull:8'),
		(11, 101, 'keep', 1001, 'alice', 'issue_open', $1, false, 'issue:2')`, sourceTime.AddDate(-1, 0, 0))
	f.exec(t, `INSERT INTO contribution_daily_rollups (installation_id, repository_id, user_id, day, kind, is_bot, event_count, additions, deletions)
		VALUES (11,101,1001,($1::timestamptz AT TIME ZONE 'UTC')::date,'comment',false,1,0,0)`, sourceTime.AddDate(-1, 0, 0))
	run := f.begin(t, sourceTime.Add(time.Hour))
	f.claim(t, run, 101)
	f.claim(t, run, 102)
	additions, deletions := int64(12), int64(4)
	a := contribution("a", "commit", "commits", sourceTime)
	a.Metadata = models.ContributionMetadata{IsInMergedPR: true, Additions: &additions, Deletions: &deletions}
	b := contribution("b", "review_comment", "review_comment:2", sourceTime)
	b.IsBot = true
	f.stage(t, run.ID, 101, models.ContributionPage{Events: []models.Contribution{b, a}, CompletedScopes: []string{"pull:8"}, CompletedKinds: []string{"comment", "review_comment"}, Next: models.ContributionCursor{Phase: models.PhaseDone}})
	f.stage(t, run.ID, 102, models.ContributionPage{Next: models.ContributionCursor{Phase: models.PhaseDone}})
	f.publish(t, run.ID)
	if got := f.ids(t); !reflect.DeepEqual(got, []string{"a", "b", "keep"}) {
		t.Fatalf("complete source/kind replacement failed: %v", got)
	}
	rows, err := contributions.ContributionRows(ctx, f.pool, 11, f.userID)
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for rows.Next() {
		var id int64
		var login, kind, repo string
		var at time.Time
		var metadata models.ContributionMetadata
		if err := rows.Scan(&id, &login, &kind, &repo, &at, &metadata); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		kinds = append(kinds, kind)
		if kind == "commit" && (!metadata.IsInMergedPR || metadata.Additions == nil || *metadata.Additions != additions) {
			t.Fatalf("metadata lost: %+v", metadata)
		}
		if kind == "review_comment" && !metadata.IsBot {
			t.Fatal("authoritative bot metadata lost")
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(kinds, []string{"issue_open", "commit", "review_comment"}) {
		t.Fatalf("unstable equal-time event order: %v", kinds)
	}
	rows, err = contributions.ContributionRows(ctx, f.pool, 11, 0)
	if err != nil {
		t.Fatal(err)
	}
	if rows.Next() {
		rows.Close()
		t.Fatal("user zero bypassed API grant")
	}
	rows.Close()
	var removed, count, adds, dels int64
	if err := f.pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE kind IN ('comment', 'review')), COALESCE(sum(event_count),0), COALESCE(sum(additions),0), COALESCE(sum(deletions),0)
		FROM contribution_daily_rollups WHERE installation_id = 11`).Scan(&removed, &count, &adds, &dels); err != nil {
		t.Fatal(err)
	}
	if removed != 0 || count != 3 || adds != 12 || dels != 4 {
		t.Fatalf("rollups retained removed dates or lost facts: removed=%d count=%d +%d -%d", removed, count, adds, dels)
	}
}

func TestFullHistoryPublishesAllRealKindsAndPreservesWatermarkOverlap(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	run := f.begin(t, sourceTime)
	kinds := []string{"commit", "pr_open", "pr_merge", "pr_close_no_merge", "review", "review_comment", "comment", "issue_open", "issue_close"}
	var events []models.Contribution
	for i, kind := range kinds {
		scope := "pull:3"
		switch kind {
		case "commit":
			scope = "commits"
		case "comment":
			scope = "comment:1"
		case "review_comment":
			scope = "review_comment:1"
		case "issue_open", "issue_close":
			scope = "issue:1"
		}
		event := contribution(kind, kind, scope, sourceTime.Add(-time.Duration(i+1)*time.Hour))
		event.Metadata = models.ContributionMetadata{IsSelfReview: kind == "review", IsSelfMerge: kind == "pr_merge",
			HasLinkedIssue: true, HasLinkedPR: true, State: "approved"}
		events = append(events, event)
	}
	f.claim(t, run, 101)
	f.claim(t, run, 102)
	f.stage(t, run.ID, 101, models.ContributionPage{Events: events, Next: models.ContributionCursor{Phase: models.PhaseDone}})
	f.stage(t, run.ID, 102, models.ContributionPage{Next: models.ContributionCursor{Phase: models.PhaseDone}})
	f.publish(t, run.ID)
	var eventCount, rollupCount int
	if err := f.pool.QueryRow(ctx, `SELECT count(DISTINCT kind) FROM contribution_events WHERE installation_id = 11`).Scan(&eventCount); err != nil {
		t.Fatal(err)
	}
	if err := f.pool.QueryRow(ctx, `SELECT count(DISTINCT kind) FROM contribution_daily_rollups WHERE installation_id = 11`).Scan(&rollupCount); err != nil {
		t.Fatal(err)
	}
	if eventCount != 9 || rollupCount != 9 {
		t.Fatalf("real kinds lost in publication: events=%d rollups=%d", eventCount, rollupCount)
	}
	next := f.begin(t, sourceTime.Add(24*time.Hour))
	if next.FullHistory {
		t.Fatal("complete current-version coverage unnecessarily restarted historical collection")
	}
	progress := f.claim(t, next, 101)
	if !progress.Window.ActivitySince.Equal(sourceTime.Add(-time.Hour)) || !progress.Window.CommitsSince.Equal(sourceTime.Add(-30*24*time.Hour)) {
		t.Fatalf("lookback anchored to now instead of last successful watermark: %+v", progress.Window)
	}
}
