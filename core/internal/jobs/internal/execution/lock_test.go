package execution_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/internal/execution"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

const (
	sessionLockKey = `hashtextextended('gitorgasm:test_session_lock:' || $1::bigint::text, 0)`
	sessionLockID  = 41
)

func TestWithSessionLockReturnsConnectionAfterPanic(t *testing.T) {
	pool := testdb.New(t)
	const panicValue = "callback panic"
	func() {
		defer func() {
			if got := recover(); got != panicValue {
				t.Fatalf("recovered panic = %v, want the callback panic", got)
			}
		}()
		_ = execution.WithSessionLock(t.Context(), pool, sessionLockKey, sessionLockID, func(conn *pgxpool.Conn) error {
			// Ensure a regression can't make the test database cleanup hang.
			t.Cleanup(conn.Release)
			panic(panicValue)
		})
		t.Fatal("panicking callback returned normally")
	}()
	if got := pool.Stat().AcquiredConns(); got != 0 {
		t.Fatalf("acquired connections = %d after a panic, want 0", got)
	}
	if got := pool.Stat().IdleConns(); got != 1 {
		t.Fatalf("idle connections = %d after a panic, want the released connection", got)
	}
	// Hold the original connection so the retry can't succeed by re-entering
	// a leaked lock in the same PostgreSQL session.
	original, err := pool.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer original.Release()
	if err := execution.WithSessionLock(t.Context(), pool, sessionLockKey, sessionLockID, func(*pgxpool.Conn) error {
		return nil
	}); err != nil {
		t.Fatalf("relock after panic: %v", err)
	}
}

func TestWithSessionLockReturnsCallbackErrorAndReleases(t *testing.T) {
	pool := testdb.New(t)
	callbackErr := errors.New("callback failed")
	err := execution.WithSessionLock(t.Context(), pool, sessionLockKey, sessionLockID, func(*pgxpool.Conn) error {
		return callbackErr
	})
	if !errors.Is(err, callbackErr) {
		t.Fatalf("err = %v, want the callback error", err)
	}
	if got := pool.Stat().AcquiredConns(); got != 0 {
		t.Fatalf("acquired connections = %d after a callback error, want 0", got)
	}
	if err := execution.WithSessionLock(t.Context(), pool, sessionLockKey, sessionLockID, func(*pgxpool.Conn) error {
		return nil
	}); err != nil {
		t.Fatalf("relock after callback error: %v", err)
	}
}

func TestWithSessionLockRejectsCancelledParent(t *testing.T) {
	pool := testdb.New(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	err := execution.WithSessionLock(ctx, pool, sessionLockKey, sessionLockID, func(*pgxpool.Conn) error {
		t.Error("callback ran with a cancelled parent context")
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

func TestWithSessionLockUnlocksAfterParentCancellation(t *testing.T) {
	pool := testdb.New(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	err := execution.WithSessionLock(ctx, pool, sessionLockKey, sessionLockID, func(*pgxpool.Conn) error {
		cancel()
		return ctx.Err()
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if got := pool.Stat().IdleConns(); got != 1 {
		t.Fatalf("idle connections = %d, want the unlocked connection returned to the pool", got)
	}
}

func TestWithSessionLockSnoozesWhileAnotherSessionHoldsLock(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()
	var snoozeErr error
	if err := execution.WithSessionLock(ctx, pool, sessionLockKey, sessionLockID, func(*pgxpool.Conn) error {
		snoozeErr = execution.WithSessionLock(ctx, pool, sessionLockKey, sessionLockID, func(*pgxpool.Conn) error {
			t.Error("callback ran while another session held the lock")
			return nil
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var snooze *river.JobSnoozeError
	if !errors.As(snoozeErr, &snooze) || snooze.Duration != 30*time.Second {
		t.Fatalf("err = %v, want a 30-second snooze while another session holds the lock", snoozeErr)
	}
}

func TestWithSessionLockDiscardsConnectionWhenUnlockFails(t *testing.T) {
	pool := testdb.New(t)
	err := execution.WithSessionLock(t.Context(), pool, sessionLockKey, sessionLockID, func(conn *pgxpool.Conn) error {
		_ = conn.Conn().Close(t.Context())
		return nil
	})
	if err == nil {
		t.Fatal("unlock on a closed connection reported success")
	}
	if got := pool.Stat().TotalConns(); got != 0 {
		t.Fatalf("total connections = %d, want the unusable connection discarded", got)
	}
}

func TestWithSessionLockDiscardsConnectionWhenLockWasNotHeld(t *testing.T) {
	pool := testdb.New(t)
	callbackErr := errors.New("callback failed after releasing the lock")
	err := execution.WithSessionLock(t.Context(), pool, sessionLockKey, sessionLockID, func(conn *pgxpool.Conn) error {
		if _, err := conn.Exec(t.Context(), `SELECT pg_advisory_unlock(`+sessionLockKey+`)`, sessionLockID); err != nil {
			return err
		}
		return callbackErr
	})
	if !errors.Is(err, callbackErr) || !strings.Contains(err.Error(), "not held") {
		t.Fatalf("err = %v, want both the callback error and the failed unlock", err)
	}
	if got := pool.Stat().TotalConns(); got != 0 {
		t.Fatalf("total connections = %d, want the connection discarded", got)
	}
}
