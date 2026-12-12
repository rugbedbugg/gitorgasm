package scores

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	urlquery "github.com/upayanmazumder/gitorgasm/core/internal/httpapi/internal/query"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/internal/access"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/internal/ordering"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/internal/paging"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
	"github.com/upayanmazumder/gitorgasm/core/internal/scorer"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/scores"
)

type scoreResponse struct {
	Data        json.RawMessage     `json:"data"`
	Page        paging.PageInfo     `json:"page"`
	Totals      scores.BoardCounts  `json:"totals"`
	Period      periodBounds        `json:"period"`
	State       scores.ScoringState `json:"state"`
	Fresh       bool                `json:"fresh"`
	Provisional bool                `json:"provisional,omitempty"`
}

// boardParams selects one page of one score board.
type boardParams struct {
	View   string
	Search string
	Sort   ordering.Sort
	Page   paging.Params
}

// ScoreSorts lists the supported score board sort keys.
var ScoreSorts = []string{"rank", "name", "commits", "pull_requests", "reviews", "issues", "lines"}

// readBoardParams validates the view, page, per_page and q query parameters.
func readBoardParams(w http.ResponseWriter, r *http.Request) (boardParams, bool) {
	params, err := urlquery.Allowed(r.URL.RawQuery, "view", "page", "per_page", "q", "sort", "order")
	if err != nil {
		response.Error(w, r, http.StatusBadRequest, "invalid_query", err.Error())
		return boardParams{}, false
	}
	board := boardParams{View: scores.ViewContributors}
	if params.Has("view") {
		board.View = params.Get("view")
	}
	if board.View != scores.ViewContributors && board.View != scores.ViewRepositories && board.View != scores.ViewTeams {
		response.Error(w, r, http.StatusBadRequest, "invalid_query", "view must be contributors, repositories or teams")
		return boardParams{}, false
	}
	board.Search, err = urlquery.Search(params.Get("q"))
	if err != nil {
		response.Error(w, r, http.StatusBadRequest, "invalid_query", err.Error())
		return boardParams{}, false
	}
	board.Page, err = paging.Parse(params)
	if err != nil {
		paging.WriteError(w, r)
		return boardParams{}, false
	}
	sort, ok := ordering.ParseSort(w, r, params, ScoreSorts, "rank", func(key string) bool { return key == "rank" || key == "name" })
	if !ok {
		return boardParams{}, false
	}
	board.Sort = sort
	return board, true
}

// loadPage fills one board page from a stored snapshot. A missing snapshot means
// its generation was replaced after the caller observed it.
func (out *scoreResponse) loadPage(ctx context.Context, tx pgx.Tx, id, generation, userID, viewerGitHubID int64, key string, board boardParams) error {
	rows, total, counts, provisional, found, err := scores.LoadSnapshotPage(ctx, tx, id, generation, userID, viewerGitHubID, key,
		board.View, board.Search, board.Sort.Key, board.Sort.Descending, board.Page.Offset(), board.Page.PerPage)
	if err != nil {
		return err
	}
	if !found {
		return scores.ErrStaleGeneration
	}
	out.Data, out.Page, out.Totals, out.Provisional = rows, paging.Info(board.Page, total), counts, provisional
	return nil
}

func (s *Handler) Get(w http.ResponseWriter, r *http.Request, u *identity.SessionUser) {
	id, ok := access.ResolveOrganization(s.Pool, s.Log, w, r, u)
	if !ok {
		return
	}
	board, ok := readBoardParams(w, r)
	if !ok {
		return
	}
	var out scoreResponse
	var etag string
	notModified := false
	err := scorer.ReadOnlyUser(r.Context(), s.Pool, u.UserID, id, scoreStatementLimit, func(tx pgx.Tx) error {
		state, err := scores.GetScoringState(r.Context(), tx, id, u.UserID)
		if err != nil {
			return err
		}
		if state.ScoredGeneration == 0 {
			return errScoresPending
		}
		fresh := scoreFresh(state, s.Now())
		visible, err := scores.VisibleTeamsDigest(r.Context(), tx, id, u.UserID, u.GitHubID)
		if err != nil {
			return err
		}
		etag, err = scoreETag(state, fresh, u.GitHubID, visible, board)
		if err != nil {
			return err
		}
		if response.NotModified(r, etag) {
			notModified = true
			return nil
		}
		if err := out.loadPage(r.Context(), tx, id, state.ScoredGeneration, u.UserID, u.GitHubID, "default", board); err != nil {
			return err
		}
		out.State, out.Period = state, defaultPeriod(state.DataAsOf)
		out.Fresh = !out.Provisional && fresh
		return nil
	})
	if err != nil {
		s.scoreError(w, r, err)
		return
	}
	if response.Cacheable(w, r, etag) || notModified {
		return
	}
	response.JSON(w, http.StatusOK, out)
}

// scoreETag validates a default board page from scoring state and the viewer's visible teams:
// rescoring changes the scored generation or last_scored_at, freshness can expire without a write,
// and a privacy or membership change alters the board without touching scoring state.
func scoreETag(state scores.ScoringState, fresh bool, viewerGitHubID int64, visibleTeams string, board boardParams) (string, error) {
	encoded, err := json.Marshal(state)
	if err != nil {
		return "", err
	}
	parts := []string{
		strconv.FormatInt(state.ScoredGeneration, 10), board.View, strconv.Itoa(board.Page.Page),
		strconv.Itoa(board.Page.PerPage), board.Search, board.Sort.Key, board.Sort.Direction(),
		strconv.FormatBool(state.InputProvisional),
		strconv.FormatBool(fresh), strconv.FormatInt(viewerGitHubID, 10), visibleTeams, string(encoded),
	}
	return response.ETag([]byte(strings.Join(parts, "|"))), nil
}

func scoreFresh(state scores.ScoringState, now time.Time) bool {
	return !state.InputProvisional && !state.IngestionFailed && !state.PendingWork && state.InputVersion == contributions.InputVersion &&
		state.Generation == state.ScoredGeneration && state.LastIngestedAt != nil &&
		!state.LastIngestedAt.Before(now.UTC().Add(-24*time.Hour))
}
