package jobs_test

import (
	"encoding/hex"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertest"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/maintenance"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/secure"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
	storemaintenance "github.com/upayanmazumder/gitorgasm/core/internal/store/maintenance"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

func TestPurgeKeepsRowsInsideRetention(t *testing.T) {
	pool := testdb.New(t)
	system := storemaintenance.NewSystem(testdb.System(t, pool))
	ctx := t.Context()
	now := time.Now()
	day := 24 * time.Hour
	userID, err := identity.UpsertUser(ctx, pool, &models.User{ID: 7, Login: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	for id, expires := range map[string]time.Time{"expired": now.Add(-time.Minute), "live": now.Add(time.Hour)} {
		if err := identity.CreateSession(ctx, pool, identity.NewSession{IDHash: secure.Hash(id), UserID: userID, KeyVersion: 1, TokenSealed: []byte{1}, ExpiresAt: expires}); err != nil {
			t.Fatal(err)
		}
	}
	deliveries := []struct {
		id        string
		age       time.Duration
		processed bool
	}{
		{"processed-old", 15 * day, true},
		{"processed-recent", 13 * day, true},
		{"unprocessed-old", 31 * day, false},
		{"unprocessed-recent", 20 * day, false},
	}
	for _, d := range deliveries {
		if _, err := pool.Exec(ctx, `
			INSERT INTO webhook_deliveries (delivery_id, event, payload, received_at, processed_at)
			VALUES ($1, 'ping', '{}', $2::timestamptz, CASE WHEN $3::boolean THEN $2::timestamptz END)`, d.id, now.Add(-d.age), d.processed); err != nil {
			t.Fatal(err)
		}
	}
	for login, age := range map[string]time.Duration{"stale-org": 31 * day, "recent-org": 29 * day} {
		if _, err := pool.Exec(ctx, `INSERT INTO public_reports (login_key, login, status, requested_at) VALUES ($1, $1, 'ready', $2)`, login, now.Add(-age)); err != nil {
			t.Fatal(err)
		}
	}

	log := slog.New(slog.DiscardHandler)
	clock := func() time.Time { return now }
	if err := (&maintenance.PurgeSessionsWorker{Maintenance: system, Now: clock, Log: log}).Work(ctx, &river.Job[queue.PurgeSessions]{}); err != nil {
		t.Fatal(err)
	}
	if err := (&maintenance.PurgeWebhookDeliveriesWorker{Maintenance: system, Now: clock, Log: log}).Work(ctx, &river.Job[queue.PurgeWebhookDeliveries]{}); err != nil {
		t.Fatal(err)
	}
	if err := (&maintenance.PurgePublicReportsWorker{Maintenance: system, Now: clock, Log: log}).Work(ctx, &river.Job[queue.PurgePublicReports]{}); err != nil {
		t.Fatal(err)
	}

	ids := func(sql string) string {
		t.Helper()
		rows, err := pool.Query(ctx, sql)
		if err != nil {
			t.Fatal(err)
		}
		got, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(got, ",")
	}
	if got, want := ids(`SELECT encode(id_hash, 'hex') FROM sessions`), hex.EncodeToString(secure.Hash("live")); got != want {
		t.Fatalf("sessions = %q, want only the live session %q", got, want)
	}
	if got := ids(`SELECT delivery_id FROM webhook_deliveries ORDER BY 1`); got != "processed-recent,unprocessed-recent" {
		t.Fatalf("deliveries = %q, want processed-recent,unprocessed-recent", got)
	}
	if got := ids(`SELECT login_key FROM public_reports ORDER BY 1`); got != "recent-org" {
		t.Fatalf("public reports = %q, want recent-org", got)
	}
}

func TestReconcilePublishesRequestStateWithSyncJobs(t *testing.T) {
	pool, _ := setup(t, &fakeGitHub{})
	seedStale(t, pool)
	ctx := t.Context()
	worker := testdb.Worker(t, pool)
	tw := rivertest.NewWorker(t, riverpgxv5.New(worker), &river.Config{}, &maintenance.ReconcileWorker{Pool: worker, Maintenance: storemaintenance.NewSystem(testdb.System(t, pool))})
	tx, err := worker.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tw.Work(ctx, t, tx, queue.Reconcile{}, nil); err != nil {
		t.Fatal(err)
	}
	var requested, enqueued bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM sync_state WHERE installation_id=$1 AND requested_at IS NOT NULL),
		EXISTS(SELECT FROM river_job WHERE kind='sync_installation' AND args->>'installation_id'=$1::bigint::text)`, instID).
		Scan(&requested, &enqueued); err != nil {
		t.Fatal(err)
	}
	if !requested || !enqueued {
		t.Fatalf("reconcile request=%v job=%v", requested, enqueued)
	}
}
