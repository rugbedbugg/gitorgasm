package scores

import (
	"testing"
	"time"
)

func instant(s string) *time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return &t
}

// TestResolvePeriod keeps the Go bounds in step with scoring/src/query/period.rs.
func TestResolvePeriod(t *testing.T) {
	const asOf = "2026-12-04T15:30:00Z" // a Friday
	preset := func(name string) scoreQuery {
		return scoreQuery{"period": map[string]any{"kind": "preset", "preset": name, "as_of": asOf}}
	}
	for _, tc := range []struct {
		name       string
		query      scoreQuery
		start, end *time.Time
		invalid    bool
	}{
		{name: "no period", query: scoreQuery{}},
		{name: "all", query: scoreQuery{"period": map[string]any{"kind": "all"}}},
		{name: "last 7 days", query: preset("last7_days"), start: instant("2026-11-27T15:30:00Z"), end: instant(asOf)},
		{name: "last 30 days", query: preset("last30_days"), start: instant("2026-11-04T15:30:00Z"), end: instant(asOf)},
		{name: "last 90 days", query: preset("last90_days"), start: instant("2026-09-05T15:30:00Z"), end: instant(asOf)},
		{name: "last 365 days", query: preset("last365_days"), start: instant("2025-12-04T15:30:00Z"), end: instant(asOf)},
		{name: "today", query: preset("today"), start: instant("2026-12-04T00:00:00Z"), end: instant(asOf)},
		{name: "this week starts Monday", query: preset("this_week"), start: instant("2026-11-30T00:00:00Z"), end: instant(asOf)},
		{name: "this month", query: preset("this_month"), start: instant("2026-12-01T00:00:00Z"), end: instant(asOf)},
		{name: "unknown preset", query: preset("last_year"), invalid: true},
		{name: "empty today", query: scoreQuery{"period": map[string]any{"kind": "preset", "preset": "today", "as_of": "2026-12-04T00:00:00Z"}}, invalid: true},
		{name: "custom", query: scoreQuery{"period": map[string]any{"kind": "custom", "start": "2026-09-01T00:00:00Z", "end": "2026-10-01T00:00:00Z"}}, start: instant("2026-09-01T00:00:00Z"), end: instant("2026-10-01T00:00:00Z")},
		{name: "custom empty", query: scoreQuery{"period": map[string]any{"kind": "custom", "start": "2026-10-01T00:00:00Z", "end": "2026-10-01T00:00:00Z"}}, invalid: true},
		{name: "custom offset", query: scoreQuery{"period": map[string]any{"kind": "custom", "start": "2026-09-01T02:00:00+02:00", "end": "2026-10-01T00:00:00Z"}}, start: instant("2026-09-01T00:00:00Z"), end: instant("2026-10-01T00:00:00Z")},
		{name: "unknown kind", query: scoreQuery{"period": map[string]any{"kind": "rolling"}}, invalid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := resolvePeriod(tc.query)
			if tc.invalid {
				if err == nil {
					t.Fatalf("resolvePeriod = %+v, want error", got)
				}
				return
			}
			if err != nil || !sameInstant(got.Start, tc.start) || !sameInstant(got.End, tc.end) {
				t.Fatalf("resolvePeriod = %+v, %v; want %v..%v", got, err, tc.start, tc.end)
			}
		})
	}
}

func TestDefaultPeriod(t *testing.T) {
	if got := defaultPeriod(nil); got.Start != nil || got.End != nil {
		t.Fatalf("no anchor = %+v", got)
	}
	got := defaultPeriod(instant("2026-12-04T15:30:00Z"))
	if !sameInstant(got.Start, instant("2026-11-04T15:30:00Z")) || !sameInstant(got.End, instant("2026-12-04T15:30:00Z")) {
		t.Fatalf("default period = %+v", got)
	}
}

func sameInstant(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}
