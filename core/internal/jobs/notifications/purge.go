package notifications

import (
	"context"
	"log/slog"
	"time"

	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	storenotifications "github.com/upayanmazumder/gitorgasm/core/internal/store/notifications"
)

// Retention windows for the inbox and for push subscriptions.
const (
	readRetention          = 30 * 24 * time.Hour
	anyRetention           = 90 * 24 * time.Hour
	subscriptionIdle       = 180 * 24 * time.Hour
	subscriptionMaxFailure = 5
)

// PurgeWorker deletes old notifications and dead push subscriptions.
type PurgeWorker struct {
	river.WorkerDefaults[queue.PurgeNotifications]
	Notifications *storenotifications.System
	Now           func() time.Time
	Log           *slog.Logger
}

func (w *PurgeWorker) Work(ctx context.Context, _ *river.Job[queue.PurgeNotifications]) error {
	now := w.Now()
	notifications, err := w.Notifications.PurgeNotifications(ctx, now.Add(-readRetention), now.Add(-anyRetention))
	if err != nil {
		return err
	}
	subscriptions, err := w.Notifications.PurgePushSubscriptions(ctx, now.Add(-subscriptionIdle), subscriptionMaxFailure)
	if err != nil {
		return err
	}
	w.Log.InfoContext(ctx, "purged notifications", "notifications", notifications, "push_subscriptions", subscriptions)
	return nil
}
