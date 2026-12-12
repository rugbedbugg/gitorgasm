package ingest

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/internal/execution"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
)

const publicationBatchSize = 25

// PublishReady publishes one bounded batch and books its score in the same transaction.
func PublishReady(ctx context.Context, tx pgx.Tx, client *river.Client[pgx.Tx], runID, installationID int64, now func() time.Time) (int, error) {
	count, bucket, err := contributions.PublishContributionBatch(ctx, tx, runID, installationID,
		func() time.Time { return queue.ProvisionalScoreBucketEnd(now()) }, publicationBatchSize)
	if err != nil || bucket == nil {
		return count, err
	}
	_, err = client.InsertTx(ctx, tx, queue.ScoreProvisional{InstallationID: installationID, Bucket: *bucket}, nil)
	return count, err
}

func (w *Worker) ingest(ctx context.Context, conn *pgxpool.Conn, id, coordinatorID int64) error {
	started := w.Now().UTC()
	var run *contributions.ContributionRun
	err := execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
		if _, err := tenancy.WorkerInstallationLogin(ctx, tx, id); err != nil {
			return err
		}
		kind, err := contributions.PendingRunKind(ctx, tx, id, started)
		if err != nil {
			return err
		}
		if kind == "scoped" {
			return river.JobSnooze(time.Minute)
		}
		run, err = contributions.OpenContributionRun(ctx, tx, id, started)
		if err != nil || run != nil {
			return err
		}
		// One full pass per organization in any store.SyncGap, counted from the start of the last
		// finished pass, so no repository is collected twice inside it. Other organizations are unaffected.
		last, err := contributions.LastFullCollection(ctx, tx, id)
		if err != nil {
			return err
		}
		if contributions.CollectionWait(last, started) > 0 {
			return nil
		}
		run, err = contributions.BeginContributionRun(ctx, tx, id, started)
		return err
	})
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("ingest: open run: %w", err)
	}
	if run == nil {
		return nil
	}

	client, err := execution.InsertClient(ctx, w.Pool)
	if err != nil {
		return err
	}
	publish := func() (int, error) {
		var published int
		err := execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
			var err error
			published, err = PublishReady(ctx, tx, client, run.ID, id, w.Now)
			return err
		})
		return published, err
	}
	// Recover completed checkpoints before collecting more pages.
	for {
		if w.Now().Sub(started) > ingestBudget {
			return river.JobSnooze(time.Second)
		}
		n, err := publish()
		if err != nil {
			return fmt.Errorf("ingest: publish checkpoints: %w", err)
		}
		if n < publicationBatchSize {
			break
		}
	}

	var wait time.Duration
	err = execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
		var incomplete bool
		var err error
		wait, incomplete, err = DispatchRepositories(ctx, tx, client, run, coordinatorID)
		if err != nil || wait > 0 || incomplete {
			return err
		}
		generation, err := contributions.PublishContributionRun(ctx, tx, run.ID, id)
		if err != nil {
			return err
		}
		_, err = client.InsertTx(ctx, tx, queue.ScoreOrganization{InstallationID: id, Generation: generation}, nil)
		return err
	})
	if err != nil {
		return fmt.Errorf("ingest: dispatch repositories: %w", err)
	}
	if wait > 0 {
		return river.JobSnooze(wait)
	}
	return nil
}
