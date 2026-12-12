package store

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// BindUser binds an authenticated internal user and clears any installation scope.
// The settings expire when tx ends, including on a pooled connection.
func BindUser(ctx context.Context, tx pgx.Tx, userID int64) error {
	if userID <= 0 {
		return errors.New("database user context requires a positive user ID")
	}
	return bind(ctx, tx, userID, 0)
}

// BindInstallation binds an authenticated user to one installation for tx.
// RLS independently checks the user's current grant; this does not confer access.
func BindInstallation(ctx context.Context, tx pgx.Tx, userID, installationID int64) error {
	if userID <= 0 || installationID <= 0 {
		return errors.New("database installation context requires positive user and installation IDs")
	}
	return bind(ctx, tx, userID, installationID)
}

// BindWorker binds one installation only when the connection authenticated as the
// worker role. Caller-controlled settings cannot turn an API connection into a worker.
func BindWorker(ctx context.Context, tx pgx.Tx, installationID int64) error {
	if installationID <= 0 {
		return errors.New("database worker context requires a positive installation ID")
	}
	var worker bool
	if err := tx.QueryRow(ctx, "SELECT session_user = 'gitorgasm_worker'").Scan(&worker); err != nil {
		return err
	}
	if !worker {
		return errors.New("database worker context requires the gitorgasm_worker login")
	}
	return bind(ctx, tx, 0, installationID)
}

func bind(ctx context.Context, tx pgx.Tx, userID, installationID int64) error {
	_, err := tx.Exec(ctx, `SELECT
		set_config('app.user_id', COALESCE(NULLIF($1::bigint, 0)::text, ''), true),
		set_config('app.installation_id', COALESCE(NULLIF($2::bigint, 0)::text, ''), true)`,
		userID, installationID)
	return err
}

// WithUser runs fn with a transaction-local authenticated user context.
func WithUser(ctx context.Context, pool *pgxpool.Pool, userID int64, fn func(pgx.Tx) error) error {
	return withContext(ctx, pool, func(tx pgx.Tx) error { return BindUser(ctx, tx, userID) }, fn)
}

// WithInstallation runs fn with a transaction-local user and installation context.
func WithInstallation(ctx context.Context, pool *pgxpool.Pool, userID, installationID int64, fn func(pgx.Tx) error) error {
	return withContext(ctx, pool, func(tx pgx.Tx) error { return BindInstallation(ctx, tx, userID, installationID) }, fn)
}

// WithInstallationReadOnly runs fn in a RepeatableRead read-only transaction bound to one user and installation.
func WithInstallationReadOnly(ctx context.Context, pool *pgxpool.Pool, userID, installationID int64, fn func(pgx.Tx) error) error {
	return pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if err := BindInstallation(ctx, tx, userID, installationID); err != nil {
			return err
		}
		return fn(tx)
	})
}

// WithWorker runs fn as the authenticated worker, scoped to one installation.
func WithWorker(ctx context.Context, pool *pgxpool.Pool, installationID int64, fn func(pgx.Tx) error) error {
	return withContext(ctx, pool, func(tx pgx.Tx) error { return BindWorker(ctx, tx, installationID) }, fn)
}

// WithPublic runs fn in a read-only transaction bound to one installation's
// public data. The public_read policies, honored only for the api login, expose
// that installation's non-private repositories and their events, the 'public'
// snapshot and scoring state. Read-only mode stops a FOR ALL policy from
// authorizing DELETE; the policies' WITH CHECK (false) blocks the rest.
func WithPublic(ctx context.Context, pool *pgxpool.Pool, installationID int64, statementTimeout time.Duration, fn func(pgx.Tx) error) error {
	if installationID <= 0 {
		return errors.New("database public context requires a positive installation ID")
	}
	return pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT
			set_config('app.public_installation_id', $1::text, true),
			set_config('statement_timeout', $2, true)`,
			strconv.FormatInt(installationID, 10), fmt.Sprintf("%dms", statementTimeout.Milliseconds())); err != nil {
			return err
		}
		return fn(tx)
	})
}

// rollbackTimeout matches the lock cleanup budget in jobs/internal/execution.
const rollbackTimeout = 5 * time.Second

func withContext(ctx context.Context, pool *pgxpool.Pool, bindTx func(pgx.Tx) error, fn func(pgx.Tx) error) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() {
		// Roll back even after ctx ends, but never wait on a stuck connection for long.
		rollback, cancel := context.WithTimeout(context.WithoutCancel(ctx), rollbackTimeout)
		defer cancel()
		_ = tx.Rollback(rollback)
	}()
	if err := bindTx(tx); err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
