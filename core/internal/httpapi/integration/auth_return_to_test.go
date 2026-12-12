package integration_test

import (
	"net/http"
	"net/url"
	"testing"
)

func TestLoginReturnsToSameOriginPath(t *testing.T) {
	h := newGrantHarness(t, &fakeGitHub{token: "alice-token", installs: "[]"})
	for _, tc := range []struct {
		name     string
		returnTo string // raw query value, already encoded
		want     string
	}{
		{"valid path round trips", url.QueryEscape("/organizations/acme?view=teams"), appOrigin + "/organizations/acme?view=teams"},
		{"protocol relative falls back", url.QueryEscape("//evil.com"), appOrigin + "/organizations"},
		{"absolute URL falls back", url.QueryEscape("https://evil.com"), appOrigin + "/organizations"},
		{"backslash falls back", url.QueryEscape(`/\evil.com`), appOrigin + "/organizations"},
		{"api path falls back", url.QueryEscape("/api/v1/me"), appOrigin + "/organizations"},
		{"missing falls back", "", appOrigin + "/organizations"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := h.with(t)
			path := "/v1/auth/login"
			if tc.returnTo != "" {
				path += "?return_to=" + tc.returnTo
			}
			login := h.do("GET", path, "", nil, nil)
			if login.Code != http.StatusFound {
				t.Fatalf("login = %d %s", login.Code, login.Body)
			}
			cookie := responseCookie(t, login, oauthCookieName)
			loc, err := url.Parse(login.Header().Get("Location"))
			if err != nil {
				t.Fatal(err)
			}
			rec := completeOAuth(t, h, cookie, loc.Query().Get("state"), "")
			if rec.Code != http.StatusFound || rec.Header().Get("Location") != tc.want {
				t.Fatalf("callback = %d to %q, want %q", rec.Code, rec.Header().Get("Location"), tc.want)
			}
		})
	}
}
