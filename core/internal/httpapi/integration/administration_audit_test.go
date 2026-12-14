package integration_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

type administrationAuditEntry struct {
	ID            int64           `json:"id"`
	OccurredAt    time.Time       `json:"occurred_at"`
	ActorUserID   *int64          `json:"actor_user_id"`
	ActorLogin    *string         `json:"actor_login"`
	ActorGitHubID *int64          `json:"actor_github_id"`
	Action        string          `json:"action"`
	Target        *string         `json:"target"`
	Metadata      json.RawMessage `json:"metadata"`
	RequestID     *string         `json:"request_id"`
}

type administrationAuditPage struct {
	Data []administrationAuditEntry `json:"data"`
	Page pageInfo                   `json:"page"`
}

func TestAdministrationAuditIsTenantScopedOrderedAndPaged(t *testing.T) {
	h, gh := newAdminHarness(t)
	alice := h.seedActor(1, "alice", "token-alice")
	h.seedActor(3, "carol", "token-carol")
	h.seedTenant(4, "globex", 200, 20)
	h.exec(`INSERT INTO user_installations (user_id, installation_id) VALUES ($1,20)`, h.userID(1))
	gh.set(func(f *adminGitHub) { f.roles["token-alice"], f.roles["token-carol"] = "admin", "admin" })
	const path = "/v1/organizations/acme/administration/audit"
	// Identical timestamps force the stable ID tie-breaker across every page.
	h.exec(`INSERT INTO audit_events (installation_id, actor_user_id, action, target, occurred_at, metadata)
		SELECT 10, $1, CASE WHEN n % 2 = 0 THEN 'organization.administration_requested' ELSE 'organization.administration_completed' END,
			'administration_operation:fixture', '2026-01-01T00:00:00Z', '{"kind":"team_delete","status":"completed"}'::jsonb
		FROM generate_series(1,105) n`, h.userID(3))
	h.exec(`INSERT INTO audit_events (installation_id, action, metadata) VALUES (20, 'organization.administration_requested', '{"tenant":"other"}'), (NULL, 'organization.administration_requested', '{"tenant":"historical_unscoped"}')`)
	firstRec := h.do("GET", path+"?per_page=50", alice, nil, nil)
	first := decode[administrationAuditPage](t, firstRec)
	if firstRec.Code != http.StatusOK || len(first.Data) != 50 || first.Page != (pageInfo{Page: 1, PerPage: 50, TotalItems: 105, TotalPages: 3}) || first.Data[0].ActorUserID == nil || *first.Data[0].ActorUserID != h.userID(3) ||
		first.Data[0].ActorLogin == nil || *first.Data[0].ActorLogin != "carol" {
		t.Fatalf("owner tenant audit = %d %s", firstRec.Code, firstRec.Body)
	}
	second := decode[administrationAuditPage](t, h.do("GET", path+"?per_page=50&page=2", alice, nil, nil))
	if len(second.Data) != 50 || second.Page.Page != 2 || second.Page.TotalItems != 105 {
		t.Fatalf("audit second page = %+v", second)
	}
	third := decode[administrationAuditPage](t, h.do("GET", path+"?per_page=50&page=3", alice, nil, nil))
	if len(third.Data) != 5 || third.Page.TotalPages != 3 {
		t.Fatalf("audit third page = %+v", third)
	}
	pastEnd := decode[administrationAuditPage](t, h.do("GET", path+"?per_page=50&page=4", alice, nil, nil))
	if len(pastEnd.Data) != 0 || pastEnd.Page != (pageInfo{Page: 4, PerPage: 50, TotalItems: 105, TotalPages: 3}) {
		t.Fatalf("audit past the end = %+v", pastEnd)
	}
	previous := int64(1<<63 - 1)
	for _, entry := range append(append(first.Data, second.Data...), third.Data...) {
		if entry.ID >= previous || strings.Contains(string(entry.Metadata), "tenant") {
			t.Fatalf("unstable/cross-tenant audit = %+v", entry)
		}
		previous = entry.ID
	}
	// Other actors and organizations see their own scope, never this one's rows.
	if rec := h.do("GET", "/v1/organizations/globex/administration/audit", alice, nil, nil); rec.Code != http.StatusOK || decode[administrationAuditPage](t, rec).Page.TotalItems != 1 {
		t.Fatalf("other tenant audit = %d %s", rec.Code, rec.Body)
	}
	filtered := decode[administrationAuditPage](t, h.do("GET", path+"?action=organization.administration_requested&per_page=100", alice, nil, nil))
	if len(filtered.Data) != 52 || filtered.Page.TotalItems != 52 || filtered.Page.TotalPages != 1 {
		t.Fatalf("exact-action audit filter = %+v", filtered)
	}
	for _, entry := range filtered.Data {
		if entry.Action != "organization.administration_requested" {
			t.Fatalf("wrong filtered action = %s", entry.Action)
		}
	}
	for _, query := range []string{"per_page=0", "per_page=101", "per_page=", "limit=10", "action=invalid", "action=a.b&action=c.d", "cursor=e30", "unexpected=1"} {
		if rec := h.do("GET", path+"?"+query, alice, nil, nil); rec.Code != http.StatusBadRequest {
			t.Fatalf("invalid audit query %s = %d %s", query, rec.Code, rec.Body)
		}
	}
	assertInvalidPages(h, path, alice)
	h.exec(`DELETE FROM user_installations WHERE user_id = $1 AND installation_id = 10`, h.userID(1))
	if rec := h.do("GET", path, alice, nil, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("audit revoked grant = %d %s", rec.Code, rec.Body)
	}
	var unchanged int
	if err := h.pool.QueryRow(t.Context(), `SELECT count(*) FROM audit_events`).Scan(&unchanged); err != nil || unchanged != 107 {
		t.Fatalf("audit reads mutated history = %d (%v)", unchanged, err)
	}
}

func TestAdministrationOwnersCanReadDirectoriesWithoutMembersWrite(t *testing.T) {
	h, gh := newAdminHarness(t)
	alice := h.seedActor(1, "alice", "token-alice")
	bob := h.seedActor(2, "bob", "token-bob")
	gh.set(func(f *adminGitHub) {
		f.roles["token-alice"], f.roles["token-bob"], f.members = "admin", "member", "read"
	})
	for _, suffix := range []string{"teams", "members", "invitations", "users?q=octo", "audit"} {
		path := "/v1/organizations/acme/administration/" + suffix
		if rec := h.do("GET", path, alice, nil, nil); rec.Code != http.StatusOK {
			t.Fatalf("read-only owner %s = %d %s", suffix, rec.Code, rec.Body)
		}
		if rec := h.do("GET", path, bob, nil, nil); rec.Code != http.StatusForbidden || decode[adminError](t, rec).Error.Code != "not_owner" {
			t.Fatalf("nonowner directory %s = %d %s", suffix, rec.Code, rec.Body)
		}
	}
	capabilities := decode[capabilities](t, h.do("GET", "/v1/organizations/acme/administration", alice, nil, nil))
	if capabilities.Data.CanManage || capabilities.Data.Reason == nil || *capabilities.Data.Reason != "members_permission_required" {
		t.Fatalf("write capability = %+v", capabilities)
	}
	rec := h.do("POST", administrationOperations, alice, []byte(`{"kind":"invite","mode":"execute","targets":[{"kind":"login","login":"new-user"}]}`), adminHeaders("00000000-0000-4000-8000-000000000001"))
	if rec.Code != http.StatusForbidden || decode[adminError](t, rec).Error.Code != "members_permission_required" || administrationWriteCount(gh) != 0 {
		t.Fatalf("write without Members write = %d %s", rec.Code, rec.Body)
	}
}

func TestAdministrationAuditNamesOnlyActorsGrantedOnTheOrganization(t *testing.T) {
	h, gh := newAdminHarness(t)
	alice := h.seedActor(1, "alice", "token-alice")
	h.seedActor(2, "bob", "token-bob")
	h.seedActor(3, "carol", "token-carol")
	gh.set(func(f *adminGitHub) { f.roles["token-alice"] = "admin" })
	// carol keeps her account but loses the acme grant, so her past actions stay anonymous.
	h.exec(`DELETE FROM user_installations WHERE user_id = $1 AND installation_id = 10`, h.userID(3))
	h.exec(`INSERT INTO audit_events (installation_id, actor_user_id, action, target, metadata)
		VALUES (10, $1, 'installation.sync_requested', 'installation:10', '{}'),
		       (10, $2, 'installation.sync_requested', 'installation:10', '{}'),
		       (10, $3, 'installation.sync_requested', 'installation:10', '{}')`, h.userID(1), h.userID(2), h.userID(3))

	rec := h.do("GET", "/v1/organizations/acme/administration/audit?per_page=10", alice, nil, nil)
	page := decode[administrationAuditPage](t, rec)
	if rec.Code != http.StatusOK || len(page.Data) != 3 {
		t.Fatalf("audit = %d %s", rec.Code, rec.Body)
	}
	got := map[int64]administrationAuditEntry{}
	for _, entry := range page.Data {
		got[*entry.ActorUserID] = entry
	}
	for githubID, login := range map[int64]string{1: "alice", 2: "bob"} {
		entry := got[h.userID(githubID)]
		if entry.ActorLogin == nil || *entry.ActorLogin != login || entry.ActorGitHubID == nil || *entry.ActorGitHubID != githubID {
			t.Fatalf("granted actor %s = %+v", login, entry)
		}
	}
	if carol := got[h.userID(3)]; carol.ActorLogin != nil || carol.ActorGitHubID != nil {
		t.Fatalf("actor without a grant was named: %+v", carol)
	}
}
