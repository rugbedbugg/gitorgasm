// Package publicdata serves anonymous, read-only organization data built from public GitHub data:
// the public slice of installed organizations, and reports for organizations without the app.
package publicdata

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/middleware/admission"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/publicreports"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
)

// Where the data of an organization comes from.
const (
	sourceInstallation = "installation"
	sourceReport       = "report"
	sourceNone         = "none"
)

// reportRetention is how long a requested public report stays servable. An older report reads as
// absent, so an organization that uninstalled never falls back to stale pre-install numbers.
const reportRetention = 30 * 24 * time.Hour

const (
	statementTimeout = 10 * time.Second
	reportFreshFor   = 24 * time.Hour
	// ReportLimit and ReportWindow bound new report requests per process across all visitors.
	// ReportSourceLimit bounds one network source, so no visitor can spend the shared allowance.
	ReportLimit       = 30
	ReportSourceLimit = 5
	ReportWindow      = time.Hour
	globalKey         = "global"
	// MaxConcurrent bounds anonymous requests in flight. Each can hold an API connection for up to
	// statementTimeout, and the API pool has 10 by default, so most stay free for signed-in users.
	MaxConcurrent = 4
)

// Handler serves the /v1/public routes. SystemPool is used only to resolve an installation by login.
type Handler struct {
	Pool           *pgxpool.Pool
	SystemPool     *pgxpool.Pool
	Jobs           *river.Client[pgx.Tx]
	ReportsEnabled bool
	Limiter        *admission.WindowLimiter
	Sources        *admission.WindowLimiter
	// TrustForwardedIP makes the leftmost X-Forwarded-For entry the visitor. Without it the per-source limit is off.
	TrustForwardedIP bool
	Log              *slog.Logger
	Now              func() time.Time
}

// subject is the resolved data source of one requested organization.
type subject struct {
	Source         string
	Login          string
	InstallationID int64
	Report         *publicreports.Report
}

// hasReportData reports whether a report with data exists.
func (s subject) hasReportData() bool { return s.Source == sourceReport && s.Report.HasData() }

// validLogin reports whether login is a GitHub organization name: 1-39 alphanumerics or hyphens,
// with no leading, trailing or doubled hyphen.
func validLogin(login string) bool {
	if len(login) < 1 || len(login) > 39 || login[0] == '-' || login[len(login)-1] == '-' || strings.Contains(login, "--") {
		return false
	}
	for _, c := range login {
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '-' {
			return false
		}
	}
	return true
}

// resolve validates the path login and finds its data source: an installation first, then a report.
// It writes the error response and returns false when the request is already answered.
func (h *Handler) resolve(w http.ResponseWriter, r *http.Request) (subject, bool) {
	login := r.PathValue("login")
	if !validLogin(login) {
		response.Error(w, r, http.StatusBadRequest, "invalid_login", "login is not a valid GitHub organization name")
		return subject{}, false
	}
	sub, err := h.lookup(r.Context(), login)
	if err != nil {
		response.InternalError(h.Log, w, r, err)
		return subject{}, false
	}
	return sub, true
}

func (h *Handler) lookup(ctx context.Context, login string) (subject, error) {
	inst, err := tenancy.GetPublicInstallation(ctx, h.SystemPool, login)
	if err == nil {
		return subject{Source: sourceInstallation, Login: inst.Login, InstallationID: inst.InstallationID}, nil
	}
	if !errors.Is(err, store.ErrNotFound) {
		return subject{}, err
	}
	report, err := publicreports.Get(ctx, h.Pool, strings.ToLower(login))
	if errors.Is(err, store.ErrNotFound) {
		return subject{Source: sourceNone, Login: login}, nil
	}
	if err != nil {
		return subject{}, err
	}
	if time.Since(report.RequestedAt) > reportRetention {
		return subject{Source: sourceNone, Login: login}, nil
	}
	return subject{Source: sourceReport, Login: report.Login, Report: &report}, nil
}

func (h *Handler) notFound(w http.ResponseWriter, r *http.Request) {
	response.Error(w, r, http.StatusNotFound, "public_data_not_found", "no public data is available for this organization")
}

// writeJSON sends a revalidatable body.
func (h *Handler) writeJSON(w http.ResponseWriter, r *http.Request, v any) {
	if err := response.CachedJSON(w, r, v); err != nil {
		response.InternalError(h.Log, w, r, err)
	}
}

func (h *Handler) readReport(ctx context.Context, loginKey string, fn func(pgx.Tx, publicreports.Report) error) error {
	return pgx.BeginTxFunc(ctx, h.Pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		report, err := publicreports.Get(ctx, tx, loginKey)
		if err != nil {
			return err
		}
		return fn(tx, report)
	})
}
