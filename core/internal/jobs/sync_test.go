package jobs_test

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/sync"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/scores"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/webhooks"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

func TestSyncMirrorsRepositoriesAndTombstonesRemoved(t *testing.T) {
	f := &fakeGitHub{}
	pool, gh := setup(t, f)
	seedStale(t, pool)
	w := &sync.Worker{Pool: testdb.Worker(t, pool), Revocations: webhooks.NewSystem(testdb.System(t, pool)), GitHub: gh, Now: time.Now}

	if err := work(t, w); err != nil {
		t.Fatalf("sync: %v", err)
	}
	if got := activeRepos(t, pool); strings.Join(got, ",") != "api,infra,web" {
		t.Fatalf("active repos = %v", got)
	}
	var seen int
	var lastErr *string
	if err := pool.QueryRow(t.Context(), `SELECT repositories_seen, last_error FROM sync_state WHERE installation_id = $1`, instID).Scan(&seen, &lastErr); err != nil {
		t.Fatal(err)
	}
	if seen != 3 || lastErr != nil {
		t.Fatalf("sync_state seen=%d err=%v", seen, lastErr)
	}
	// "removed" was already known, so this is not a first sync: members hear about the change.
	if got := notifyJobs(t, pool, "org_repositories_changed"); len(got) != 1 {
		t.Fatalf("repository change notifications = %v, want one", got)
	} else {
		for key, body := range got {
			if !strings.HasPrefix(key, "repos:") || body != "3 repositories added, 1 removed." {
				t.Fatalf("repository change notification %q: %q", key, body)
			}
		}
	}

	// A second run is idempotent and reuses the cached installation token.
	if err := work(t, w); err != nil {
		t.Fatalf("second sync: %v", err)
	}
	if got := activeRepos(t, pool); len(got) != 3 {
		t.Fatalf("after second sync = %v", got)
	}
	if got := notifyJobs(t, pool, "org_repositories_changed"); len(got) != 1 {
		t.Fatalf("an unchanged pass notified again: %v", got)
	}
	if n := f.tokenMints.Load(); n != 1 {
		t.Fatalf("token mints = %d, want 1", n)
	}
}

func TestSyncSnoozesOnRateLimitWithoutTombstoning(t *testing.T) {
	f := &fakeGitHub{rateLimitPage: 2}
	pool, gh := setup(t, f)
	seedStale(t, pool)
	err := work(t, &sync.Worker{Pool: testdb.Worker(t, pool), Revocations: webhooks.NewSystem(testdb.System(t, pool)), GitHub: gh, Now: time.Now})

	var snooze *river.JobSnoozeError
	if !errors.As(err, &snooze) || snooze.Duration < time.Minute || snooze.Duration > 3*time.Minute {
		t.Fatalf("err = %v, want snooze until the rate-limit reset", err)
	}
	// A partial pass must not delete repositories it did not reach.
	if got := activeRepos(t, pool); strings.Join(got, ",") != "api,removed,web" {
		t.Fatalf("active repos = %v", got)
	}
	var lastErr *string
	if err := pool.QueryRow(t.Context(), `SELECT last_error FROM sync_state WHERE installation_id = $1`, instID).Scan(&lastErr); err != nil {
		t.Fatal(err)
	}
	if lastErr == nil || *lastErr != "github_rate_limited" {
		t.Fatalf("last_error = %v", lastErr)
	}
}

func TestSyncDropsPublicSnapshotWhenLaterPageFails(t *testing.T) {
	f := &fakeGitHub{rateLimitPage: 2}
	pool, gh := setup(t, f)
	seedStale(t, pool)
	ctx := t.Context()
	// Repository 100 (api) is public here and private on the first GitHub page.
	if _, err := pool.Exec(ctx, `INSERT INTO repositories (github_id, installation_id, owner_id, name, full_name, private, fork, archived, synced_at)
		VALUES (100, $1, 100, 'api', 'acme/api', false, false, false, now() - interval '1 hour')`, instID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO scoring_state (installation_id, generation, scored_generation, data_as_of, input_version)
		VALUES ($1, 1, 1, now(), 3)`, instID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO score_snapshots (installation_id, generation, query_key, result)
		VALUES ($1, 1, 'public', '{"contributors":[],"repositories":[]}')`, instID); err != nil {
		t.Fatal(err)
	}
	w := &sync.Worker{Pool: testdb.Worker(t, pool), Revocations: webhooks.NewSystem(testdb.System(t, pool)), GitHub: gh, Now: time.Now}
	var snooze *river.JobSnoozeError
	if err := work(t, w); !errors.As(err, &snooze) {
		t.Fatalf("err = %v, want snooze from the failing second page", err)
	}
	var private bool
	var snapshots int
	if err := pool.QueryRow(ctx, `SELECT private FROM repositories WHERE github_id = 100`).Scan(&private); err != nil || !private {
		t.Fatalf("first page did not commit the private change: private=%v err=%v", private, err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM score_snapshots WHERE installation_id = $1 AND query_key = 'public'`, instID).Scan(&snapshots); err != nil || snapshots != 0 {
		t.Fatalf("public snapshots after failed pass = %d (%v), want 0", snapshots, err)
	}
	// A scoring job that read the repositories while public must not republish them.
	var generation int64
	if err := pool.QueryRow(ctx, `SELECT generation FROM scoring_state WHERE installation_id = $1`, instID).Scan(&generation); err != nil || generation <= 1 {
		t.Fatalf("scoring generation after failed pass = %d (%v), want it bumped past 1", generation, err)
	}
	err := store.WithWorker(ctx, testdb.Worker(t, pool), instID, func(tx pgx.Tx) error {
		return scores.StoreWorkerPublicSnapshot(ctx, tx, instID, 1, time.Now(), json.RawMessage(`{"contributors":[],"repositories":[]}`))
	})
	if !errors.Is(err, scores.ErrStaleGeneration) {
		t.Fatalf("stale public snapshot err = %v, want ErrStaleGeneration", err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM score_snapshots WHERE installation_id = $1 AND query_key = 'public'`, instID).Scan(&snapshots); err != nil || snapshots != 0 {
		t.Fatalf("public snapshots after stale write = %d (%v), want 0", snapshots, err)
	}
}

func TestConcurrentSyncOfSameInstallationIsDeferred(t *testing.T) {
	f := &fakeGitHub{}
	pool, gh := setup(t, f)
	ctx := t.Context()
	holder, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Release()
	if _, err := holder.Exec(ctx, `SELECT pg_advisory_lock(hashtextextended('gitorgasm:sync_installation:' || $1::bigint::text, 0))`, instID); err != nil {
		t.Fatal(err)
	}
	err = work(t, &sync.Worker{Pool: testdb.Worker(t, pool), Revocations: webhooks.NewSystem(testdb.System(t, pool)), GitHub: gh, Now: time.Now})
	if _, ok := errors.AsType[*river.JobSnoozeError](err); !ok {
		t.Fatalf("err = %v, want snooze while another pass holds the lock", err)
	}
	if f.tokenMints.Load() != 0 {
		t.Fatal("the deferred pass called GitHub")
	}
}

func TestSyncMarksUninstalledInstallationDeleted(t *testing.T) {
	f := &fakeGitHub{gone: true}
	pool, gh := setup(t, f)
	seedStale(t, pool)
	if _, err := pool.Exec(t.Context(), `WITH added AS (
		INSERT INTO users (github_id, login) VALUES (1, 'first'), (2, 'second') RETURNING id)
		INSERT INTO user_installations (user_id, installation_id) SELECT id, $1 FROM added`, instID); err != nil {
		t.Fatal(err)
	}
	if err := work(t, &sync.Worker{Pool: testdb.Worker(t, pool), Revocations: webhooks.NewSystem(testdb.System(t, pool)), GitHub: gh, Now: time.Now}); err != nil {
		t.Fatalf("sync: %v", err)
	}
	var active int
	err := pool.QueryRow(t.Context(), `SELECT count(*) FROM installations WHERE deleted_at IS NULL AND suspended_at IS NULL`).Scan(&active)
	if err != nil || active != 0 {
		t.Fatalf("active installations = %d (%v), want none", active, err)
	}
	var grants int
	var finished *time.Time
	var code *string
	if err := pool.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM user_installations WHERE installation_id = $1),
		last_finished_at, last_error_code FROM sync_state WHERE installation_id = $1`, instID).Scan(&grants, &finished, &code); err != nil {
		t.Fatal(err)
	}
	if grants != 0 || finished == nil || code == nil || *code != "installation_not_found" {
		t.Fatalf("uninstall grants=%d finished=%v code=%v", grants, finished, code)
	}
	// A permanent failure notifies at once, keyed by code and day.
	if got := notifyJobs(t, pool, "org_sync_failed"); len(got) != 1 {
		t.Fatalf("sync failure notifications = %v, want one", got)
	} else {
		for key := range got {
			if !strings.HasPrefix(key, "sync_failed:"+strconv.FormatInt(instID, 10)+":installation_not_found:") {
				t.Fatalf("sync failure dedupe key = %q", key)
			}
		}
	}
}

func TestSyncInitialFetchFailureFinishesAttemptAndPreservesSuccess(t *testing.T) {
	f := &fakeGitHub{installationStatus: 500}
	pool, gh := setup(t, f)
	seedStale(t, pool)
	ctx := t.Context()
	previous := time.Now().UTC().Add(-time.Hour).Truncate(time.Microsecond)
	if _, err := pool.Exec(ctx, `INSERT INTO sync_state (installation_id,last_succeeded_at,last_finished_at)
		VALUES ($1,$2,$2)`, instID, previous); err != nil {
		t.Fatal(err)
	}
	if err := work(t, &sync.Worker{Pool: testdb.Worker(t, pool), Revocations: webhooks.NewSystem(testdb.System(t, pool)), GitHub: gh, Now: time.Now}); err == nil {
		t.Fatal("initial GitHub failure was accepted")
	}
	var started, finished, succeeded *time.Time
	var code, text *string
	if err := pool.QueryRow(ctx, `SELECT last_started_at,last_finished_at,last_succeeded_at,last_error_code,last_error
		FROM sync_state WHERE installation_id=$1`, instID).Scan(&started, &finished, &succeeded, &code, &text); err != nil {
		t.Fatal(err)
	}
	if started == nil || finished == nil || finished.Before(*started) || succeeded == nil || !succeeded.Equal(previous) ||
		code == nil || *code != "github_unavailable" || text == nil || *text != "github_unavailable" {
		t.Fatalf("attempt started=%v finished=%v success=%v code=%v text=%v", started, finished, succeeded, code, text)
	}
	if got := activeRepos(t, pool); len(got) != 1 || got[0] != "removed" {
		t.Fatalf("failed initial fetch changed repositories: %v", got)
	}
	if f.tokenMints.Load() != 0 {
		t.Fatal("initial fetch failure continued into repository collection")
	}
	// A transient failure that River will retry does not notify yet.
	if got := notifyJobs(t, pool, "org_sync_failed"); len(got) != 0 {
		t.Fatalf("retryable failure notified: %v", got)
	}
}

func TestSyncPublishesWithSingleWorkerConnection(t *testing.T) {
	pool, gh := setup(t, &fakeGitHub{})
	seedStale(t, pool)
	cfg := testdb.Worker(t, pool).Config()
	cfg.MaxConns = 1
	workerPool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(workerPool.Close)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	worker := &sync.Worker{Pool: workerPool, Revocations: webhooks.NewSystem(testdb.System(t, pool)), GitHub: gh, Now: time.Now}
	if err := worker.Work(ctx, &river.Job[queue.SyncInstallation]{Args: queue.SyncInstallation{InstallationID: instID}}); err != nil {
		t.Fatalf("sync holding the only worker connection: %v", err)
	}
	if got := activeRepos(t, pool); strings.Join(got, ",") != "api,infra,web" {
		t.Fatalf("single-connection publication repositories = %v", got)
	}
	var full, people, incremental int
	if err := pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE kind = 'ingest_contributions'),
		count(*) FILTER (WHERE kind = 'sync_people'), count(*) FILTER (WHERE kind = 'ingest_incremental')
		FROM river_job WHERE args->>'installation_id' = $1::bigint::text`, instID).Scan(&full, &people, &incremental); err != nil {
		t.Fatal(err)
	}
	if full != 1 || people != 1 || incremental != 0 {
		t.Fatalf("followups without dirty work: full=%d people=%d incremental=%d", full, people, incremental)
	}

	const apiRepoID = 100 // acme/api from the first fake GitHub repository page
	// Recover durable work even when there is no queued incremental job.
	if err := contributions.MarkDirtySource(ctx, pool, instID, apiRepoID, "commits", time.Now().UTC(), false, false); err != nil {
		t.Fatal(err)
	}
	if err := worker.Work(ctx, &river.Job[queue.SyncInstallation]{Args: queue.SyncInstallation{InstallationID: instID}}); err != nil {
		t.Fatalf("sync with dirty work: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE kind = 'ingest_incremental'
		AND args->>'installation_id' = $1::bigint::text`, instID).Scan(&incremental); err != nil || incremental != 1 {
		t.Fatalf("incremental jobs for durable work = %d, %v", incremental, err)
	}
}

func TestReleaseTransferredRepositoriesRefusesWorkerWithoutTenantContext(t *testing.T) {
	pool, _ := setup(t, &fakeGitHub{})
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `
		INSERT INTO accounts (github_id, login, type) VALUES (100, 'acme', 'Organization'), (200, 'target', 'Organization');
		INSERT INTO installations (github_id, account_id, repository_selection) VALUES (10, 100, 'all'), (20, 200, 'all');
		INSERT INTO repositories (github_id, installation_id, owner_id, name, full_name, private, fork, archived, synced_at)
		VALUES (500, 10, 100, 'moved', 'acme/moved', false, false, false, now())`); err != nil {
		t.Fatal(err)
	}
	_, err := testdb.Worker(t, pool).Exec(ctx, `SELECT public.app_release_transferred_repositories(20, ARRAY[500]::bigint[])`)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
		t.Fatalf("worker without app.installation_id: err = %v, want SQLSTATE 42501", err)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM repositories WHERE github_id = 500`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("repository survived = %d (%v), want 1", n, err)
	}
}

func TestSyncTransfersRepositoryAcrossTenantsUnderRLS(t *testing.T) {
	pool, _ := setup(t, &fakeGitHub{})
	ctx := t.Context()
	if err := tenancy.UpsertInstallation(ctx, pool, &models.Installation{
		ID: instID, RepositorySelection: "all", Account: &models.Account{ID: 100, Login: "acme", Type: "Organization"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO accounts (github_id, login, type) VALUES (200, 'target', 'Organization');
		INSERT INTO installations (github_id, account_id, repository_selection) VALUES (20, 200, 'all');
		INSERT INTO repositories (github_id, installation_id, owner_id, name, full_name, private, fork, archived, synced_at)
		VALUES (500, 10, 100, 'moved', 'acme/moved', false, false, false, now());
		INSERT INTO scoring_state (installation_id, generation, scored_generation, data_as_of, input_version)
		VALUES (10, 1, 1, now(), 3);
		INSERT INTO score_snapshots (installation_id, generation, query_key, result)
		VALUES (10, 1, 'public', '{"contributors":[],"repositories":[]}');
	`); err != nil {
		t.Fatal(err)
	}
	worker := testdb.Worker(t, pool)
	transferErr := make(chan error, 1)
	if err := store.WithWorker(ctx, worker, 10, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM scoring_state WHERE installation_id = 10 FOR UPDATE`); err != nil {
			return err
		}
		go func() {
			transferErr <- store.WithWorker(ctx, worker, 20, func(tx pgx.Tx) error {
				_, err := tenancy.SyncRepositoriesPage(ctx, tx, 20, []models.Repository{{
					ID: 500, Name: "moved", FullName: "target/moved", Owner: models.Owner{ID: 200},
				}}, time.Now().UTC())
				return err
			})
		}()

		waitCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		ticker := time.NewTicker(10 * time.Millisecond)
		defer ticker.Stop()
		for {
			var blocked bool
			if err := pool.QueryRow(waitCtx, `SELECT EXISTS (
				SELECT FROM pg_stat_activity WHERE datname = current_database()
				AND $1 = ANY(pg_blocking_pids(pid))
			)`, int64(tx.Conn().PgConn().PID())).Scan(&blocked); err != nil {
				return err
			}
			if blocked {
				break
			}
			select {
			case <-waitCtx.Done():
				return waitCtx.Err()
			case <-ticker.C:
			}
		}
		// The transfer must not lock the public snapshot while it waits for scoring.
		var snapshot int
		return tx.QueryRow(ctx, `SELECT 1 FROM score_snapshots
			WHERE installation_id = 10 AND query_key = 'public' FOR UPDATE NOWAIT`).Scan(&snapshot)
	}); err != nil {
		t.Fatalf("transfer must wait for scoring before locking the public snapshot: %v", err)
	}
	if err := <-transferErr; err != nil {
		t.Fatalf("transfer upsert under RLS: %v", err)
	}
	var inst int64
	var pubCount int
	if err := pool.QueryRow(ctx, `SELECT installation_id FROM repositories WHERE github_id = 500`).Scan(&inst); err != nil || inst != 20 {
		t.Fatalf("transferred installation_id = %d (%v), want 20", inst, err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM score_snapshots WHERE installation_id = 10 AND query_key = 'public'`).Scan(&pubCount); err != nil || pubCount != 0 {
		t.Fatalf("old installation public snapshot count = %d (%v), want 0", pubCount, err)
	}
	var generation int64
	if err := pool.QueryRow(ctx, `SELECT generation FROM scoring_state WHERE installation_id = 10`).Scan(&generation); err != nil || generation <= 1 {
		t.Fatalf("old installation scoring generation = %d (%v), want it bumped past 1", generation, err)
	}
	err := store.WithWorker(ctx, worker, 10, func(tx pgx.Tx) error {
		return scores.StoreWorkerPublicSnapshot(ctx, tx, 10, 1, time.Now(), json.RawMessage(`{"contributors":[],"repositories":[]}`))
	})
	if !errors.Is(err, scores.ErrStaleGeneration) {
		t.Fatalf("stale public snapshot err = %v, want ErrStaleGeneration", err)
	}
}
