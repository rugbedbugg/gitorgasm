package jobs_test

import (
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertest"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/maintenance"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/sync"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/webhook"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	storemaintenance "github.com/upayanmazumder/gitorgasm/core/internal/store/maintenance"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/webhooks"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

// An unsuspend payload does not restore access (ADR 0009); only a live GitHub read does. When the
// follow-up sync of that webhook fails for good, reconciliation must still re-read GitHub for the
// stored suspension, with no signed-in member to trigger it.
func TestReconcileRecoversAnUnsuspendWhoseFollowUpSyncFailed(t *testing.T) {
	f := &fakeGitHub{}
	pool, gh := setup(t, f)
	ctx := t.Context()
	seedStale(t, pool)
	// A clean sync an hour ago: the daily refresh gap is closed and must not hold back the status check.
	seedSync(t, pool, instID, time.Hour, nil)
	worker := testdb.Worker(t, pool)
	system := testdb.System(t, pool)
	driver := riverpgxv5.New(worker)
	hooks := rivertest.NewWorker(t, driver, &river.Config{}, &webhook.Worker{Pool: worker, Deliveries: webhooks.NewSystem(system), GitHub: gh})
	reconciler := rivertest.NewWorker(t, driver, &river.Config{}, &maintenance.ReconcileWorker{Pool: worker, Maintenance: storemaintenance.NewSystem(system)})
	syncer := &sync.Worker{Pool: worker, GitHub: gh, Now: time.Now}

	deliver := func(id, payload string) {
		t.Helper()
		if _, err := webhooks.InsertWebhookDelivery(ctx, pool, webhooks.WebhookDelivery{DeliveryID: id, Event: "installation", Payload: []byte(payload)}); err != nil {
			t.Fatal(err)
		}
		inTx(t, worker, func(tx pgx.Tx) {
			if res, err := hooks.Work(ctx, t, tx, queue.ProcessWebhook{DeliveryID: id}, nil); err != nil || res.EventKind != river.EventKindJobCompleted {
				t.Fatalf("work %s: %v %+v", id, err, res)
			}
		})
	}
	reconcile := func() {
		t.Helper()
		inTx(t, worker, func(tx pgx.Tx) {
			if _, err := reconciler.Work(ctx, t, tx, queue.Reconcile{}, nil); err != nil {
				t.Fatal(err)
			}
		})
	}
	// liveSyncs counts sync jobs that are still waiting to run.
	liveSyncs := func() (n int) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE kind = 'sync_installation'
			AND args->>'installation_id' = $1::bigint::text AND state IN ('available', 'pending', 'retryable', 'scheduled', 'running')`, instID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	// runSync works the queued status check and marks it finished, as River would.
	runSync := func() error {
		t.Helper()
		if n := liveSyncs(); n != 1 {
			t.Fatalf("live sync jobs = %d, want 1", n)
		}
		err := work(t, syncer)
		if _, execErr := pool.Exec(ctx, `UPDATE river_job SET state = 'completed', finalized_at = now()
			WHERE kind = 'sync_installation' AND state <> 'completed'`); execErr != nil {
			t.Fatal(execErr)
		}
		return err
	}
	public := func() bool {
		t.Helper()
		_, err := tenancy.GetPublicInstallation(ctx, system, "acme")
		if errors.Is(err, store.ErrNotFound) {
			return false
		}
		if err != nil {
			t.Fatal(err)
		}
		return true
	}
	ingestion := func() (n int) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE kind LIKE 'ingest%'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	deliver("d-suspend", `{"action":"suspend",`+acmeInstallation+`,"suspended_at":"2026-01-02T00:00:00Z"}}`)
	deliver("d-unsuspend", `{"action":"unsuspend",`+acmeInstallation+`}}`)
	// The unsuspend follow-up cannot reach GitHub, and River gives up on it.
	f.installationDown.Store(true)
	if err := work(t, syncer); err == nil {
		t.Fatal("the follow-up sync succeeded although GitHub was down")
	}
	if _, err := pool.Exec(ctx, `UPDATE river_job SET state = 'discarded', finalized_at = now() WHERE kind = 'sync_installation'`); err != nil {
		t.Fatal(err)
	}
	f.installationDown.Store(false)
	if public() {
		t.Fatal("the unsuspend payload restored public access without a live read")
	}

	// GitHub still reports the installation suspended: the check runs, and access stays off.
	f.suspended.Store(true)
	reconcile()
	if err := runSync(); err != nil {
		t.Fatal(err)
	}
	if public() {
		t.Fatal("a still-suspended installation became public")
	}
	if got := f.repositoryLists.Load(); got != 0 {
		t.Fatalf("a still-suspended installation listed its repositories %d times", got)
	}
	if got := ingestion(); got != 0 {
		t.Fatalf("a still-suspended installation queued %d ingestion jobs", got)
	}
	// A check that is still queued covers the next reconcile.
	reconcile()
	reconcile()
	if n := liveSyncs(); n != 1 {
		t.Fatalf("two reconciles queued %d status checks, want 1", n)
	}

	// GitHub now reports it unsuspended: the next check clears the suspension and resumes collection.
	f.suspended.Store(false)
	if err := runSync(); err != nil {
		t.Fatal(err)
	}
	if !public() {
		t.Fatal("the live unsuspended answer did not restore public discovery")
	}
	if got := activeRepos(t, pool); len(got) != 3 {
		t.Fatalf("repositories after recovery = %v, want the three from GitHub", got)
	}
}

// inTx runs fn in a worker transaction and commits it.
func inTx(t *testing.T, pool *pgxpool.Pool, fn func(pgx.Tx)) {
	t.Helper()
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	fn(tx)
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
}
