package integration_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/config"
	"github.com/upayanmazumder/gitorgasm/core/internal/scorer"
)

func newScoreProcessHarness(t *testing.T, runner *scorer.Runner) (*harness, string) {
	t.Helper()
	h := newHarnessWithScorer(t, &config.GitHub{
		APIBaseURL: "http://127.0.0.1:1", WebBaseURL: "http://127.0.0.1:1",
	}, runner)
	session := h.seedTenant(1, "acme", 100, 10, "api")
	h.exec(`INSERT INTO scoring_state(installation_id,generation,scored_generation,last_ingested_at,data_as_of,input_version)
		VALUES(10,1,1,now(),now(),3);
		INSERT INTO score_snapshots(installation_id,generation,query_key,result)
		VALUES(10,1,'default','{"contributors":[],"repositories":[],"teams":[]}');`)
	return h, session
}

func TestScorerDeadlineReturnsBusy(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "score")
	// Leave validation unblocked so the test specifically exercises calculation.
	script := "#!/bin/sh\nif [ \"$1\" = --validate-query ]; then exit 0; fi\n: > \"$0.started\"\nexec sleep 30\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	h, session := newScoreProcessHarness(t, scorer.New(bin, 1, time.Second))
	handler := h.srv
	h.srv = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), time.Second)
		defer cancel()
		handler.ServeHTTP(w, r.WithContext(ctx))
	})
	rec := h.do(http.MethodPost, "/v1/organizations/acme/scores/query", session, []byte(`{}`), map[string]string{"Origin": appOrigin})
	if _, err := os.Stat(bin + ".started"); err != nil {
		t.Fatalf("request did not reach the scoring process: %v", err)
	}
	if rec.Code != http.StatusServiceUnavailable || decode[adminError](t, rec).Error.Code != "scores_busy" {
		t.Fatalf("scoring deadline returned %d %s, want 503 scores_busy", rec.Code, rec.Body)
	}
}

func TestScorerSingleCalculationPerColdQueryAndExport(t *testing.T) {
	runner, calls := countingScorer(t)
	h, session := newScoreProcessHarness(t, runner)
	for _, tc := range []struct {
		endpoint string
		body     string
	}{
		{"query", `{"filter":{"search":"alice"}}`},
		{"export?view=contributors", `{"filter":{"search":"bob"}}`}, // Distinct key so export is also cold.
	} {
		before := calls()
		rec := h.do(http.MethodPost, "/v1/organizations/acme/scores/"+tc.endpoint, session, []byte(tc.body), map[string]string{"Origin": appOrigin})
		if rec.Code != http.StatusOK {
			t.Fatalf("%s returned %d %s", tc.endpoint, rec.Code, rec.Body)
		}
		after := calls()
		if calculations, validations := after.calculations-before.calculations, after.validations-before.validations; calculations != 1 || validations != 0 {
			t.Fatalf("%s launched %d calculations and %d validations; want 1 calculation only", tc.endpoint, calculations, validations)
		}
	}
}

func TestScoreCalculationsAreRateLimitedPerUser(t *testing.T) {
	runner, calls := countingScorer(t)
	h, session := newScoreProcessHarness(t, runner)
	post := func(search string) *httptest.ResponseRecorder {
		t.Helper()
		return h.do(http.MethodPost, "/v1/organizations/acme/scores/query", session, []byte(`{"filter":{"search":"`+search+`"}}`), map[string]string{"Origin": appOrigin})
	}
	for i := range 6 {
		if rec := post("user" + strconv.Itoa(i)); rec.Code != http.StatusOK {
			t.Fatalf("calculation %d returned %d %s", i+1, rec.Code, rec.Body)
		}
	}
	rec := post("user6")
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" || decode[adminError](t, rec).Error.Code != "score_rate_limited" {
		t.Fatalf("seventh calculation returned %d %s Retry-After %q, want 429 score_rate_limited", rec.Code, rec.Body, rec.Header().Get("Retry-After"))
	}
	if got := calls().calculations; got != 6 {
		t.Fatalf("scorer ran %d times, want 6: a refused request must not start a process", got)
	}
	// A cached result is never charged.
	if rec := post("user0"); rec.Code != http.StatusOK {
		t.Fatalf("cached query returned %d %s", rec.Code, rec.Body)
	}
}

func TestScoreRequestWaitsForScorerWithoutHoldingConnection(t *testing.T) {
	bin := os.Getenv("SCORING_BIN")
	if bin == "" {
		t.Fatal("SCORING_BIN required")
	}
	runner := scorer.New(bin, 1, 5*time.Second)
	h, session := newScoreProcessHarness(t, runner)
	// Another tenant takes the only process slot, so the request has to wait for it.
	other, err := runner.Reserve(t.Context(), 99, 99)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		req := httptest.NewRequest(http.MethodPost, "/v1/organizations/acme/scores/query", strings.NewReader(`{"filter":{"search":"wait"}}`))
		req.AddCookie(&http.Cookie{Name: "__Host-gitorgasm_session", Value: session})
		req.Header.Set("Origin", appOrigin)
		rec := httptest.NewRecorder()
		h.srv.ServeHTTP(rec, req)
		done <- rec
	}()
	// The request is waiting once it has finished its first snapshot attempt.
	time.Sleep(300 * time.Millisecond)
	select {
	case rec := <-done:
		t.Fatalf("request finished while the slot was taken: %d %s", rec.Code, rec.Body)
	default:
	}
	if held := h.api.Stat().AcquiredConns(); held != 0 {
		t.Fatalf("waiting request holds %d API connections, want 0", held)
	}
	other.Release()
	rec := <-done
	if rec.Code != http.StatusOK {
		t.Fatalf("request after the slot freed = %d %s", rec.Code, rec.Body)
	}
}
