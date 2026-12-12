package scores

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	urlquery "github.com/upayanmazumder/gitorgasm/core/internal/httpapi/internal/query"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/internal/access"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/scores"
)

type exportBreakdown struct {
	Commits        float64 `json:"commits"`
	PullRequests   float64 `json:"pullRequests"`
	Reviews        float64 `json:"reviews"`
	ReviewComments float64 `json:"reviewComments"`
	Issues         float64 `json:"issues"`
	Comments       float64 `json:"comments"`
	Penalties      float64 `json:"penalties"`
}

type exportRow struct {
	Rank        uint32          `json:"rank"`
	UserID      int64           `json:"userId"`
	UserLogin   string          `json:"userLogin"`
	RepoName    string          `json:"repoName"`
	TeamSlug    string          `json:"teamSlug"`
	TeamName    string          `json:"teamName"`
	MemberCount uint32          `json:"memberCount"`
	Score       float64         `json:"score"`
	Breakdown   exportBreakdown `json:"breakdown"`
	Additions   int64           `json:"additions"`
	Deletions   int64           `json:"deletions"`
}

// Export calculates exactly the same validated snapshot as Query, without a row cap.
func (s *Handler) Export(w http.ResponseWriter, r *http.Request, u *identity.SessionUser) {
	id, ok := access.ResolveOrganization(s.Pool, s.Log, w, r, u)
	if !ok {
		return
	}
	params, err := urlquery.Allowed(r.URL.RawQuery, "view")
	if errors.Is(err, urlquery.ErrMalformed) {
		response.Error(w, r, http.StatusBadRequest, "invalid_query", "invalid export parameters")
		return
	}
	if err != nil {
		response.Error(w, r, http.StatusBadRequest, "invalid_query", "only one view parameter is accepted")
		return
	}
	view := "contributors"
	if params.Has("view") {
		view = params.Get("view")
	}
	if view != "contributors" && view != "repositories" && view != "teams" {
		response.Error(w, r, http.StatusBadRequest, "invalid_query", "view must be contributors, repositories or teams")
		return
	}
	query, ok := readScoreQuery(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), scoreRequestTimeout)
	defer cancel()
	var data json.RawMessage
	err = s.ensureSnapshot(ctx, id, u.UserID, query, func(tx pgx.Tx, ref snapshotRef) error {
		var err error
		data, err = scores.LoadSnapshot(ctx, tx, id, ref.Generation, u.UserID, u.GitHubID, ref.Key)
		if err == nil && data == nil {
			err = scores.ErrStaleGeneration
		}
		return err
	})
	if err != nil {
		s.scoreError(w, r, err)
		return
	}
	rows, err := selectedExportRows(data, view)
	if err != nil {
		response.InternalError(s.Log, w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="gitorgasm-`+view+`.csv"`)
	writer := csv.NewWriter(w)
	writer.UseCRLF = true
	if err := writeExport(writer, rows, view); err != nil {
		s.Log.WarnContext(r.Context(), "score export interrupted", "error", err)
		return
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		s.Log.WarnContext(r.Context(), "score export interrupted", "error", err)
	}
}

// Decode only the requested view; the other boards need no extra row allocations.
func selectedExportRows(data json.RawMessage, view string) ([]exportRow, error) {
	switch view {
	case "contributors":
		var board struct {
			Rows []exportRow `json:"contributors"`
		}
		err := json.Unmarshal(data, &board)
		return board.Rows, err
	case "repositories":
		var board struct {
			Rows []exportRow `json:"repositories"`
		}
		err := json.Unmarshal(data, &board)
		return board.Rows, err
	default:
		var board struct {
			Rows []exportRow `json:"teams"`
		}
		err := json.Unmarshal(data, &board)
		return board.Rows, err
	}
}

func csvText(cell string) string {
	if cell != "" && strings.ContainsRune("=+-@\t\r\n", rune(cell[0])) {
		return "'" + cell
	}
	return cell
}

func writeExport(writer *csv.Writer, rows []exportRow, view string) error {
	if err := writer.Write([]string{"rank", "identity", "name", "memberCount", "score", "commits", "pullRequests", "reviews", "reviewComments", "issues", "comments", "penalties", "additions", "deletions"}); err != nil {
		return err
	}
	record := make([]string, 14)
	for _, row := range rows {
		record[0] = strconv.FormatUint(uint64(row.Rank), 10)
		switch view {
		case "contributors":
			record[1] = strconv.FormatInt(row.UserID, 10)
			record[2] = csvText(row.UserLogin)
			record[3] = ""
		case "repositories":
			record[1] = csvText(row.RepoName)
			record[2] = csvText(row.RepoName)
			record[3] = ""
		case "teams":
			record[1] = csvText(row.TeamSlug)
			record[2] = csvText(row.TeamName)
			record[3] = strconv.FormatUint(uint64(row.MemberCount), 10)
		}
		record[4] = strconv.FormatFloat(row.Score, 'g', -1, 64)
		b := row.Breakdown
		for i, value := range [...]float64{b.Commits, b.PullRequests, b.Reviews, b.ReviewComments, b.Issues, b.Comments, b.Penalties} {
			record[i+5] = strconv.FormatFloat(value, 'g', -1, 64)
		}
		record[12] = strconv.FormatInt(row.Additions, 10)
		record[13] = strconv.FormatInt(row.Deletions, 10)
		if err := writer.Write(record); err != nil {
			return err
		}
	}
	return nil
}
