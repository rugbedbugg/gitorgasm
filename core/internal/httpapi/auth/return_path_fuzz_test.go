package auth

import (
	"net/url"
	"strings"
	"testing"
)

// FuzzValidReturnPath checks that an accepted path always resolves to the app origin and never into the API.
func FuzzValidReturnPath(f *testing.F) {
	for _, seed := range []string{"/organizations", "/organizations/acme?tab=scores", "//evil.test", `/\evil.test`,
		"/api/v1/me", "https://evil.test", "/%2F%2Fevil.test", "/a@b", "", "/" + strings.Repeat("a", maxReturnPath)} {
		f.Add(seed)
	}
	origin := &url.URL{Scheme: "https", Host: "app.example.test"}
	f.Fuzz(func(t *testing.T, raw string) {
		p, ok := validReturnPath(raw)
		if !ok {
			return
		}
		if len(raw) > maxReturnPath {
			t.Fatalf("accepted %d bytes", len(raw))
		}
		dest := origin.ResolveReference(&url.URL{Path: p.Path, RawQuery: p.RawQuery})
		if dest.Scheme != origin.Scheme || dest.Host != origin.Host || dest.User != nil {
			t.Fatalf("%q redirects to %s", raw, dest)
		}
		if strings.HasPrefix(dest.Path, "/api/") {
			t.Fatalf("%q redirects into the API: %s", raw, dest)
		}
		again, err := url.Parse(dest.String())
		if err != nil || again.Host != origin.Host {
			t.Fatalf("%q round-trips to another host: %s", raw, dest)
		}
	})
}
