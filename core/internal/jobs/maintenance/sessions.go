package maintenance

import (
	"context"
	"log/slog"
	"time"

	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/maintenance"
)

// PurgeSessionsWorker deletes expired sessions.
type PurgeSessionsWorker struct {
	river.WorkerDefaults[queue.PurgeSessions]
	Maintenance *maintenance.System
	Now         func() time.Time
	Log         *slog.Logger
}

func (w *PurgeSessionsWorker) Work(ctx context.Context, _ *river.Job[queue.PurgeSessions]) error {
	n, err := w.Maintenance.PurgeExpiredSessions(ctx, w.Now())
	if err != nil {
		return err
	}
	w.Log.InfoContext(ctx, "purged expired sessions", "rows", n)
	return nil
}
