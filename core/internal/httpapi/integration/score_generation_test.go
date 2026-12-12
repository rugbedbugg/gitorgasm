package integration_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/config"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/scoring"
	"github.com/upayanmazumder/gitorgasm/core/internal/scorer"
)

func pausedRealScorer(t *testing.T) (*scorer.Runner, func(), func()) {
	t.Helper()
	dir := t.TempDir()
	started := filepath.Join(dir, "started")
	gate := filepath.Join(dir, "release")
	bin := filepath.Join(dir, "score")
	real := os.Getenv("SCORING_BIN")
	if real == "" {
		t.Fatal("SCORING_BIN required")
	}
	script := fmt.Sprintf("#!/bin/sh\nif [ \"$1\" = --validate-query ]; then exec %q \"$@\"; fi\ninput=$(cat)\n: > %q\nwhile [ ! -f %q ]; do sleep 0.01; done\nprintf '%%s' \"$input\" | %q\n", real, started, gate, real)
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	release := func() {
		if err := os.WriteFile(gate, nil, 0o600); err != nil {
			t.Error(err)
		}
	}
	t.Cleanup(release)
	wait := func() {
		t.Helper()
		timer := time.NewTimer(5 * time.Second)
		defer timer.Stop()
		tick := time.NewTicker(time.Millisecond)
		defer tick.Stop()
		for {
			if _, err := os.Stat(started); err == nil {
				return
			}
			select {
			case <-timer.C:
				t.Fatal("real score process never reached pause")
			case <-tick.C:
			}
		}
	}
	return scorer.New(bin, 2, time.Second), wait, release
}

func TestScoringGenerationAdvanceDiscardsPausedResults(t *testing.T) {
	for _, mode := range []string{"background", "custom"} {
		t.Run(mode, func(t *testing.T) {
			runner, wait, release := pausedRealScorer(t)
			h := newHarnessWithScorer(t, &config.GitHub{APIBaseURL: "http://127.0.0.1:1", WebBaseURL: "http://127.0.0.1:1"}, runner)
			session := h.seedTenant(1, "acme", 100, 10, "api")
			h.exec(`INSERT INTO contribution_events(installation_id,repository_id,event_id,user_id,user_login,kind,occurred_at,is_bot,source_scope)
			VALUES(10,10000,'commit-1',1,'alice','commit','2026-10-01T01:00:00Z',false,'commits');
			INSERT INTO scoring_state(installation_id,generation,scored_generation,last_ingested_at,data_as_of,input_version)
			VALUES(10,1,0,'2026-10-02T00:00:00Z','2026-10-02T00:00:00Z',3);`)
			var background <-chan error
			var custom <-chan *httptest.ResponseRecorder
			if mode == "background" {
				done := make(chan error, 1)
				background = done
				go func() {
					done <- (&scoring.Worker{Pool: h.worker, Scorer: runner}).Work(t.Context(), &river.Job[queue.ScoreOrganization]{Args: queue.ScoreOrganization{InstallationID: 10, Generation: 1}})
				}()
			} else {
				h.exec(`UPDATE scoring_state SET scored_generation=1 WHERE installation_id=10;
				INSERT INTO score_snapshots(installation_id,generation,query_key,result) VALUES(10,1,'default','{"contributors":[],"repositories":[],"teams":[]}');`)
				done := make(chan *httptest.ResponseRecorder, 1)
				custom = done
				go func() {
					req := httptest.NewRequest(http.MethodPost, "/v1/organizations/acme/scores/query", strings.NewReader(`{"filter":{"excludeBots":true}}`))
					req.AddCookie(&http.Cookie{Name: "__Host-gitorgasm_session", Value: session})
					req.Header.Set("Origin", appOrigin)
					rec := httptest.NewRecorder()
					h.srv.ServeHTTP(rec, req)
					done <- rec
				}()
			}
			wait()
			// The consistent input is already captured; the subprocess must not retain a connection.
			for _, pool := range []*pgxpool.Pool{h.api, h.worker} {
				func() {
					ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
					defer cancel()
					var held []*pgxpool.Conn
					defer func() {
						for _, conn := range held {
							conn.Release()
						}
					}()
					for range pool.Config().MaxConns {
						conn, err := pool.Acquire(ctx)
						if err != nil {
							t.Fatalf("paused scorer retained a database connection: %v", err)
						}
						held = append(held, conn)
					}
				}()
			}
			// Advancing inputs must invalidate the captured generation before publication.
			h.exec(`UPDATE scoring_state SET generation=2 WHERE installation_id=10;
			INSERT INTO contribution_events(installation_id,repository_id,event_id,user_id,user_login,kind,occurred_at,is_bot,source_scope)
			VALUES(10,10000,'commit-2',1,'alice','commit','2026-10-01T02:00:00Z',false,'commits');`)
			release()
			if mode == "background" {
				if err := <-background; err != nil {
					t.Fatal(err)
				}
			} else {
				rec := <-custom
				if rec.Code != http.StatusConflict || decode[adminError](t, rec).Error.Code != "scores_changed" {
					t.Fatalf("generation race = %d %s", rec.Code, rec.Body)
				}
			}
			var obsolete, currentJobs int
			if err := h.pool.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM score_snapshots WHERE installation_id=10 AND generation=2),
			(SELECT count(*) FROM river_job WHERE kind='score_organization' AND args->>'installation_id'='10' AND args->>'generation'='2')`).Scan(&obsolete, &currentJobs); err != nil {
				t.Fatal(err)
			}
			if obsolete != 0 || currentJobs != 1 {
				t.Fatalf("obsolete publication=%d current jobs=%d", obsolete, currentJobs)
			}
		})
	}
}
