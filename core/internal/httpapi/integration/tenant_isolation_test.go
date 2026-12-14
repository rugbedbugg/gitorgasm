package integration_test

import (
	"net/http"
	"testing"
)

func TestForeignTenantSessionsCannotReachScoreQueriesOrOperations(t *testing.T) {
	h, gh := newAdminHarness(t)
	alice := h.seedActor(1, "alice", "token-alice")
	outsider := h.seedTenant(3, "globex", 200, 20)
	gh.set(func(f *adminGitHub) { f.roles["token-alice"] = "admin" })
	receipt := submitAdministration(t, h, alice, `{"kind":"invite","mode":"plan","targets":[{"kind":"login","login":"new-user"}]}`, 1)

	before, _, _, _ := gh.snapshot()
	for _, tc := range []struct {
		method, path string
		body         []byte
		headers      map[string]string
	}{
		{"POST", "/v1/organizations/acme/scores/query", []byte(`{"period":{"kind":"preset","preset":"last7_days"}}`), map[string]string{"Origin": appOrigin}},
		{"GET", administrationOperations + "/" + receipt.ID + "/events", nil, nil},
		{"POST", administrationOperations + "/" + receipt.ID + "/execute", nil, adminHeaders("00000000-0000-4000-8000-000000000002")},
		{"POST", administrationOperations + "/" + receipt.ID + "/cancel", nil, map[string]string{"Origin": appOrigin}},
	} {
		rec := h.do(tc.method, tc.path, outsider, tc.body, tc.headers)
		if rec.Code != http.StatusNotFound || decode[adminError](t, rec).Error.Code != "organization_not_found" {
			t.Fatalf("foreign tenant %s %s = %d %s, want 404 organization_not_found", tc.method, tc.path, rec.Code, rec.Body)
		}
	}
	if after, _, _, _ := gh.snapshot(); len(after) != len(before) {
		t.Fatalf("a foreign tenant caused GitHub calls: %q", after[len(before):])
	}
	// The receipt is untouched: its owner still reads it as an unconfirmed plan.
	if op := readAdministration(t, h, alice, receipt.ID); op.ID != receipt.ID || op.Mode != "plan" || op.CancelRequestedAt != nil {
		t.Fatalf("receipt after foreign requests = %+v", op)
	}
}
