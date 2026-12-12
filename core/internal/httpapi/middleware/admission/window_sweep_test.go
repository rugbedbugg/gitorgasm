package admission

import (
	"strconv"
	"testing"
	"time"
)

func TestWindowLimiterDropsExpiredKeysWithoutScanningEachRequest(t *testing.T) {
	now := time.Unix(1000, 0)
	l := NewWindowLimiter(1, time.Minute, func() time.Time { return now })
	for i := range 1000 {
		l.Allow(strconv.Itoa(i))
	}
	now = now.Add(30 * time.Second)
	l.Allow("late")
	if len(l.events) != 1001 {
		t.Fatalf("keys = %d, want no sweep inside the window", len(l.events))
	}
	now = now.Add(time.Minute)
	if ok, _ := l.Allow("0"); !ok {
		t.Fatal("expired key still limited")
	}
	if len(l.events) != 1 {
		t.Fatalf("keys = %d after a window, want 1", len(l.events))
	}
}
