package jobs_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertest"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/maintenance"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/sync"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
	storemaintenance "github.com/upayanmazumder/gitorgasm/core/internal/store/maintenance"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

// seedSync records a finished sync `ago` before now. errCode marks it as failed.
func seedSync(t *testing.T, pool *pgxpool.Pool, id int64, ago time.Duration, errCode *string) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), `DELETE FROM sync_state WHERE installation_id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `INSERT INTO sync_state(installation_id, requested_at, last_started_at, last_finished_at, last_succeeded_at, last_error_code)
		VALUES ($1, now() - $2::interval, now() - $2::interval, now() - $2::interval, now() - $2::interval, $3)`, id, ago.String(), errCode); err != nil {
		t.Fatal(err)
	}
}

// seedCollection records a finished full collection that started `ago` before now.
func seedCollection(t *testing.T, pool *pgxpool.Pool, id int64, ago time.Duration, version int) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), `INSERT INTO contribution_runs(installation_id, window_end, started_at, completed_at, input_version)
		VALUES ($1, now() - $2::interval, now() - $2::interval, now() - $2::interval, $3)`, id, ago.String(), version); err != nil {
		t.Fatal(err)
	}
}

// syncCase is the state of one organization when a refresh arrives.
type syncCase struct {
	name         string
	syncAgo      time.Duration
	syncError    *string
	collectedAgo time.Duration // zero: no finished collection
	version      int
	covered      bool // a refresh is skipped
}

func syncCases() []syncCase {
	failed := "github_unavailable"
	const hour = time.Hour
	current := contributions.InputVersion
	return []syncCase{
		{"synced and collected an hour ago", hour, nil, hour, current, true},
		{"synced 25 hours ago", 25 * hour, nil, 25 * hour, current, false},
		{"the last sync failed", hour, &failed, hour, current, false},
		// Recovery of a missing or old collection belongs to the collector. It never lifts the sync gap.
		{"no collection ever finished", hour, nil, 0, 0, true},
		{"collected under an older input version", hour, nil, hour, current - 1, true},
		{"a recent collection does not extend the gap", 25 * hour, nil, 2 * hour, current, false},
		{"a recent collection does not lift the gap", hour, nil, 30 * time.Hour, current, true},
	}
}

func (c syncCase) seed(t *testing.T, pool *pgxpool.Pool, id int64) {
	t.Helper()
	seedSync(t, pool, id, c.syncAgo, c.syncError)
	if c.collectedAgo > 0 {
		seedCollection(t, pool, id, c.collectedAgo, c.version)
	}
}

func TestRefreshSyncIsSkippedWhileARecentSyncCoversIt(t *testing.T) {
	for _, tc := range syncCases() {
		t.Run(tc.name, func(t *testing.T) {
			pool, gh := setup(t, &fakeGitHub{})
			seedStale(t, pool)
			tc.seed(t, pool, instID)
			// The refresh queued its request marker when it was inserted.
			if _, err := pool.Exec(t.Context(), `UPDATE sync_state SET requested_at = now() WHERE installation_id = $1`, instID); err != nil {
				t.Fatal(err)
			}
			w := &sync.Worker{Pool: testdb.Worker(t, pool), GitHub: gh, Now: time.Now}
			job := &river.Job[queue.SyncInstallation]{Args: queue.SyncInstallation{InstallationID: instID, Refresh: true}}
			if err := w.Work(t.Context(), job); err != nil {
				t.Fatal(err)
			}
			ran := len(activeRepos(t, pool)) == 3 // a pass tombstones the stale repository and adds the three real ones
			if ran == tc.covered {
				t.Fatalf("refresh ran = %v, want %v", ran, !tc.covered)
			}
			var marker *time.Time
			if err := pool.QueryRow(t.Context(), `SELECT requested_at FROM sync_state WHERE installation_id = $1`, instID).Scan(&marker); err != nil {
				t.Fatal(err)
			}
			if tc.covered && marker != nil {
				t.Fatal("a skipped refresh left its request marker, which reads as an interrupted sync")
			}
		})
	}
}

// Webhooks and sign-ins change what GitHub reports, so they run even inside the gap.
func TestEventSyncRunsInsideTheGap(t *testing.T) {
	pool, gh := setup(t, &fakeGitHub{})
	seedStale(t, pool)
	syncCases()[0].seed(t, pool, instID)
	w := &sync.Worker{Pool: testdb.Worker(t, pool), GitHub: gh, Now: time.Now}
	if err := work(t, w); err != nil {
		t.Fatal(err)
	}
	if got := activeRepos(t, pool); len(got) != 3 {
		t.Fatalf("an event-driven sync inside the gap left repos %v", got)
	}
}

func TestReconcileQueuesRefreshesOnlyForOrganizationsOutsideTheirGap(t *testing.T) {
	for _, tc := range syncCases() {
		t.Run(tc.name, func(t *testing.T) {
			pool, _ := setup(t, &fakeGitHub{})
			seedStale(t, pool)
			tc.seed(t, pool, instID)
			// A second organization has its own clock: it is due whatever the first one is.
			other := int64(instID + 1)
			if err := tenancy.UpsertInstallation(t.Context(), pool, &models.Installation{ID: other, RepositorySelection: "all",
				Account: &models.Account{ID: 200, Login: "globex", Type: "Organization"}}); err != nil {
				t.Fatal(err)
			}
			worker := testdb.Worker(t, pool)
			tw := rivertest.NewWorker(t, riverpgxv5.New(worker), &river.Config{}, &maintenance.ReconcileWorker{Pool: worker, Maintenance: storemaintenance.NewSystem(testdb.System(t, pool))})
			tx, err := worker.Begin(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(t.Context()) }()
			if _, err := tw.Work(t.Context(), t, tx, queue.Reconcile{}, nil); err != nil {
				t.Fatal(err)
			}
			queued := func(id int64) (n int) {
				if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM river_job WHERE kind = 'sync_installation'
					AND args->>'installation_id' = $1::bigint::text AND (args->>'refresh')::boolean`, id).Scan(&n); err != nil {
					t.Fatal(err)
				}
				return n
			}
			want := 1
			if tc.covered {
				want = 0
			}
			if got := queued(instID); got != want {
				t.Fatalf("refreshes queued for the first organization = %d, want %d", got, want)
			}
			if got := queued(other); got != 1 {
				t.Fatalf("refreshes queued for the other organization = %d, want 1: its gap must not depend on the first", got)
			}
		})
	}
}

// A pass that is still live covers the next reconcile, even past River's one-minute uniqueness window.
func TestReconcileJoinsALiveSyncJob(t *testing.T) {
	pool, _ := setup(t, &fakeGitHub{})
	seedStale(t, pool)
	worker := testdb.Worker(t, pool)
	tw := rivertest.NewWorker(t, riverpgxv5.New(worker), &river.Config{}, &maintenance.ReconcileWorker{Pool: worker, Maintenance: storemaintenance.NewSystem(testdb.System(t, pool))})
	reconcile := func() (n int) {
		t.Helper()
		tx, err := worker.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(t.Context()) }()
		if _, err := tw.Work(t.Context(), t, tx, queue.Reconcile{}, nil); err != nil {
			t.Fatal(err)
		}
		if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM river_job WHERE kind = 'sync_installation'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if got := reconcile(); got != 1 {
		t.Fatalf("first reconcile queued %d sync jobs, want 1", got)
	}
	if _, err := pool.Exec(t.Context(), `UPDATE river_job SET unique_key = NULL WHERE kind = 'sync_installation'`); err != nil {
		t.Fatal(err)
	}
	if got := reconcile(); got != 1 {
		t.Fatalf("reconcile with a live sync job left %d sync jobs, want 1", got)
	}
}

// A sync holds its full pass until the collection gap ends, however far away that is. A prior
// collection that ran late leaves a valid refresh well over six hours from it, and the pass must not be
// dropped. Refreshes and event-driven syncs behave the same.
func TestSyncHoldsAFullPassUntilTheCollectionGapEnds(t *testing.T) {
	const hour = time.Hour
	for _, refresh := range []bool{true, false} {
		for _, tc := range []struct {
			name      string
			collected time.Duration // zero: no finished collection
			wait      time.Duration // how long the queued pass is held; zero runs now
		}{
			{"no collection yet", 0, 0},
			{"the gap is over", 25 * hour, 0},
			{"the gap ends in half an hour", 23*hour + 30*time.Minute, 30 * time.Minute},
			{"a delayed prior collection leaves twenty hours", 4 * hour, 20 * hour},
			{"a collection that started a minute ago", time.Minute, 24*hour - time.Minute},
		} {
			t.Run(map[bool]string{true: "refresh ", false: "event "}[refresh]+tc.name, func(t *testing.T) {
				pool, gh := setup(t, &fakeGitHub{})
				seedStale(t, pool)
				if tc.collected > 0 {
					seedCollection(t, pool, instID, tc.collected, contributions.InputVersion)
				}
				w := &sync.Worker{Pool: testdb.Worker(t, pool), GitHub: gh, Now: time.Now}
				job := &river.Job[queue.SyncInstallation]{Args: queue.SyncInstallation{InstallationID: instID, Refresh: refresh}}
				if err := w.Work(t.Context(), job); err != nil {
					t.Fatal(err)
				}
				var held *time.Duration
				var n int
				if err := pool.QueryRow(t.Context(), `SELECT count(*), max(scheduled_at - now()) FROM river_job
					WHERE kind = 'ingest_contributions' AND args->>'installation_id' = $1::bigint::text`, instID).Scan(&n, &held); err != nil {
					t.Fatal(err)
				}
				if n != 1 {
					t.Fatalf("queued full passes = %d, want 1", n)
				}
				if tc.wait > 0 && (held == nil || *held < tc.wait-time.Minute || *held > tc.wait+time.Minute) {
					t.Fatalf("pass held for %v, want about %v", held, tc.wait)
				}
				if tc.wait == 0 && held != nil && *held > time.Minute {
					t.Fatalf("pass held for %v, want it to run now", *held)
				}
			})
		}
	}
}

// An organization with no finished collection of the current input version gets a full pass from reconcile
// at once, while its sync stays gated. Only a new pass rebuilds it, so the sync gap must not delay that.
func TestReconcileRecoversAMissingOrOldCollectionWithoutLiftingTheSyncGap(t *testing.T) {
	for _, tc := range []struct {
		name   string
		seed   func(t *testing.T, pool *pgxpool.Pool)
		queued int
		syncs  int
	}{
		{"no collection", func(t *testing.T, pool *pgxpool.Pool) { t.Helper() }, 1, 0},
		{"older input version", func(t *testing.T, pool *pgxpool.Pool) {
			t.Helper()
			seedCollection(t, pool, instID, time.Hour, contributions.InputVersion-1)
		}, 1, 0},
		{"current collection", func(t *testing.T, pool *pgxpool.Pool) {
			t.Helper()
			seedCollection(t, pool, instID, time.Hour, contributions.InputVersion)
		}, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pool, _ := setup(t, &fakeGitHub{})
			seedStale(t, pool)
			seedSync(t, pool, instID, time.Hour, nil)
			tc.seed(t, pool)
			worker := testdb.Worker(t, pool)
			tw := rivertest.NewWorker(t, riverpgxv5.New(worker), &river.Config{}, &maintenance.ReconcileWorker{Pool: worker, Maintenance: storemaintenance.NewSystem(testdb.System(t, pool))})
			for range 2 { // the second run must not queue another pass
				tx, err := worker.Begin(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				if _, err := tw.Work(t.Context(), t, tx, queue.Reconcile{}, nil); err != nil {
					t.Fatal(err)
				}
				if err := tx.Commit(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			count := func(kind string) (n int) {
				if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM river_job WHERE kind = $1`, kind).Scan(&n); err != nil {
					t.Fatal(err)
				}
				return n
			}
			if got := count("ingest_contributions"); got != tc.queued {
				t.Fatalf("full passes queued = %d, want %d", got, tc.queued)
			}
			if got := count("sync_installation"); got != tc.syncs {
				t.Fatalf("syncs queued = %d, want %d: the sync gap must stay", got, tc.syncs)
			}
		})
	}
}
