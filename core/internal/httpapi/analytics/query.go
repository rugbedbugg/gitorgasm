package analytics

import (
	"net/http"
	"net/url"
	"strconv"
	"time"

	urlquery "github.com/upayanmazumder/gitorgasm/core/internal/httpapi/internal/query"
)

func queryValues(r *http.Request, allowed ...string) (url.Values, error) {
	values, err := urlquery.Allowed(r.URL.RawQuery, allowed...)
	if err != nil {
		return nil, errInvalidQuery
	}
	for _, entries := range values {
		if entries[0] == "" {
			return nil, errInvalidQuery
		}
	}
	return values, nil
}

func timestamp(value string) (*time.Time, error) {
	if value == "" {
		return nil, nil
	}
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil || parsed.Year() < 1 || parsed.Year() > 9999 {
		return nil, errInvalidQuery
	}
	utc := parsed.UTC()
	if utc.Year() < 1 || utc.Year() > 9999 {
		return nil, errInvalidQuery
	}
	return &utc, nil
}

func requestedBounds(q url.Values) (*time.Time, *time.Time, error) {
	from, err := timestamp(q.Get("from"))
	if err != nil {
		return nil, nil, err
	}
	to, err := timestamp(q.Get("to"))
	if err != nil || from != nil && to != nil && !from.Before(*to) {
		return nil, nil, errInvalidQuery
	}
	return from, to, nil
}

func anchoredBounds(from, to, lastIngestedAt *time.Time) (*time.Time, *time.Time, error) {
	if to == nil && lastIngestedAt != nil {
		utc := lastIngestedAt.UTC()
		to = &utc
	}
	if from == nil && to != nil {
		start := to.AddDate(0, 0, -30)
		from = &start
	}
	if from != nil && to != nil && !from.Before(*to) {
		return nil, nil, errInvalidQuery
	}
	if from != nil && from.Year() < 1 || to != nil && to.Year() > 9999 {
		return nil, nil, errInvalidQuery
	}
	return from, to, nil
}

func contributorID(r *http.Request) (int64, error) {
	value := r.PathValue("userID")
	for _, ch := range value {
		if ch < '0' || ch > '9' {
			return 0, errInvalidQuery
		}
	}
	id, err := strconv.ParseInt(value, 10, 64)
	if err != nil || id <= 0 {
		return 0, errInvalidQuery
	}
	return id, nil
}
