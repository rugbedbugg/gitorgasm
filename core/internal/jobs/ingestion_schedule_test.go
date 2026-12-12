package jobs_test

import (
	"errors"
	"testing"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/ingest"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/sync"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

func TestSyncCoalescesOnlyQueuedFullIngestion(t *testing.T) {
	pool, gh := setup(t, &fakeGitHub{})
	seedStale(t, pool)
	worker := &sync.Worker{Pool: testdb.Worker(t, pool), GitHub: gh}
	client, err := queue.NewInsertClient(pool)
	if err != nil {
		t.Fatal(err)
	}
	args := queue.IngestContributions{InstallationID: instID}

	for _, tc := range []struct {
		state       string
		wantNewJobs int
	}{
		{state: "available", wantNewJobs: 0},
		{state: "scheduled", wantNewJobs: 0},
		{state: "retryable", wantNewJobs: 0},
		{state: "pending", wantNewJobs: 1},
		{state: "running", wantNewJobs: 1},
		{state: "completed", wantNewJobs: 1},
	} {
		t.Run(tc.state, func(t *testing.T) {
			ctx := t.Context()
			if _, err := pool.Exec(ctx, `DELETE FROM river_job WHERE kind = $1`, args.Kind()); err != nil {
				t.Fatal(err)
			}
			// The old minute bucket must not prevent matching an earlier queued job.
			first, err := client.Insert(ctx, args, &river.InsertOpts{ScheduledAt: time.Now().Add(-time.Hour)})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := pool.Exec(ctx, `UPDATE river_job SET state = $2::river_job_state,
				attempted_at = CASE WHEN $2 IN ('scheduled', 'retryable', 'running', 'completed') THEN now() END,
				finalized_at = CASE WHEN $2 = 'completed' THEN now() END WHERE id = $1`, first.Job.ID, tc.state); err != nil {
				t.Fatal(err)
			}
			if err := work(t, worker); err != nil {
				t.Fatal(err)
			}
			var added int
			if err := pool.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE kind = $1 AND id <> $2`, args.Kind(), first.Job.ID).Scan(&added); err != nil {
				t.Fatal(err)
			}
			if added != tc.wantNewJobs {
				t.Fatalf("new full ingestion jobs = %d, want %d", added, tc.wantNewJobs)
			}
		})
	}
}

func TestSyncSchedulesFullIngestionWhilePriorJobIsClaimed(t *testing.T) {
	pool, gh := setup(t, &fakeGitHub{})
	seedStale(t, pool)
	worker := &sync.Worker{Pool: testdb.Worker(t, pool), GitHub: gh}
	ctx := t.Context()
	if err := work(t, worker); err != nil {
		t.Fatal(err)
	}
	claim, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = claim.Rollback(t.Context()) }()
	args := queue.IngestContributions{InstallationID: instID}
	var runningID int64
	// Mirror River's fetch transition and leave it uncommitted: another snapshot still sees available.
	if err := claim.QueryRow(ctx, `UPDATE river_job SET state = 'running', attempt = 1, attempted_at = now()
		WHERE kind = $1 AND state = 'available' RETURNING id`, args.Kind()).Scan(&runningID); err != nil {
		t.Fatal(err)
	}
	if err := worker.Work(ctx, &river.Job[queue.SyncInstallation]{Args: queue.SyncInstallation{InstallationID: instID}}); err != nil {
		t.Fatalf("sync during a River claim: %v", err)
	}
	if err := claim.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	var followups int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE kind = $1 AND state = 'available' AND id <> $2`,
		args.Kind(), runningID).Scan(&followups); err != nil || followups != 1 {
		t.Fatalf("new runnable full ingestion jobs = %d, %v", followups, err)
	}
}

func TestSyncRecoversUnpublishedScoresWithoutDuplicatingActiveWork(t *testing.T) {
	pool, gh := setup(t, &fakeGitHub{})
	ctx := t.Context()
	if err := tenancy.UpsertInstallation(ctx, pool, &models.Installation{
		ID: instID, RepositorySelection: "all", Account: &models.Account{ID: 100, Login: "acme", Type: "Organization"},
	}); err != nil {
		t.Fatal(err)
	}
	client, err := queue.NewInsertClient(pool)
	if err != nil {
		t.Fatal(err)
	}
	args := queue.ScoreOrganization{InstallationID: instID, Generation: 2}
	failed, err := client.Insert(ctx, args, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE river_job SET state = 'discarded', finalized_at = now() WHERE id = $1`, failed.Job.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO scoring_state (installation_id, generation, scored_generation) VALUES ($1, 2, 1)`, instID); err != nil {
		t.Fatal(err)
	}
	worker := &sync.Worker{Pool: testdb.Worker(t, pool), GitHub: gh}
	for range 2 {
		if err := work(t, worker); err != nil {
			t.Fatal(err)
		}
	}
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM river_job
		WHERE kind = $1 AND state = 'available' AND args->>'installation_id' = $2::bigint::text AND args->>'generation' = '2'`,
		args.Kind(), instID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("runnable retry jobs for the unpublished generation = %d, %v", count, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE scoring_state SET generation = 3, scored_generation = 3 WHERE installation_id = $1`, instID); err != nil {
		t.Fatal(err)
	}
	if err := work(t, worker); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE kind = $1 AND state = 'available'`,
		args.Kind()).Scan(&count); err != nil || count != 1 {
		t.Fatalf("runnable jobs after latest generation was published = %d, %v", count, err)
	}
}

// A full collection starts at least store.SyncGap after the previous one started, counted from that
// moment and not from the UTC day. The boundary is exact, and another organization is unaffected.
func TestFullCollectionGapIsRollingAndPerOrganization(t *testing.T) {
	pool, _ := setup(t, &fakeGitHub{})
	seedStale(t, pool)
	ctx := t.Context()
	other := int64(instID + 1)
	if err := tenancy.UpsertInstallation(ctx, pool, &models.Installation{ID: other, RepositorySelection: "all",
		Account: &models.Account{ID: 200, Login: "globex", Type: "Organization"}}); err != nil {
		t.Fatal(err)
	}
	// The last pass started just before UTC midnight. A UTC-day gate would allow another minutes later.
	previous := time.Date(2026, 12, 6, 23, 58, 0, 0, time.UTC)
	for _, id := range []int64{instID, other} {
		if _, err := pool.Exec(ctx, `INSERT INTO contribution_runs(installation_id, window_end, started_at, completed_at, input_version)
			VALUES ($1, $2, $2, $2, $3)`, id, previous, contributions.InputVersion); err != nil {
			t.Fatal(err)
		}
	}
	runs := func(id int64) (n int) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM contribution_runs WHERE installation_id = $1 AND source_scope IS NULL`, id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	ingest := func(id int64, at time.Time) {
		t.Helper()
		w := &ingest.Worker{Pool: testdb.Worker(t, pool), Now: func() time.Time { return at }}
		// A started pass snoozes while its repository jobs run; that is not a failure.
		err := w.Work(ctx, &river.Job[queue.IngestContributions]{JobRow: &rivertype.JobRow{ID: 1}, Args: queue.IngestContributions{InstallationID: id}})
		if _, snoozed := errors.AsType[*river.JobSnoozeError](err); err != nil && !snoozed {
			t.Fatal(err)
		}
	}

	ingest(instID, previous.Add(4*time.Minute)) // just after midnight
	ingest(instID, previous.Add(store.SyncGap-time.Second))
	if got := runs(instID); got != 1 {
		t.Fatalf("full passes after one second short of the gap = %d, want 1", got)
	}
	ingest(instID, previous.Add(store.SyncGap))
	if got := runs(instID); got != 2 {
		t.Fatalf("full passes at the end of the gap = %d, want 2", got)
	}
	// The second organization has not started again, so its own gap is still open.
	if got := runs(other); got != 1 {
		t.Fatalf("another organization's passes = %d, want 1", got)
	}
	ingest(other, previous.Add(store.SyncGap-time.Second))
	if got := runs(other); got != 1 {
		t.Fatalf("another organization's passes after its own gap = %d, want 1", got)
	}

	// A pass under an older input version is always rebuilt.
	if _, err := pool.Exec(ctx, `UPDATE contribution_runs SET input_version = $2 WHERE installation_id = $1`, other, contributions.InputVersion-1); err != nil {
		t.Fatal(err)
	}
	ingest(other, previous.Add(time.Hour))
	if got := runs(other); got != 2 {
		t.Fatalf("passes after an input version change = %d, want 2", got)
	}
}
