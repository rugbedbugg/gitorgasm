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

// Each supported event either asks for a sync, a people sync, or marks one contribution source dirty.
func TestWebhookEventsEnqueueTheirFollowUp(t *testing.T) {
	for _, tc := range []struct {
		name, event, payload string
		jobs                 []string
		dirty                string
	}{
		{"organization", "organization", `{"action":"member_added","installation":{"id":10}}`, []string{"sync_installation", "sync_people"}, ""},
		{"membership", "membership", `{"action":"added","installation":{"id":10}}`, []string{"sync_people"}, ""},
		{"team", "team", `{"action":"edited","installation":{"id":10}}`, []string{"sync_people"}, ""},
		{"team_add", "team_add", `{"installation":{"id":10}}`, []string{"sync_people"}, ""},
		{"repository", "repository", `{"action":"renamed","installation":{"id":10}}`, []string{"sync_installation"}, ""},
		{"pull request", "pull_request", `{"action":"opened","installation":{"id":10},"repository":{"id":999},"pull_request":{"number":5}}`, []string{"ingest_incremental"}, "pull:5"},
		{"issue", "issues", `{"action":"opened","installation":{"id":10},"repository":{"id":999},"issue":{"number":7}}`, []string{"ingest_incremental"}, "issue:7"},
		{"push off the default branch", "push", `{"installation":{"id":10},"repository":{"id":999},"ref":"refs/heads/topic"}`, nil, ""},
		{"ping", "ping", `{"installation":{"id":10}}`, nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pool, gh := setup(t, &fakeGitHub{})
			ctx := t.Context()
			seedStale(t, pool)
			worker := testdb.Worker(t, pool)
			tw := rivertest.NewWorker(t, riverpgxv5.New(worker), &river.Config{}, &webhook.Worker{Pool: worker, Deliveries: webhooks.NewSystem(testdb.System(t, pool)), GitHub: gh})
			if _, err := webhooks.InsertWebhookDelivery(ctx, pool, webhooks.WebhookDelivery{DeliveryID: "d", Event: tc.event, Payload: []byte(tc.payload)}); err != nil {
				t.Fatal(err)
			}
			tx, err := worker.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(ctx) }()
			if res, err := tw.Work(ctx, t, tx, queue.ProcessWebhook{DeliveryID: "d"}, nil); err != nil || res.EventKind != river.EventKindJobCompleted {
				t.Fatalf("work: %v %+v", err, res)
			}
			if err := tx.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			var kinds []string
			if err := pool.QueryRow(ctx, `SELECT coalesce(array_agg(DISTINCT kind ORDER BY kind), '{}') FROM river_job WHERE kind <> 'process_webhook'`).Scan(&kinds); err != nil {
				t.Fatal(err)
			}
			if len(kinds) != len(tc.jobs) {
				t.Fatalf("jobs = %v, want %v", kinds, tc.jobs)
			}
			for i := range kinds {
				if kinds[i] != tc.jobs[i] {
					t.Fatalf("jobs = %v, want %v", kinds, tc.jobs)
				}
			}
			var dirty string
			if err := pool.QueryRow(ctx, `SELECT coalesce(string_agg(source_scope, ','), '') FROM contribution_dirty_sources`).Scan(&dirty); err != nil {
				t.Fatal(err)
			}
			if dirty != tc.dirty {
				t.Fatalf("dirty sources = %q, want %q", dirty, tc.dirty)
			}
		})
	}
}
