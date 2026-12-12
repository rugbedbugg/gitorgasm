package scoring

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/scorer"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/scores"
)

type ProvisionalWorker struct {
	river.WorkerDefaults[queue.ScoreProvisional]
	Pool   *pgxpool.Pool
	Scorer *scorer.Runner
}

func (w *ProvisionalWorker) Timeout(*river.Job[queue.ScoreProvisional]) time.Duration {
	return queue.ScoringTimeout
}

func (w *ProvisionalWorker) Work(ctx context.Context, job *river.Job[queue.ScoreProvisional]) error {
	id := job.Args.InstallationID
	var reserved bool
	var delay time.Duration
	err := store.WithWorker(ctx, w.Pool, id, func(tx pgx.Tx) error {
		var err error
		reserved, delay, err = scores.ReserveWorkerProvisionalScore(ctx, tx, id, job.Args.Bucket, time.Now())
		return err
	})
	if err != nil {
		return fmt.Errorf("provisional score: reserve: %w", err)
	}
	if delay > 0 {
		return river.JobSnooze(delay)
	}
	if !reserved {
		return nil
	}

	var generation int64
	var asOf time.Time
	var input *scorer.Input
	defer func() {
		if input != nil {
			_ = input.Close()
		}
	}()
	err = scorer.ReadOnlyWorker(ctx, w.Pool, id, scoreJobStatementTimeout, func(tx pgx.Tx) error {
		state, err := scores.WorkerScoringState(ctx, tx, id)
		if err != nil {
			return err
		}
		if !state.InputProvisional || state.ScoredGeneration >= state.Generation {
			return errAlreadyScored
		}
		generation, asOf = state.Generation, *state.DataAsOf
		input, err = prepareDefaultInput(ctx, tx, w.Scorer, id, asOf)
		return err
	})
	if errors.Is(err, errAlreadyScored) {
		return nil
	}
	if errors.Is(err, store.ErrNotFound) {
		return river.JobCancel(err)
	}
	if err != nil {
		return fmt.Errorf("provisional score: prepare input: %w", err)
	}
	result, err := w.Scorer.Calculate(ctx, input)
	if err != nil {
		return fmt.Errorf("provisional score: calculate: %w", err)
	}
	err = store.WithWorker(ctx, w.Pool, id, func(tx pgx.Tx) error {
		return scores.StoreWorkerProvisionalSnapshot(ctx, tx, id, generation, asOf, result)
	})
	if errors.Is(err, scores.ErrStaleGeneration) {
		return nil
	}
	return err
}
