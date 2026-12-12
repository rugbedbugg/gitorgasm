package publicdata

import (
	"net/http"
	"net/url"
	"strings"

	urlquery "github.com/upayanmazumder/gitorgasm/core/internal/httpapi/internal/query"

	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/internal/ordering"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/internal/paging"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/scores"
)

// query is the validated common part of every list request.
type query struct {
	Values url.Values
	Search string
	Page   paging.Params
}

// readQuery accepts only the allowed keys, each once, and validates q, page and per_page.
func readQuery(w http.ResponseWriter, r *http.Request, allowed ...string) (query, bool) {
	values, err := urlquery.Allowed(r.URL.RawQuery, append(allowed, "q", "page", "per_page", "sort", "order")...)
	if err != nil {
		response.Error(w, r, http.StatusBadRequest, "invalid_query", err.Error())
		return query{}, false
	}
	search, err := urlquery.Search(values.Get("q"))
	if err != nil {
		response.Error(w, r, http.StatusBadRequest, "invalid_query", err.Error())
		return query{}, false
	}
	page, err := paging.Parse(values)
	if err != nil {
		paging.WriteError(w, r)
		return query{}, false
	}
	return query{Values: values, Search: search, Page: page}, true
}

var repositorySorts = []string{"name", "pushed", "stars"}

func ascendingScore(key string) bool { return key == "rank" || key == "name" }

func ascendingRepository(key string) bool { return key == "name" }

// scoreQuery is a validated public scores request.
type scoreQuery struct {
	query
	View string
	Sort ordering.Sort
}

func readScoreQuery(w http.ResponseWriter, r *http.Request) (scoreQuery, bool) {
	q, ok := readQuery(w, r, "view")
	if !ok {
		return scoreQuery{}, false
	}
	view := "contributors"
	if q.Values.Has("view") {
		view = q.Values.Get("view")
	}
	if view != "contributors" && view != "repositories" {
		response.Error(w, r, http.StatusBadRequest, "invalid_view", "view must be contributors or repositories")
		return scoreQuery{}, false
	}
	sort, ok := ordering.ParseSort(w, r, q.Values, scores.ScoreSorts, "rank", ascendingScore)
	if !ok {
		return scoreQuery{}, false
	}
	return scoreQuery{query: q, View: view, Sort: sort}, true
}

// repositoryQuery is a validated public repositories request.
type repositoryQuery struct {
	query
	Sort ordering.Sort
	Kind string
}

func readRepositoryQuery(w http.ResponseWriter, r *http.Request) (repositoryQuery, bool) {
	q, ok := readQuery(w, r, "kind")
	if !ok {
		return repositoryQuery{}, false
	}
	q.Search = strings.ToLower(q.Search)
	sort, ok := ordering.ParseSort(w, r, q.Values, repositorySorts, "name", ascendingRepository)
	if !ok {
		return repositoryQuery{}, false
	}
	kind, ok := ordering.Choice(w, r, q.Values, "kind", []string{"all", "source", "fork", "archived"}, "all")
	if !ok {
		return repositoryQuery{}, false
	}
	return repositoryQuery{query: q, Sort: sort, Kind: kind}, true
}
