// Package administration executes reviewed organization changes without replaying external writes.
package administration

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/internal/execution"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/secure"
)

// Worker revalidates the initiating session and live ownership for every target.
type Worker struct {
	river.WorkerDefaults[queue.AdministerOrganization]
	Pool             *pgxpool.Pool
	GitHub           *github.Client
	Keyring          *secure.Keyring
	TokenRefreshSkew time.Duration
	Now              func() time.Time
	Log              *slog.Logger
	WriteInterval    time.Duration
}

func (*Worker) Timeout(*river.Job[queue.AdministerOrganization]) time.Duration {
	return 15 * time.Minute
}

// One key per installation: writes for an installation are serialized across queues and replicas,
// while other installations proceed. Global pacing is the queue's single worker per process.
const administrationLockKey = `hashtextextended('gitorgasm:administration:' || $1::bigint::text, 0)`

var errExecution = errors.New("organization administration execution failed")

// executionFailure keeps the cause for a redacted log line while River only ever sees errExecution.
type executionFailure struct{ cause error }

func (*executionFailure) Error() string        { return errExecution.Error() }
func (*executionFailure) Is(target error) bool { return target == errExecution }

func failed(cause error) error {
	if _, ok := errors.AsType[*executionFailure](cause); ok {
		return cause
	}
	return &executionFailure{cause: cause}
}

// failureAttrs describes a failure by fixed codes only; upstream and SQL messages may carry credentials or data.
func failureAttrs(err error) []any {
	if failure, ok := errors.AsType[*executionFailure](err); ok {
		err = failure.cause
	}
	attrs := []any{"failure", execution.GitHubFailureCode(err)}
	if api, ok := errors.AsType[*github.APIError](err); ok {
		attrs = append(attrs, "github_operation", api.Operation, "github_status", api.Status)
	}
	if pg, ok := errors.AsType[*pgconn.PgError](err); ok {
		attrs = append(attrs, "sqlstate", pg.Code)
	}
	return attrs
}

func (w *Worker) Work(ctx context.Context, job *river.Job[queue.AdministerOrganization]) error {
	installationID := job.Args.InstallationID
	err := execution.WithSessionLock(ctx, w.Pool, administrationLockKey, installationID, func(conn *pgxpool.Conn) error {
		return w.execute(ctx, conn, installationID, job.Args.OperationID)
	})
	if err == nil {
		return nil
	}
	if snooze, ok := errors.AsType[*river.JobSnoozeError](err); ok {
		return snooze // No durable claim and no external request has occurred.
	}
	// Neither PostgreSQL nor upstream errors (which may contain credentials) enter River logs.
	if w.Log != nil {
		attrs := []any{"operation_id", job.Args.OperationID, "installation_id", installationID}
		if job.JobRow != nil {
			attrs = append(attrs, "job_id", job.ID)
		}
		attrs = append(attrs, failureAttrs(err)...)
		w.Log.ErrorContext(ctx, "administration job failed", attrs...)
	}
	return errExecution
}
