package admission

import (
	"net/http"

	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
)

// Concurrency is one bound shared by every handler it wraps.
type Concurrency struct{ slots chan struct{} }

// NewConcurrency allows at most n calls at once across all handlers wrapped by the result.
func NewConcurrency(n int) *Concurrency { return &Concurrency{slots: make(chan struct{}, n)} }

// Limit rejects a call that finds no free slot at once with 503 instead of queueing,
// so a few stalled callers cannot build up a backlog.
func (c *Concurrency) Limit(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		select {
		case c.slots <- struct{}{}:
			defer func() { <-c.slots }()
			next(w, r)
		default:
			response.Error(w, r, http.StatusServiceUnavailable, "busy", "too many concurrent requests; try again")
		}
	}
}

// LimitConcurrent bounds concurrent calls of one handler, as Concurrency.Limit does.
func LimitConcurrent(n int, next http.HandlerFunc) http.HandlerFunc {
	return NewConcurrency(n).Limit(next)
}
