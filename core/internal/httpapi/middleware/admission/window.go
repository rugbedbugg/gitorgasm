package admission

import (
	"slices"
	"sync"
	"time"
)

// WindowLimiter allows at most limit events per key within a sliding window. State is
// in-process, so with N API replicas the effective ceiling is N times the limit.
type WindowLimiter struct {
	limit  int
	window time.Duration
	now    func() time.Time
	mu     sync.Mutex
	events map[string][]time.Time
	// lastSweep limits the scan for fully expired keys to once per window, so a request
	// does not walk every key; expired keys live at most two windows.
	lastSweep time.Time
}

// NewWindowLimiter allows limit events per key in each window; now is the clock, injectable for tests.
func NewWindowLimiter(limit int, window time.Duration, now func() time.Time) *WindowLimiter {
	return &WindowLimiter{limit: limit, window: window, now: now, events: map[string][]time.Time{}}
}

// Allow records one event for key. When refused, retryAfter is the wait until a slot frees.
func (l *WindowLimiter) Allow(key string) (ok bool, retryAfter time.Duration) {
	_, ok, retryAfter = l.Reserve(key)
	return ok, retryAfter
}

// Reserve records one event for key like Allow and returns the event's timestamp, which
// RefundAt accepts to remove exactly this event.
func (l *WindowLimiter) Reserve(key string) (at time.Time, ok bool, retryAfter time.Duration) {
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Sub(l.lastSweep) >= l.window {
		l.lastSweep = now
		for k, times := range l.events { // Bounds memory: drop keys whose events all expired.
			if len(times) == 0 || now.Sub(times[len(times)-1]) >= l.window {
				delete(l.events, k)
			}
		}
	}
	times := l.events[key]
	for len(times) > 0 && now.Sub(times[0]) >= l.window {
		times = times[1:]
	}
	if len(times) >= l.limit {
		l.events[key] = times
		return time.Time{}, false, l.window - now.Sub(times[0])
	}
	l.events[key] = append(times, now)
	return now, true, 0
}

// RefundAt removes the event Reserve recorded at at. It does nothing once that event has
// left the window, so a later event's charge is never removed in its place.
func (l *WindowLimiter) RefundAt(key string, at time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	times := l.events[key]
	for i, t := range slices.Backward(times) {
		if t.Equal(at) {
			l.events[key] = append(times[:i], times[i+1:]...)
			return
		}
	}
}

// Refund removes the most recent event for key, e.g. after a failed upstream call that
// did not spend shared quota.
func (l *WindowLimiter) Refund(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if times := l.events[key]; len(times) > 0 {
		l.events[key] = times[:len(times)-1]
	}
}

// TTLCache holds values for a fixed duration, with a hard entry bound.
type TTLCache[V any] struct {
	ttl     time.Duration
	max     int
	now     func() time.Time
	mu      sync.Mutex
	entries map[string]ttlEntry[V]
}

type ttlEntry[V any] struct {
	value   V
	expires time.Time
}

// NewTTLCache keeps at most max entries, each for ttl; now is the clock, injectable for tests.
func NewTTLCache[V any](ttl time.Duration, max int, now func() time.Time) *TTLCache[V] {
	return &TTLCache[V]{ttl: ttl, max: max, now: now, entries: map[string]ttlEntry[V]{}}
}

// Get returns the value for key if it has not expired, and drops it if it has.
func (c *TTLCache[V]) Get(key string) (V, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[key]
	if !ok || !c.now().Before(e.expires) {
		delete(c.entries, key)
		var zero V
		return zero, false
	}
	return e.value, true
}

// Set stores value for key until the TTL passes; when full it drops expired entries, then arbitrary ones.
func (c *TTLCache[V]) Set(key string, value V) {
	now := c.now()
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.entries) >= c.max {
		for k, e := range c.entries {
			if !now.Before(e.expires) {
				delete(c.entries, k)
			}
		}
		for k := range c.entries { // Still full: evict arbitrary entries; the cache is only an optimization.
			if len(c.entries) < c.max {
				break
			}
			delete(c.entries, k)
		}
	}
	c.entries[key] = ttlEntry[V]{value, now.Add(c.ttl)}
}
