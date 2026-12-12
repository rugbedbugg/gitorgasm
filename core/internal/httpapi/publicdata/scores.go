package publicdata

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/internal/paging"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/publicreports"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/scores"
)

var errScoresPending = errors.New("public score snapshot is pending")

type period struct {
	Start *time.Time `json:"start"`
	End   *time.Time `json:"end"`
}

type scoresResponse struct {
	Login    string                   `json:"login"`
	Source   string                   `json:"source"`
	Data     json.RawMessage          `json:"data"`
	Page     paging.PageInfo          `json:"page"`
	Totals   scores.PublicBoardCounts `json:"totals"`
	Period   period                   `json:"period"`
	DataAsOf *time.Time               `json:"data_as_of"`
}

// Scores returns one page of the contributor or repository board of the last 30 days.
func (h *Handler) Scores(w http.ResponseWriter, r *http.Request) {
	// Bad queries are rejected before resolve, so they use no database connection.
	q, ok := readScoreQuery(w, r)
	if !ok {
		return
	}
	sub, ok := h.resolve(w, r)
	if !ok {
		return
	}
	out := scoresResponse{Login: sub.Login, Source: sub.Source}
	switch {
	case sub.Source == sourceInstallation:
		if err := h.installedScores(r, sub, q, &out); err != nil {
			if errors.Is(err, errScoresPending) {
				response.Error(w, r, http.StatusServiceUnavailable, "scores_pending", "the public scores are not ready")
				return
			}
			response.InternalError(h.Log, w, r, err)
			return
		}
	case sub.hasReportData():
		var found bool
		if err := h.readReport(r.Context(), sub.Report.LoginKey, func(tx pgx.Tx, report publicreports.Report) error {
			if !report.HasData() {
				return nil
			}
			rows, total, counts, ok, err := publicreports.LoadScoresPage(r.Context(), tx, report.LoginKey, q.View, q.Search,
				q.Sort.Key, q.Sort.Descending, q.Page.Offset(), q.Page.PerPage)
			if err != nil || !ok {
				return err
			}
			found = true
			out.Login = report.Login
			out.Data, out.Page = rows, paging.Info(q.Page, total)
			out.Totals = scores.PublicBoardCounts{Contributors: counts.Contributors, Repositories: counts.Repositories}
			out.Period = period{Start: report.PeriodStart, End: report.PeriodEnd}
			out.DataAsOf = report.DataAsOf
			return nil
		}); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				h.notFound(w, r)
				return
			}
			response.InternalError(h.Log, w, r, err)
			return
		}
		if !found {
			h.notFound(w, r)
			return
		}
	default:
		h.notFound(w, r)
		return
	}
	h.writeJSON(w, r, out)
}

func (h *Handler) installedScores(r *http.Request, sub subject, q scoreQuery, out *scoresResponse) error {
	return store.WithPublic(r.Context(), h.Pool, sub.InstallationID, statementTimeout, func(tx pgx.Tx) error {
		state, err := scores.GetPublicScoringState(r.Context(), tx, sub.InstallationID)
		if errors.Is(err, store.ErrNotFound) || (err == nil && state.ScoredGeneration == 0) {
			return errScoresPending
		}
		if err != nil {
			return err
		}
		rows, total, counts, found, err := scores.LoadPublicSnapshotPage(r.Context(), tx, sub.InstallationID, state.ScoredGeneration,
			q.View, q.Search, q.Sort.Key, q.Sort.Descending, q.Page.Offset(), q.Page.PerPage)
		if err != nil {
			return err
		}
		if !found {
			return errScoresPending
		}
		out.Data, out.Page, out.Totals, out.DataAsOf = rows, paging.Info(q.Page, total), counts, state.DataAsOf
		if state.DataAsOf != nil {
			end := state.DataAsOf.UTC()
			start := end.AddDate(0, 0, -30)
			out.Period = period{Start: &start, End: &end}
		}
		return nil
	})
}
