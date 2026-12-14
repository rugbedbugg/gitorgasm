package sync

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/internal/execution"
	notifyjobs "github.com/upayanmazumder/gitorgasm/core/internal/jobs/notifications"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
)

// Worker mirrors an installation and its repositories from GitHub.
type Worker struct {
	river.WorkerDefaults[queue.SyncInstallation]
	Pool        *pgxpool.Pool
	GitHub      *github.Client
	Revocations interface {
		RevokeInstallation(context.Context, int64) error
	}
	Now func() time.Time
}

func (w *Worker) Timeout(*river.Job[queue.SyncInstallation]) time.Duration { return 15 * time.Minute }

// syncLockKey namespaces per-installation advisory locks away from goose and River.
const syncLockKey = `hashtextextended('gitorgasm:sync_installation:' || $1::bigint::text, 0)`

func (w *Worker) Work(ctx context.Context, job *river.Job[queue.SyncInstallation]) error {
	// One connection holds the session lock for the full pass to prevent out-of-order tombstones.
	return execution.WithSessionLock(ctx, w.Pool, syncLockKey, job.Args.InstallationID, func(conn *pgxpool.Conn) error {
		if job.Args.Refresh {
			covered, err := w.refreshCovered(ctx, conn, job.Args.InstallationID)
			if err != nil || covered {
				return err
			}
		}
		// Direct calls without a River row (tests, recovery paths) count as non-final attempts.
		lastAttempt := job.JobRow != nil && job.Attempt >= job.MaxAttempts
		return w.sync(ctx, conn, job.Args.InstallationID, lastAttempt)
	})
}

// refreshCovered reports whether a sync that finished while this refresh waited already covers it,
// and settles the request if so. The API and the reconcile job check the gap when they queue a
// refresh, but a pass can end in between. Without this, two refreshes would run inside store.SyncGap.
func (w *Worker) refreshCovered(ctx context.Context, conn *pgxpool.Conn, id int64) (bool, error) {
	covered := false
	err := execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
		until, err := tenancy.RefreshGapUntil(ctx, tx, id, true)
		if err != nil || until == nil {
			return err
		}
		covered = true
		return tenancy.SettleSyncRequest(ctx, tx, id)
	})
	return covered, err
}

// sync runs one pass. lastAttempt lets a transient failure notify members only when River will not
// retry it.
func (w *Worker) sync(ctx context.Context, conn *pgxpool.Conn, id int64, lastAttempt bool) (result error) {
	started := time.Now().UTC()
	if w.Now != nil {
		started = w.Now().UTC()
	}
	if err := execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
		return tenancy.SyncStarted(ctx, tx, id, started)
	}); err != nil {
		return err
	}
	seen, finished := 0, false
	code := ""
	defer func() {
		if finished {
			return
		}
		if code == "" {
			code = execution.GitHubFailureCode(result)
		}
		finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		result = errors.Join(result, execution.WithWorkerConn(finishCtx, conn, id, func(tx pgx.Tx) error {
			if err := tenancy.SyncFinished(finishCtx, tx, id, seen, code); err != nil {
				return err
			}
			if !notifyjobs.SyncFailureFinal(code, lastAttempt) {
				return nil
			}
			client, err := execution.InsertClient(finishCtx, w.Pool)
			if err != nil {
				return err
			}
			return notifyjobs.Enqueue(finishCtx, tx, client, id, func(login string) (queue.NotifyInstallation, bool) {
				return notifyjobs.SyncFailed(id, login, code, started), true
			})
		}))
	}()
	inst, err := w.GitHub.GetInstallation(ctx, id)
	if github.IsKind(err, github.KindNotFound) {
		code = "installation_not_found"
		w.GitHub.ForgetInstallation(id)
		if w.Revocations == nil {
			return errors.New("installation revocation store is required")
		}
		return w.Revocations.RevokeInstallation(ctx, id)
	}
	if err != nil {
		code = execution.GitHubFailureCode(err)
		return execution.RetryDecision(err)
	}
	if inst.ID != id || inst.Account == nil {
		code = "github_invalid"
		return errors.New("GitHub returned a different installation identity")
	}
	if err := execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
		return tenancy.UpsertInstallation(ctx, tx, inst)
	}); err != nil {
		return err
	}
	if inst.SuspendedAt != nil {
		code = "installation_suspended"
		return nil
	}
	client, err := execution.InsertClient(ctx, w.Pool)
	if err != nil {
		return err
	}
	var delta tenancy.RepositorySyncDelta
	err = w.GitHub.ListInstallationRepositories(ctx, id, func(page []models.Repository) error {
		return w.persistPage(ctx, conn, id, client, started, &seen, &delta, page)
	})
	if err != nil {
		code = execution.GitHubFailureCode(err)
		return execution.RetryDecision(err)
	}
	result = w.enqueueFollowups(ctx, conn, id, client, started, delta, seen)
	finished = result == nil
	return result
}
