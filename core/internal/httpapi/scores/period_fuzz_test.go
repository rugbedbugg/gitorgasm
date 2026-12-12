package scores

import (
	"testing"
	"time"
)

func FuzzPeriodInstant(f *testing.F) {
	for _, seed := range []string{"2026-01-01T00:00:00Z", "2016-12-31T23:59:60Z", "2026-01-01T00:00:00.5+05:30", "60", "not a time"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, text string) {
		parsed, leap, err := periodInstant(text)
		if err != nil {
			return
		}
		if parsed.Location() != time.UTC {
			t.Fatalf("%q parsed outside UTC", text)
		}
		if leap && len(text) <= 19 {
			t.Fatalf("%q reported a leap second", text)
		}
	})
}
