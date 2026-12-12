package integration_test

import (
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
)

type repositorySearchPage struct {
	Data []tenancy.Repository `json:"data"`
	Page pageInfo             `json:"page"`
}

func TestRepositorySearchLiteralSubstrings(t *testing.T) {
	h := newHarness(t)
	session := h.seedTenant(1, "acme", 100, 10, "API", "api", "percent%repo", "under_score", `back\slash`, "ordinary", "removed")
	h.exec(`UPDATE repositories SET deleted_at = now() WHERE name = 'removed'`)

	for _, tc := range []struct {
		name  string
		query string
		want  []string
	}{
		{name: "case and trim", query: "  ApI  ", want: []string{"API", "api"}},
		{name: "percent is literal", query: "%", want: []string{"percent%repo"}},
		{name: "underscore is literal", query: "_", want: []string{"under_score"}},
		{name: "backslash is literal", query: `\`, want: []string{`back\slash`}},
		{name: "short query", query: "p", want: []string{"API", "api", "percent%repo"}},
		{name: "qualified full name", query: "ACME/ord", want: []string{"ordinary"}},
		{name: "empty is unchanged", query: "", want: []string{"API", "api", `back\slash`, "ordinary", "percent%repo", "under_score"}},
		{name: "whitespace is unchanged", query: "   ", want: []string{"API", "api", `back\slash`, "ordinary", "percent%repo", "under_score"}},
		{name: "deleted repository", query: "removed", want: []string{}},
		{name: "no matches", query: "absent", want: []string{}},
		{name: "one hundred Unicode characters", query: strings.Repeat("界", 100), want: []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := h.with(t)
			rec := h.do("GET", "/v1/organizations/acme/repositories?q="+url.QueryEscape(tc.query), session, nil, nil)
			if rec.Code != 200 {
				t.Fatalf("search = %d %s", rec.Code, rec.Body)
			}
			page := decode[repositorySearchPage](t, rec)
			names := make([]string, len(page.Data))
			for i, repo := range page.Data {
				names[i] = repo.Name
			}
			if !slices.Equal(names, tc.want) || page.Page.TotalItems != int64(len(tc.want)) {
				t.Fatalf("repositories = %v, page = %+v; want %v", names, page.Page, tc.want)
			}
		})
	}
}

func TestRepositorySearchQueryValidation(t *testing.T) {
	h := newHarness(t)
	session := h.seedTenant(1, "acme", 100, 10, "api")
	for _, tc := range []struct {
		name  string
		query string
	}{
		{name: "unknown", query: "unknown=value"},
		{name: "repeated search", query: "q=api&q=api"},
		{name: "repeated page", query: "page=1&page=2"},
		{name: "repeated per_page", query: "per_page=10&per_page=25"},
		{name: "legacy cursor", query: "cursor=e30"},
		{name: "legacy limit", query: "limit=10"},
		{name: "too long", query: "q=" + strings.Repeat("a", 101)},
		{name: "too many Unicode characters", query: "q=" + url.QueryEscape(strings.Repeat("界", 101))},
		{name: "embedded control", query: "q=a%00b"},
		{name: "trimmed control", query: "q=%0Aapi"},
		{name: "Unicode control", query: "q=" + url.QueryEscape("a\u0085b")},
		{name: "invalid UTF-8", query: "q=%FF"},
		{name: "malformed escape", query: "q=%ZZ"},
		{name: "semicolon", query: "q=api;other=x"},
		{name: "query string over 4096 bytes", query: "q=api" + strings.Repeat("&", 4100)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := h.with(t)
			rec := h.do("GET", "/v1/organizations/acme/repositories?"+tc.query, session, nil, nil)
			if rec.Code != 400 || decode[adminError](t, rec).Error.Code != "invalid_query" {
				t.Fatalf("invalid query = %d %s, want 400 invalid_query", rec.Code, rec.Body)
			}
		})
	}
}

func TestRepositorySearchStablePaging(t *testing.T) {
	h := newHarness(t)
	names := []string{"z-api", "API", "api", "api-b", "not-a-match"}
	for i := range 10 {
		names = append(names, "api-"+string(rune('c'+i)))
	}
	session := h.seedTenant(1, "acme", 100, 10, names...)
	h.seedTenant(2, "globex", 200, 20, "API", "api")

	var ids []int64
	for _, n := range []string{"1", "2", "3"} {
		rec := h.do("GET", "/v1/organizations/ACME/repositories?q=%20ApI%20&per_page=10&page="+n, session, nil, nil)
		if rec.Code != 200 {
			t.Fatalf("page %s = %d %s", n, rec.Code, rec.Body)
		}
		page := decode[repositorySearchPage](t, rec)
		if page.Page.TotalItems != 14 || page.Page.TotalPages != 2 {
			t.Fatalf("page %s info = %+v", n, page.Page)
		}
		if n == "3" && len(page.Data) != 0 {
			t.Fatalf("page past the end = %s", rec.Body)
		}
		for _, repo := range page.Data {
			ids = append(ids, repo.GitHubID)
		}
	}
	// API and api tie under lower(name), so github_id orders them; z-api sorts last.
	if len(ids) != 14 || ids[0] != 10001 || ids[1] != 10002 || ids[2] != 10003 || ids[13] != 10000 {
		t.Fatalf("paged IDs = %v", ids)
	}
	assertInvalidPages(h, "/v1/organizations/acme/repositories?q=api", session)
}

func TestRepositorySearchHidesInaccessibleTenants(t *testing.T) {
	h := newHarness(t)
	session := h.seedTenant(1, "acme", 100, 10, "api", "api-next")
	h.seedTenant(2, "globex", 200, 20, "private-api")
	for _, login := range []string{"globex", "absent"} {
		rec := h.do("GET", "/v1/organizations/"+login+"/repositories?q=api", session, nil, nil)
		if rec.Code != 404 {
			t.Fatalf("inaccessible search = %d %s, want 404", rec.Code, rec.Body)
		}
	}
	h.exec(`DELETE FROM user_installations WHERE installation_id = 10`)
	rec := h.do("GET", "/v1/organizations/acme/repositories?q=api&page=2&per_page=10", session, nil, nil)
	if rec.Code != 404 {
		t.Fatalf("grant loss = %d %s, want 404", rec.Code, rec.Body)
	}
}
