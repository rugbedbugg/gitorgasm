package scoring

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/internal/execution"
	notifyjobs "github.com/upayanmazumder/gitorgasm/core/internal/jobs/notifications"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/scorer"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/scores"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
)

type Worker struct {
	river.WorkerDefaults[queue.ScoreOrganization]
	Pool   *pgxpool.Pool
	Scorer *scorer.Runner
}

const scoreJobStatementTimeout = 5 * time.Minute

var (
	errAlreadyScored    = errors.New("generation already scored or not eligible for this job")
	errProvisionalInput = errors.New("scoring input is currently provisional")
)

func (w *Worker) Timeout(*river.Job[queue.ScoreOrganization]) time.Duration {
	return queue.ScoringTimeout
}

func (w *Worker) Work(ctx context.Context, job *river.Job[queue.ScoreOrganization]) error {
	id, generation := job.Args.InstallationID, job.Args.Generation
	var dataAsOf time.Time
	var result json.RawMessage
	var input *scorer.Input
	var login string
	var query json.RawMessage
	defer func() {
		if input != nil {
			_ = input.Close()
		}
	}()
	err := scorer.ReadOnlyWorker(ctx, w.Pool, id, scoreJobStatementTimeout, func(tx pgx.Tx) error {
		state, err := scores.WorkerScoringState(ctx, tx, id)
		if err != nil {
			return err
		}
		if state.Generation != generation {
			return scores.ErrStaleGeneration
		}
		if state.InputProvisional {
			return errProvisionalInput
		}
		if state.ScoredGeneration >= generation {
			return errAlreadyScored
		}
		if state.DataAsOf == nil {
			return errAlreadyScored
		}
		dataAsOf = *state.DataAsOf
		login, query, err = defaultQuery(ctx, tx, id, dataAsOf)
		if err != nil {
			return err
		}
		input, err = w.Scorer.PrepareWorkerInput(ctx, tx, id, login, query)
		return err
	})
	if errors.Is(err, errAlreadyScored) {
		return nil
	}
	if errors.Is(err, errProvisionalInput) {
		return w.ensureCurrent(ctx, id)
	}
	if errors.Is(err, store.ErrNotFound) {
		return river.JobCancel(err)
	}
	if errors.Is(err, scores.ErrStaleGeneration) {
		return w.ensureCurrent(ctx, id)
	}
	if err != nil {
		return err
	}
	result, err = w.Scorer.Calculate(ctx, input)
	if err != nil {
		return err
	}
	public, err := w.publicBoard(ctx, id, generation, login, query)
	if errors.Is(err, scores.ErrStaleGeneration) {
		return w.ensureCurrent(ctx, id)
	}
	if err != nil {
		return err
	}
	// A scored generation always has a public snapshot: it is stored first, and only
	// the default snapshot marks the generation scored.
	err = store.WithWorker(ctx, w.Pool, id, func(tx pgx.Tx) error {
		if err := scores.StoreWorkerPublicSnapshot(ctx, tx, id, generation, dataAsOf, public); err != nil {
			return err
		}
		if err := scores.StoreWorkerSnapshot(ctx, tx, id, generation, "default", result, true); err != nil {
			return err
		}
		client, err := execution.InsertClient(ctx, w.Pool)
		if err != nil {
			return err
		}
		_, err = client.InsertTx(ctx, tx, notifyjobs.ScoresReady(id, login, generation), nil)
		return err
	})
	if errors.Is(err, scores.ErrStaleGeneration) {
		return w.ensureCurrent(ctx, id)
	}
	return err
}

func prepareDefaultInput(ctx context.Context, tx pgx.Tx, runner *scorer.Runner, id int64, asOf time.Time) (*scorer.Input, error) {
	login, query, err := defaultQuery(ctx, tx, id, asOf)
	if err != nil {
		return nil, err
	}
	return runner.PrepareWorkerInput(ctx, tx, id, login, query)
}

func defaultQuery(ctx context.Context, tx pgx.Tx, id int64, asOf time.Time) (string, json.RawMessage, error) {
	login, err := tenancy.WorkerInstallationLogin(ctx, tx, id)
	if err != nil {
		return "", nil, err
	}
	rules, err := scores.WorkerActiveRules(ctx, tx, id)
	if err != nil {
		return "", nil, err
	}
	type period struct {
		Kind   string `json:"kind"`
		Preset string `json:"preset"`
		AsOf   string `json:"as_of"`
	}
	query, err := json.Marshal(struct {
		Period period          `json:"period"`
		Rules  json.RawMessage `json:"rules,omitempty"`
	}{period{Kind: "preset", Preset: "last30_days", AsOf: asOf.UTC().Format(time.RFC3339Nano)}, rules})
	if err != nil {
		return "", nil, err
	}
	return login, query, nil
}

// publicBoard scores the same query over public repositories only. It runs after
// the default calculation because the worker scorer has one slot.
func (w *Worker) publicBoard(ctx context.Context, id, generation int64, login string, query json.RawMessage) (json.RawMessage, error) {
	var input *scorer.Input
	defer func() {
		if input != nil {
			_ = input.Close()
		}
	}()
	err := scorer.ReadOnlyWorker(ctx, w.Pool, id, scoreJobStatementTimeout, func(tx pgx.Tx) error {
		state, err := scores.WorkerScoringState(ctx, tx, id)
		if err != nil {
			return err
		}
		if state.Generation != generation {
			return scores.ErrStaleGeneration
		}
		input, err = w.Scorer.PrepareWorkerPublicInput(ctx, tx, id, login, query)
		return err
	})
	if err != nil {
		return nil, err
	}
	return w.Scorer.Calculate(ctx, input)
}

func (w *Worker) ensureCurrent(ctx context.Context, id int64) error {
	client, err := execution.InsertClient(ctx, w.Pool)
	if err != nil {
		return err
	}
	return store.WithWorker(ctx, w.Pool, id, func(tx pgx.Tx) error {
		state, err := scores.WorkerScoringState(ctx, tx, id)
		if errors.Is(err, store.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if state.Generation == 0 || state.ScoredGeneration >= state.Generation {
			return nil
		}
		if state.InputProvisional {
			bucket := queue.ProvisionalScoreBucketEnd(time.Now().UTC())
			if state.ProvisionalBucket != nil {
				bucket = *state.ProvisionalBucket
			}
			_, err = client.InsertTx(ctx, tx, queue.ScoreProvisional{InstallationID: id, Bucket: bucket}, nil)
			return err
		}
		_, err = client.InsertTx(ctx, tx, queue.ScoreOrganization{InstallationID: id, Generation: state.Generation}, nil)
		return err
	})
}
