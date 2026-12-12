package jobs_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertest"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/webhook"
	"github.com/upayanmazumder/gitorgasm/core/internal/secure"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/webhooks"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

func TestWebhookWorkerAppliesEvents(t *testing.T) {
	f := &fakeGitHub{}
	pool, gh := setup(t, f)
	ctx := t.Context()
	seedStale(t, pool)
	userID, err := identity.UpsertUser(ctx, pool, &models.User{ID: 7, Login: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	if err := tenancy.ReplaceUserInstallations(ctx, pool, userID, []int64{instID}); err != nil {
		t.Fatal(err)
	}
	if err := identity.CreateSession(ctx, pool, identity.NewSession{IDHash: secure.Hash("h"), UserID: userID, KeyVersion: 1, TokenSealed: []byte{1}, ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}

	worker := testdb.Worker(t, pool)
	tw := rivertest.NewWorker(t, riverpgxv5.New(worker), &river.Config{}, &webhook.Worker{Pool: worker, Deliveries: webhooks.NewSystem(testdb.System(t, pool)), GitHub: gh})
	deliver := func(id, event, payload string) {
		t.Helper()
		if _, err := webhooks.InsertWebhookDelivery(ctx, pool, webhooks.WebhookDelivery{DeliveryID: id, Event: event, Payload: []byte(payload)}); err != nil {
			t.Fatal(err)
		}
		tx, err := worker.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		res, err := tw.Work(ctx, t, tx, queue.ProcessWebhook{DeliveryID: id}, nil)
		if err != nil || res.EventKind != river.EventKindJobCompleted {
			t.Fatalf("work %s: %v %+v", id, err, res)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}

	deliver("d-sync", "installation_repositories", `{"action":"added","installation":{"id":10}}`)
	var requested, enqueued bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM sync_state WHERE installation_id=$1 AND requested_at IS NOT NULL),
		EXISTS(SELECT FROM river_job WHERE kind='sync_installation' AND args->>'installation_id'=$1::bigint::text)`, instID).
		Scan(&requested, &enqueued); err != nil {
		t.Fatal(err)
	}
	if !requested || !enqueued {
		t.Fatalf("webhook sync request=%v job=%v", requested, enqueued)
	}

	deliver("d-revoke", "github_app_authorization", `{"action":"revoked","sender":{"id":7}}`)
	sessions, grants := countRows(t, pool, "sessions"), countRows(t, pool, "user_installations")
	if sessions != 0 || grants != 0 {
		t.Fatalf("after revoke sessions=%d grants=%d, want 0 and 0", sessions, grants)
	}

	// Restore the grant (the user signed in again), then uninstall the App.
	if err := tenancy.ReplaceUserInstallations(ctx, pool, userID, []int64{instID}); err != nil {
		t.Fatal(err)
	}
	deliver("d-uninstall", "installation", `{"action":"deleted","installation":{"id":10,"repository_selection":"all","account":{"id":100,"login":"acme","type":"Organization"}}}`)
	if grants := countRows(t, pool, "user_installations"); grants != 0 {
		t.Fatalf("grants after uninstall = %d, want 0", grants)
	}
	var processed int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM webhook_deliveries WHERE processed_at IS NOT NULL`).Scan(&processed); err != nil {
		t.Fatal(err)
	}
	if processed != 3 {
		t.Fatalf("processed deliveries = %d, want 3", processed)
	}
}

// countRows fails the test when the count query fails, so a broken query cannot read as zero rows.
func countRows(t *testing.T, pool *pgxpool.Pool, table string) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM "+pgx.Identifier{table}.Sanitize()).Scan(&n); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}
