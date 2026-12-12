package scorer

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
)

func writeInput(ctx context.Context, w io.Writer, q store.DBTX, installationID, userID int64, worker, public bool, organization string, query json.RawMessage) error {
	var rows pgx.Rows
	var err error
	switch {
	case public:
		rows, err = contributions.WorkerPublicContributionRows(ctx, q, installationID)
	case worker:
		rows, err = contributions.WorkerContributionRows(ctx, q, installationID)
	default:
		rows, err = contributions.ContributionRows(ctx, q, installationID, userID)
	}
	if err != nil {
		return err
	}
	defer rows.Close()
	sw, err := beginSignals(w, organization, query)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var login, kind, repo string
		var at time.Time
		var metadata json.RawMessage
		if err := rows.Scan(&id, &login, &kind, &repo, &at, &metadata); err != nil {
			return err
		}
		if err := sw.write(signal{UserID: id, UserLogin: login, Type: kind, Repo: repo, EventTimestamp: at, Metadata: metadata}); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	if public {
		// Public boards carry no teams or memberships.
		return sw.endWithoutPeople()
	}
	if err := sw.openTeams(); err != nil {
		return err
	}
	enc := sw.enc
	if err := writeTeams(ctx, w, enc, q, installationID, userID, worker); err != nil {
		return err
	}
	if _, err := io.WriteString(w, `],"memberships":[`); err != nil {
		return err
	}
	if err := writeMemberships(ctx, w, enc, q, installationID, userID, worker); err != nil {
		return err
	}
	_, err = io.WriteString(w, `]}`)
	return err
}

// Input holds one coherent database snapshot without retaining a database connection.
type Input struct {
	file    *os.File
	release func()
}

// Close releases the private input and its scorer reservation; repeated calls are harmless.
func (in *Input) Close() error {
	if in.release == nil {
		return nil
	}
	release := in.release
	in.release = nil
	defer release()
	return errors.Join(in.file.Close(), os.Remove(in.file.Name()))
}

// PrepareUserInput captures a granted user's inputs within the caller's snapshot. The input takes
// over res, which the caller reserved before opening tx.
func (r *Runner) PrepareUserInput(ctx context.Context, tx pgx.Tx, res *Reservation, installationID, userID int64, organization string, query json.RawMessage) (*Input, error) {
	if userID <= 0 || installationID <= 0 {
		return nil, errors.New("scoring input requires positive user and installation IDs")
	}
	if res == nil || res.release == nil {
		return nil, errors.New("scoring input requires a scorer reservation")
	}
	return r.writeInputFile(ctx, tx, res.take(), installationID, userID, false, false, organization, query)
}

// PrepareWorkerInput captures the bound worker installation's inputs.
func (r *Runner) PrepareWorkerInput(ctx context.Context, tx pgx.Tx, installationID int64, organization string, query json.RawMessage) (*Input, error) {
	if err := store.BindWorker(ctx, tx, installationID); err != nil {
		return nil, err
	}
	return r.prepareInput(ctx, tx, installationID, 0, true, false, organization, query)
}

// PrepareWorkerPublicInput captures the bound worker installation's inputs limited
// to public repositories, with no teams or memberships.
func (r *Runner) PrepareWorkerPublicInput(ctx context.Context, tx pgx.Tx, installationID int64, organization string, query json.RawMessage) (*Input, error) {
	if err := store.BindWorker(ctx, tx, installationID); err != nil {
		return nil, err
	}
	return r.prepareInput(ctx, tx, installationID, 0, true, true, organization, query)
}

func (r *Runner) prepareInput(ctx context.Context, tx pgx.Tx, installationID, userID int64, worker, public bool, organization string, query json.RawMessage) (*Input, error) {
	release, err := r.acquire(ctx, installationID, userID)
	if err != nil {
		return nil, err
	}
	return r.writeInputFile(ctx, tx, release, installationID, userID, worker, public, organization, query)
}

func (r *Runner) writeInputFile(ctx context.Context, tx pgx.Tx, release func(), installationID, userID int64, worker, public bool, organization string, query json.RawMessage) (*Input, error) {
	file, err := os.CreateTemp("", "gitorgasm-score-*")
	if err != nil {
		release()
		return nil, err
	}
	input := &Input{file: file, release: release}
	buffered := bufio.NewWriterSize(file, 64<<10)
	if err := writeInput(ctx, buffered, tx, installationID, userID, worker, public, organization, query); err != nil {
		return nil, errors.Join(err, input.Close())
	}
	if err := buffered.Flush(); err != nil {
		return nil, errors.Join(err, input.Close())
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil, errors.Join(err, input.Close())
	}
	return input, nil
}

// ReadOnlyUser keeps one user's generation, rules, directory and events in one snapshot.
func ReadOnlyUser(ctx context.Context, pool *pgxpool.Pool, userID, installationID int64, statementTimeout time.Duration, fn func(pgx.Tx) error) error {
	return readOnly(ctx, pool, statementTimeout, func(tx pgx.Tx) error {
		return store.BindInstallation(ctx, tx, userID, installationID)
	}, fn)
}

// ReadOnlyWorker keeps one worker installation's scoring input in one snapshot.
func ReadOnlyWorker(ctx context.Context, pool *pgxpool.Pool, installationID int64, statementTimeout time.Duration, fn func(pgx.Tx) error) error {
	return readOnly(ctx, pool, statementTimeout, func(tx pgx.Tx) error {
		return store.BindWorker(ctx, tx, installationID)
	}, fn)
}

func readOnly(ctx context.Context, pool *pgxpool.Pool, statementTimeout time.Duration, bind func(pgx.Tx) error, fn func(pgx.Tx) error) error {
	return pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) error {
		if err := bind(tx); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "SELECT set_config('statement_timeout', $1, true)", strconv.FormatInt(statementTimeout.Milliseconds(), 10)); err != nil {
			return err
		}
		return fn(tx)
	})
}
