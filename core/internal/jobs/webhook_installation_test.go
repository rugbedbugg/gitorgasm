package jobs_test

import (
	"testing"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertest"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/webhook"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/webhooks"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

const acmeInstallation = `"installation":{"id":10,"repository_selection":"all","account":{"id":100,"login":"acme","type":"Organization"}`

// ADR 0009: an installation payload may narrow access but never restore it; the sync re-reads GitHub.
func TestInstallationWebhooksNeverRestoreAccessFromThePayload(t *testing.T) {
	pool, gh := setup(t, &fakeGitHub{})
	ctx := t.Context()
	seedStale(t, pool)
	worker := testdb.Worker(t, pool)
	tw := rivertest.NewWorker(t, riverpgxv5.New(worker), &river.Config{}, &webhook.Worker{Pool: worker, Deliveries: webhooks.NewSystem(testdb.System(t, pool)), GitHub: gh})
	deliver := func(id, payload string) {
		t.Helper()
		if _, err := webhooks.InsertWebhookDelivery(ctx, pool, webhooks.WebhookDelivery{DeliveryID: id, Event: "installation", Payload: []byte(payload)}); err != nil {
			t.Fatal(err)
		}
		tx, err := worker.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if res, err := tw.Work(ctx, t, tx, queue.ProcessWebhook{DeliveryID: id}, nil); err != nil || res.EventKind != river.EventKindJobCompleted {
			t.Fatalf("work %s: %v %+v", id, err, res)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}
	state := func() (suspended, deleted bool) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT suspended_at IS NOT NULL, deleted_at IS NOT NULL FROM installations WHERE github_id = 10`).Scan(&suspended, &deleted); err != nil {
			t.Fatal(err)
		}
		return suspended, deleted
	}

	deliver("d-suspend", `{"action":"suspend",`+acmeInstallation+`,"suspended_at":"2026-01-02T00:00:00Z"}}`)
	if suspended, _ := state(); !suspended {
		t.Fatal("suspend webhook did not suspend the installation")
	}
	deliver("d-old-unsuspend", `{"action":"unsuspend",`+acmeInstallation+`}}`)
	if suspended, _ := state(); !suspended {
		t.Fatal("unsuspend payload cleared the suspension without a live read")
	}
	deliver("d-uninstall", `{"action":"deleted",`+acmeInstallation+`}}`)
	deliver("d-replayed-create", `{"action":"created",`+acmeInstallation+`}}`)
	if _, deleted := state(); !deleted {
		t.Fatal("created payload restored an uninstalled installation")
	}
	var syncs int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE kind = 'sync_installation'`).Scan(&syncs); err != nil {
		t.Fatal(err)
	}
	if syncs == 0 {
		t.Fatal("installation webhooks enqueued no sync")
	}
}
