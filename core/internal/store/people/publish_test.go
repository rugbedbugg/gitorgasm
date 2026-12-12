package people_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/people"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

var directoryTime = time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)

type directoryFixture struct {
	pool   *pgxpool.Pool
	worker *pgxpool.Pool
	actor  int64
}

func newDirectoryFixture(t *testing.T) directoryFixture {
	t.Helper()
	f := directoryFixture{pool: testdb.New(t)}
	f.worker = testdb.Worker(t, f.pool)
	f.exec(t, `INSERT INTO accounts (github_id, login, type) VALUES (1, 'acme', 'Organization'), (2, 'other', 'Organization');
		INSERT INTO installations (github_id, account_id, repository_selection) VALUES (11, 1, 'all'), (22, 2, 'all');
		INSERT INTO repositories (github_id, installation_id, owner_id, name, full_name, private, fork, archived, synced_at)
		VALUES (101, 11, 1, 'repo', 'acme/repo', false, false, false, now()),
		(102, 11, 1, 'removed', 'acme/removed', false, false, false, now()),
		(202, 22, 2, 'repo', 'other/repo', false, false, false, now());
		UPDATE repositories SET deleted_at = now() WHERE github_id = 102`)
	f.exec(t, `INSERT INTO teams (installation_id, github_id, slug, name, privacy) VALUES (22, 2002, 'other-team', 'Other Team', 'closed');
		INSERT INTO organization_members (installation_id, github_user_id, login, role) VALUES (22, 200, 'other-member', 'member');
		INSERT INTO team_repositories (installation_id, team_id, repository_id) VALUES (22, 2002, 202)`)
	if err := f.pool.QueryRow(t.Context(), `INSERT INTO users (github_id, login) VALUES (9, 'owner') RETURNING id`).Scan(&f.actor); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `INSERT INTO user_installations (user_id, installation_id) VALUES ($1, 11)`, f.actor)
	return f
}

func (f directoryFixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := f.pool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

func (f directoryFixture) start(t *testing.T) people.Run {
	t.Helper()
	var run people.Run
	err := store.WithWorker(t.Context(), f.worker, 11, func(tx pgx.Tx) error {
		var err error
		run, err = people.StartRun(t.Context(), tx, 11, directoryTime)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return run
}

func (f directoryFixture) stage(t *testing.T, runID int64, resource string, parent int64, page int, rows any, next people.Cursor) {
	t.Helper()
	if err := store.WithWorker(t.Context(), f.worker, 11, func(tx pgx.Tx) error {
		return people.StagePage(t.Context(), tx, runID, resource, parent, page, rows, next)
	}); err != nil {
		t.Fatal(err)
	}
}

func (f directoryFixture) publish(t *testing.T, runID int64) int64 {
	t.Helper()
	var generation int64
	err := store.WithWorker(t.Context(), f.worker, 11, func(tx pgx.Tx) error {
		var err error
		generation, err = people.Publish(t.Context(), tx, 11, runID, directoryTime.Add(time.Minute))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return generation
}

func directoryTeams() []people.Team {
	return []people.Team{
		{ID: 1001, Slug: "core", Name: "Core", Privacy: "closed"},
		{ID: 1002, Slug: "empty", Name: "Empty", Privacy: "secret"},
	}
}

// Finish the remaining resources after the top-level teams page has been staged.
func (f directoryFixture) finish(t *testing.T, runID int64, members []people.Member, teamMembers []people.Member) {
	t.Helper()
	f.stage(t, runID, people.ResourceMembers, 0, 1, members, people.Cursor{Resource: people.ResourceOwners, PageNumber: 1})
	f.stage(t, runID, people.ResourceOwners, 0, 1, []people.Member{{ID: 1, Login: "alice"}},
		people.Cursor{Resource: people.ResourceTeamMembers, TeamID: 1001, TeamSlug: "core", PageNumber: 1})
	f.stage(t, runID, people.ResourceTeamMembers, 1001, 1, teamMembers,
		people.Cursor{Resource: people.ResourceTeamMaintainers, TeamID: 1001, TeamSlug: "core", PageNumber: 1})
	f.stage(t, runID, people.ResourceTeamMaintainers, 1001, 1, []people.Member{{ID: 1, Login: "alice"}},
		people.Cursor{Resource: people.ResourceTeamRepositories, TeamID: 1001, TeamSlug: "core", PageNumber: 1})
	f.stage(t, runID, people.ResourceTeamRepositories, 1001, 1,
		[]people.Repository{{ID: 101}, {ID: 102}, {ID: 202}, {ID: 999}},
		people.Cursor{Resource: people.ResourceInvitations, PageNumber: 1})
	f.stage(t, runID, people.ResourceInvitations, 0, 1,
		[]people.Invitation{{ID: 500, Role: "direct_member", InvitedAt: directoryTime, TeamCount: 0}},
		people.Cursor{Resource: people.ResourceComplete})
}

func TestStartRunReplacesRunOlderThanResumeLimit(t *testing.T) {
	f := newDirectoryFixture(t)
	var staleID int64
	if err := f.pool.QueryRow(t.Context(), `INSERT INTO people_sync_runs (installation_id, started_at)
		VALUES (11, $1) RETURNING id`, directoryTime.Add(-48*time.Hour)).Scan(&staleID); err != nil {
		t.Fatal(err)
	}
	run := f.start(t)
	if run.ID == staleID {
		t.Fatalf("StartRun resumed the pruned run %d", staleID)
	}
	var n int
	if err := f.pool.QueryRow(t.Context(), `SELECT count(*) FROM people_sync_runs WHERE installation_id = 11 AND id = $1`, run.ID).Scan(&n); err != nil || n != 1 {
		t.Fatalf("returned run %d exists %d times (%v)", run.ID, n, err)
	}
	f.stage(t, run.ID, people.ResourceTeams, 0, 1, directoryTeams(), people.Cursor{Resource: people.ResourceMembers, PageNumber: 1})
}

func TestPublishPreservesDirectoryOnFailureAndResumesIdempotently(t *testing.T) {
	f := newDirectoryFixture(t)
	ctx := t.Context()
	members := []people.Member{{ID: 1, Login: "alice", Role: "member"}, {ID: 2, Login: "bob", Role: "admin"}}
	run := f.start(t)
	f.stage(t, run.ID, people.ResourceTeams, 0, 1, directoryTeams(), people.Cursor{Resource: people.ResourceMembers, PageNumber: 1})
	f.finish(t, run.ID, members, members)
	if generation := f.publish(t, run.ID); generation != 0 {
		t.Fatalf("directory before contribution publication scored generation %d", generation)
	}
	f.exec(t, `INSERT INTO scoring_state (installation_id, generation, last_ingested_at, data_as_of, input_version)
		VALUES (11, 7, $1, $1, 3)`, directoryTime)
	run = f.start(t)
	changed := directoryTeams()
	changed[0].Name = "Changed Core"
	f.stage(t, run.ID, people.ResourceTeams, 0, 1, changed, people.Cursor{Resource: people.ResourceTeams, PageNumber: 2, NextURL: "https://api.github.com/orgs/acme/teams?page=2"})
	err := store.WithWorker(ctx, f.worker, 11, func(tx pgx.Tx) error {
		_, err := people.Publish(ctx, tx, 11, run.ID, directoryTime)
		return err
	})
	if !errors.Is(err, people.ErrIncomplete) {
		t.Fatalf("partial publication = %v", err)
	}
	if err := store.WithWorker(ctx, f.worker, 11, func(tx pgx.Tx) error {
		return people.RecordFailure(ctx, tx, 11, "github_unavailable", directoryTime.Add(time.Second))
	}); err != nil {
		t.Fatal(err)
	}
	var oldName string
	if err := f.pool.QueryRow(ctx, `SELECT name FROM teams WHERE installation_id = 11 AND github_id = 1001`).Scan(&oldName); err != nil || oldName != "Core" {
		t.Fatalf("failed run replaced directory: %q, %v", oldName, err)
	}
	state, err := people.State(ctx, f.pool, f.actor, 11)
	if err != nil || state.LastErrorCode == nil || *state.LastErrorCode != "github_unavailable" || state.LastSucceededAt == nil {
		t.Fatalf("failure freshness = %+v, %v", state, err)
	}
	resumed := f.start(t)
	if resumed.ID != run.ID || resumed.Cursor.Resource != people.ResourceTeams || resumed.Cursor.PageNumber != 2 || resumed.Cursor.NextURL != "https://api.github.com/orgs/acme/teams?page=2" {
		t.Fatalf("resume = %+v, original = %+v", resumed, run)
	}
	// Replaying a completed page must not rewind the cursor or overwrite its normalized rows.
	f.stage(t, run.ID, people.ResourceTeams, 0, 1, directoryTeams(), people.Cursor{Resource: people.ResourceMembers, PageNumber: 1})
	resumed = f.start(t)
	if resumed.Cursor.Resource != people.ResourceTeams || resumed.Cursor.PageNumber != 2 {
		t.Fatalf("replay rewound cursor: %+v", resumed.Cursor)
	}
	var teams []people.Team
	err = store.WithWorker(ctx, f.worker, 11, func(tx pgx.Tx) error {
		var err error
		teams, err = people.RunTeams(ctx, tx, run.ID)
		return err
	})
	if err != nil || len(teams) != 2 || teams[0].ID != 1001 || teams[0].Name != "Changed Core" || teams[1].ID != 1002 {
		t.Fatalf("staged team sequence = %+v, %v", teams, err)
	}
	f.stage(t, run.ID, people.ResourceTeams, 0, 2, []people.Team{}, people.Cursor{Resource: people.ResourceMembers, PageNumber: 1})
	f.finish(t, run.ID, members, []people.Member{{ID: 1, Login: "alice"}})
	rollback := errors.New("simulated score enqueue failure")
	err = store.WithWorker(ctx, f.worker, 11, func(tx pgx.Tx) error {
		if _, err := people.Publish(ctx, tx, 11, run.ID, directoryTime); err != nil {
			return err
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
	if err := f.pool.QueryRow(ctx, `SELECT name FROM teams WHERE installation_id = 11 AND github_id = 1001`).Scan(&oldName); err != nil || oldName != "Core" {
		t.Fatalf("rolled back publication replaced directory: %q, %v", oldName, err)
	}
	if generation := f.publish(t, run.ID); generation != 8 {
		t.Fatalf("membership publication generation = %d, want 8", generation)
	}
	var generation int64
	var covered, asOf time.Time
	if err := f.pool.QueryRow(ctx, `SELECT generation, last_ingested_at, data_as_of FROM scoring_state WHERE installation_id = 11`).Scan(&generation, &covered, &asOf); err != nil || generation != 8 || !covered.Equal(directoryTime) || !asOf.Equal(directoryTime) {
		t.Fatalf("directory changed coverage: %d %s %s, %v", generation, covered, asOf, err)
	}
	var staging, associations int
	if err := f.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM people_sync_runs), (SELECT count(*) FROM team_repositories WHERE installation_id = 11)`).Scan(&staging, &associations); err != nil || staging != 0 || associations != 1 {
		t.Fatalf("staging=%d accessible repository associations=%d, %v", staging, associations, err)
	}
	var foreignAssociations int
	if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM team_repositories WHERE installation_id = 22`).Scan(&foreignAssociations); err != nil || foreignAssociations != 1 {
		t.Fatalf("publication changed foreign directory: %d, %v", foreignAssociations, err)
	}
	got, _, err := people.ListMembers(ctx, f.pool, f.actor, 11, "admin", "", "login", false, 0, 100)
	if err != nil || len(got) != 1 || got[0].ID != 1 || got[0].Role != "admin" {
		t.Fatalf("filtered stable-ID owner derivation = %+v, %v", got, err)
	}
	got, _, err = people.ListMembers(ctx, f.pool, f.actor, 11, "member", "", "login", false, 0, 100)
	if err != nil || len(got) != 1 || got[0].ID != 2 || got[0].Role != "member" {
		t.Fatalf("untrusted list role was retained = %+v, %v", got, err)
	}
	var maintainer string
	if err := f.pool.QueryRow(ctx, `SELECT role FROM team_memberships WHERE installation_id = 11 AND team_id = 1001 AND github_user_id = 1`).Scan(&maintainer); err != nil || maintainer != "maintainer" {
		t.Fatalf("stable-ID maintainer role = %q, %v", maintainer, err)
	}
	invitations, _, err := people.ListInvitations(ctx, f.pool, f.actor, 11, 0, 100)
	if err != nil || len(invitations) != 1 || invitations[0].InviteeID != nil || invitations[0].InviteeLogin != nil {
		t.Fatalf("unresolved invitation = %+v, %v", invitations, err)
	}
	state, err = people.State(ctx, f.pool, f.actor, 11)
	if err != nil || state.LastErrorCode != nil || state.LastSucceededAt == nil {
		t.Fatalf("successful freshness = %+v, %v", state, err)
	}
}

func TestPublishCanonicalDigestTracksMembershipAndEmptyRemovedTeams(t *testing.T) {
	f := newDirectoryFixture(t)
	members := []people.Member{{ID: 1, Login: "alice"}, {ID: 2, Login: "bob"}}
	run := f.start(t)
	f.stage(t, run.ID, people.ResourceTeams, 0, 1, directoryTeams(), people.Cursor{Resource: people.ResourceMembers, PageNumber: 1})
	f.finish(t, run.ID, members, members)
	f.publish(t, run.ID)
	f.exec(t, `INSERT INTO scoring_state (installation_id, generation) VALUES (11, 3)`)
	for _, tc := range []struct {
		name    string
		teams   []people.Team
		members []people.Member
		want    int64
	}{
		{"reordered_identical_directory", []people.Team{directoryTeams()[1], directoryTeams()[0]}, []people.Member{members[1], members[0]}, 0},
		{"membership_removed", directoryTeams(), members[:1], 4},
		{"empty_team_removed", directoryTeams()[:1], members[:1], 5},
		{"empty_team_added", directoryTeams(), members[:1], 6},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run := f.start(t)
			f.stage(t, run.ID, people.ResourceTeams, 0, 1, tc.teams, people.Cursor{Resource: people.ResourceMembers, PageNumber: 1})
			f.finish(t, run.ID, members, tc.members)
			if got := f.publish(t, run.ID); got != tc.want {
				t.Fatalf("scoring generation = %d, want %d", got, tc.want)
			}
		})
	}
	// Removing every team still publishes a meaningful empty directory.
	run = f.start(t)
	f.stage(t, run.ID, people.ResourceTeams, 0, 1, []people.Team{}, people.Cursor{Resource: people.ResourceComplete})
	if got := f.publish(t, run.ID); got != 7 {
		t.Fatalf("all teams removed generation = %d", got)
	}
	var remaining int
	if err := f.pool.QueryRow(t.Context(), `SELECT count(*) FROM teams WHERE installation_id = 11`).Scan(&remaining); err != nil || remaining != 0 {
		t.Fatalf("removed teams remain: %d, %v", remaining, err)
	}
}

func TestDirectoryReadsRequireGrantAndPageByLogin(t *testing.T) {
	f := newDirectoryFixture(t)
	ctx := t.Context()
	if _, err := people.State(ctx, f.pool, f.actor, 22); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("foreign freshness = %v", err)
	}
	if _, _, err := people.ListMembers(ctx, f.pool, f.actor, 22, "", "", "login", false, 0, 100); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("foreign members = %v", err)
	}
	if _, _, err := people.ListInvitations(ctx, f.pool, f.actor, 22, 0, 100); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("foreign invitations = %v", err)
	}
	members, total, err := people.ListMembers(ctx, f.pool, f.actor, 11, "", "", "login", false, 0, 100)
	if err != nil || members == nil || len(members) != 0 || total != 0 {
		t.Fatalf("never synced members = %#v total %d, %v", members, total, err)
	}
	invitations, total, err := people.ListInvitations(ctx, f.pool, f.actor, 11, 0, 100)
	if err != nil || invitations == nil || len(invitations) != 0 || total != 0 {
		t.Fatalf("never synced invitations = %#v total %d, %v", invitations, total, err)
	}
	state, err := people.State(ctx, f.pool, f.actor, 11)
	if err != nil || state.LastSucceededAt != nil {
		t.Fatalf("never synced freshness = %+v, %v", state, err)
	}
	for id := 1; id <= 102; id++ {
		f.exec(t, `INSERT INTO organization_members (installation_id, github_user_id, login, role) VALUES (11, $1, $2, 'member')`, id, fmt.Sprintf("User-%03d", 103-id))
		f.exec(t, `INSERT INTO organization_invitations (installation_id, github_id, role, invited_at, team_count) VALUES (11, $1, 'direct_member', $2, 0)`, id, directoryTime)
	}
	members, total, err = people.ListMembers(ctx, f.pool, f.actor, 11, "all", "", "login", false, 0, 100)
	if err != nil || len(members) != 100 || total != 102 || members[0].ID != 102 || members[99].ID != 3 {
		t.Fatalf("first members page = %d total %d, %v", len(members), total, err)
	}
	members, total, err = people.ListMembers(ctx, f.pool, f.actor, 11, "all", "", "login", false, 100, 100)
	if err != nil || len(members) != 2 || total != 102 || members[0].ID != 2 || members[1].ID != 1 {
		t.Fatalf("next members = %+v total %d, %v", members, total, err)
	}
	members, total, err = people.ListMembers(ctx, f.pool, f.actor, 11, "all", "", "login", false, 200, 100)
	if err != nil || len(members) != 0 || total != 102 {
		t.Fatalf("past-end members = %+v total %d, %v", members, total, err)
	}
	members, total, err = people.ListMembers(ctx, f.pool, f.actor, 11, "all", "uSeR-00", "login", false, 0, 25)
	if err != nil || len(members) != 9 || total != 9 || members[0].ID != 102 {
		t.Fatalf("searched members = %+v total %d, %v", members, total, err)
	}
	if members, total, err = people.ListMembers(ctx, f.pool, f.actor, 11, "all", "%", "login", false, 0, 25); err != nil || len(members) != 0 || total != 0 {
		t.Fatalf("wildcard search was not literal = %+v total %d, %v", members, total, err)
	}
	invitations, total, err = people.ListInvitations(ctx, f.pool, f.actor, 11, 100, 100)
	if err != nil || len(invitations) != 2 || total != 102 || invitations[0].ID != 2 || invitations[1].ID != 1 {
		t.Fatalf("next invitations = %+v total %d, %v", invitations, total, err)
	}
	if _, _, err := people.ListMembers(ctx, f.pool, f.actor, 11, "", "", "login", false, 0, 101); !errors.Is(err, store.ErrInvalidPage) {
		t.Fatalf("oversized page = %v", err)
	}
	f.exec(t, `DELETE FROM user_installations WHERE user_id = $1 AND installation_id = 11`, f.actor)
	if _, _, err := people.ListMembers(ctx, f.pool, f.actor, 11, "", "", "login", false, 0, 100); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("revoked grant members = %v", err)
	}
}

func TestPublishTracksEmptyTeamRepositoryRestrictionsWithoutScoringGenerationZero(t *testing.T) {
	f := newDirectoryFixture(t)
	f.exec(t, `INSERT INTO scoring_state (installation_id, generation) VALUES (11, 0)`)
	for _, tc := range []struct {
		name         string
		repositories []people.Repository
		want         int64
	}{
		{"no_contributions_yet", []people.Repository{}, 0},
		{"repository_added_to_empty_team", []people.Repository{{ID: 101}}, 2},
		{"all_repositories_removed", []people.Repository{}, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run := f.start(t)
			f.stage(t, run.ID, people.ResourceTeams, 0, 1, directoryTeams()[:1],
				people.Cursor{Resource: people.ResourceTeamRepositories, TeamID: 1001, TeamSlug: "core", PageNumber: 1})
			f.stage(t, run.ID, people.ResourceTeamRepositories, 1001, 1, tc.repositories,
				people.Cursor{Resource: people.ResourceComplete})
			if got := f.publish(t, run.ID); got != tc.want {
				t.Fatalf("empty-team repository scoring generation = %d, want %d", got, tc.want)
			}
			if tc.want == 0 {
				var generation int64
				if err := f.pool.QueryRow(t.Context(), `SELECT generation FROM scoring_state WHERE installation_id = 11`).Scan(&generation); err != nil || generation != 0 {
					t.Fatalf("directory scored generation zero: %d, %v", generation, err)
				}
				f.exec(t, `UPDATE scoring_state SET generation = 1 WHERE installation_id = 11`)
			}
		})
	}
}

func TestWorkerDirectoryRejectsMissingAndForeignContext(t *testing.T) {
	f := newDirectoryFixture(t)
	ctx := t.Context()
	run := f.start(t)
	for _, tc := range []struct {
		name           string
		installationID int64
	}{
		{name: "missing"},
		{name: "foreign", installationID: 22},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scoped := func(fn func(pgx.Tx) error) error {
				return pgx.BeginFunc(ctx, f.worker, func(tx pgx.Tx) error {
					if tc.installationID != 0 {
						if err := store.BindWorker(ctx, tx, tc.installationID); err != nil {
							return err
						}
					}
					return fn(tx)
				})
			}
			if err := scoped(func(tx pgx.Tx) error {
				_, err := people.InstallationIdentity(ctx, tx, 11)
				return err
			}); !errors.Is(err, store.ErrNotFound) {
				t.Fatalf("unbound directory identity = %v", err)
			}
			if err := scoped(func(tx pgx.Tx) error {
				_, err := people.StartRun(ctx, tx, 11, directoryTime)
				return err
			}); !errors.Is(err, store.ErrNotFound) {
				t.Fatalf("unbound directory start = %v", err)
			}
			if err := scoped(func(tx pgx.Tx) error {
				return people.StagePage(ctx, tx, run.ID, people.ResourceTeams, 0, 1,
					directoryTeams(), people.Cursor{Resource: people.ResourceComplete})
			}); err == nil {
				t.Fatal("unbound directory checkpoint succeeded")
			}
			if err := scoped(func(tx pgx.Tx) error {
				return people.RecordFailure(ctx, tx, 11, "github_unavailable", directoryTime)
			}); err == nil {
				t.Fatal("unbound directory failure write succeeded")
			}
			if err := scoped(func(tx pgx.Tx) error {
				_, err := people.Publish(ctx, tx, 11, run.ID, directoryTime)
				return err
			}); err == nil {
				t.Fatal("unbound directory publication succeeded")
			}
		})
	}
	if resumed := f.start(t); resumed.ID != run.ID || resumed.Cursor.Resource != people.ResourceTeams {
		t.Fatalf("denied checkpoint changed owned directory: %+v", resumed)
	}
}
