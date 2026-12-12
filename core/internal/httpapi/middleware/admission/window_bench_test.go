package admission

import (
	"strconv"
	"testing"
	"time"
)

func BenchmarkWindowLimiterReserve(b *testing.B) {
	now := time.Unix(1_700_000_000, 0)
	l := NewWindowLimiter(5, time.Hour, func() time.Time { return now })
	for i := range 10_000 {
		l.Allow(strconv.Itoa(i))
	}
	b.ReportAllocs()
	i := 0
	for b.Loop() {
		l.Allow(strconv.Itoa(i % 10_000))
		i++
	}
}
