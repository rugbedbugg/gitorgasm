package integration_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/upayanmazumder/gitorgasm/core/internal/secure"
)

const administrationOperations = "/v2/organizations/acme/administration/operations"

func submitAdministration(t *testing.T, h *harness, session, body string, key int) adminOperation {
	t.Helper()
	rec := h.do("POST", administrationOperations, session, []byte(body), adminHeaders(fmt.Sprintf("00000000-0000-4000-8000-%012d", key)))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("submit = %d %s", rec.Code, rec.Body)
	}
	return decode[struct{ Data adminOperation }](t, rec).Data
}

func readAdministration(t *testing.T, h *harness, session, id string) adminOperation {
	t.Helper()
	rec := h.do("GET", administrationOperations+"/"+id, session, nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("receipt = %d %s", rec.Code, rec.Body)
	}
	return decode[struct{ Data adminOperation }](t, rec).Data
}

func administrationWriteCount(gh *adminGitHub) int {
	gh.mu.Lock()
	defer gh.mu.Unlock()
	return len(gh.writes)
}

func TestAdministrationTypedPlansConfirmAllResourceKinds(t *testing.T) {
	for _, tc := range []struct {
		name, intent, targetKind, targetRef, status string
		resultIdentity                              bool
	}{
		{"invitation", `"kind":"invite","targets":[{"kind":"login","login":"new-user"}]`, "login", "new-user", "invited", false},
		{"team membership", `"kind":"team_membership","team_slug":"core","targets":[{"kind":"login","login":"member"}]`, "login", "member", "unchanged", false},
		{"organization role", `"kind":"organization_role","role":"admin","targets":[{"kind":"login","login":"member"}]`, "login", "member", "succeeded", false},
		{"member removal", `"kind":"member_removal","targets":[{"kind":"login","login":"member"}]`, "login", "member", "succeeded", false},
		{"explicit maintainer removal", `"kind":"team_member_removal","team_slug":"core","targets":[{"kind":"login","login":"maintainer"}]`, "login", "maintainer", "succeeded", false},
		{"unresolved invitation cancellation", `"kind":"invitation_cancellation","targets":[{"kind":"invitation","id":45}]`, "invitation", "45", "succeeded", false},
		{"team creation named with spaces", `"kind":"team_create","targets":[],"payload":{"name":"Platform Team","privacy":"closed"}`, "team", "Platform Team", "succeeded", true},
		{"sparse team update", `"kind":"team_update","targets":[{"kind":"team","slug":"core"}],"payload":{"description":""}`, "team", "core", "succeeded", true},
		{"team deletion", `"kind":"team_delete","targets":[{"kind":"team","slug":"core"}]`, "team", "core", "succeeded", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, gh := newAdminHarness(t)
			alice := h.seedActor(1, "alice", "token-alice")
			gh.set(func(f *adminGitHub) { f.roles["token-alice"] = "admin" })
			plan := submitAdministration(t, h, alice, `{"mode":"plan",`+tc.intent+`}`, 1)
			if plan.Mode != "plan" || len(plan.Results) != 1 || plan.Results[0].TargetKind != tc.targetKind || plan.Results[0].TargetRef != tc.targetRef {
				t.Fatalf("typed plan = %+v", plan)
			}
			h.runAdministration(gh, plan.ID)
			ready := readAdministration(t, h, alice, plan.ID)
			if ready.Status != "ready" || ready.PlanExpiresAt == nil || ready.CompletedAt == nil || ready.Results[0].PredictedStatus == nil || *ready.Results[0].PredictedStatus != tc.status || administrationWriteCount(gh) != 0 {
				t.Fatalf("read-only plan = %+v, writes %d", ready, administrationWriteCount(gh))
			}
			confirmPath := administrationOperations + "/" + plan.ID + "/execute"
			headers := adminHeaders("00000000-0000-4000-8000-000000000002")
			rec := h.do("POST", confirmPath, alice, nil, headers)
			execution := decode[struct{ Data adminOperation }](t, rec).Data
			if rec.Code != http.StatusAccepted || execution.Mode != "execute" || execution.PlanOf == nil || *execution.PlanOf != plan.ID || execution.ID == plan.ID || rec.Header().Get("Location") != administrationOperations+"/"+execution.ID {
				t.Fatalf("confirmation = %d %s", rec.Code, rec.Body)
			}
			h.runAdministration(gh, execution.ID)
			completed := readAdministration(t, h, alice, execution.ID)
			if completed.Status != "completed" || completed.Results[0].Status != tc.status {
				t.Fatalf("execution = %+v", completed)
			}
			wantResultID := int64(4000)
			if tc.name == "sparse team update" {
				wantResultID = 3000
			}
			if tc.resultIdentity && (completed.Results[0].ResultID == nil || *completed.Results[0].ResultID != wantResultID || completed.Results[0].ResultSlug == nil || *completed.Results[0].ResultSlug != "github-returned-slug") {
				t.Fatalf("GitHub-returned identity = %+v", completed.Results[0])
			}
			writes := administrationWriteCount(gh)
			h.runAdministration(gh, execution.ID)
			rec = h.do("POST", confirmPath, alice, nil, headers)
			if rec.Code != http.StatusOK || decode[struct{ Data adminOperation }](t, rec).Data.ID != execution.ID || administrationWriteCount(gh) != writes {
				t.Fatalf("terminal confirmation replay = %d %s", rec.Code, rec.Body)
			}
			cancelled := h.do("POST", administrationOperations+"/"+execution.ID+"/cancel", alice, nil, map[string]string{"Origin": appOrigin})
			terminal := decode[struct{ Data adminOperation }](t, cancelled).Data
			if cancelled.Code != http.StatusOK || terminal.Status != "completed" || terminal.CancelRequestedAt != nil {
				t.Fatalf("completed cancellation replay = %d %s", cancelled.Code, cancelled.Body)
			}
			if got := readAdministration(t, h, alice, plan.ID); got.Status != "ready" || got.PlanOf != nil {
				t.Fatalf("confirmation mutated plan = %+v", got)
			}
			var itemCount, plannedCount, confirmedCount int
			if err := h.pool.QueryRow(t.Context(), `SELECT
				count(*) FILTER (WHERE action = 'organization.administration_item'),
				count(*) FILTER (WHERE action = 'organization.administration_planned'),
				count(*) FILTER (WHERE action = 'organization.administration_confirmed')
				FROM audit_events WHERE installation_id = 10`).Scan(&itemCount, &plannedCount, &confirmedCount); err != nil || itemCount != 1 || plannedCount != 1 || confirmedCount != 1 {
				t.Fatalf("lifecycle audits = %d/%d/%d (%v)", itemCount, plannedCount, confirmedCount, err)
			}
		})
	}
}

func TestAdministrationConfirmationRequiresReadyLiveExactActorAndCurrentSession(t *testing.T) {
	h, gh := newAdminHarness(t)
	alice := h.seedActor(1, "alice", "token-alice")
	second := h.addSession(h.userID(1), "token-alice-second")
	carol := h.seedActor(3, "carol", "token-carol")
	gh.set(func(f *adminGitHub) {
		f.roles["token-alice"], f.roles["token-alice-second"], f.roles["token-carol"] = "admin", "admin", "admin"
	})
	plan := submitAdministration(t, h, alice, `{"kind":"invite","mode":"plan","targets":[{"kind":"login","login":"new-user"}]}`, 1)
	path := administrationOperations + "/" + plan.ID + "/execute"
	headers := adminHeaders("00000000-0000-4000-8000-000000000002")
	if rec := h.do("POST", path, alice, nil, headers); rec.Code != http.StatusConflict || decode[adminError](t, rec).Error.Code != "plan_not_ready" {
		t.Fatalf("queued plan confirmation = %d %s", rec.Code, rec.Body)
	}
	h.runAdministration(gh, plan.ID)
	if rec := h.do("POST", path, alice, nil, adminHeaders("00000000-0000-4000-8000-000000000001")); rec.Code != http.StatusConflict || decode[adminError](t, rec).Error.Code != "idempotency_conflict" {
		t.Fatalf("confirmation key already bound to plan = %d %s", rec.Code, rec.Body)
	}
	for _, method := range []string{"execute", "cancel"} {
		if rec := h.do("POST", administrationOperations+"/"+plan.ID+"/"+method, carol, nil, headers); rec.Code != http.StatusNotFound {
			t.Fatalf("other actor %s = %d %s", method, rec.Code, rec.Body)
		}
	}
	for _, body := range [][]byte{[]byte(`{}`), []byte(" "), []byte(`null`)} {
		for _, endpoint := range []string{path, administrationOperations + "/" + plan.ID + "/cancel"} {
			if rec := h.do("POST", endpoint, alice, body, headers); rec.Code != http.StatusBadRequest || decode[adminError](t, rec).Error.Code != "invalid_request" {
				t.Fatalf("unexpected body = %d %s", rec.Code, rec.Body)
			}
		}
	}
	for _, endpoint := range []string{path, administrationOperations + "/" + plan.ID + "/cancel"} {
		if rec := h.do("POST", endpoint+"?extra=1", alice, nil, headers); rec.Code != http.StatusBadRequest {
			t.Fatalf("unexpected query = %d %s", rec.Code, rec.Body)
		}
	}
	if rec := h.do("POST", path, alice, nil, map[string]string{"Origin": appOrigin}); rec.Code != http.StatusBadRequest || decode[adminError](t, rec).Error.Code != "invalid_idempotency_key" {
		t.Fatalf("confirmation without key = %d %s", rec.Code, rec.Body)
	}
	gh.set(func(f *adminGitHub) { f.roles["token-alice"] = "member" })
	if rec := h.do("POST", path, alice, nil, headers); rec.Code != http.StatusForbidden {
		t.Fatalf("lost owner = %d %s", rec.Code, rec.Body)
	}
	gh.set(func(f *adminGitHub) { f.roles["token-alice"] = "admin" })
	h.exec(`DELETE FROM user_installations WHERE user_id = $1`, h.userID(1))
	if rec := h.do("POST", path, alice, nil, headers); rec.Code != http.StatusNotFound {
		t.Fatalf("lost grant = %d %s", rec.Code, rec.Body)
	}
	h.exec(`INSERT INTO user_installations (user_id, installation_id) VALUES ($1,10)`, h.userID(1))
	h.seedTenant(4, "globex", 200, 20)
	h.exec(`UPDATE installations SET account_id = 200 WHERE github_id = 10`)
	if rec := h.do("POST", path, alice, nil, headers); rec.Code != http.StatusNotFound {
		t.Fatalf("changed organization account = %d %s", rec.Code, rec.Body)
	}
	h.exec(`UPDATE installations SET account_id = 100 WHERE github_id = 10`)
	h.exec(`UPDATE sessions SET expires_at = now() - interval '1 second' WHERE id_hash = $1`, secure.Hash(alice))
	if rec := h.do("POST", path, alice, nil, headers); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expired original session = %d %s", rec.Code, rec.Body)
	}
	h.exec(`UPDATE sessions SET expires_at = now() + interval '1 hour' WHERE id_hash = $1`, secure.Hash(alice))
	h.exec(`UPDATE administration_operations SET plan_expires_at = now() - interval '1 second' WHERE id = $1`, plan.ID)
	if rec := h.do("POST", path, alice, nil, headers); rec.Code != http.StatusConflict || decode[adminError](t, rec).Error.Code != "plan_expired" {
		t.Fatalf("expired plan = %d %s", rec.Code, rec.Body)
	}
	h.exec(`UPDATE administration_operations SET plan_expires_at = now() + interval '1 hour' WHERE id = $1`, plan.ID)
	rec := h.do("POST", path, second, nil, headers)
	execution := decode[struct{ Data adminOperation }](t, rec).Data
	if rec.Code != http.StatusAccepted {
		t.Fatalf("current-session confirmation = %d %s", rec.Code, rec.Body)
	}
	var bound []byte
	if err := h.pool.QueryRow(t.Context(), `SELECT session_hash FROM administration_operations WHERE id = $1`, execution.ID).Scan(&bound); err != nil || string(bound) != string(secure.Hash(second)) {
		t.Fatalf("confirmation session binding = %x (%v)", bound, err)
	}
	h.exec(`DELETE FROM sessions WHERE id_hash = $1`, secure.Hash(alice))
	h.exec(`UPDATE administration_operations SET plan_expires_at = now() - interval '1 second' WHERE id = $1`, plan.ID)
	if rec := h.do("POST", path, second, nil, headers); rec.Code != http.StatusAccepted || decode[struct{ Data adminOperation }](t, rec).Data.ID != execution.ID {
		t.Fatalf("confirmed expired-plan replay = %d %s", rec.Code, rec.Body)
	}
	h.runAdministration(gh, execution.ID)
	if got := readAdministration(t, h, second, execution.ID); got.Status != "completed" || got.Results[0].Status != "invited" {
		t.Fatalf("execution used stale session = %+v", got)
	}
	var jobs, confirms int
	if err := h.pool.QueryRow(t.Context(), `SELECT
		(SELECT count(*) FROM river_job WHERE kind = 'administer_organization'),
		(SELECT count(*) FROM audit_events WHERE action = 'organization.administration_confirmed')`).Scan(&jobs, &confirms); err != nil || jobs != 2 || confirms != 1 {
		t.Fatalf("confirmation idempotency = jobs %d audits %d (%v)", jobs, confirms, err)
	}
}

func TestAdministrationCancelQueuedReadyAndBetweenTargets(t *testing.T) {
	for _, stage := range []string{"queued execution", "queued plan", "planning plan", "ready plan", "running execution"} {
		t.Run(stage, func(t *testing.T) {
			h, gh := newAdminHarness(t)
			alice := h.seedActor(1, "alice", "token-alice")
			gh.set(func(f *adminGitHub) { f.roles["token-alice"] = "admin" })
			mode := "execute"
			if strings.Contains(stage, "plan") {
				mode = "plan"
			}
			op := submitAdministration(t, h, alice, `{"kind":"invite","mode":"`+mode+`","targets":[{"kind":"login","login":"new-first"},{"kind":"login","login":"new-second"}]}`, 1)
			cancel := func() {
				t.Helper()
				rec := h.do("POST", administrationOperations+"/"+op.ID+"/cancel", alice, nil, map[string]string{"Origin": appOrigin})
				if rec.Code != http.StatusOK || decode[struct{ Data adminOperation }](t, rec).Data.CancelRequestedAt == nil {
					t.Fatalf("cancel = %d %s", rec.Code, rec.Body)
				}
			}
			if stage == "ready plan" {
				h.runAdministration(gh, op.ID)
			}
			if stage == "planning plan" {
				h.exec(`UPDATE administration_operations SET status = 'planning', started_at = now() WHERE id = $1`, op.ID)
			}
			if stage == "running execution" {
				gh.set(func(f *adminGitHub) { f.onWrite = func(string) { cancel() } })
				h.runAdministration(gh, op.ID)
			} else {
				cancel()
				h.runAdministration(gh, op.ID)
			}
			cancel()
			got := readAdministration(t, h, alice, op.ID)
			if got.Status != "interrupted" || got.CompletedAt == nil {
				t.Fatalf("cancelled receipt = %+v", got)
			}
			wantWrites := 0
			if stage == "running execution" {
				wantWrites = 1
				if got.Results[0].Status != "invited" || got.Results[1].Status != "not_attempted" {
					t.Fatalf("cancel preserved completed target = %+v", got.Results)
				}
			}
			if administrationWriteCount(gh) != wantWrites {
				t.Fatalf("writes after cancel = %d", administrationWriteCount(gh))
			}
			var cancelled, items int
			if err := h.pool.QueryRow(t.Context(), `SELECT count(*) FILTER (WHERE action = 'organization.administration_cancelled'), count(*) FILTER (WHERE action = 'organization.administration_item') FROM audit_events WHERE installation_id = 10`).Scan(&cancelled, &items); err != nil || cancelled != 1 || items != 2 {
				t.Fatalf("cancel audits = %d item audits %d (%v)", cancelled, items, err)
			}
		})
	}
}

func TestAdministrationOldOperationRoutesAreRemoved(t *testing.T) {
	h, _ := newAdminHarness(t)
	for _, tc := range []struct{ method, path string }{
		{"GET", "/v1/organizations/acme/administration/operations"},
		{"POST", "/v1/organizations/acme/administration/operations"},
		{"GET", "/v1/organizations/acme/administration/operations/" + strings.Repeat("a", 43)},
	} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		req.Header.Set("Origin", appOrigin)
		rec := httptest.NewRecorder()
		h.srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("removed route %s %s = %d", tc.method, tc.path, rec.Code)
		}
	}
}

func TestAdministrationConfirmAuditFailureRollsBackJobAndExecution(t *testing.T) {
	h, gh := newAdminHarness(t)
	alice := h.seedActor(1, "alice", "token-alice")
	gh.set(func(f *adminGitHub) { f.roles["token-alice"] = "admin" })
	plan := submitAdministration(t, h, alice, `{"kind":"invite","mode":"plan","targets":[{"kind":"login","login":"new-user"}]}`, 1)
	h.runAdministration(gh, plan.ID)
	h.exec(`ALTER TABLE audit_events ADD CONSTRAINT reject_confirmation CHECK (action <> 'organization.administration_confirmed') NOT VALID`)
	rec := h.do("POST", administrationOperations+"/"+plan.ID+"/execute", alice, nil, adminHeaders("00000000-0000-4000-8000-000000000002"))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("audit failure = %d %s", rec.Code, rec.Body)
	}
	var operations, jobs int
	if err := h.pool.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM administration_operations), (SELECT count(*) FROM river_job WHERE kind = 'administer_organization')`).Scan(&operations, &jobs); err != nil || operations != 1 || jobs != 1 {
		t.Fatalf("confirmation rollback operations/jobs = %d/%d (%v)", operations, jobs, err)
	}
}

func TestAdministrationExecutionFailuresAreDurableAndNeverReplayed(t *testing.T) {
	for _, tc := range []struct {
		name, body, status, code string
		writes                   int
		configure                func(*adminGitHub)
	}{
		{"stable self removal", `{"kind":"member_removal","mode":"execute","targets":[{"kind":"login","login":"renamed-alice"}]}`, "completed", "self_removal_forbidden", 0, nil},
		{"team name conflict", `{"kind":"team_create","mode":"execute","targets":[],"payload":{"name":"Team 1","privacy":"closed"}}`, "completed", "team_conflict", 0, nil},
		{"uncertain external write", `{"kind":"invite","mode":"execute","targets":[{"kind":"login","login":"new-first"},{"kind":"login","login":"new-second"}]}`, "interrupted", "outcome_unknown", 1, func(f *adminGitHub) { f.writeStatus = http.StatusServiceUnavailable }},
		{"owner lost between targets", `{"kind":"invite","mode":"execute","targets":[{"kind":"login","login":"new-first"},{"kind":"login","login":"new-second"}]}`, "interrupted", "invitation_sent", 1, func(f *adminGitHub) {
			f.onWrite = func(string) { f.set(func(f *adminGitHub) { f.roles["token-alice"] = "member" }) }
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, gh := newAdminHarness(t)
			alice := h.seedActor(1, "alice", "token-alice")
			gh.set(func(f *adminGitHub) {
				f.roles["token-alice"] = "admin"
				if tc.configure != nil {
					tc.configure(f)
				}
			})
			op := submitAdministration(t, h, alice, tc.body, 1)
			h.runAdministration(gh, op.ID)
			gh.set(func(f *adminGitHub) { f.roles["token-alice"] = "admin"; f.onWrite = nil })
			first := readAdministration(t, h, alice, op.ID)
			if first.Status != tc.status || first.Results[0].Code == nil || *first.Results[0].Code != tc.code {
				t.Fatalf("durable result = %+v", first)
			}
			h.runAdministration(gh, op.ID)
			replay := h.do("POST", administrationOperations, alice, []byte(tc.body), adminHeaders("00000000-0000-4000-8000-000000000001"))
			if replay.Code != http.StatusOK || decode[struct{ Data adminOperation }](t, replay).Data.ID != op.ID || administrationWriteCount(gh) != tc.writes {
				t.Fatalf("terminal failure replay = %d %s, writes %d", replay.Code, replay.Body, administrationWriteCount(gh))
			}
			var items, completed int
			if err := h.pool.QueryRow(t.Context(), `SELECT count(*) FILTER (WHERE action = 'organization.administration_item'), count(*) FILTER (WHERE action = 'organization.administration_completed') FROM audit_events WHERE installation_id = 10`).Scan(&items, &completed); err != nil || items != op.TargetCount || completed != 1 {
				t.Fatalf("terminal audits = items %d completion %d (%v)", items, completed, err)
			}
		})
	}
}

func TestAdministrationHistoricalLoginReceiptUsesTypedIdentity(t *testing.T) {
	h, gh := newAdminHarness(t)
	alice := h.seedActor(1, "alice", "token-alice")
	gh.set(func(f *adminGitHub) { f.roles["token-alice"] = "admin" })
	op := submitAdministration(t, h, alice, `{"kind":"invite","mode":"execute","targets":[{"kind":"login","login":"Octo-Cat"}]}`, 1)
	h.exec(`UPDATE administration_targets SET target_ref = NULL WHERE operation_id = $1`, op.ID)
	got := readAdministration(t, h, alice, op.ID)
	if len(got.Results) != 1 || got.Results[0].TargetKind != "login" || got.Results[0].TargetRef != "octo-cat" || got.Results[0].Login == nil || *got.Results[0].Login != "Octo-Cat" {
		t.Fatalf("historical typed receipt = %+v", got)
	}
}

func TestAdministrationUncommittedExternalWriteBecomesUnknownWithoutReplay(t *testing.T) {
	h, gh := newAdminHarness(t)
	alice := h.seedActor(1, "alice", "token-alice")
	gh.set(func(f *adminGitHub) { f.roles["token-alice"] = "admin" })
	op := submitAdministration(t, h, alice, `{"kind":"invite","mode":"execute","targets":[{"kind":"login","login":"new-first"},{"kind":"login","login":"new-second"}]}`, 1)
	gh.set(func(f *adminGitHub) {
		f.onWrite = func(string) {
			h.exec(`ALTER TABLE audit_events ADD CONSTRAINT reject_target_ack CHECK (action <> 'organization.administration_item') NOT VALID`)
		}
	})
	if err := h.administrationWork(gh, op.ID); err == nil {
		t.Fatal("failed durable acknowledgment unexpectedly succeeded")
	}
	gh.set(func(f *adminGitHub) { f.onWrite = nil })
	h.exec(`ALTER TABLE audit_events DROP CONSTRAINT reject_target_ack`)
	h.runAdministration(gh, op.ID)
	got := readAdministration(t, h, alice, op.ID)
	if got.Status != "interrupted" || got.Results[0].Status != "unknown" || got.Results[1].Status != "not_attempted" || administrationWriteCount(gh) != 1 {
		t.Fatalf("uncommitted external write = %+v, writes %d", got, administrationWriteCount(gh))
	}
	h.runAdministration(gh, op.ID)
	var items, completed, followups int
	if err := h.pool.QueryRow(t.Context(), `SELECT
		(SELECT count(*) FROM audit_events WHERE action = 'organization.administration_item'),
		(SELECT count(*) FROM audit_events WHERE action = 'organization.administration_completed'),
		(SELECT count(*) FROM river_job WHERE kind = 'sync_people')`).Scan(&items, &completed, &followups); err != nil || items != 2 || completed != 1 || followups != 0 || administrationWriteCount(gh) != 1 {
		t.Fatalf("unknown finalization audits/followups = %d/%d/%d (%v)", items, completed, followups, err)
	}
}
