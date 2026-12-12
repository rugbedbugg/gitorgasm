package integration_test

import (
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertest"

	"github.com/upayanmazumder/gitorgasm/core/internal/config"
	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/incremental"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/scoring"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/webhook"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/webhooks"
)

func TestSignedCommentDeletionRefreshesScoresWithoutAdvancingFullCoverage(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /app/installations/10/access_tokens", func(w http.ResponseWriter, r *http.Request) {
		if _, err := fmt.Fprintf(w, `{"token":"fixture-only","expires_at":%q}`, time.Now().Add(time.Hour).UTC().Format(time.RFC3339)); err != nil {
			t.Errorf("write fixture token: %v", err)
		}
	})
	mux.HandleFunc("GET /repos/acme/api", func(w http.ResponseWriter, r *http.Request) {
		if _, err := fmt.Fprint(w, `{"id":10000,"full_name":"acme/api"}`); err != nil {
			t.Errorf("write fixture repository: %v", err)
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	cfg := &config.GitHub{AppID: 42, PrivateKey: key, APIBaseURL: srv.URL, WebBaseURL: srv.URL, WebhookSecret: []byte(webhookSecret), RequestTimeout: time.Second}
	h := newHarnessWithGitHub(t, cfg)
	session := h.seedTenant(1, "acme", 100, 10, "api")
	h.seedTenant(2, "globex", 200, 20, "other")
	covered := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	h.exec(`INSERT INTO contribution_events (installation_id,repository_id,event_id,user_id,user_login,kind,occurred_at,is_bot,metadata,source_scope)
		VALUES (10,10000,'commit-fixture',1,'alice','commit',$1,false,'{}','commits'),
		       (10,10000,'comment-fixture',1,'alice','comment',$1,false,'{}','comment:500'),
		       (20,20000,'other-comment',2,'bob','comment',$1,false,'{}','comment:500')`, covered)
	h.exec(`INSERT INTO scoring_state (installation_id,generation,scored_generation,last_ingested_at,data_as_of,input_version)
		VALUES (10,1,1,$1,$1,3)`, covered)
	h.exec(`INSERT INTO score_snapshots (installation_id,generation,query_key,result)
		VALUES (10,1,'default','{"contributors":[],"repositories":[],"teams":[]}')`)
	ctx := t.Context()
	gh := github.New(cfg)
	tw := rivertest.NewWorker(t, riverpgxv5.New(h.worker), &river.Config{}, &webhook.Worker{Pool: h.worker, Deliveries: webhooks.NewSystem(h.system), GitHub: gh})
	deliver := func(id string, installationID int64) {
		t.Helper()
		body := []byte(fmt.Sprintf(`{"action":"deleted","installation":{"id":%d},"repository":{"id":10000},"comment":{"id":500,"updated_at":%q}}`, installationID, covered.Format(time.RFC3339)))
		rec := h.do("POST", "/webhooks/github", "", body, map[string]string{"X-Hub-Signature-256": sign(body), "X-GitHub-Delivery": id, "X-GitHub-Event": "issue_comment", "Content-Type": "application/json"})
		if rec.Code != http.StatusAccepted {
			t.Fatalf("delivery = %d %s", rec.Code, rec.Body)
		}
		tx, err := h.worker.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := tx.Rollback(ctx); err != nil && !errors.Is(err, pgx.ErrTxClosed) {
				t.Errorf("rollback fixture transaction: %v", err)
			}
		}()
		if _, err := tw.Work(ctx, t, tx, queue.ProcessWebhook{DeliveryID: id}, nil); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}
	// A valid signature is not permission to attach another tenant's repository.
	deliver("foreign-comment-delete", 20)
	var pending int
	if err := h.pool.QueryRow(ctx, `SELECT count(*) FROM contribution_dirty_sources`).Scan(&pending); err != nil {
		t.Fatal(err)
	}
	if pending != 0 {
		t.Fatal("foreign installation dirtied a repository")
	}
	deliver("comment-delete", 10)
	before := h.do("GET", "/v1/organizations/acme/scores", session, nil, nil)
	stale := decode[struct {
		Fresh bool `json:"fresh"`
		State struct {
			Pending bool `json:"pending_work"`
		} `json:"state"`
	}](t, before)
	if before.Code != http.StatusOK || stale.Fresh || !stale.State.Pending {
		t.Fatalf("pending snapshot = %d %s", before.Code, before.Body)
	}
	worker := &incremental.Worker{Pool: h.worker, GitHub: gh, Now: time.Now}
	if err := worker.Work(ctx, &river.Job[queue.IngestIncremental]{Args: queue.IngestIncremental{InstallationID: 10}}); err != nil {
		t.Fatal(err)
	}
	var generation int64
	var fullCoverage, dataAsOf time.Time
	if err := h.pool.QueryRow(ctx, `SELECT generation,last_ingested_at,data_as_of FROM scoring_state WHERE installation_id=10`).Scan(&generation, &fullCoverage, &dataAsOf); err != nil {
		t.Fatal(err)
	}
	if generation != 2 || !fullCoverage.Equal(covered) || !dataAsOf.After(covered) {
		t.Fatalf("coverage changed incorrectly: generation=%d full=%s scoped=%s", generation, fullCoverage, dataAsOf)
	}
	var own, foreign int
	if err := h.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM contribution_events WHERE installation_id=10),(SELECT count(*) FROM contribution_events WHERE installation_id=20)`).Scan(&own, &foreign); err != nil {
		t.Fatal(err)
	}
	if own != 1 || foreign != 1 {
		t.Fatalf("source deletion affected unrelated history own=%d foreign=%d", own, foreign)
	}
	if err := (&scoring.Worker{Pool: h.worker, Scorer: testScorer()}).Work(ctx, &river.Job[queue.ScoreOrganization]{Args: queue.ScoreOrganization{InstallationID: 10, Generation: 2}}); err != nil {
		t.Fatal(err)
	}
	after := h.do("GET", "/v1/organizations/acme/scores", session, nil, nil)
	got := decode[struct {
		Data []struct {
			Score float64 `json:"score"`
		} `json:"data"`
	}](t, after)
	if after.Code != http.StatusOK || len(got.Data) != 1 || got.Data[0].Score != 1 {
		t.Fatalf("refreshed score = %d %s", after.Code, after.Body)
	}
}
