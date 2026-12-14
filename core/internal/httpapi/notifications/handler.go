// Package notifications serves the inbox, notification preferences, Web Push subscriptions, and
// operator announcements.
package notifications

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/middleware/admission"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
	storenotifications "github.com/upayanmazumder/gitorgasm/core/internal/store/notifications"
)

// maxBody bounds every request body; a full preference set with 200 organizations fits.
const maxBody = 64 << 10

// Test notifications per user and window.
const (
	TestLimit  = 3
	TestWindow = time.Hour
)

// Handler serves /v1/notifications and /v1/announcements.
type Handler struct {
	Pool          *pgxpool.Pool
	Jobs          *river.Client[pgx.Tx]
	Notifications *storenotifications.System // system-pool operations
	// VAPIDPublicKey is empty when Web Push is not configured.
	VAPIDPublicKey string
	AdminGitHubIDs []int64
	Tests          *admission.WindowLimiter
	Log            *slog.Logger
	Now            func() time.Time
}

func (h *Handler) pushEnabled(w http.ResponseWriter, r *http.Request) bool {
	if h.VAPIDPublicKey == "" {
		response.Error(w, r, http.StatusServiceUnavailable, "push_not_configured", "Web Push is not configured on this deployment")
		return false
	}
	return true
}

// decode reads one JSON object with no unknown fields into v.
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		response.Error(w, r, http.StatusUnsupportedMediaType, "invalid_request", "the request must use application/json")
		return false
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			response.Error(w, r, http.StatusRequestEntityTooLarge, "request_too_large", "the request body must not exceed 64 KiB")
		} else {
			response.Error(w, r, http.StatusBadRequest, "invalid_request", "the request body could not be read")
		}
		return false
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil || dec.More() {
		response.Error(w, r, http.StatusBadRequest, "invalid_request", "the request body is not valid JSON for this operation")
		return false
	}
	return true
}
