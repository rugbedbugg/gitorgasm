package webhook

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/webhooks"
)

// Worker applies a stored webhook delivery.
type Worker struct {
	river.WorkerDefaults[queue.ProcessWebhook]
	Pool       *pgxpool.Pool
	Deliveries *webhooks.System
	GitHub     *github.Client
}

// Work applies one stored delivery once. A missing delivery cancels the job; a failure is recorded on the delivery.
func (w *Worker) Work(ctx context.Context, job *river.Job[queue.ProcessWebhook]) error {
	d, err := w.Deliveries.Get(ctx, job.Args.DeliveryID)
	if errors.Is(err, store.ErrNotFound) {
		return river.JobCancel(err)
	}
	if err != nil {
		return err
	}
	if d.ProcessedAt != nil {
		return nil
	}
	var p webhookPayload
	if err := json.Unmarshal(d.Payload, &p); err != nil {
		return river.JobCancel(errors.Join(err, w.finishFailed(ctx, d.DeliveryID, "invalid payload: "+err.Error())))
	}
	if err := w.apply(ctx, d.Event, &p, d.ReceivedAt); err != nil {
		return errors.Join(err, w.finishFailed(ctx, d.DeliveryID, err.Error()))
	}
	return w.Deliveries.Finish(ctx, d.DeliveryID, "")
}

// finishFailed records a failure even when ctx has ended, so the delivery row shows why it stopped.
func (w *Worker) finishFailed(ctx context.Context, deliveryID, reason string) error {
	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := w.Deliveries.Finish(finishCtx, deliveryID, reason); err != nil {
		return fmt.Errorf("record webhook failure: %w", err)
	}
	return nil
}
