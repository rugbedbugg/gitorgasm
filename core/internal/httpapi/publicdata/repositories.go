package publicdata

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/internal/paging"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/publicreports"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
)

// Repositories lists the public repositories of an organization.
func (h *Handler) Repositories(w http.ResponseWriter, r *http.Request) {
	// Bad queries are rejected before resolve, so they use no database connection.
	q, ok := readRepositoryQuery(w, r)
	if !ok {
		return
	}
	sub, ok := h.resolve(w, r)
	if !ok {
		return
	}
	var repos []tenancy.PublicRepository
	var total int64
	var err error
	switch {
	case sub.Source == sourceInstallation:
		err = store.WithPublic(r.Context(), h.Pool, sub.InstallationID, statementTimeout, func(tx pgx.Tx) error {
			var err error
			repos, total, err = tenancy.ListPublicRepositories(r.Context(), tx, sub.InstallationID, q.Search, q.Sort.Key, q.Sort.Descending,
				q.Kind, q.Page.Offset(), q.Page.PerPage)
			return err
		})
	case sub.hasReportData():
		found := false
		err = h.readReport(r.Context(), sub.Report.LoginKey, func(tx pgx.Tx, report publicreports.Report) error {
			if !report.HasData() {
				return nil
			}
			rows, n, err := publicreports.ListRepositories(r.Context(), tx, report.LoginKey, q.Search, q.Sort.Key, q.Sort.Descending,
				q.Kind, q.Page.Offset(), q.Page.PerPage)
			if err != nil {
				return err
			}
			found = true
			total = n
			return json.Unmarshal(rows, &repos)
		})
		if errors.Is(err, store.ErrNotFound) || (err == nil && !found) {
			h.notFound(w, r)
			return
		}
	default:
		h.notFound(w, r)
		return
	}
	if err != nil {
		response.InternalError(h.Log, w, r, err)
		return
	}
	h.writeJSON(w, r, paging.New(repos, q.Page, total))
}
