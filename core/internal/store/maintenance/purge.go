package maintenance

import (
	"context"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/maintenance/maintenancedb"
)

// purgeBatch caps the rows one DELETE removes, so a large backlog never holds long locks.
const purgeBatch = 10_000

var queries = maintenancedb.New()

// purge commits each batch separately so cancellation retains completed deletions.
func purge(ctx context.Context, batch func(context.Context) (int64, error)) (int64, error) {
	var total int64
	for {
		n, err := batch(ctx)
		if err != nil {
			return total, err
		}
		total += n
		if n < purgeBatch {
			return total, nil
		}
	}
}

// purgeExpiredSessions deletes sessions that expired before now and returns the row count.
func purgeExpiredSessions(ctx context.Context, q store.DBTX, now time.Time) (int64, error) {
	return purge(ctx, func(ctx context.Context) (int64, error) {
		return queries.PurgeExpiredSessions(ctx, q, maintenancedb.PurgeExpiredSessionsParams{Before: now, Batch: purgeBatch})
	})
}

// purgeWebhookDeliveries returns the count of old processed and unprocessed deliveries removed.
func purgeWebhookDeliveries(ctx context.Context, q store.DBTX, processedBefore, unprocessedBefore time.Time) (int64, error) {
	return purge(ctx, func(ctx context.Context) (int64, error) {
		return queries.PurgeWebhookDeliveries(ctx, q, maintenancedb.PurgeWebhookDeliveriesParams{
			ProcessedBefore: processedBefore, UnprocessedBefore: unprocessedBefore, Batch: purgeBatch})
	})
}

// purgeStalePublicReports deletes public reports requested before the cutoff and returns the row count.
func purgeStalePublicReports(ctx context.Context, q store.DBTX, before time.Time) (int64, error) {
	return purge(ctx, func(ctx context.Context) (int64, error) {
		return queries.PurgeStalePublicReports(ctx, q, maintenancedb.PurgeStalePublicReportsParams{Before: before, Batch: purgeBatch})
	})
}
