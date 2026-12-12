package integration_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	analyticsapi "github.com/upayanmazumder/gitorgasm/core/internal/httpapi/analytics"
	analyticsstore "github.com/upayanmazumder/gitorgasm/core/internal/store/analytics"
)

func seedAnalyticsCoverage(h *harness, installationID int64, end time.Time) {
	h.t.Helper()
	h.exec(`INSERT INTO scoring_state(installation_id,generation,scored_generation,last_ingested_at,data_as_of,input_version)
		VALUES($1,1,1,$2,$2,3)`, installationID, end)
}

func rebuildAnalytics(t *testing.T, h *harness, installationID int64, repositories ...int64) {
	t.Helper()
	if err := pgx.BeginFunc(t.Context(), h.pool, func(tx pgx.Tx) error {
		return analyticsstore.RebuildRepositories(t.Context(), tx, installationID, repositories)
	}); err != nil {
		t.Fatal(err)
	}
}

func TestAnalyticsExactBoundsProfilesAndHeatmap(t *testing.T) {
	h := newHarness(t)
	session := h.seedTenant(1, "acme", 100, 10, "Alpha", "alpha", "zulu", "removed")
	end := time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)
	seedAnalyticsCoverage(h, 10, end)
	h.exec(`INSERT INTO organization_members(installation_id,github_user_id,login,role) VALUES
		(10,11,'alice','admin'),(10,44,'no-events','member');
		INSERT INTO teams(installation_id,github_id,slug,name,privacy) VALUES(10,50,'empty','Empty','closed')`)
	kinds := []string{"commit", "pr_open", "pr_merge", "pr_close_no_merge", "review", "review_comment", "comment", "issue_open", "issue_close"}
	for index, kind := range kinds {
		h.exec(`INSERT INTO contribution_events(installation_id,repository_id,event_id,user_id,user_login,kind,occurred_at,is_bot,metadata)
			VALUES(10,10000,$1,11,'alice',$2,'2026-11-01T12:00:00Z',$3,'{"additions":2,"deletions":1,"isSelfReview":true}')`,
			fmt.Sprintf("kind-%d", index), kind, kind == "pr_merge")
	}
	h.exec(`INSERT INTO contribution_events(installation_id,repository_id,event_id,user_id,user_login,kind,occurred_at,is_bot,metadata) VALUES
		(10,10000,'before',11,'alice','commit','2026-11-01T11:59:59Z',false,'{"additions":5,"deletions":2}'),
		(10,10001,'second',11,'alice','commit','2026-11-02T00:00:00Z',false,'{"additions":7,"deletions":3}'),
		(10,10002,'third',11,'alice','review','2026-11-02T11:59:59Z',false,'{}'),
		(10,10000,'exclusive',11,'alice','commit','2026-11-02T12:00:00Z',false,'{"additions":1000}'),
		(10,10003,'deleted',55,'hidden','commit','2026-11-01T12:00:00Z',false,'{}'),
		(10,10000,'tie-33',33,'charlie','comment','2026-11-01T12:00:00Z',true,'{}'),
		(10,10000,'tie-22',22,'bob','comment','2026-11-01T12:00:00Z',false,'{}');
		UPDATE repositories SET deleted_at=now() WHERE github_id=10003`)
	rebuildAnalytics(t, h, 10, 10000, 10001, 10002, 10003)

	rec := h.do("GET", "/v1/organizations/acme/analytics/overview", session, nil, nil)
	got := decode[analyticsapi.OverviewResponse](t, rec)
	if rec.Code != http.StatusOK || got.From == nil || !got.From.Equal(end.AddDate(0, 0, -30)) || got.To == nil || !got.To.Equal(end) ||
		got.RepositoryCount != 3 || got.MemberCount != 2 || got.TeamCount != 1 || got.ActiveContributors != 3 || len(got.Counts) != 9 {
		t.Fatalf("overview directory, bounds or activity = %d %s", rec.Code, rec.Body)
	}
	for _, kind := range kinds {
		want := int64(1)
		switch kind {
		case "commit", "comment":
			want = 3
		case "review":
			want = 2
		}
		if got.Counts[kind] != want {
			t.Fatalf("%s count=%d want=%d: %s", kind, got.Counts[kind], want, rec.Body)
		}
	}
	if len(got.TopContributors) != 3 || got.TopContributors[0].UserID != 11 || got.TopContributors[0].EventCount != 12 ||
		got.TopContributors[1].UserID != 22 || got.TopContributors[2].UserID != 33 {
		t.Fatalf("actual counts or stable-ID ties = %s", rec.Body)
	}

	bounds := "from=2026-11-01T12:00:00Z&to=2026-11-02T12:00:00Z"
	rec = h.do("GET", "/v1/organizations/acme/contributors/11?"+bounds+"&per_page=10", session, nil, nil)
	profile := decode[analyticsapi.ContributorResponse](t, rec)
	if rec.Code != http.StatusOK || profile.UserID != 11 || profile.UserLogin != "alice" || profile.Counts["commit"] != 2 ||
		profile.Additions != 25 || profile.Deletions != 12 || len(profile.Repositories.Data) != 3 ||
		profile.Repositories.Page.TotalItems != 3 || profile.Repositories.Page.TotalPages != 1 || profile.Repositories.Page.PerPage != 10 ||
		profile.Repositories.Data[0].RepositoryID != 10000 || profile.Repositories.Data[0].Counts["commit"] != 1 ||
		profile.Repositories.Data[1].RepositoryID != 10001 || profile.Repositories.Data[2].RepositoryID != 10002 {
		t.Fatalf("exact intraday totals or busiest-first repositories = %d %s", rec.Code, rec.Body)
	}
	rec = h.do("GET", "/v1/organizations/acme/contributors/11?"+bounds+"&per_page=10&page=2", session, nil, nil)
	past := decode[analyticsapi.ContributorResponse](t, rec)
	if rec.Code != http.StatusOK || len(past.Repositories.Data) != 0 || past.Repositories.Page.TotalItems != 3 || past.Repositories.Page.Page != 2 || past.Additions != 25 {
		t.Fatalf("page past the end keeps totals = %d %s", rec.Code, rec.Body)
	}
	assertInvalidPages(h, "/v1/organizations/acme/contributors/11", session)
	for _, path := range []string{"/analytics/overview", "/contributors/11?" + bounds, "/contributors/11/heatmap"} {
		assertNotModified(h, "/v1/organizations/acme"+path, session)
	}

	rec = h.do("GET", "/v1/organizations/acme/contributors/11/heatmap", session, nil, nil)
	heatmap := decode[analyticsapi.HeatmapResponse](t, rec)
	if rec.Code != http.StatusOK || len(heatmap.Days) != 365 || heatmap.Days[364].Date != "2026-11-01" || heatmap.Days[364].Count != 10 || heatmap.Days[0].Count != 0 ||
		heatmap.From == nil || heatmap.To == nil || heatmap.To.Sub(*heatmap.From) != 365*24*time.Hour {
		t.Fatalf("default fully-covered UTC heatmap = %d %s", rec.Code, rec.Body)
	}
	rec = h.do("GET", "/v1/organizations/acme/contributors/11/heatmap?end=2026-11-01T20:00:00-05:00", session, nil, nil)
	heatmap = decode[analyticsapi.HeatmapResponse](t, rec)
	if rec.Code != http.StatusOK || len(heatmap.Days) != 365 || heatmap.Days[364].Date != "2026-11-02" || heatmap.Days[364].Count != 3 {
		t.Fatalf("explicit end UTC date inclusive = %d %s", rec.Code, rec.Body)
	}
	// A period start shortens the window to that period, so a week shows seven squares.
	rec = h.do("GET", "/v1/organizations/acme/contributors/11/heatmap?start=2026-10-26T15:00:00Z&end=2026-11-01T00:00:00Z", session, nil, nil)
	heatmap = decode[analyticsapi.HeatmapResponse](t, rec)
	if rec.Code != http.StatusOK || len(heatmap.Days) != 7 || heatmap.Days[0].Date != "2026-10-26" || heatmap.Days[6].Date != "2026-11-01" || heatmap.Days[6].Count != 10 {
		t.Fatalf("week heatmap = %d %s", rec.Code, rec.Body)
	}
	if rec = h.do("GET", "/v1/organizations/acme/contributors/11/heatmap?start=2026-11-02T00:00:00Z&end=2026-11-01T00:00:00Z", session, nil, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("start after end = %d %s, want 400", rec.Code, rec.Body)
	}
	rec = h.do("GET", "/v1/organizations/acme/contributors/44", session, nil, nil)
	quiet := decode[analyticsapi.ContributorResponse](t, rec)
	if rec.Code != http.StatusOK || quiet.UserLogin != "no-events" || quiet.Additions != 0 || len(quiet.Repositories.Data) != 0 || quiet.Counts["commit"] != 0 {
		t.Fatalf("known directory member without events = %d %s", rec.Code, rec.Body)
	}
}

func TestAnalyticsValidationIsolationAndPending(t *testing.T) {
	h := newHarness(t)
	session := h.seedTenant(1, "acme", 100, 10, "api")
	other := h.seedTenant(2, "other", 200, 20, "private")
	h.exec(`INSERT INTO organization_members(installation_id,github_user_id,login,role) VALUES
		(10,11,'alice','member'),(20,22,'private-member','member')`)
	base := "/v1/organizations/acme"
	for _, suffix := range []string{"/analytics/overview", "/contributors/11", "/contributors/11/heatmap"} {
		rec := h.do("GET", base+suffix, session, nil, nil)
		got := decode[struct {
			From  *time.Time           `json:"from"`
			To    *time.Time           `json:"to"`
			State analyticsapi.State   `json:"state"`
			Days  []analyticsstore.Day `json:"days"`
		}](t, rec)
		if rec.Code != http.StatusOK || got.From != nil || got.To != nil || !got.State.Pending || got.State.Fresh || len(got.Days) != 0 {
			t.Fatalf("never completed must not invent an anchor: %d %s", rec.Code, rec.Body)
		}
		if denied := h.do("GET", base+suffix, other, nil, nil); denied.Code != http.StatusNotFound {
			t.Fatalf("cross-tenant read = %d %s", denied.Code, denied.Body)
		}
	}
	explicit := h.do("GET", base+"/contributors/11/heatmap?end=2026-11-01T00:00:00Z", session, nil, nil)
	pendingHeatmap := decode[analyticsapi.HeatmapResponse](t, explicit)
	if explicit.Code != http.StatusOK || len(pendingHeatmap.Days) != 365 || !pendingHeatmap.State.Pending || pendingHeatmap.Days[364].Date != "2026-11-01" {
		t.Fatalf("explicit pending heatmap keeps coverage visible: %d %s", explicit.Code, explicit.Body)
	}
	for _, day := range pendingHeatmap.Days {
		if day.Count != 0 {
			t.Fatalf("uncollected dates must remain zero: %+v", day)
		}
	}
	for _, suffix := range []string{"/contributors/22", "/contributors/22/heatmap", "/contributors/999", "/contributors/999/heatmap"} {
		if rec := h.do("GET", base+suffix, session, nil, nil); rec.Code != http.StatusNotFound {
			t.Fatalf("unknown or foreign contributor = %d %s", rec.Code, rec.Body)
		}
	}
	cases := []struct{ name, path string }{
		{"unknown", "/analytics/overview?unknown=1"},
		{"repeated", "/analytics/overview?from=2026-01-01T00:00:00Z&from=2026-01-02T00:00:00Z"},
		{"malformed", "/analytics/overview?from=yesterday"},
		{"empty", "/analytics/overview?from="},
		{"query string over 4096 bytes", "/analytics/overview" + "?" + strings.Repeat("&", 4100)},
		{"equal", "/analytics/overview?from=2026-01-01T00:00:00Z&to=2026-01-01T00:00:00Z"},
		{"reversed", "/analytics/overview?from=2026-01-02T00:00:00Z&to=2026-01-01T00:00:00Z"},
		{"wildcard", "/contributors/%25"}, {"negative", "/contributors/-1"}, {"zero", "/contributors/0"},
		{"overflow", "/contributors/9223372036854775808"}, {"login", "/contributors/alice"},
		{"profile unknown", "/contributors/11?extra=1"}, {"profile cursor", "/contributors/11?cursor=not-a-cursor"},
		{"profile limit", "/contributors/11?limit=10"}, {"profile repeated page", "/contributors/11?page=1&page=2"},
		{"heatmap malformed", "/contributors/11/heatmap?end=2026-01-01"},
		{"heatmap repeated", "/contributors/11/heatmap?end=2026-01-01T00:00:00Z&end=2026-01-02T00:00:00Z"},
		{"heatmap unknown", "/contributors/11/heatmap?from=2026-01-01T00:00:00Z"},
		{"heatmap early date", "/contributors/11/heatmap?end=0001-01-01T00:00:00Z"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := h.with(t)
			rec := h.do("GET", base+tc.path, session, nil, nil)
			if rec.Code != http.StatusBadRequest || decode[struct {
				Error struct {
					Code string `json:"code"`
				} `json:"error"`
			}](t, rec).Error.Code != "invalid_query" {
				t.Fatalf("validation = %d %s", rec.Code, rec.Body)
			}
		})
	}
	seedAnalyticsCoverage(h, 10, time.Now().UTC())
	rec := h.do("GET", base+"/analytics/overview", session, nil, nil)
	fresh := decode[analyticsapi.OverviewResponse](t, rec)
	if rec.Code != http.StatusOK || !fresh.State.Fresh || fresh.State.Pending {
		t.Fatalf("completed input should be fresh: %d %s", rec.Code, rec.Body)
	}
	h.exec(`UPDATE scoring_state SET data_as_of=last_ingested_at+interval '1 hour',last_ingested_at=last_ingested_at-interval '2 days' WHERE installation_id=10`)
	rec = h.do("GET", base+"/analytics/overview", session, nil, nil)
	stale := decode[analyticsapi.OverviewResponse](t, rec)
	if stale.State.Fresh || stale.To == nil || !stale.To.Equal(*stale.State.LastIngestedAt) || stale.To.Equal(*stale.State.DataAsOf) {
		t.Fatalf("scoped data timestamp must not claim full coverage: %s", rec.Body)
	}
	h.exec(`INSERT INTO contribution_dirty_sources(installation_id,repository_id,source_scope,event_time) VALUES(10,10000,'commits',now())`)
	rec = h.do("GET", base+"/analytics/overview", session, nil, nil)
	if state := decode[analyticsapi.OverviewResponse](t, rec).State; !state.Pending || !state.PendingWork || state.Fresh {
		t.Fatalf("dirty pending state = %s", rec.Body)
	}
	h.exec(`DELETE FROM user_installations WHERE installation_id=10`)
	for _, suffix := range []string{"/analytics/overview", "/contributors/11", "/contributors/11/heatmap"} {
		if rec := h.do("GET", base+suffix, session, nil, nil); rec.Code != http.StatusNotFound {
			t.Fatalf("grant loss = %d %s", rec.Code, rec.Body)
		}
	}
}

func TestAnalyticsContributorRepositoriesHaveNoSilentCap(t *testing.T) {
	h := newHarness(t)
	session := h.seedTenant(1, "acme", 100, 10)
	seedAnalyticsCoverage(h, 10, time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC))
	h.exec(`INSERT INTO repositories(github_id,installation_id,owner_id,name,full_name,private,fork,archived,stargazers,synced_at)
		SELECT 10000+n,10,100,'repo-'||lpad(n::text,4,'0'),'acme/repo-'||lpad(n::text,4,'0'),true,false,false,0,now()
		FROM generate_series(1,1005)n;
		INSERT INTO contribution_events(installation_id,repository_id,event_id,user_id,user_login,kind,occurred_at,is_bot)
		SELECT 10,10000+n,'commit',11,'alice','commit','2026-11-01T00:00:00Z',false FROM generate_series(1,1005)n`)
	h.exec(`INSERT INTO contribution_events(installation_id,repository_id,event_id,user_id,user_login,kind,occurred_at,is_bot)
		SELECT 10,10001,'tie-'||n,n,'person-'||n,'comment','2026-11-01T00:00:00Z',false FROM generate_series(21,32)n`)
	overviewRec := h.do("GET", "/v1/organizations/acme/analytics/overview", session, nil, nil)
	overview := decode[analyticsapi.OverviewResponse](t, overviewRec)
	if overviewRec.Code != http.StatusOK || len(overview.TopContributors) != 10 || overview.TopContributors[0].UserID != 11 {
		t.Fatalf("top ten actual contributors = %d %s", overviewRec.Code, overviewRec.Body)
	}
	for index, contributor := range overview.TopContributors[1:] {
		if contributor.UserID != 21+int64(index) || contributor.EventCount != 1 {
			t.Fatalf("stable-ID top ten cutoff = %s", overviewRec.Body)
		}
	}
	seen := make(map[int64]bool)
	for page := 1; ; page++ {
		rec := h.do("GET", fmt.Sprintf("/v1/organizations/acme/contributors/11?per_page=100&page=%d", page), session, nil, nil)
		got := decode[analyticsapi.ContributorResponse](t, rec)
		if rec.Code != http.StatusOK || len(got.Repositories.Data) > 100 || got.Counts["commit"] != 1005 ||
			got.Repositories.Page.TotalItems != 1005 || got.Repositories.Page.TotalPages != 11 {
			t.Fatalf("repository page = %d %s", rec.Code, rec.Body)
		}
		for _, repository := range got.Repositories.Data {
			if seen[repository.RepositoryID] {
				t.Fatalf("duplicate paged repository %d", repository.RepositoryID)
			}
			seen[repository.RepositoryID] = true
		}
		if int64(page) >= got.Repositories.Page.TotalPages {
			break
		}
	}
	if len(seen) != 1005 {
		t.Fatalf("silently truncated repository count = %d", len(seen))
	}
}
