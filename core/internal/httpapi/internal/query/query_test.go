package query

import (
	"errors"
	"strings"
	"testing"
)

func TestAllowed(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, raw string
		want      error
	}{
		{"empty", "", nil},
		{"known", "page=2&q=a", nil},
		{"unknown key", "page=2&x=1", ErrUnknown},
		{"repeated key", "page=1&page=2", ErrUnknown},
		{"bad escape", "q=%zz", ErrMalformed},
		{"too long", "q=" + strings.Repeat("a", MaxLength), ErrMalformed},
	} {
		if _, err := Allowed(tc.raw, "page", "q"); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", tc.name, err, tc.want)
		}
	}
}

func TestSearch(t *testing.T) {
	t.Parallel()
	if got, err := Search("  héllo  "); err != nil || got != "héllo" {
		t.Fatalf("Search = %q, %v", got, err)
	}
	for _, raw := range []string{"a\x00b", "\xff", strings.Repeat("é", MaxSearch+1)} {
		if _, err := Search(raw); !errors.Is(err, ErrSearch) {
			t.Errorf("Search(%q) err = %v", raw, err)
		}
	}
	if _, err := Search(strings.Repeat("é", MaxSearch)); err != nil {
		t.Fatalf("Search at the limit: %v", err)
	}
}
