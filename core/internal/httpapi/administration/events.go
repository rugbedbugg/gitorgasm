package administration

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"time"

	"github.com/jackc/pgx/v5"

	domain "github.com/upayanmazumder/gitorgasm/core/internal/administration"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	adminstore "github.com/upayanmazumder/gitorgasm/core/internal/store/administration"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
)

type receiptEventTiming struct {
	poll, heartbeat, recheck, lifetime, write time.Duration
}

var receiptEventsTiming = receiptEventTiming{
	poll: time.Second, heartbeat: 15 * time.Second, recheck: 15 * time.Second,
	lifetime: 15 * time.Minute, write: 15 * time.Second,
}

// Events sends current snapshots, not a replay log; Last-Event-ID has no meaning here.
func (h *Handler) Events(w http.ResponseWriter, r *http.Request, u *identity.SessionUser) {
	if !validateQuery(w, r) {
		return
	}
	id := r.PathValue("id")
	if !operationIDPattern.MatchString(id) {
		response.Error(w, r, http.StatusNotFound, "operation_not_found", "operation not found")
		return
	}
	ctx, cancel := streamContext(r.Context(), h.Draining, receiptEventsTiming.lifetime)
	defer cancel()
	r = r.WithContext(ctx)
	access := h.authorize(w, r, u, true)
	if access == nil {
		return
	}
	load := func(ctx context.Context) (adminstore.Operation, error) {
		var operation adminstore.Operation
		err := store.WithInstallation(ctx, h.Pool, u.UserID, access.InstallationID, func(tx pgx.Tx) error {
			var err error
			operation, err = adminstore.GetOperation(ctx, tx, u.UserID, access.InstallationID, id)
			return err
		})
		return operation, err
	}
	initial, err := load(ctx)
	if errors.Is(err, store.ErrNotFound) {
		response.Error(w, r, http.StatusNotFound, "operation_not_found", "operation not found")
		return
	}
	if err != nil {
		response.InternalError(h.Log, w, r, errors.New("administration receipt lookup failed"))
		return
	}
	controller := http.NewResponseController(w)
	// Override only this response's ordinary server write timeout, never the server's defaults.
	if err := controller.SetWriteDeadline(time.Time{}); err != nil {
		response.InternalError(h.Log, w, r, errors.New("administration stream unavailable"))
		return
	}
	authorizer := domain.Authorizer{
		Pool: h.Pool, GitHub: h.GitHub, Keyring: h.Keyring,
		TokenRefreshSkew: h.TokenRefreshSkew, Now: h.Now,
	}
	check := func(ctx context.Context) bool {
		current, err := authorizer.Check(ctx, u.UserID, u.SessionHash, access.Organization)
		return err == nil && current.CanManage && current.InstallationID == access.InstallationID &&
			current.AccountID == access.AccountID && current.Actor.GitHubID == access.Actor.GitHubID
	}
	streamReceipt(ctx, w, initial, load, check, receiptEventsTiming)
}

// streamContext ends a receipt stream at its lifetime or when the server starts draining, because
// http.Server.Shutdown waits for open streams and never cancels them itself.
func streamContext(parent, draining context.Context, lifetime time.Duration) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(parent, lifetime)
	if draining == nil {
		return ctx, cancel
	}
	stop := context.AfterFunc(draining, cancel)
	return ctx, func() {
		stop()
		cancel()
	}
}

// All receipt and authorization queries finish before the loop waits or writes to the client.
func streamReceipt(ctx context.Context, w http.ResponseWriter, initial adminstore.Operation,
	load func(context.Context) (adminstore.Operation, error), check func(context.Context) bool, timing receiptEventTiming,
) {
	controller := http.NewResponseController(w)
	write := func(prefix string, data []byte) bool {
		deadline := time.Now().Add(timing.write)
		if expires, ok := ctx.Deadline(); ok && expires.Before(deadline) {
			deadline = expires
		}
		if ctx.Err() != nil || controller.SetWriteDeadline(deadline) != nil {
			return false
		}
		if _, err := io.WriteString(w, prefix); err != nil {
			return false
		}
		if data != nil {
			if _, err := w.Write(data); err != nil {
				return false
			}
		}
		if _, err := io.WriteString(w, "\n\n"); err != nil {
			return false
		}
		if err := controller.Flush(); err != nil {
			return false
		}
		// An idle heartbeat interval must not inherit the preceding frame's deadline.
		return controller.SetWriteDeadline(time.Time{}) == nil
	}
	receipt := func(operation adminstore.Operation) bool {
		data, err := json.Marshal(operation)
		if err != nil {
			return false
		}
		return write("event: receipt\ndata: ", data)
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	if !receipt(initial) {
		return
	}
	last := initial
	terminal := func(status string) bool {
		return status == "ready" || status == "completed" || status == "interrupted"
	}
	if terminal(last.Status) {
		write("event: end\ndata: {}", nil)
		return
	}
	nextCheck := time.Now().Add(timing.recheck)
	poll := time.NewTicker(timing.poll)
	defer poll.Stop()
	heartbeat := time.NewTicker(timing.heartbeat)
	defer heartbeat.Stop()
	recheck := time.NewTicker(timing.recheck)
	defer recheck.Stop()
	for {
		var pollReceipt, sendHeartbeat bool
		select {
		case <-ctx.Done():
			return
		case <-poll.C:
			pollReceipt = true
		case <-heartbeat.C:
			sendHeartbeat = true
		case <-recheck.C:
		}
		if ctx.Err() != nil {
			return
		}
		// Check before any due frame even if the heartbeat and authorization ticks coincide.
		if !time.Now().Before(nextCheck) {
			if !check(ctx) {
				return
			}
			nextCheck = nextCheck.Add(timing.recheck)
		}
		if sendHeartbeat && !write(": heartbeat", nil) {
			return
		}
		if !pollReceipt {
			continue
		}
		current, err := load(ctx)
		if err != nil {
			return
		}
		// Compare the DTO itself so unchanged polls neither serialize nor send JSON.
		if reflect.DeepEqual(last, current) {
			continue
		}
		if !receipt(current) {
			return
		}
		last = current
		if terminal(last.Status) {
			write("event: end\ndata: {}", nil)
			return
		}
	}
}
