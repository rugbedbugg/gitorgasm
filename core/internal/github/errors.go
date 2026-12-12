package github

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ErrorKind classifies GitHub failures for retry decisions.
type ErrorKind int

const (
	KindTransient    ErrorKind = iota // network errors and 5xx: retry with backoff
	KindRateLimited                   // primary or secondary rate limit: wait RetryAfter
	KindUnauthorized                  // 401: credential revoked or expired
	KindForbidden                     // 403 without rate-limit signals: permission missing
	KindNotFound                      // 404: resource gone or not visible to this credential
	KindInvalid                       // other 4xx: request is wrong, do not retry
)

// APIError is a classified GitHub error.
type APIError struct {
	Operation  string
	Status     int
	Kind       ErrorKind
	RetryAfter time.Duration
	Message    string
	// OAuthCode is a fixed OAuth error identifier, never the response description.
	OAuthCode string
	// Err is the transport error, kept so callers can tell a cancelled context from a GitHub fault.
	Err error
}

// Unwrap exposes the transport error, such as context.Canceled.
func (e *APIError) Unwrap() error { return e.Err }

func (e *APIError) Error() string {
	return fmt.Sprintf("github %s: status %d: %s", e.Operation, e.Status, e.Message)
}

// IsKind reports whether err is an APIError of the given kind.
func IsKind(err error, kind ErrorKind) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Kind == kind
}

// classify honors both a primary reset and a secondary Retry-After when GitHub reports both.
func classify(op string, resp *http.Response, body []byte, now time.Time) *APIError {
	e := &APIError{Operation: op, Status: resp.StatusCode, Message: summarize(body)}
	remaining := resp.Header.Get("X-RateLimit-Remaining")
	_, hasRetry := rateLimitRetryUntil(resp.Header, now)
	switch {
	case resp.StatusCode == http.StatusTooManyRequests ||
		(resp.StatusCode == http.StatusForbidden && (remaining == "0" || hasRetry ||
			strings.Contains(strings.ToLower(e.Message), "rate limit"))):
		e.Kind = KindRateLimited
		e.RetryAfter = rateLimitDelay(resp.Header, now)
	case resp.StatusCode == http.StatusUnauthorized:
		e.Kind = KindUnauthorized
	case resp.StatusCode == http.StatusForbidden:
		e.Kind = KindForbidden
	case resp.StatusCode == http.StatusNotFound:
		e.Kind = KindNotFound
	case resp.StatusCode >= 500:
		e.Kind = KindTransient
	default:
		e.Kind = KindInvalid
	}
	return e
}

// rateLimitDelay is the wait GitHub asks for: Retry-After, the primary reset when no allowance
// remains, or one minute when it reports neither. The later of the first two wins.
func rateLimitDelay(hdr http.Header, now time.Time) time.Duration {
	var delay time.Duration
	retryUntil, hasRetry := rateLimitRetryUntil(hdr, now)
	if hasRetry {
		delay = max(0, retryUntil.Sub(now))
	}
	if hdr.Get("X-RateLimit-Remaining") == "0" {
		delay = max(delay, rateLimitReset(hdr).Sub(now))
	}
	if !hasRetry && delay == 0 {
		delay = time.Minute
	}
	return delay
}

func rateLimitReset(hdr http.Header) time.Time {
	seconds, err := strconv.ParseInt(hdr.Get("X-RateLimit-Reset"), 10, 64)
	if err != nil || seconds <= 0 || seconds >= 253402300799 {
		return time.Time{}
	}
	return time.Unix(seconds, 0).Add(time.Second)
}

func rateLimitRetryUntil(hdr http.Header, now time.Time) (time.Time, bool) {
	value := hdr.Get("Retry-After")
	if seconds, err := strconv.ParseInt(value, 10, 64); err == nil && seconds >= 0 && seconds <= (1<<63-1)/int64(time.Second) {
		return now.Add(time.Duration(seconds) * time.Second), true
	}
	if until, err := http.ParseTime(value); err == nil {
		return until, true
	}
	return time.Time{}, false
}

func summarize(body []byte) string {
	var m struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &m) == nil && m.Message != "" {
		return m.Message
	}
	if len(body) > 200 {
		body = body[:200]
	}
	return string(body)
}
