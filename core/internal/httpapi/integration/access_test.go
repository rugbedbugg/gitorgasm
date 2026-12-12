package integration_test

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/upayanmazumder/gitorgasm/core/internal/config"
	"github.com/upayanmazumder/gitorgasm/core/internal/permissions"
)

type installationAccessFixture struct {
	mu        sync.Mutex
	status    int
	accountID int64
	members   string
	suspended bool
	calls     int
}

func newAccessHarness(t *testing.T) (*harness, *installationAccessFixture) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &installationAccessFixture{accountID: 100, members: "read"}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.calls++
		if r.URL.Path != "/app/installations/10" {
			http.NotFound(w, r)
			return
		}
		if f.status != 0 {
			if f.status == http.StatusTooManyRequests {
				w.Header().Set("Retry-After", "30")
			}
			w.WriteHeader(f.status)
			_, _ = w.Write([]byte(`{"message":"private upstream message"}`))
			return
		}
		var suspended any
		if f.suspended {
			suspended = "2026-10-01T00:00:00Z"
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": 10, "repository_selection": "selected", "suspended_at": suspended,
			"account":     map[string]any{"id": f.accountID, "login": "acme", "type": "Organization"},
			"permissions": map[string]string{"metadata": "read", "contents": "write", "pull_requests": "read", "issues": "read", "members": f.members},
			"events":      []string{"push", "pull_request", "pull_request_review", "pull_request_review_comment", "issues", "issue_comment", "organization", "membership", "member", "team", "team_add", "repository"},
		})
	}))
	t.Cleanup(srv.Close)
	return newHarnessWithGitHub(t, &config.GitHub{AppID: 42, PrivateKey: key, APIBaseURL: srv.URL, WebBaseURL: srv.URL}), f
}

func TestAccessLiveRanksPersistAndHideOtherTenants(t *testing.T) {
	h, f := newAccessHarness(t)
	session := h.seedTenant(1, "acme", 100, 10)
	h.seedTenant(2, "globex", 200, 20)
	for _, tc := range []struct {
		name       string
		wantPeople bool
	}{{"read", false}, {"write", true}, {"admin", true}} {
		t.Run(tc.name, func(t *testing.T) {
			h := h.with(t)
			f.mu.Lock()
			f.members = tc.name
			f.mu.Unlock()
			rec := h.do("GET", "/v1/organizations/acme/access", session, nil, nil)
			got := decode[struct {
				Capabilities permissions.Capabilities  `json:"capabilities"`
				Requirements []permissions.Requirement `json:"requirements"`
				CheckedAt    string                    `json:"checked_at"`
			}](t, rec)
			if rec.Code != 200 || !got.Capabilities.Ingest || !got.Capabilities.TeamScores || got.Capabilities.People != tc.wantPeople || got.CheckedAt == "" {
				t.Fatalf("access = %d %s", rec.Code, rec.Body)
			}
			var permission string
			var checked, event bool
			if err := h.pool.QueryRow(t.Context(), `SELECT permissions->>'members',permissions_checked_at IS NOT NULL, events ? 'push' FROM installations WHERE github_id=10`).Scan(&permission, &checked, &event); err != nil {
				t.Fatal(err)
			}
			if permission != tc.name || !checked || !event {
				t.Fatalf("persisted access: %s %v %v", permission, checked, event)
			}
		})
	}
	f.mu.Lock()
	before := f.calls
	f.mu.Unlock()
	if rec := h.do("GET", "/v1/organizations/globex/access", session, nil, nil); rec.Code != 404 {
		t.Fatalf("other tenant = %d %s", rec.Code, rec.Body)
	}
	f.mu.Lock()
	after := f.calls
	f.mu.Unlock()
	if after != before {
		t.Fatal("inaccessible tenant reached GitHub")
	}
	f.mu.Lock()
	f.suspended = true
	f.mu.Unlock()
	rec := h.do("GET", "/v1/organizations/acme/access", session, nil, nil)
	got := decode[struct {
		Capabilities permissions.Capabilities `json:"capabilities"`
	}](t, rec)
	if rec.Code != 200 || got.Capabilities != (permissions.Capabilities{}) {
		t.Fatalf("suspended access = %d %s", rec.Code, rec.Body)
	}
}

func TestAccessOutageNeverReturnsCachedSuccessOrPrivateErrors(t *testing.T) {
	h, f := newAccessHarness(t)
	session := h.seedTenant(1, "acme", 100, 10)
	if rec := h.do("GET", "/v1/organizations/acme/access", session, nil, nil); rec.Code != 200 {
		t.Fatalf("initial check = %d %s", rec.Code, rec.Body)
	}
	for _, tc := range []struct {
		name           string
		upstream, want int
	}{{"rate limit", 429, 503}, {"server", 500, 502}, {"permission", 403, 502}} {
		t.Run(tc.name, func(t *testing.T) {
			h := h.with(t)
			f.mu.Lock()
			f.status = tc.upstream
			f.mu.Unlock()
			rec := h.do("GET", "/v1/organizations/acme/access", session, nil, nil)
			if rec.Code != tc.want || strings.Contains(rec.Body.String(), "private upstream") {
				t.Fatalf("failed check = %d %s", rec.Code, rec.Body)
			}
			if tc.want == 503 && rec.Header().Get("Retry-After") != "30" {
				t.Fatalf("retry-after = %q", rec.Header().Get("Retry-After"))
			}
		})
	}
	f.mu.Lock()
	f.status = 0
	f.accountID = 999
	f.mu.Unlock()
	if rec := h.do("GET", "/v1/organizations/acme/access", session, nil, nil); rec.Code != 502 {
		t.Fatalf("identity mismatch = %d %s", rec.Code, rec.Body)
	}
	var account int64
	if err := h.pool.QueryRow(t.Context(), `SELECT account_id FROM installations WHERE github_id=10`).Scan(&account); err != nil || account != 100 {
		t.Fatalf("account = %d (%v)", account, err)
	}
}
