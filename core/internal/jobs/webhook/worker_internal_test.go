package webhook

import (
	"context"
	"testing"

	"github.com/upayanmazumder/gitorgasm/core/internal/store/webhooks"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

func TestFinishFailedRecordsAfterContextEnds(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()
	if _, err := webhooks.InsertWebhookDelivery(ctx, pool, webhooks.WebhookDelivery{DeliveryID: "d-late", Event: "push", Payload: []byte(`{}`)}); err != nil {
		t.Fatal(err)
	}
	w := &Worker{Deliveries: webhooks.NewSystem(testdb.System(t, pool))}
	ended, cancel := context.WithCancel(ctx)
	cancel()
	if err := w.finishFailed(ended, "d-late", "apply failed"); err != nil {
		t.Fatalf("finishFailed after cancel: %v", err)
	}
	var reason *string
	if err := pool.QueryRow(ctx, `SELECT last_error FROM webhook_deliveries WHERE delivery_id = 'd-late'`).Scan(&reason); err != nil {
		t.Fatal(err)
	}
	if reason == nil || *reason != "apply failed" {
		t.Fatalf("error = %v, want apply failed", reason)
	}
}
