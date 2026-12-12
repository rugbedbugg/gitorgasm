package administration

import (
	"strings"
	"testing"
)

func TestDenialMessageMatchesReason(t *testing.T) {
	for code, want := range map[string]string{
		"not_owner":                   "owner access is required",
		"unsupported_account":         "not supported for this account",
		"members_permission_required": "Members write permission",
		"installation_suspended":      "installation is suspended",
	} {
		if got := denialMessage(code); !strings.Contains(got, want) {
			t.Errorf("denialMessage(%q) = %q, want it to mention %q", code, got, want)
		}
	}
}
