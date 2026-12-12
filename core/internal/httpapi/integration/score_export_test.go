package integration_test

import (
	"encoding/csv"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/scoring"
)

func TestScoreCSVUsesSameQueryAndNeutralizesTextNotNumbers(t *testing.T) {
	h, alice, _, _, _ := newScoreFixture(t)
	h.exec(`INSERT INTO teams(installation_id,github_id,slug,name,privacy) VALUES(10,50,'sheet','=SUM(1,2)','closed');
		INSERT INTO organization_members(installation_id,github_user_id,login,role) VALUES(10,7,'alice','member');
		INSERT INTO team_memberships(installation_id,team_id,github_user_id,login,role) VALUES(10,50,7,'alice','member');
		INSERT INTO team_repositories(installation_id,team_id,repository_id) VALUES(10,50,10000);
		INSERT INTO contribution_events(installation_id,repository_id,event_id,user_id,user_login,kind,occurred_at,is_bot,source_scope)
		VALUES(10,10000,'unmerged',7,'alice','pr_close_no_merge',now()-interval '1 hour',false,'pull:5');
		UPDATE scoring_state SET generation=2 WHERE installation_id=10;`)
	if err := (&scoring.Worker{Pool: h.worker, Scorer: testScorer()}).Work(t.Context(), &river.Job[queue.ScoreOrganization]{Args: queue.ScoreOrganization{InstallationID: 10, Generation: 2}}); err != nil {
		t.Fatal(err)
	}
	var rules map[string]any
	if err := json.Unmarshal([]byte(presetRules(4)), &rules); err != nil {
		t.Fatal(err)
	}
	rules["prClosedNoMergePenalty"] = -2
	body, err := json.Marshal(map[string]any{"rules": rules})
	if err != nil {
		t.Fatal(err)
	}
	query := h.do("POST", "/v1/organizations/acme/scores/query", alice, body, map[string]string{"Origin": appOrigin})
	if query.Code != http.StatusOK {
		t.Fatalf("query=%d %s", query.Code, query.Body)
	}
	jsonBoards := decode[scoreBoard](t, query)
	if jsonBoards.Data[0].Score != 6 {
		t.Fatalf("custom rules fixture=%s", query.Body)
	}
	for _, view := range []string{"contributors", "repositories", "teams"} {
		t.Run(view, func(t *testing.T) {
			h := h.with(t)
			rec := h.do("POST", "/v1/organizations/acme/scores/export?view="+view, alice, body, map[string]string{"Origin": appOrigin})
			if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "text/csv; charset=utf-8" || rec.Header().Get("Content-Disposition") != `attachment; filename="gitorgasm-`+view+`.csv"` {
				t.Fatalf("export=%d headers=%v body=%s", rec.Code, rec.Header(), rec.Body)
			}
			records, err := csv.NewReader(strings.NewReader(rec.Body.String())).ReadAll()
			if err != nil {
				t.Fatal(err)
			}
			if len(records) != 2 || len(records[0]) != 14 || records[0][5] != "commits" || records[0][11] != "penalties" {
				t.Fatalf("CSV schema=%v", records)
			}
			row := records[1]
			if row[0] != "1" || row[4] != "6" || row[5] != "8" || row[11] != "-2" {
				t.Fatalf("CSV is not the same score breakdown=%v", row)
			}
			if view == "teams" {
				if row[1] != "sheet" || row[2] != "'=SUM(1,2)" || row[3] != "1" {
					t.Fatalf("unsafe team text/count=%v", row)
				}
			} else if row[3] != "" {
				t.Fatalf("non-team member count=%q", row[3])
			}
			if !strings.HasSuffix(rec.Body.String(), "\r\n") || strings.Count(rec.Body.String(), "\n") != strings.Count(rec.Body.String(), "\r\n") {
				t.Fatalf("CSV must use CRLF: %q", rec.Body.String())
			}
		})
	}
	for _, path := range []string{"/v1/organizations/globex/scores/export", "/v1/organizations/unknown/scores/export"} {
		if rec := h.do("POST", path, alice, []byte(`{}`), map[string]string{"Origin": appOrigin}); rec.Code != http.StatusNotFound {
			t.Fatalf("tenant export=%d %s", rec.Code, rec.Body)
		}
	}
	for _, query := range []string{"view=unknown", "view=", "view=teams&view=contributors", "extra=true"} {
		if rec := h.do("POST", "/v1/organizations/acme/scores/export?"+query, alice, []byte(`{}`), map[string]string{"Origin": appOrigin}); rec.Code != http.StatusBadRequest {
			t.Fatalf("invalid export query=%d %s", rec.Code, rec.Body)
		}
	}
	h.exec(`UPDATE scoring_state SET generation=generation+1 WHERE installation_id=10`)
	if rec := h.do("POST", "/v1/organizations/acme/scores/export", alice, []byte(`{}`), map[string]string{"Origin": appOrigin}); rec.Code != http.StatusServiceUnavailable || decode[adminError](t, rec).Error.Code != "scores_pending" {
		t.Fatalf("pending export=%d %s", rec.Code, rec.Body)
	}
}

func TestScoreCSVExportsEverySelectedContributorBeyondOneThousand(t *testing.T) {
	h := newHarness(t)
	session := h.seedTenant(1, "acme", 100, 10, "api")
	h.exec(`INSERT INTO contribution_events(installation_id,repository_id,event_id,user_id,user_login,kind,occurred_at,is_bot,source_scope)
		SELECT 10,10000,'commit-'||id,id,'user-'||id,'commit','2026-10-01T12:00:00Z',false,'commits' FROM generate_series(1000,2000)id;
		INSERT INTO scoring_state(installation_id,generation,input_version,last_ingested_at,data_as_of) VALUES(10,1,3,'2026-10-02T00:00:00Z','2026-10-02T00:00:00Z');`)
	if err := (&scoring.Worker{Pool: h.worker, Scorer: testScorer()}).Work(t.Context(), &river.Job[queue.ScoreOrganization]{Args: queue.ScoreOrganization{InstallationID: 10, Generation: 1}}); err != nil {
		t.Fatal(err)
	}
	rec := h.do("POST", "/v1/organizations/acme/scores/export", session, []byte(`{}`), map[string]string{"Origin": appOrigin})
	if rec.Code != http.StatusOK {
		t.Fatalf("export=%d %s", rec.Code, rec.Body)
	}
	records, err := csv.NewReader(strings.NewReader(rec.Body.String())).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	seen := make(map[int]bool, 1001)
	for _, row := range records[1:] {
		id, err := strconv.Atoi(row[1])
		if err != nil || id < 1000 || id > 2000 || seen[id] || row[4] != "1" {
			t.Fatalf("invalid/duplicate contributor row=%v err=%v", row, err)
		}
		seen[id] = true
	}
	if len(seen) != 1001 {
		t.Fatalf("CSV silently truncated selected contributors: %d", len(seen))
	}
}
