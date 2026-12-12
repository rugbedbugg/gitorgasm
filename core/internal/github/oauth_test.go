package github

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/config"
)

func TestRefreshUserTokenUsesWebOriginAndRotatedExpiries(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/login/oauth/access_token" {
			t.Errorf("unexpected OAuth route: %s %s", r.Method, r.URL.Path)
		}
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		for key, want := range map[string]string{"client_id": "client", "client_secret": "secret", "grant_type": "refresh_token", "refresh_token": "old-refresh"} {
			if r.Form.Get(key) != want {
				t.Errorf("incorrect %s", key)
			}
		}
		if r.Form.Get("code") != "" || r.Form.Get("redirect_uri") != "" {
			t.Error("refresh included code-exchange parameters")
		}
		_, _ = w.Write([]byte(`{"access_token":"new-access","expires_in":28800,"refresh_token":"new-refresh","refresh_token_expires_in":15897600}`))
	}))
	defer server.Close()
	client := New(&config.GitHub{WebBaseURL: server.URL, APIBaseURL: "http://unused.invalid", ClientID: "client", ClientSecret: "secret", RequestTimeout: time.Second})
	client.now = func() time.Time { return now }
	token, err := client.RefreshUserToken(t.Context(), "old-refresh")
	if err != nil {
		t.Fatal(err)
	}
	if token.AccessToken != "new-access" || token.RefreshToken != "new-refresh" || !token.ExpiresAt.Equal(now.Add(8*time.Hour)) || !token.RefreshExpiresAt.Equal(now.Add(15897600*time.Second)) {
		t.Fatalf("incorrect rotated credentials or expiries")
	}
}

func TestOAuthErrorsDoNotLeakResponseCredentials(t *testing.T) {
	for _, tc := range []struct {
		name       string
		status     int
		body, code string
		kind       ErrorKind
	}{
		{"bad refresh", 200, `{"error":"bad_refresh_token","error_description":"private-token"}`, "bad_refresh_token", KindUnauthorized},
		{"bad refresh non200", 400, `{"error":"bad_refresh_token","error_description":"private-token"}`, "bad_refresh_token", KindUnauthorized},
		{"client configuration", 200, `{"error":"incorrect_client_credentials","error_description":"private-token"}`, "incorrect_client_credentials", KindInvalid},
		{"unsupported grant", 200, `{"error":"unsupported_grant_type","error_description":"private-token"}`, "unsupported_grant_type", KindInvalid},
		{"server wins", 503, `{"error":"bad_refresh_token","error_description":"private-token"}`, "bad_refresh_token", KindTransient},
		{"rate limit wins", 429, `{"error":"bad_refresh_token","error_description":"private-token"}`, "bad_refresh_token", KindRateLimited},
		{"unknown error", 200, `{"error":"private-token"}`, "oauth_error", KindTransient},
		{"malformed success", 200, `{"access_token":"private-token"`, "", KindTransient},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			client := New(&config.GitHub{WebBaseURL: server.URL, RequestTimeout: time.Second})
			_, err := client.RefreshUserToken(t.Context(), "private-token")
			var api *APIError
			if !errors.As(err, &api) || api.Kind != tc.kind || api.OAuthCode != tc.code || strings.Contains(err.Error(), "private-token") {
				t.Fatalf("unsafe or misclassified error: %v", err)
			}
		})
	}
}
