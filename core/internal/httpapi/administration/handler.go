// Package administration exposes owner-only organization administration receipts and directories.
package administration

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	domain "github.com/upayanmazumder/gitorgasm/core/internal/administration"
	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
	"github.com/upayanmazumder/gitorgasm/core/internal/secure"
	storeadmin "github.com/upayanmazumder/gitorgasm/core/internal/store/administration"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
)

type Handler struct {
	Pool             *pgxpool.Pool
	Jobs             *river.Client[pgx.Tx]
	GitHub           *github.Client
	Keyring          *secure.Keyring
	TokenRefreshSkew time.Duration
	Log              *slog.Logger
	Now              func() time.Time
	Search           *SearchGuard
	// Draining is cancelled when the server starts shutting down; open receipt streams end then.
	Draining context.Context
}

func (h *Handler) authorize(w http.ResponseWriter, r *http.Request, u *identity.SessionUser, requireOwner bool) *domain.Access {
	return h.authorizeAccess(w, r, u, requireOwner, true)
}

func (h *Handler) readOwner(w http.ResponseWriter, r *http.Request, u *identity.SessionUser) *domain.Access {
	return h.authorizeAccess(w, r, u, true, false)
}

func (h *Handler) authorizeAccess(w http.ResponseWriter, r *http.Request, u *identity.SessionUser, requireOwner, requireMembersWrite bool) *domain.Access {
	authorizer := domain.Authorizer{Pool: h.Pool, GitHub: h.GitHub, Keyring: h.Keyring, TokenRefreshSkew: h.TokenRefreshSkew, Now: h.Now}
	check := authorizer.Check
	if !requireMembersWrite {
		check = authorizer.CheckOwner
	}
	access, err := check(r.Context(), u.UserID, u.SessionHash, r.PathValue("login"))
	if err != nil {
		if denied, ok := errors.AsType[*domain.AccessError](err); ok {
			if denied.RetryAfter > 0 || denied.Code == "github_rate_limited" {
				seconds := max(1, int((denied.RetryAfter+time.Second-1)/time.Second))
				w.Header().Set("Retry-After", strconv.Itoa(seconds))
			}
			response.Error(w, r, denied.Status, denied.Code, denied.Message)
		} else {
			response.InternalError(h.Log, w, r, errors.New("administration authorization failed"))
		}
		return nil
	}
	if requireOwner && !access.CanManage {
		code := "not_owner"
		if access.Reason != nil {
			code = *access.Reason
		}
		response.Error(w, r, http.StatusForbidden, code, denialMessage(code))
		return nil
	}
	return access
}

// denialMessage gives each owner-denial reason its own text, so the message never contradicts the code.
func denialMessage(code string) string {
	switch code {
	case "unsupported_account", "members_permission_required":
		return storeadmin.OutcomeMessage(code)
	case "installation_suspended":
		return "The GitHub App installation is suspended."
	default:
		return "organization owner access is required"
	}
}

func (h *Handler) Capabilities(w http.ResponseWriter, r *http.Request, u *identity.SessionUser) {
	if !validateQuery(w, r) {
		return
	}
	if access := h.authorize(w, r, u, false); access != nil {
		response.JSON(w, http.StatusOK, struct {
			Data *domain.Access `json:"data"`
		}{access})
	}
}

// githubError exposes only fixed product copy, never an upstream message or token.
func (h *Handler) githubError(w http.ResponseWriter, r *http.Request, err error) {
	if upstream, ok := errors.AsType[*github.APIError](err); ok {
		h.Log.WarnContext(r.Context(), "administration GitHub read failed", "status", upstream.Status, "kind", int(upstream.Kind))
		switch upstream.Kind {
		case github.KindRateLimited:
			seconds := max(1, int(upstream.RetryAfter.Seconds()))
			w.Header().Set("Retry-After", strconv.Itoa(seconds))
			response.Error(w, r, http.StatusServiceUnavailable, "github_rate_limited", "GitHub rate limit reached; retry later")
			return
		case github.KindUnauthorized:
			response.Error(w, r, http.StatusUnauthorized, "github_reauthentication_required", "sign in again to authorize GitHub administration")
			return
		case github.KindForbidden:
			response.Error(w, r, http.StatusForbidden, "github_forbidden", "GitHub denied access to this organization resource")
			return
		case github.KindNotFound:
			response.Error(w, r, http.StatusNotFound, "github_not_found", "the organization resource is no longer available")
			return
		case github.KindInvalid:
			response.Error(w, r, http.StatusBadRequest, "github_invalid", "GitHub could not accept this directory request")
			return
		default: // Transient failures report the generic upstream error below.
		}
	}
	response.Error(w, r, http.StatusBadGateway, "github_unavailable", "GitHub is unavailable; try again later")
}
