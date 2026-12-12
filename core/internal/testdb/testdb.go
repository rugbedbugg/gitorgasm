// Package testdb creates isolated migrated databases; CI requires TEST_DATABASE_URL so tests cannot silently skip.
package testdb

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/upayanmazumder/gitorgasm/core/internal/db"
	"github.com/upayanmazumder/gitorgasm/core/internal/secure"
)

// New creates a database, applies all migrations, and drops it when the test ends.
func New(t testing.TB) *pgxpool.Pool {
	t.Helper()
	base := os.Getenv("TEST_DATABASE_URL")
	if base == "" {
		if os.Getenv("CI") != "" {
			t.Fatal("TEST_DATABASE_URL is required in CI")
		}
		t.Skip("TEST_DATABASE_URL is not set; run `make test`")
	}
	ctx := t.Context()
	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatalf("connect admin: %v", err)
	}
	// Cleanups run last-in first-out, so the database is dropped before admin closes,
	// and each is registered as soon as its resource exists, so an early Fatal leaks nothing.
	t.Cleanup(func() {
		cctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 5*time.Second)
		defer cancel()
		_ = admin.Close(cctx)
	})
	if err := db.ProvisionRoles(ctx, admin, db.RolePasswords{
		API: "gitorgasm_api", Worker: "gitorgasm_worker", System: "gitorgasm_system",
	}); err != nil {
		t.Fatalf("provision roles: %v", err)
	}
	name := "gitorgasm_test_" + strings.ToLower(strings.NewReplacer("-", "", "_", "").Replace(secure.RandomToken()[:12]))
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatalf("create database: %v", err)
	}
	t.Cleanup(func() {
		cctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 30*time.Second)
		defer cancel()
		if _, err := admin.Exec(cctx, fmt.Sprintf("DROP DATABASE IF EXISTS %s WITH (FORCE)", name)); err != nil {
			t.Logf("drop database %s: %v", name, err)
		}
	})
	u, err := url.Parse(base)
	if err != nil {
		t.Fatalf("parse url: %v", err)
	}
	u.Path = "/" + name
	pool, err := db.Open(ctx, u.String(), db.Limits{
		MaxConns: 8, StatementTimeout: 15 * time.Second, LockTimeout: 5 * time.Second, IdleInTxTimeout: 30 * time.Second,
	})
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	runtimePools.Lock()
	runtimePools.byOwner[pool] = make(map[string]*pgxpool.Pool)
	runtimePools.Unlock()
	t.Cleanup(func() {
		runtimePools.Lock()
		cached := runtimePools.byOwner[pool]
		delete(runtimePools.byOwner, pool)
		runtimePools.Unlock()
		for _, runtimePool := range cached {
			runtimePool.Close()
		}
		pool.Close()
	})
	if err := db.Migrate(ctx, pool, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return pool
}

var runtimePools = struct {
	sync.Mutex
	byOwner map[*pgxpool.Pool]map[string]*pgxpool.Pool
}{byOwner: make(map[*pgxpool.Pool]map[string]*pgxpool.Pool)}

// API returns the database's cached, bounded API login pool; owner is only for seeding and assertions.
func API(t testing.TB, owner *pgxpool.Pool) *pgxpool.Pool {
	t.Helper()
	return runtimePool(t, owner, "gitorgasm_api")
}

// Worker returns the database's cached, bounded worker login pool.
func Worker(t testing.TB, owner *pgxpool.Pool) *pgxpool.Pool {
	t.Helper()
	return runtimePool(t, owner, "gitorgasm_worker")
}

// System returns the database's cached, bounded privileged system login pool.
func System(t testing.TB, owner *pgxpool.Pool) *pgxpool.Pool {
	t.Helper()
	return runtimePool(t, owner, "gitorgasm_system")
}

func runtimePool(t testing.TB, owner *pgxpool.Pool, role string) *pgxpool.Pool {
	t.Helper()
	runtimePools.Lock()
	defer runtimePools.Unlock()
	cached, ok := runtimePools.byOwner[owner]
	if !ok {
		t.Fatal("runtime login requires an owner pool returned by testdb.New")
	}
	if pool := cached[role]; pool != nil {
		return pool
	}
	u, err := url.Parse(owner.Config().ConnString())
	if err != nil {
		t.Fatalf("parse owner database URL: %v", err)
	}
	u.User = url.UserPassword(role, role)
	maxConns := int32(2)
	if role == "gitorgasm_worker" {
		maxConns = 3
	}
	pool, err := db.Open(t.Context(), u.String(), db.Limits{
		MaxConns: maxConns, StatementTimeout: 15 * time.Second, LockTimeout: 5 * time.Second, IdleInTxTimeout: 30 * time.Second,
	})
	if err != nil {
		t.Fatalf("open %s database: %v", role, err)
	}
	if err := db.ValidateRuntimeRole(t.Context(), pool, role); err != nil {
		pool.Close()
		t.Fatal(err)
	}
	cached[role] = pool
	return pool
}
