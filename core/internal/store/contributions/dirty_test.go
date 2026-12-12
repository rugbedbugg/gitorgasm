package contributions_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
)

func (f fixture) mark(t *testing.T, scope string, deleted, full bool) {
	t.Helper()
	if err := store.WithWorker(t.Context(), f.worker, 11, func(tx pgx.Tx) error {
		return contributions.MarkDirtySource(t.Context(), tx, 11, 101, scope, sourceTime, deleted, full)
	}); err != nil {
		t.Fatal(err)
	}
}

func (f fixture) dirty(t *testing.T, now time.Time) *contributions.DirtySource {
	t.Helper()
	var dirty *contributions.DirtySource
	if err := store.WithWorker(t.Context(), f.worker, 11, func(tx pgx.Tx) error {
		var err error
		dirty, err = contributions.ClaimDirtySource(t.Context(), tx, 11, now)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return dirty
}

func (f fixture) publishDirty(t *testing.T, dirty *contributions.DirtySource) int64 {
	t.Helper()
	var generation int64
	if err := store.WithWorker(t.Context(), f.worker, 11, func(tx pgx.Tx) error {
		var err error
		generation, err = contributions.PublishDirtySource(t.Context(), tx, dirty)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return generation
}

func TestDirtyRevisionCASForcedHistoryAndIndependentCoverage(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	f.exec(t, `INSERT INTO scoring_state (installation_id, generation, input_version, last_ingested_at, data_as_of)
		VALUES (11, 7, $2, $1, $1)`, sourceTime, contributions.InputVersion)
	f.exec(t, `INSERT INTO repository_ingest_state (repository_id, ingested_until) VALUES (101, $1)`, sourceTime)
	f.exec(t, `INSERT INTO contribution_events (installation_id, repository_id, event_id, user_id, user_login, kind, occurred_at, is_bot, source_scope)
		VALUES (11, 101, 'rewritten-old', 1001, 'alice', 'commit', $1, false, 'commits'),
		(11, 101, 'unrelated', 1001, 'alice', 'issue_open', $1, false, 'issue:4')`, sourceTime.AddDate(-2, 0, 0))
	f.exec(t, `INSERT INTO contribution_daily_rollups (installation_id, repository_id, user_id, day, kind, is_bot, event_count, additions, deletions)
		VALUES (11,101,1001,($1::timestamptz AT TIME ZONE 'UTC')::date,'commit',false,1,1,0)`, sourceTime.AddDate(-2, 0, 0))
	f.mark(t, "commits", false, true)
	claimed := f.dirty(t, sourceTime.Add(time.Hour))
	if claimed == nil || claimed.Revision != 1 || !claimed.FullHistory {
		t.Fatalf("forced claim=%+v", claimed)
	}
	progress := f.claim(t, claimed.Run, 101)
	if progress.Window.CommitsSince.Year() != 2008 {
		t.Fatalf("forced push did not replace full branch history: %+v", progress.Window)
	}
	f.stage(t, claimed.Run.ID, 101, models.ContributionPage{Events: []models.Contribution{contribution("replacement", "commit", "commits", sourceTime)}, Next: models.ContributionCursor{Phase: models.PhaseDone}})
	// A newer ordinary push must survive acknowledgement of the force-push revision.
	f.mark(t, "commits", false, false)
	resumed := f.dirty(t, sourceTime.Add(2*time.Hour))
	if resumed.Run.ID != claimed.Run.ID || !resumed.Run.WindowEnd.Equal(claimed.Run.WindowEnd) || resumed.Revision != 1 {
		t.Fatalf("new delivery restarted durable claim: %+v", resumed)
	}
	if generation := f.publishDirty(t, claimed); generation != 8 {
		t.Fatalf("scoped generation=%d", generation)
	}
	if got := f.ids(t); !reflect.DeepEqual(got, []string{"replacement", "unrelated"}) {
		t.Fatalf("forced replacement result: %v", got)
	}
	var revision int64
	var force bool
	if err := f.pool.QueryRow(ctx, `SELECT revision, full_history FROM contribution_dirty_sources WHERE installation_id = 11`).Scan(&revision, &force); err != nil {
		t.Fatal(err)
	}
	if revision != 2 || !force {
		t.Fatalf("arrival during collection lost: revision=%d force=%t", revision, force)
	}
	var covered, asOf, watermark time.Time
	var version int
	if err := f.pool.QueryRow(ctx, `SELECT s.last_ingested_at, s.data_as_of, s.input_version, r.ingested_until
		FROM scoring_state s CROSS JOIN repository_ingest_state r WHERE s.installation_id = 11 AND r.repository_id = 101`).Scan(&covered, &asOf, &version, &watermark); err != nil {
		t.Fatal(err)
	}
	if !covered.Equal(sourceTime) || !watermark.Equal(sourceTime) || !asOf.Equal(claimed.Run.WindowEnd) || version != contributions.InputVersion {
		t.Fatalf("scoped refresh fabricated full coverage: covered=%s asOf=%s watermark=%s version=%d", covered, asOf, watermark, version)
	}
	next := f.dirty(t, sourceTime.Add(3*time.Hour))
	if next.Revision != 2 || next.Run.ID == claimed.Run.ID {
		t.Fatalf("new revision not claimed separately: %+v", next)
	}
	f.claim(t, next.Run, 101)
	f.stage(t, next.Run.ID, 101, models.ContributionPage{Events: []models.Contribution{contribution("replacement", "commit", "commits", sourceTime)}, Next: models.ContributionCursor{Phase: models.PhaseDone}})
	f.publishDirty(t, next)
	if pending := f.dirty(t, sourceTime.Add(4*time.Hour)); pending != nil {
		t.Fatalf("acknowledged revision remains pending: %+v", pending)
	}
	var obsolete int
	if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM contribution_daily_rollups WHERE installation_id = 11 AND kind = 'commit'
		AND day < ($1::timestamptz AT TIME ZONE 'UTC')::date`, sourceTime).Scan(&obsolete); err != nil || obsolete != 0 {
		t.Fatalf("removed historical rollup survived: count=%d err=%v", obsolete, err)
	}
}

func TestDirtySourceCompleteReplacementDeletionAndPermissionLoss(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	f.exec(t, `INSERT INTO contribution_events (installation_id, repository_id, event_id, user_id, user_login, kind, occurred_at, is_bot, source_scope)
		VALUES (11, 101, 'obsolete-review', 1001, 'alice', 'review', $1, false, 'pull:8'),
		(11, 101, 'comment', 1001, 'alice', 'comment', $1, false, 'comment:9'),
		(11, 101, 'commit', 1001, 'alice', 'commit', $1, false, 'commits')`, sourceTime.AddDate(-1, 0, 0))
	f.mark(t, "pull:8", false, false)
	d := f.dirty(t, sourceTime)
	progress := f.claim(t, d.Run, 101)
	if progress.Window.ActivitySince.Year() != 2008 {
		t.Fatalf("delayed source refresh truncated history: %+v", progress.Window)
	}
	f.stage(t, d.Run.ID, 101, models.ContributionPage{Events: []models.Contribution{contribution("open", "pr_open", "pull:8", sourceTime.AddDate(-1, 0, 0)), contribution("commit", "commit", "commits", sourceTime.AddDate(-1, 0, 0))}, Next: models.ContributionCursor{Phase: models.PhaseDone}})
	f.publishDirty(t, d)
	if got := f.ids(t); !reflect.DeepEqual(got, []string{"comment", "commit", "open"}) {
		t.Fatalf("complete source failed to remove dismissed review: %v", got)
	}
	f.mark(t, "comment:9", true, false)
	d = f.dirty(t, sourceTime.Add(time.Hour))
	f.claim(t, d.Run, 101)
	// Losing repository access cannot acknowledge a signed tombstone or erase history.
	if err := store.WithWorker(ctx, f.worker, 11, func(tx pgx.Tx) error { return contributions.SkipDirtySource(ctx, tx, d) }); err != nil {
		t.Fatal(err)
	}
	if got := f.ids(t); !reflect.DeepEqual(got, []string{"comment", "commit", "open"}) {
		t.Fatalf("permission failure deleted published history: %v", got)
	}
	d = f.dirty(t, sourceTime.Add(2*time.Hour))
	if d == nil || !d.IsDeleted {
		t.Fatalf("permission failure lost dirty tombstone: %+v", d)
	}
	if err := store.WithWorker(ctx, f.worker, 11, func(tx pgx.Tx) error {
		_, err := contributions.DirtyRepository(ctx, tx, 11, 101)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	f.claim(t, d.Run, 101)
	f.stage(t, d.Run.ID, 101, models.ContributionPage{Next: models.ContributionCursor{Phase: models.PhaseDone}})
	f.publishDirty(t, d)
	if got := f.ids(t); !reflect.DeepEqual(got, []string{"commit", "open"}) {
		t.Fatalf("confirmed deletion failed: %v", got)
	}
}

func TestDirtyRejectsForeignInactiveRepositoriesAndPrunesSoftDeletes(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	for _, tc := range []struct {
		name                         string
		installationID, repositoryID int64
	}{
		{name: "foreign repository", installationID: 11, repositoryID: 202},
		{name: "unknown repository", installationID: 11, repositoryID: 404},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := store.WithWorker(ctx, f.worker, tc.installationID, func(tx pgx.Tx) error {
				return contributions.MarkDirtySource(ctx, tx, tc.installationID, tc.repositoryID, "commits", sourceTime, false, false)
			})
			if !errors.Is(err, pgx.ErrNoRows) {
				t.Fatalf("foreign dirty mark=%v", err)
			}
		})
	}
	f.exec(t, `UPDATE installations SET suspended_at = now() WHERE github_id = 11`)
	if err := store.WithWorker(ctx, f.worker, 11, func(tx pgx.Tx) error {
		return contributions.MarkDirtySource(ctx, tx, 11, 101, "commits", sourceTime, false, false)
	}); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("suspended mark=%v", err)
	}
	f.exec(t, `UPDATE installations SET suspended_at = NULL WHERE github_id = 11`)
	f.mark(t, "commits", false, false)
	d := f.dirty(t, sourceTime)
	f.claim(t, d.Run, 101)
	f.exec(t, `UPDATE repositories SET deleted_at = now() WHERE github_id = 101`)
	if pending := f.dirty(t, sourceTime.Add(time.Hour)); pending != nil {
		t.Fatalf("soft-deleted repository permanently dirty: %+v", pending)
	}
	var runs int
	if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM contribution_runs WHERE id = $1`, d.Run.ID).Scan(&runs); err != nil || runs != 0 {
		t.Fatalf("soft-deleted repository staging survived: count=%d err=%v", runs, err)
	}
}
