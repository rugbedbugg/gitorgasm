package maintenance

import (
	"context"
	"log/slog"
	"time"

	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/maintenance"
)

// Processed webhook GUIDs remain for 14 days to deduplicate redeliveries.
const (
	webhookProcessedRetention   = 14 * 24 * time.Hour
	webhookUnprocessedRetention = 30 * 24 * time.Hour
)

// PurgeWebhookDeliveriesWorker deletes webhook payloads after their retention window.
type PurgeWebhookDeliveriesWorker struct {
	river.WorkerDefaults[queue.PurgeWebhookDeliveries]
	Maintenance *maintenance.System
	Now         func() time.Time
	Log         *slog.Logger
}

func (w *PurgeWebhookDeliveriesWorker) Work(ctx context.Context, _ *river.Job[queue.PurgeWebhookDeliveries]) error {
	now := w.Now()
	n, err := w.Maintenance.PurgeWebhookDeliveries(ctx, now.Add(-webhookProcessedRetention), now.Add(-webhookUnprocessedRetention))
	if err != nil {
		return err
	}
	w.Log.InfoContext(ctx, "purged webhook deliveries", "rows", n)
	return nil
}
