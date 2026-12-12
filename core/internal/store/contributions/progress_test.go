package contributions_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
)

func TestPendingRunKindKeepsPausedPassAheadOfNewerSourceWork(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	assertKind := func(want string, at ...time.Time) {
		t.Helper()
		now := sourceTime
		if len(at) > 0 {
			now = at[0]
		}
		var got string
		err := store.WithWorker(ctx, f.worker, 11, func(tx pgx.Tx) error {
			var err error
			got, err = contributions.PendingRunKind(ctx, tx, 11, now)
			return err
		})
		if err != nil || got != want {
			t.Fatalf("pending kind=%q want=%q err=%v", got, want, err)
		}
	}
	// Old-version or stale (> 7d) staging cannot block the other ingestion mode indefinitely.
	f.exec(t, `INSERT INTO contribution_runs (installation_id, window_end, input_version) VALUES (11, $1, 0)`, sourceTime)
	assertKind("")
	f.exec(t, `INSERT INTO contribution_runs (installation_id, window_end, started_at, input_version, source_repository_id, source_scope, dirty_revision)
		VALUES (11, $1, $2, $3, 101, 'commits', 1)`, sourceTime, sourceTime.Add(-8*24*time.Hour), contributions.InputVersion)
	assertKind("", sourceTime)
	f.exec(t, `DELETE FROM contribution_runs WHERE installation_id = 11`)
	run := f.begin(t, sourceTime)
	f.claim(t, run, 101)
	f.mark(t, "issue:3", false, false)
	assertKind("full")
	resumed, err := f.open(ctx, sourceTime.Add(time.Hour))
	if err != nil || resumed == nil || resumed.ID != run.ID {
		t.Fatalf("paused full pass lost: %+v %v", resumed, err)
	}
	assertKind("full")
	for _, repositoryID := range []int64{101, 102} {
		f.claim(t, resumed, repositoryID)
		f.stage(t, resumed.ID, repositoryID, models.ContributionPage{Next: models.ContributionCursor{Phase: models.PhaseDone}})
	}
	f.publish(t, run.ID)
	assertKind("")
	source := f.dirty(t, sourceTime.Add(2*time.Hour))
	if source == nil {
		t.Fatal("dirty source disappeared while earlier full run completed")
	}
	assertKind("scoped")
	// Reopening the full-run path cannot hide the unfinished scoped pass.
	if run, err := f.open(ctx, sourceTime.Add(3*time.Hour)); err != nil || run != nil {
		t.Fatalf("scoped pass incorrectly exposed as full: %+v %v", run, err)
	}
	assertKind("scoped")
	f.claim(t, source.Run, 101)
	f.stage(t, source.Run.ID, 101, models.ContributionPage{Next: models.ContributionCursor{Phase: models.PhaseDone}})
	f.publishDirty(t, source)
	assertKind("")
}

func TestWorkerContributionProgressRejectsMissingAndForeignContext(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	run := f.begin(t, sourceTime)
	f.claim(t, run, 101)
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
				var n int64
				err := tx.QueryRow(ctx, `SELECT count(*) FROM repositories WHERE installation_id = 11`).Scan(&n)
				if err == nil && n != 0 {
					t.Fatalf("unbound tenant repositories visible: %d", n)
				}
				return err
			}); err != nil {
				t.Fatal(err)
			}
			if err := scoped(func(tx pgx.Tx) error {
				open, err := contributions.OpenContributionRun(ctx, tx, 11, sourceTime)
				if err == nil && open != nil {
					t.Fatalf("unbound contribution run visible: %+v", open)
				}
				return err
			}); err != nil {
				t.Fatal(err)
			}
			if err := scoped(func(tx pgx.Tx) error {
				_, err := contributions.BeginContributionRun(ctx, tx, 11, sourceTime)
				return err
			}); err == nil {
				t.Fatal("unbound contribution run creation succeeded")
			}
			if err := scoped(func(tx pgx.Tx) error {
				return contributions.StageContributionPage(ctx, tx, run.ID, 101,
					models.ContributionPage{Next: models.ContributionCursor{Phase: models.PhaseDone}})
			}); err == nil {
				t.Fatal("unbound contribution checkpoint succeeded")
			}
			if err := scoped(func(tx pgx.Tx) error {
				_, err := contributions.PublishContributionRun(ctx, tx, run.ID, 11)
				return err
			}); err == nil {
				t.Fatal("unbound contribution publication succeeded")
			}
		})
	}
	if progress := f.claim(t, run, 101); progress.Finished() {
		t.Fatal("denied checkpoints advanced owned progress")
	}
}

func TestRepositoryCheckpointReplayPreservesTimeAndCountsUniqueEvents(t *testing.T) {
	f := newFixture(t)
	run := f.begin(t, sourceTime)
	f.claim(t, run, 101)
	ctx := t.Context()
	checkpoint := func() (*int64, *time.Time) {
		t.Helper()
		var count *int64
		var at *time.Time
		if err := f.pool.QueryRow(ctx, `SELECT events_collected, checkpoint_at
			FROM contribution_run_repositories WHERE run_id = $1 AND repository_id = 101`, run.ID).Scan(&count, &at); err != nil {
			t.Fatal(err)
		}
		return count, at
	}
	if count, at := checkpoint(); count != nil || at != nil {
		t.Fatalf("claim produced a checkpoint: count = %v, time = %v", count, at)
	}
	page := models.ContributionPage{
		Events: []models.Contribution{contribution("first", "commit", "commits", sourceTime.Add(-time.Minute))},
		Next: models.ContributionCursor{
			Phase: models.PhaseCommits, ItemID: "first", NestedStep: "commit_associations",
			NestedURL: "/private-cursor", NestedState: json.RawMessage(`{"parent":{},"commit_refresh":true}`),
		},
	}
	f.stage(t, run.ID, 101, page)
	if count, at := checkpoint(); count == nil || *count != 1 || at == nil {
		t.Fatalf("first checkpoint: count = %v, time = %v", count, at)
	}

	// A fixed old time makes the replay and advancement checks independent of clock resolution.
	prior := time.Unix(0, 0).UTC()
	f.exec(t, `UPDATE contribution_run_repositories SET checkpoint_at = $2 WHERE run_id = $1 AND repository_id = 101`, run.ID, prior)
	page.Next.NestedState = json.RawMessage(`{"commit_refresh":true,"parent":{}}`)
	f.stage(t, run.ID, 101, page)
	if count, at := checkpoint(); count == nil || *count != 1 || at == nil || !at.Equal(prior) {
		t.Fatalf("replay changed the count or checkpoint time: count = %v, time = %v", count, at)
	}

	page.Events[0].Login = "updated"
	page.Events = append(page.Events, contribution("second", "commit", "commits", sourceTime.Add(-2*time.Minute)))
	page.Next.NestedState = json.RawMessage(`{"parent":{}}`)
	f.stage(t, run.ID, 101, page)
	if count, at := checkpoint(); count == nil || *count != 2 || at == nil || !at.After(prior) {
		t.Fatalf("nested checkpoint did not advance: count = %v, time = %v", count, at)
	}
	var login string
	if err := f.pool.QueryRow(ctx, `SELECT user_login FROM staged_contributions
		WHERE run_id = $1 AND repository_id = 101 AND event_id = 'first'`, run.ID).Scan(&login); err != nil || login != "updated" {
		t.Fatalf("replayed event metadata = %q, err = %v", login, err)
	}

	if err := store.WithWorker(ctx, f.worker, 11, func(tx pgx.Tx) error {
		return contributions.SkipRunRepository(ctx, tx, run.ID, 101)
	}); err != nil {
		t.Fatal(err)
	}
	var staged int
	if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM staged_contributions WHERE run_id = $1`, run.ID).Scan(&staged); err != nil || staged != 0 {
		t.Fatalf("skip retained %d staged events, err = %v", staged, err)
	}
	if count, at := checkpoint(); count != nil || at != nil {
		t.Fatalf("skip retained checkpoint: count = %v, time = %v", count, at)
	}
}
