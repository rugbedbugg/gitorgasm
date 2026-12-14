package maintenance

import (
	"context"
	"log/slog"
	"time"

	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/maintenance"
)

// publicReportRetention matches the window the public API serves a report for.
const publicReportRetention = 30 * 24 * time.Hour

// PurgePublicReportsWorker deletes public reports after their retention window.
type PurgePublicReportsWorker struct {
	river.WorkerDefaults[queue.PurgePublicReports]
	Maintenance *maintenance.System
	Now         func() time.Time
	Log         *slog.Logger
}

func (w *PurgePublicReportsWorker) Work(ctx context.Context, _ *river.Job[queue.PurgePublicReports]) error {
	n, err := w.Maintenance.PurgeStalePublicReports(ctx, w.Now().Add(-publicReportRetention))
	if err != nil {
		return err
	}
	w.Log.InfoContext(ctx, "purged public reports", "rows", n)
	return nil
}
