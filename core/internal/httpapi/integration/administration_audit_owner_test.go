package integration_test

import (
	"net/http"
	"testing"
)

// The database lets any granted member's session read the tenant's audit rows, so the owner rule
// is enforced only by the live GitHub role check in the handler. This test pins that boundary.
func TestAdministrationAuditIsOwnerOnlyByLiveRole(t *testing.T) {
	h, gh := newAdminHarness(t)
	owner := h.seedActor(1, "owner", "token-owner")
	member := h.seedActor(2, "member", "token-member")
	gh.set(func(f *adminGitHub) { f.roles["token-owner"], f.roles["token-member"] = "admin", "member" })
	h.exec(`INSERT INTO audit_events (installation_id, action, metadata) VALUES (10, 'organization.administration_requested', '{}')`)
	const path = "/v1/organizations/acme/administration/audit"
	if rec := h.do("GET", path, owner, nil, nil); rec.Code != http.StatusOK {
		t.Fatalf("owner audit = %d %s", rec.Code, rec.Body)
	}
	if rec := h.do("GET", path, member, nil, nil); rec.Code != http.StatusForbidden || decode[adminError](t, rec).Error.Code != "not_owner" {
		t.Fatalf("member audit = %d %s, want 403 not_owner", rec.Code, rec.Body)
	}
	gh.set(func(f *adminGitHub) { f.roles["token-owner"] = "member" })
	if rec := h.do("GET", path, owner, nil, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("demoted owner audit = %d %s, want 403", rec.Code, rec.Body)
	}
	gh.set(func(f *adminGitHub) { f.roles["token-owner"] = "admin" })
	h.exec(`DELETE FROM user_installations WHERE user_id = $1`, h.userID(1))
	if rec := h.do("GET", path, owner, nil, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("owner without grant = %d %s, want 404", rec.Code, rec.Body)
	}
}
