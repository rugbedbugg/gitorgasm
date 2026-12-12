// Package query holds the query-string rules shared by every API handler.
package query

import (
	"errors"
	"net/url"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxLength bounds the raw query string of every API request.
const MaxLength = 4096

// MaxSearch is the longest q value, in characters.
const MaxSearch = 100

var (
	// ErrMalformed means the query string does not parse or is longer than MaxLength.
	ErrMalformed = errors.New("query parameters are malformed")
	// ErrUnknown means a key is not allowed or appears more than once.
	ErrUnknown = errors.New("query parameters are unknown or repeated")
	// ErrSearch means q is not valid UTF-8, has control characters or is too long.
	ErrSearch = errors.New("q must be valid UTF-8 of at most 100 characters without control characters")
)

// Allowed parses raw and accepts only the given keys, each at most once.
func Allowed(raw string, keys ...string) (url.Values, error) {
	if len(raw) > MaxLength {
		return nil, ErrMalformed
	}
	values, err := url.ParseQuery(raw)
	if err != nil {
		return nil, ErrMalformed
	}
	for key, vs := range values {
		if !slices.Contains(keys, key) || len(vs) != 1 {
			return nil, ErrUnknown
		}
	}
	return values, nil
}

// Search validates a q value and returns it trimmed.
func Search(raw string) (string, error) {
	if !utf8.ValidString(raw) || strings.ContainsFunc(raw, unicode.IsControl) || utf8.RuneCountInString(raw) > MaxSearch {
		return "", ErrSearch
	}
	return strings.TrimSpace(raw), nil
}
