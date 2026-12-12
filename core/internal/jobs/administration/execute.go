package administration

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/upayanmazumder/gitorgasm/core/internal/administration"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/internal/execution"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	adminstore "github.com/upayanmazumder/gitorgasm/core/internal/store/administration"
)

type targetRunner struct {
	ctx            context.Context
	worker         *Worker
	conn           *pgxpool.Conn
	installationID int64
	id             string
	op             adminstore.Execution
	authorizer     administration.Authorizer
	interval       time.Duration
	remainingCode  string
	finalized      bool
}

func newTargetRunner(ctx context.Context, worker *Worker, conn *pgxpool.Conn, installationID int64, id string) *targetRunner {
	authorizer := administration.Authorizer{Pool: worker.Pool, InstallationID: installationID, GitHub: worker.GitHub, Keyring: worker.Keyring, TokenRefreshSkew: worker.TokenRefreshSkew, Now: worker.Now}
	interval := worker.WriteInterval
	if interval <= 0 {
		interval = time.Second
	}
	return &targetRunner{
		ctx:            ctx,
		worker:         worker,
		conn:           conn,
		installationID: installationID,
		id:             id,
		authorizer:     authorizer,
		interval:       interval,
		remainingCode:  "interrupted",
	}
}

func (w *Worker) execute(ctx context.Context, conn *pgxpool.Conn, installationID int64, id string) (resultErr error) {
	r := newTargetRunner(ctx, w, conn, installationID, id)
	skip, err := r.open()
	if err != nil || skip {
		return err
	}
	defer func() {
		if err := r.interrupt(); err != nil {
			resultErr = err
		}
	}()
	claimed, err := r.claim()
	if err != nil || !claimed {
		return err
	}
	var done bool
	if r.op.Mode == administration.ModePlan {
		if done, err = r.runPlan(); err == nil && done {
			return r.finalize("ready")
		}
		return err
	}
	if done, err = r.runTargets(); err == nil && done {
		return r.finalize("completed")
	}
	return err
}

func (r *targetRunner) open() (bool, error) {
	err := r.withWorker(func(tx pgx.Tx) error {
		var err error
		r.op, err = adminstore.LoadExecution(r.ctx, tx, r.id)
		return err
	})
	if errors.Is(err, store.ErrNotFound) {
		return true, nil // A deleted/missing receipt cannot authorize any work.
	}
	if err != nil {
		return false, failed(err)
	}
	if r.op.Status == "ready" || r.op.Status == "completed" || r.op.Status == "interrupted" {
		return true, nil
	}
	return false, nil
}

func (r *targetRunner) claim() (bool, error) {
	var claimed bool
	err := r.withWorker(func(tx pgx.Tx) error {
		var err error
		claimed, err = adminstore.ClaimOperation(r.ctx, tx, r.id)
		return err
	})
	if err != nil {
		return false, failed(err)
	}
	if !claimed {
		// The exclusive lock excludes a live executor. A previous claim means interruption,
		// not permission to replay an item whose write may already have reached GitHub.
		return false, nil
	}
	return true, nil
}

func (r *targetRunner) interrupt() error {
	if r.finalized {
		return nil
	}
	// This also covers cancellation while a write is in flight and failed durable acknowledgments.
	// It intentionally does not reuse the cancelled job context or a possibly broken lock connection.
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(r.ctx), 5*time.Second)
	defer cancel()
	if err := store.WithWorker(cleanup, r.worker.Pool, r.installationID, func(tx pgx.Tx) error {
		return adminstore.FinalizeOperation(cleanup, tx, r.id, "interrupted", r.remainingCode)
	}); err != nil {
		return failed(err)
	}
	return nil
}

func (r *targetRunner) withWorker(fn func(pgx.Tx) error) error {
	return pgx.BeginFunc(r.ctx, r.conn, func(tx pgx.Tx) error {
		if err := store.BindWorker(r.ctx, tx, r.installationID); err != nil {
			return err
		}
		return fn(tx)
	})
}

func (r *targetRunner) checkAccess() (*administration.Access, bool) {
	access, err := r.authorizer.Check(r.ctx, r.op.ActorUserID, r.op.SessionHash, r.op.Organization)
	if err != nil {
		r.remainingCode = accessFailureCode(err)
		return nil, false
	}
	if !access.CanManage {
		if access.Reason != nil {
			r.remainingCode = allowedAccessCode(*access.Reason)
		}
		return nil, false
	}
	if access.InstallationID != r.op.InstallationID || access.AccountID != r.op.AccountID {
		r.remainingCode = "organization_not_found"
		return nil, false
	}
	return access, true
}

func (r *targetRunner) cancelled() (bool, error) {
	var requested bool
	err := r.withWorker(func(tx pgx.Tx) error {
		var err error
		requested, err = adminstore.CancellationRequested(r.ctx, tx, r.id)
		return err
	})
	if requested {
		r.remainingCode = "cancelled"
	}
	return requested, err
}

func (r *targetRunner) active() bool {
	return r.ctx.Err() == nil
}

func (r *targetRunner) paced() bool {
	return wait(r.ctx, r.interval) == nil
}

func (r *targetRunner) setRemaining(outcome targetOutcome) {
	r.remainingCode = outcome.code
	if outcome.remainingCode != "" {
		r.remainingCode = outcome.remainingCode
	}
}

func (r *targetRunner) runPlan() (bool, error) {
	for position, target := range r.op.Results {
		if stop, err := r.cancelled(); err != nil {
			return false, failed(err)
		} else if stop {
			return false, nil
		}
		access, ok := r.checkAccess()
		if !ok || !r.active() {
			return false, nil
		}
		prepared, outcome, err := r.worker.precheck(r.ctx, &r.op, access, target)
		if err != nil {
			return false, failed(err)
		}
		if !r.active() {
			return false, nil
		}
		prediction := outcome
		if prediction.status == "" && !prediction.stop {
			prediction = prepared.prediction
		}
		if prediction.status != "" {
			if err := r.withWorker(func(tx pgx.Tx) error {
				return adminstore.SetPrediction(r.ctx, tx, r.id, position, prediction.status, prediction.code)
			}); err != nil {
				return false, failed(err)
			}
		}
		if outcome.stop {
			r.setRemaining(outcome)
			return false, nil
		}
	}
	return true, nil
}

func (r *targetRunner) runTargets() (bool, error) {
	for position, target := range r.op.Results {
		if stop, err := r.cancelled(); err != nil {
			return false, failed(err)
		} else if stop {
			return false, nil
		}
		access, ok := r.checkAccess()
		if !ok || !r.active() {
			return false, nil
		}
		prepared, outcome, err := r.worker.precheck(r.ctx, &r.op, access, target)
		if err != nil {
			return false, failed(err)
		}
		if !r.active() {
			return false, nil
		}
		if outcome.status == "" && !outcome.stop {
			// Pace only writes, then recheck the exact current session, grant, live
			// installation and Owner AFTER every potentially slow precondition.
			if !r.paced() {
				return false, nil
			}
			if stop, err := r.cancelled(); err != nil {
				return false, failed(err)
			} else if stop {
				return false, nil
			}
			access, ok = r.checkAccess()
			if !ok || !r.active() {
				return false, nil
			}
			if err := r.withWorker(func(tx pgx.Tx) error {
				return adminstore.StartTarget(r.ctx, tx, r.id, position)
			}); err != nil {
				if stop, checkErr := r.cancelled(); checkErr == nil && stop {
					return false, nil
				}
				return false, failed(err)
			}
			outcome = r.worker.writeTarget(r.ctx, &r.op, access, prepared)
		}
		// Record a known outcome before checking the job context: GitHub may already have applied
		// the write, and dropping it here would report the target as unknown.
		if outcome.status != "" {
			if err := r.recordOutcome(position, outcome); err != nil {
				return false, failed(err)
			}
		}
		if !r.active() {
			return false, nil
		}
		if outcome.stop {
			r.setRemaining(outcome)
			return false, nil
		}
	}
	return true, nil
}

func (r *targetRunner) recordOutcome(position int, outcome targetOutcome) error {
	record := func(ctx context.Context, tx pgx.Tx) error {
		if err := adminstore.FinishTarget(ctx, tx, r.id, position, outcome.status, outcome.code, outcome.resultID, outcome.resultSlug); err != nil {
			return err
		}
		if outcome.status != "succeeded" && outcome.status != "invited" {
			return nil
		}
		client, err := execution.InsertClient(ctx, r.worker.Pool)
		if err != nil {
			return err
		}
		_, err = client.InsertTx(ctx, tx, queue.SyncPeople{InstallationID: r.op.InstallationID}, nil)
		return err
	}
	if r.active() {
		return r.withWorker(func(tx pgx.Tx) error { return record(r.ctx, tx) })
	}
	// Like interrupt, this avoids the ended job context and the lock connection it may have broken.
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(r.ctx), 5*time.Second)
	defer cancel()
	return store.WithWorker(cleanup, r.worker.Pool, r.installationID, func(tx pgx.Tx) error { return record(cleanup, tx) })
}

func (r *targetRunner) finalize(status string) error {
	if status == "ready" {
		if err := r.withWorker(func(tx pgx.Tx) error {
			return adminstore.MarkPlanReady(r.ctx, tx, r.id)
		}); err != nil {
			if stop, checkErr := r.cancelled(); checkErr == nil && stop {
				return nil
			}
			return failed(err)
		}
		r.finalized = true
		return nil
	}
	if err := r.withWorker(func(tx pgx.Tx) error {
		return adminstore.FinalizeOperation(r.ctx, tx, r.id, "completed", "")
	}); err != nil {
		return failed(err)
	}
	r.finalized = true
	return nil
}
