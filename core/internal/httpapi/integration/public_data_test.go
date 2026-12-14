package integration_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

type publicError struct {
	Error struct {
		Code string `json:"code"`
	} `json:"error"`
}

type publicOverview struct {
	Login              string           `json:"login"`
	Source             string           `json:"source"`
	RepositoryCount    int64            `json:"repository_count"`
	RepositoriesScan   *int64           `json:"repositories_scanned"`
	MemberCount        *int64           `json:"member_count"`
	ActiveContributors int64            `json:"active_contributors"`
	Counts             map[string]int64 `json:"counts"`
	TopContributors    []struct {
		UserID     int64 `json:"user_id"`
		EventCount int64 `json:"event_count"`
	} `json:"top_contributors"`
}

type publicReport struct {
	Status      string     `json:"status"`
	RequestedAt time.Time  `json:"requested_at"`
	DataAsOf    *time.Time `json:"data_as_of"`
}

// seedPublicOrganization installs "acme" with one public repository ("open") and one private one ("secret"),
// both with activity, and a scored generation whose 'public' snapshot holds only public rows.
func seedPublicOrganization(h *harness) {
	h.t.Helper()
	h.seedTenant(1, "acme", 100, 10, "open", "secret")
	end := time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)
	seedAnalyticsCoverage(h, 10, end)
	h.exec(`UPDATE repositories SET private=false, visibility='public', stargazers=5, language='Go', pushed_at=$1 WHERE github_id=10000`, end)
	h.exec(`UPDATE repositories SET stargazers=900 WHERE github_id=10001`)
	h.exec(`INSERT INTO contribution_events(installation_id,repository_id,event_id,user_id,user_login,kind,occurred_at,is_bot,metadata) VALUES
		(10,10000,'p1',11,'alice','commit','2026-11-01T12:00:00Z',false,'{}'),
		(10,10000,'p2',11,'alice','review','2026-11-01T13:00:00Z',false,'{}'),
		(10,10001,'s1',22,'bob','commit','2026-11-01T12:00:00Z',false,'{}'),
		(10,10001,'s2',22,'bob','commit','2026-11-01T13:00:00Z',false,'{}'),
		(10,10001,'s3',11,'alice','commit','2026-11-01T14:00:00Z',false,'{}')`)
	row := func(id int64, login string, score float64, rank, commits int) string {
		return fmt.Sprintf(`{"userId":%d,"userLogin":%q,"score":%v,"rank":%d,"breakdown":{},"counts":{"commits":%d}}`, id, login, score, rank, commits)
	}
	public := fmt.Sprintf(`{"contributors":[%s,%s],"repositories":[{"repoName":"open","score":3,"rank":1,"breakdown":{},"counts":{}}],"teams":[]}`,
		row(11, "alice", 9, 1, 1), row(33, "carol", 4, 2, 7))
	h.exec(`INSERT INTO score_snapshots(installation_id,generation,query_key,result) VALUES (10,1,'public',$1::jsonb),
		(10,1,'default',$2::jsonb)`, public, `{"contributors":[{"userId":22,"userLogin":"bob","score":1,"rank":1,"breakdown":{},"counts":{}}],"repositories":[],"teams":[]}`)
}

func TestPublicInstalledOrganizationShowsOnlyPublicData(t *testing.T) {
	h := newHarness(t)
	seedPublicOrganization(h)

	org := h.do("GET", "/v1/public/organizations/ACME", "", nil, nil)
	got := decode[struct {
		Login, Source string
		DataAsOf      *time.Time `json:"data_as_of"`
		Report        *publicReport
	}](t, org)
	if org.Code != http.StatusOK || got.Login != "acme" || got.Source != "installation" || got.DataAsOf == nil || got.Report != nil {
		t.Fatalf("organization = %d %s", org.Code, org.Body)
	}

	rec := h.do("GET", "/v1/public/organizations/acme/overview", "", nil, nil)
	ov := decode[publicOverview](t, rec)
	if rec.Code != http.StatusOK || ov.Source != "installation" || ov.RepositoryCount != 1 || ov.ActiveContributors != 1 ||
		ov.Counts["commit"] != 1 || ov.Counts["review"] != 1 || len(ov.TopContributors) != 1 || ov.TopContributors[0].UserID != 11 ||
		ov.TopContributors[0].EventCount != 2 || ov.RepositoriesScan != nil || ov.MemberCount != nil {
		t.Fatalf("overview counted private activity or has wrong shape: %d %s", rec.Code, rec.Body)
	}

	rec = h.do("GET", "/v1/public/organizations/acme/repositories?sort=stars&order=desc", "", nil, nil)
	repos := decode[struct {
		Data []struct {
			Name     string `json:"name"`
			Language string `json:"language"`
		} `json:"data"`
		Page struct {
			TotalItems int64 `json:"total_items"`
		} `json:"page"`
	}](t, rec)
	if rec.Code != http.StatusOK || len(repos.Data) != 1 || repos.Data[0].Name != "open" || repos.Data[0].Language != "Go" || repos.Page.TotalItems != 1 {
		t.Fatalf("repositories = %d %s", rec.Code, rec.Body)
	}
	if rec := h.do("GET", "/v1/public/organizations/acme/repositories?kind=fork", "", nil, nil); rec.Code != http.StatusOK ||
		decode[struct {
			Page struct {
				TotalItems int64 `json:"total_items"`
			}
		}](t, rec).Page.TotalItems != 0 {
		t.Fatalf("kind=fork = %d %s", rec.Code, rec.Body)
	}
	for path, code := range map[string]string{
		"/repositories?sort=bogus":           "invalid_sort",
		"/repositories?kind=bogus":           "invalid_filter",
		"/repositories?visibility=private":   "invalid_query",
		"/scores?view=teams":                 "invalid_view",
		"/scores?sort=bogus":                 "invalid_sort",
		"/scores?page=0":                     "invalid_page",
		"/scores?view=contributors&view=all": "invalid_query",
	} {
		if rec := h.do("GET", "/v1/public/organizations/acme"+path, "", nil, nil); rec.Code != http.StatusBadRequest || decode[publicError](t, rec).Error.Code != code {
			t.Fatalf("%s = %d %s, want 400 %s", path, rec.Code, rec.Body, code)
		}
	}
}

func TestPublicInstalledScoresUsePublicSnapshot(t *testing.T) {
	h := newHarness(t)
	seedPublicOrganization(h)
	type scoreRows struct {
		Data []struct {
			UserLogin string `json:"userLogin"`
			RepoName  string `json:"repoName"`
		} `json:"data"`
		Totals struct {
			Contributors, Repositories int64
		} `json:"totals"`
		Period struct {
			Start *time.Time `json:"start"`
		} `json:"period"`
	}
	rec := h.do("GET", "/v1/public/organizations/acme/scores", "", nil, nil)
	got := decode[scoreRows](t, rec)
	if rec.Code != http.StatusOK || len(got.Data) != 2 || got.Data[0].UserLogin != "alice" || got.Totals.Contributors != 2 || got.Totals.Repositories != 1 || got.Period.Start == nil {
		t.Fatalf("scores = %d %s", rec.Code, rec.Body)
	}
	rec = h.do("GET", "/v1/public/organizations/acme/scores?sort=commits&q=CAR", "", nil, nil)
	if got := decode[scoreRows](t, rec); rec.Code != http.StatusOK || len(got.Data) != 1 || got.Data[0].UserLogin != "carol" {
		t.Fatalf("filtered scores = %d %s", rec.Code, rec.Body)
	}
	rec = h.do("GET", "/v1/public/organizations/acme/scores?sort=commits", "", nil, nil)
	if got := decode[scoreRows](t, rec); len(got.Data) != 2 || got.Data[0].UserLogin != "carol" {
		t.Fatalf("commit order (desc by default) = %s", rec.Body)
	}
	rec = h.do("GET", "/v1/public/organizations/acme/scores?view=repositories", "", nil, nil)
	if got := decode[scoreRows](t, rec); len(got.Data) != 1 || got.Data[0].RepoName != "open" {
		t.Fatalf("repository board = %s", rec.Body)
	}
	h.exec(`DELETE FROM score_snapshots WHERE query_key='public'`)
	if rec := h.do("GET", "/v1/public/organizations/acme/scores", "", nil, nil); rec.Code != http.StatusServiceUnavailable || decode[publicError](t, rec).Error.Code != "scores_pending" {
		t.Fatalf("missing snapshot = %d %s", rec.Code, rec.Body)
	}
}

func TestPublicReportRequests(t *testing.T) {
	h := newHarness(t)
	seedPublicOrganization(h)
	origin := map[string]string{"Origin": appOrigin}
	post := func(login string) *httptest.ResponseRecorder {
		return h.do("POST", "/v1/public/organizations/"+login+"/report", "", nil, origin)
	}

	if rec := post("acme"); rec.Code != http.StatusConflict || decode[publicError](t, rec).Error.Code != "organization_installed" {
		t.Fatalf("installed organization = %d %s", rec.Code, rec.Body)
	}
	if rec := post("ghostorg"); rec.Code != http.StatusServiceUnavailable || decode[publicError](t, rec).Error.Code != "public_reports_disabled" {
		t.Fatalf("disabled reports = %d %s", rec.Code, rec.Body)
	}
	if rec := post("bad--name"); rec.Code != http.StatusBadRequest || decode[publicError](t, rec).Error.Code != "invalid_login" {
		t.Fatalf("invalid login = %d %s", rec.Code, rec.Body)
	}

	h.server.Cfg.GitHubPublicToken = "token"
	h.srv = h.server.Handler()
	if rec := h.do("GET", "/v1/public/organizations/GhostOrg", "", nil, nil); rec.Code != http.StatusOK ||
		decode[struct {
			Source  string
			Enabled bool `json:"reports_enabled"`
		}](t, rec) != struct {
			Source  string
			Enabled bool `json:"reports_enabled"`
		}{"none", true} {
		t.Fatalf("unknown organization = %d %s", rec.Code, rec.Body)
	}
	if rec := h.do("GET", "/v1/public/organizations/ghostorg/overview", "", nil, nil); rec.Code != http.StatusNotFound || decode[publicError](t, rec).Error.Code != "public_data_not_found" {
		t.Fatalf("overview without data = %d %s", rec.Code, rec.Body)
	}

	first := post("GhostOrg")
	queued := decode[publicReport](t, first)
	if first.Code != http.StatusAccepted || queued.Status != "queued" {
		t.Fatalf("first request = %d %s", first.Code, first.Body)
	}
	second := post("ghostorg")
	if again := decode[publicReport](t, second); second.Code != http.StatusAccepted || again.Status != "queued" || !again.RequestedAt.Equal(queued.RequestedAt) {
		t.Fatalf("second request = %d %s", second.Code, second.Body)
	}
	var jobs int
	if err := h.pool.QueryRow(t.Context(), `SELECT count(*) FROM river_job WHERE kind='collect_public_report' AND args->>'login'='ghostorg'`).Scan(&jobs); err != nil || jobs != 1 {
		t.Fatalf("collect_public_report jobs = %d, %v", jobs, err)
	}
	if rec := h.do("GET", "/v1/public/organizations/ghostorg", "", nil, nil); decode[struct {
		Source string
		Report *publicReport
	}](t, rec).Report == nil {
		t.Fatalf("organization after request = %s", rec.Body)
	}
	for _, path := range []string{"overview", "scores", "repositories"} {
		if rec := h.do("GET", "/v1/public/organizations/ghostorg/"+path, "", nil, nil); rec.Code != http.StatusNotFound {
			t.Fatalf("%s while queued without data = %d %s", path, rec.Code, rec.Body)
		}
	}
}

func TestPublicReportDataIsServedAndFresh(t *testing.T) {
	h := newHarness(t)
	h.server.Cfg.GitHubPublicToken = "token"
	h.srv = h.server.Handler()
	now := time.Now().UTC().Truncate(time.Second)
	h.exec(`INSERT INTO public_reports(login_key,login,account_id,status,requested_at,finished_at,data_as_of,period_start,period_end,overview,repositories,scoreboards)
		VALUES('globex','Globex',7,'ready',$1,$1,$1,$2,$1,$3::jsonb,$4::jsonb,$5::jsonb)`, now, now.AddDate(0, 0, -30),
		`{"repository_count":4,"repositories_scanned":2,"member_count":3,"member_count_capped":true,"active_contributors":1,"counts":{"commit":5},
		  "top_contributors":[{"user_id":11,"user_login":"alice","event_count":5}]}`,
		`[{"github_id":1,"name":"zed","full_name":"Globex/zed","description":null,"fork":false,"archived":false,"language":"Rust","stargazers":3,"pushed_at":null},
		  {"github_id":2,"name":"abc","full_name":"Globex/abc","description":"d","fork":true,"archived":false,"language":null,"stargazers":9,"pushed_at":"2026-11-01T00:00:00Z"}]`,
		`{"contributors":[{"userId":11,"userLogin":"alice","score":2,"rank":1,"breakdown":{},"counts":{"commits":5}}],"repositories":[],"teams":[]}`)

	rec := h.do("GET", "/v1/public/organizations/GLOBEX/overview", "", nil, nil)
	ov := decode[publicOverview](t, rec)
	if rec.Code != http.StatusOK || ov.Login != "Globex" || ov.Source != "report" || ov.RepositoryCount != 4 || ov.RepositoriesScan == nil ||
		*ov.RepositoriesScan != 2 || ov.MemberCount == nil || *ov.MemberCount != 3 || ov.Counts["commit"] != 5 || ov.Counts["issue_open"] != 0 || len(ov.TopContributors) != 1 {
		t.Fatalf("report overview = %d %s", rec.Code, rec.Body)
	}
	rec = h.do("GET", "/v1/public/organizations/globex/repositories?sort=stars&order=desc&kind=fork", "", nil, nil)
	if got := decode[struct {
		Data []struct{ Name string } `json:"data"`
	}](t, rec); rec.Code != http.StatusOK || len(got.Data) != 1 || got.Data[0].Name != "abc" {
		t.Fatalf("report repositories = %d %s", rec.Code, rec.Body)
	}
	rec = h.do("GET", "/v1/public/organizations/globex/scores?view=contributors", "", nil, nil)
	if got := decode[struct {
		Data []struct {
			UserLogin string `json:"userLogin"`
		} `json:"data"`
	}](t, rec); rec.Code != http.StatusOK || len(got.Data) != 1 || got.Data[0].UserLogin != "alice" {
		t.Fatalf("report scores = %d %s", rec.Code, rec.Body)
	}
	if rec := h.do("POST", "/v1/public/organizations/globex/report", "", nil, map[string]string{"Origin": appOrigin}); rec.Code != http.StatusOK || decode[publicReport](t, rec).Status != "ready" {
		t.Fatalf("fresh report request = %d %s", rec.Code, rec.Body)
	}
}

func TestPublicReportOlderThanRetentionReadsAsAbsent(t *testing.T) {
	h := newHarness(t)
	h.server.Cfg.GitHubPublicToken = "token"
	h.srv = h.server.Handler()
	stale := time.Now().UTC().AddDate(0, 0, -31)
	h.exec(`INSERT INTO public_reports(login_key,login,account_id,status,requested_at,finished_at,data_as_of,period_start,period_end,overview,repositories,scoreboards)
		VALUES('initech','Initech',8,'ready',$1,$1,$1,$2,$1,'{"repository_count":1,"counts":{"commit":5},"top_contributors":[]}'::jsonb,'[]'::jsonb,'{"contributors":[],"repositories":[],"teams":[]}'::jsonb)`,
		stale, stale.AddDate(0, 0, -30))

	if rec := h.do("GET", "/v1/public/organizations/initech", "", nil, nil); rec.Code != http.StatusOK || decode[struct {
		Source string
		Report *publicReport
	}](t, rec) != (struct {
		Source string
		Report *publicReport
	}{"none", nil}) {
		t.Fatalf("stale report organization = %d %s", rec.Code, rec.Body)
	}
	for _, path := range []string{"overview", "scores", "repositories"} {
		if rec := h.do("GET", "/v1/public/organizations/initech/"+path, "", nil, nil); rec.Code != http.StatusNotFound || decode[publicError](t, rec).Error.Code != "public_data_not_found" {
			t.Fatalf("stale report %s = %d %s", path, rec.Code, rec.Body)
		}
	}
}
