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

	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/config"
	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/incremental"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
)

func TestCommentTombstoneCannotDeleteHistoryAfterRepositoryAccessLoss(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusForbidden} {
		t.Run(fmt.Sprintf("repository_%d", status), func(t *testing.T) {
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
				w.WriteHeader(status)
				if _, err := fmt.Fprint(w, `{"message":"Not accessible"}`); err != nil {
					t.Errorf("write fixture error: %v", err)
				}
			})
			srv := httptest.NewServer(mux)
			defer srv.Close()
			cfg := &config.GitHub{AppID: 42, PrivateKey: key, APIBaseURL: srv.URL, WebBaseURL: srv.URL, RequestTimeout: time.Second}
			h := newHarnessWithGitHub(t, cfg)
			h.seedTenant(1, "acme", 100, 10, "api")
			covered := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
			h.exec(`INSERT INTO contribution_events (installation_id,repository_id,event_id,user_id,user_login,kind,occurred_at,is_bot,source_scope) VALUES (10,10000,'comment-fixture',1,'alice','comment',$1,false,'comment:500')`, covered)
			h.exec(`INSERT INTO scoring_state (installation_id,generation,scored_generation,last_ingested_at,data_as_of,input_version) VALUES (10,1,1,$1,$1,3)`, covered)
			ctx := t.Context()
			if err := contributions.MarkDirtySource(ctx, h.pool, 10, 10000, "comment:500", time.Now().UTC(), true, false); err != nil {
				t.Fatal(err)
			}
			err = (&incremental.Worker{Pool: h.worker, GitHub: github.New(cfg), Now: time.Now}).Work(ctx, &river.Job[queue.IngestIncremental]{Args: queue.IngestIncremental{InstallationID: 10}})
			if _, ok := errors.AsType[*river.JobSnoozeError](err); !ok {
				t.Fatalf("access loss must defer without deletion: %v", err)
			}
			var events, dirty int
			var generation int64
			var fullCoverage time.Time
			if err := h.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM contribution_events WHERE installation_id=10),(SELECT count(*) FROM contribution_dirty_sources WHERE installation_id=10),generation,last_ingested_at FROM scoring_state WHERE installation_id=10`).Scan(&events, &dirty, &generation, &fullCoverage); err != nil {
				t.Fatal(err)
			}
			if events != 1 || dirty != 1 || generation != 1 || !fullCoverage.Equal(covered) {
				t.Fatalf("access loss changed history events=%d dirty=%d generation=%d coverage=%s", events, dirty, generation, fullCoverage)
			}
		})
	}
}
