package authn_test

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/upayanmazumder/gitorgasm/core/internal/administration"
	"github.com/upayanmazumder/gitorgasm/core/internal/authn"
	"github.com/upayanmazumder/gitorgasm/core/internal/config"
	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/auth"
	"github.com/upayanmazumder/gitorgasm/core/internal/secure"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

const rotatedResponse = `{"access_token":"rotated-access","expires_in":28800,"refresh_token":"rotated-refresh","refresh_token_expires_in":15897600}`

type tokenFixture struct {
	pool    *pgxpool.Pool
	api     *pgxpool.Pool
	worker  *pgxpool.Pool
	system  *identity.System
	manager authn.Manager
	userID  int64
	hash    []byte
	now     time.Time
	calls   atomic.Int32
	extra   http.HandlerFunc
}

func newTokenFixture(t *testing.T, respond http.HandlerFunc) *tokenFixture {
	t.Helper()
	f := &tokenFixture{pool: testdb.New(t), now: time.Now(), hash: secure.Hash("actor-session")}
	f.api = testdb.API(t, f.pool)
	f.worker = testdb.Worker(t, f.pool)
	f.system = identity.NewSystem(testdb.System(t, f.pool))
	var err error
	f.userID, err = identity.UpsertUser(t.Context(), f.pool, &models.User{ID: 42, Login: "owner"})
	if err != nil {
		t.Fatal(err)
	}
	activeKey := bytes.Repeat([]byte{2}, 32)
	oldKey := bytes.Repeat([]byte{1}, 32)
	keyring, err := secure.NewKeyring(2, activeKey, map[int16][]byte{1: oldKey})
	if err != nil {
		t.Fatal(err)
	}
	old, err := secure.NewKeyring(1, oldKey, nil)
	if err != nil {
		t.Fatal(err)
	}
	expires, refreshExpires := f.now.Add(time.Minute), f.now.Add(24*time.Hour)
	ad := []byte(strconv.FormatInt(f.userID, 10))
	if err := identity.CreateSession(t.Context(), f.pool, identity.NewSession{IDHash: f.hash, UserID: f.userID, KeyVersion: old.Version(), TokenSealed: old.Seal([]byte("old-access"), ad), RefreshSealed: old.Seal([]byte("old-refresh"), ad), TokenExpiresAt: &expires, RefreshExpiresAt: &refreshExpires, ExpiresAt: f.now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/login/oauth/access_token":
			f.calls.Add(1)
			if err := r.ParseForm(); err != nil {
				t.Error(err)
			}
			if r.Form.Get("refresh_token") != "old-refresh" || r.Form.Get("grant_type") != "refresh_token" {
				t.Error("wrong exact-session refresh credential")
			}
			respond(w, r)
		case "/app/installations/7":
			_, _ = w.Write([]byte(`{"id":7,"account":{"id":100,"login":"acme","type":"Organization"},"permissions":{"members":"admin"}}`))
		case "/user/memberships/orgs/acme":
			if r.Header.Get("Authorization") != "Bearer rotated-access" {
				t.Error("worker did not use rotated access token")
			}
			_, _ = w.Write([]byte(`{"state":"active","role":"admin","organization":{"id":100,"login":"acme"},"user":{"id":42,"login":"owner"}}`))
		default:
			if f.extra != nil {
				f.extra(w, r)
				return
			}
			t.Errorf("unexpected upstream route %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	f.manager = authn.Manager{Pool: f.api, Keyring: keyring, GitHub: github.New(&config.GitHub{AppID: 1, PrivateKey: key, WebBaseURL: server.URL, APIBaseURL: server.URL, ClientID: "client", ClientSecret: "secret", RequestTimeout: 5 * time.Second}), Skew: 5 * time.Minute, Now: func() time.Time { return f.now }}
	return f
}

func assertTokenError(t *testing.T, err error, status int, code string) {
	t.Helper()
	var failure *authn.TokenError
	if !errors.As(err, &failure) || failure.Status != status || failure.Code != code || strings.Contains(err.Error(), "refresh-token") {
		t.Fatalf("error=%v want=%s/%d", err, code, status)
	}
}

func TestAPIAndWorkerRefreshExactOldKeySessionOnce(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	f := newTokenFixture(t, func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		<-release
		_, _ = w.Write([]byte(rotatedResponse))
	})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	ctx := t.Context()
	if err := tenancy.UpsertInstallation(ctx, f.pool, &models.Installation{ID: 7, Account: &models.Account{ID: 100, Login: "acme", Type: "Organization"}, RepositorySelection: "all"}); err != nil {
		t.Fatal(err)
	}
	if err := tenancy.ReplaceUserInstallations(ctx, f.pool, f.userID, []int64{7}); err != nil {
		t.Fatal(err)
	}
	handler := auth.Handler{Pool: f.api, Identity: f.system, Keyring: f.manager.Keyring, GitHub: f.manager.GitHub, Cfg: &config.Config{TokenRefreshSkew: 5 * time.Minute}, Log: slog.New(slog.DiscardHandler), Now: f.manager.Now}
	apiDone := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, "/v1/me", nil)
		request.AddCookie(&http.Cookie{Name: "gitorgasm_session", Value: "actor-session"})
		handler.RequireSession(handler.Me)(recorder, request)
		apiDone <- recorder
	}()
	<-entered
	authorizer := administration.Authorizer{Pool: f.worker, InstallationID: 7, Keyring: f.manager.Keyring, GitHub: f.manager.GitHub, TokenRefreshSkew: 5 * time.Minute, Now: f.manager.Now}
	type result struct {
		access *administration.Access
		err    error
	}
	workerDone := make(chan result, 1)
	go func() {
		access, err := authorizer.Check(ctx, f.userID, f.hash, "acme")
		workerDone <- result{access, err}
	}()
	close(release)
	api := <-apiDone
	worker := <-workerDone
	if api.Code != http.StatusOK {
		t.Fatalf("API refresh=%d %s", api.Code, api.Body)
	}
	if worker.err != nil || worker.access == nil || !worker.access.CanManage || worker.access.Token != "rotated-access" {
		t.Fatalf("worker authorization=%+v %v", worker.access, worker.err)
	}
	if f.calls.Load() != 1 {
		t.Fatalf("refresh calls=%d want=1", f.calls.Load())
	}
	stored, err := identity.LookupSessionCredential(ctx, f.pool, f.userID, f.hash, f.now)
	if err != nil {
		t.Fatal(err)
	}
	if stored.KeyVersion != 2 || stored.TokenRefreshedAt == nil || stored.RefreshExpiresAt == nil || stored.TokenExpiresAt == nil {
		t.Fatal("rotation did not persist both tokens/expiries/active key")
	}
	refresh, err := f.manager.Keyring.Open(stored.KeyVersion, stored.RefreshSealed, []byte(strconv.FormatInt(f.userID, 10)))
	if err != nil || string(refresh) != "rotated-refresh" {
		t.Fatal("rotated refresh token was not stored")
	}
	clear(refresh)
	if token, err := f.manager.Valid(ctx, f.userID, secure.Hash("missing")); token != "" || err == nil {
		t.Fatal("fell back from missing exact session")
	}
	if token, err := f.manager.Valid(ctx, f.userID+1, f.hash); token != "" || err == nil {
		t.Fatal("admitted another user")
	}
}

func TestRefreshLockTimeoutPreservesWinningRotation(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	f := newTokenFixture(t, func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		<-release
		_, _ = w.Write([]byte(rotatedResponse))
	})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	first := make(chan error, 1)
	go func() { _, err := f.manager.Valid(t.Context(), f.userID, f.hash); first <- err }()
	<-entered
	_, err := f.manager.Valid(t.Context(), f.userID, f.hash)
	assertTokenError(t, err, 503, "github_unavailable")
	close(release)
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	token, err := f.manager.Valid(t.Context(), f.userID, f.hash)
	if err != nil || token != "rotated-access" || f.calls.Load() != 1 {
		t.Fatalf("winning rotation lost: calls=%d error=%v", f.calls.Load(), err)
	}
}

func TestRefreshErrorsPreserveSessionAndCredential(t *testing.T) {
	for _, tc := range []struct {
		name       string
		status     int
		body, code string
		response   int
	}{
		{"bad refresh", 200, `{"error":"bad_refresh_token"}`, "github_reauthentication_required", 401},
		{"bad refresh non200", 400, `{"error":"bad_refresh_token"}`, "github_reauthentication_required", 401},
		{"client configuration", 200, `{"error":"incorrect_client_credentials"}`, "github_unavailable", 503},
		{"client unauthorized", 401, `{"error":"incorrect_client_credentials"}`, "github_unavailable", 503},
		{"unsupported grant", 200, `{"error":"unsupported_grant_type"}`, "github_unavailable", 503},
		{"server failure", 503, `{"message":"refresh-token"}`, "github_unavailable", 503},
		{"rate limit", 429, `{"message":"refresh-token"}`, "github_rate_limited", 503},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newTokenFixture(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Retry-After", "2")
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})
			before, err := identity.LookupSessionCredential(t.Context(), f.pool, f.userID, f.hash, f.now)
			if err != nil {
				t.Fatal(err)
			}
			_, err = f.manager.Valid(t.Context(), f.userID, f.hash)
			assertTokenError(t, err, tc.response, tc.code)
			after, err := identity.LookupSessionCredential(t.Context(), f.pool, f.userID, f.hash, f.now)
			if err != nil || !bytes.Equal(before.TokenSealed, after.TokenSealed) || !bytes.Equal(before.RefreshSealed, after.RefreshSealed) {
				t.Fatal("failed refresh destroyed session credentials")
			}
		})
	}
}

func TestIncompleteSuccessfulRefreshCannotReplayConsumedToken(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"missing refresh", `{"access_token":"new","expires_in":28800}`},
		{"missing refresh expiry", `{"access_token":"new","expires_in":28800,"refresh_token":"new-refresh"}`},
		{"missing access", `{"expires_in":28800,"refresh_token":"new-refresh","refresh_token_expires_in":15897600}`},
		{"malformed json", `{"access_token":"new"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newTokenFixture(t, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(tc.body)) })
			_, err := f.manager.Valid(t.Context(), f.userID, f.hash)
			assertTokenError(t, err, 503, "github_unavailable")
			_, err = f.manager.Valid(t.Context(), f.userID, f.hash)
			assertTokenError(t, err, 401, "github_reauthentication_required")
			if f.calls.Load() != 1 {
				t.Fatal("consumed refresh was replayed")
			}
		})
	}
}

func TestRefreshEligibilityAndConfiguredSkew(t *testing.T) {
	for _, tc := range []struct {
		name, update string
		skew         time.Duration
		expected     string
		status       int
	}{
		{"nonexpiring", "UPDATE sessions SET github_token_expires_at=NULL", 5 * time.Minute, "old-access", 0},
		{"outside configured skew", "UPDATE sessions SET github_token_expires_at=now()+interval '1 minute'", 10 * time.Second, "old-access", 0},
		{"missing refresh", "UPDATE sessions SET github_refresh_sealed=NULL", 5 * time.Minute, "", 401},
		{"expired refresh", "UPDATE sessions SET github_refresh_expires_at=now()-interval '1 minute'", 5 * time.Minute, "", 401},
		{"unknown refresh expiry", "UPDATE sessions SET github_refresh_expires_at=NULL", 5 * time.Minute, "", 401},
		{"unknown key", "UPDATE sessions SET key_version=99", 5 * time.Minute, "", 401},
		{"expired session", "UPDATE sessions SET expires_at=now()-interval '1 minute'", 5 * time.Minute, "", 401},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newTokenFixture(t, func(http.ResponseWriter, *http.Request) { t.Error("ineligible refresh reached upstream") })
			if _, err := f.pool.Exec(t.Context(), tc.update); err != nil {
				t.Fatal(err)
			}
			f.manager.Skew = tc.skew
			token, err := f.manager.Valid(t.Context(), f.userID, f.hash)
			if tc.status == 0 {
				if err != nil || token != tc.expected {
					t.Fatalf("token eligibility: %v", err)
				}
			} else if err == nil {
				t.Fatal("invalid session/refresh admitted")
			}
			if f.calls.Load() != 0 {
				t.Fatal("ineligible refresh reached upstream")
			}
		})
	}
}

func TestNetworkRefreshFailurePreservesCredentials(t *testing.T) {
	f := newTokenFixture(t, func(w http.ResponseWriter, r *http.Request) {
		hijacker, ok := w.(http.Hijacker)
		if !ok {
			t.Error("fixture cannot disconnect")
			return
		}
		conn, _, err := hijacker.Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		if err := conn.Close(); err != nil {
			t.Error(err)
		}
	})
	before, err := identity.LookupSessionCredential(t.Context(), f.pool, f.userID, f.hash, f.now)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.manager.Valid(t.Context(), f.userID, f.hash)
	assertTokenError(t, err, 503, "github_unavailable")
	after, err := identity.LookupSessionCredential(t.Context(), f.pool, f.userID, f.hash, f.now)
	if err != nil || !bytes.Equal(before.TokenSealed, after.TokenSealed) || !bytes.Equal(before.RefreshSealed, after.RefreshSealed) {
		t.Fatal("network failure destroyed credentials")
	}
}

func TestGrantVerificationReusesConcurrentWinningRefresh(t *testing.T) {
	f := newTokenFixture(t, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(rotatedResponse)) })
	ctx := t.Context()
	if err := tenancy.UpsertInstallation(ctx, f.pool, &models.Installation{ID: 7, Account: &models.Account{ID: 100, Login: "acme", Type: "Organization"}, RepositorySelection: "all"}); err != nil {
		t.Fatal(err)
	}
	if err := tenancy.ReplaceUserInstallations(ctx, f.pool, f.userID, []int64{7}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, `UPDATE sessions SET github_token_expires_at=$1,grants_verified_at=now()-interval '16 minutes' WHERE id_hash=$2`, f.now.Add(10*time.Minute), f.hash); err != nil {
		t.Fatal(err)
	}
	entered, release := make(chan struct{}), make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	f.extra = func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/user/installations" {
			t.Errorf("unexpected route %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Header.Get("Authorization") == "Bearer old-access" {
			close(entered)
			<-release
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Header.Get("Authorization") != "Bearer rotated-access" {
			t.Error("reverification did not reuse winning token")
		}
		_, _ = w.Write([]byte(`{"installations":[{"id":7,"account":{"id":100,"login":"acme","type":"Organization"},"repository_selection":"all"}]}`))
	}
	var elapsed atomic.Int64
	now := func() time.Time { return f.now.Add(time.Duration(elapsed.Load())) }
	f.manager.Now = now
	handler := auth.Handler{Pool: f.api, Identity: f.system, Keyring: f.manager.Keyring, GitHub: f.manager.GitHub, Cfg: &config.Config{TokenRefreshSkew: 5 * time.Minute}, Log: slog.New(slog.DiscardHandler), Now: now}
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, "/v1/me", nil)
		request.AddCookie(&http.Cookie{Name: "gitorgasm_session", Value: "actor-session"})
		handler.RequireSession(handler.Me)(recorder, request)
		done <- recorder
	}()
	<-entered
	elapsed.Store(int64(6 * time.Minute))
	authorizer := administration.Authorizer{Pool: f.worker, InstallationID: 7, Keyring: f.manager.Keyring, GitHub: f.manager.GitHub, TokenRefreshSkew: 5 * time.Minute, Now: now}
	access, err := authorizer.Check(ctx, f.userID, f.hash, "acme")
	close(release)
	if err != nil || access == nil || !access.CanManage {
		t.Fatalf("winning refresh failed: %v", err)
	}
	recorder := <-done
	if recorder.Code != http.StatusOK {
		t.Fatalf("verification destroyed winner: %d %s", recorder.Code, recorder.Body)
	}
	if token, err := f.manager.Valid(ctx, f.userID, f.hash); err != nil || token != "rotated-access" || f.calls.Load() != 1 {
		t.Fatalf("successful concurrent rotation was revoked: %v", err)
	}
}
