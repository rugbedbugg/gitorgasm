package maintenance

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// System restricts privileged maintenance to fixed global operations.
type System struct {
	pool *pgxpool.Pool
}

func NewSystem(pool *pgxpool.Pool) *System { return &System{pool: pool} }

func (s *System) PurgeExpiredSessions(ctx context.Context, now time.Time) (int64, error) {
	return purgeExpiredSessions(ctx, s.pool, now)
}

func (s *System) PurgeWebhookDeliveries(ctx context.Context, processedBefore, unprocessedBefore time.Time) (int64, error) {
	return purgeWebhookDeliveries(ctx, s.pool, processedBefore, unprocessedBefore)
}

func (s *System) PurgeStalePublicReports(ctx context.Context, before time.Time) (int64, error) {
	return purgeStalePublicReports(ctx, s.pool, before)
}

func (s *System) JobMetrics(ctx context.Context, kinds, queues []string) (JobMetricsSnapshot, error) {
	return jobMetrics(ctx, s.pool, kinds, queues)
}

// LiveInstallation is an installation that is not deleted. Suspended is the stored state, which only a
// live GitHub read may clear (ADR 0009).
type LiveInstallation struct {
	ID        int64
	Suspended bool
}

func (s *System) LiveInstallations(ctx context.Context) ([]LiveInstallation, error) {
	rows, err := queries.LiveInstallations(ctx, s.pool)
	if err != nil {
		return nil, err
	}
	out := make([]LiveInstallation, len(rows))
	for i, r := range rows {
		out[i] = LiveInstallation{ID: r.GithubID, Suspended: r.Suspended}
	}
	return out, nil
}
