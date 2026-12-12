package contributions

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
)

func TestCollectPropagatesNestedFailures(t *testing.T) {
	for _, endpoint := range []string{"/pulls/4", "/pulls/4/reviews", "/issues/4/timeline", "/issues/comments", "/pulls/comments"} {
		t.Run(endpoint, func(t *testing.T) {
			c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/repos/org/repo"+endpoint {
					w.WriteHeader(http.StatusForbidden)
					_, _ = fmt.Fprint(w, `{"message":"Resource not accessible by integration"}`)
					return
				}
				body := "[]"
				switch r.URL.Path {
				case "/repos/org/repo/pulls":
					body = "[" + closedPull + "]"
				case "/repos/org/repo/pulls/4":
					body = closedPull
				}
				_, _ = fmt.Fprint(w, body)
			})
			_, err := contributionWindow(t, c)
			var apiErr *github.APIError
			if !errors.As(err, &apiErr) || apiErr.Kind != github.KindForbidden {
				t.Fatalf("failure not preserved: %v", err)
			}
		})
	}
}

func TestCollectRejectsMalformedPageAndCallbackFailure(t *testing.T) {
	c, _ := contributionClient(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, `null`) })
	if _, err := contributionWindow(t, c); err == nil {
		t.Fatal("null page accepted as complete")
	}
	c, _ = contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/org/repo/commits":
			_, _ = fmt.Fprint(w, "["+commitA+"]")
		case "/graphql":
			_, _ = fmt.Fprint(w, graphQLCommitFacts(t, r, map[string]string{"a": commitFactsJSON("a", 1, 0, true)}))
		default:
			t.Errorf("request after failed stage: %s", r.URL)
			_, _ = fmt.Fprint(w, `[]`)
		}
	})
	failure := errors.New("storage failed")
	err := Collect(t.Context(), c.Installation(42), 99, "org", "repo", testWindow(t), models.ContributionCursor{}, Options{}, func(models.ContributionPage) error { return failure })
	if !errors.Is(err, failure) {
		t.Fatalf("callback failure swallowed: %v", err)
	}
}

func TestCollectRejectsUnknownCommitStatistics(t *testing.T) {
	for _, response := range []string{`{"sha":"a"}`, `{"sha":"a","stats":{}}`, `{"sha":"a","stats":{"additions":1}}`, `{"sha":"a","stats":{"additions":-1,"deletions":0}}`} {
		t.Run(response, func(t *testing.T) {
			c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/repos/org/repo/commits":
					_, _ = fmt.Fprint(w, "["+commitA+"]")
				case "/graphql":
					// GraphQL has no answer for the commit, so the REST statistics decide.
					_, _ = fmt.Fprint(w, graphQLCommitFacts(t, r, nil))
				default:
					_, _ = fmt.Fprint(w, response)
				}
			})
			var events, facts int
			err := Collect(t.Context(), c.Installation(42), 99, "org", "repo", testWindow(t), models.ContributionCursor{}, Options{}, func(page models.ContributionPage) error {
				events += len(page.Events)
				facts += len(page.CommitDetails)
				return nil
			})
			if err == nil || events != 0 || facts != 0 {
				t.Fatalf("unknown stats became zero: err=%v events=%d facts=%d", err, events, facts)
			}
		})
	}
}

func TestCollectRejectsUntrustedOrCyclicPagination(t *testing.T) {
	for _, target := range []string{"https://attacker.invalid/steal", "cycle"} {
		t.Run(target, func(t *testing.T) {
			requests := 0
			c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
				requests++
				link := target
				if target == "cycle" {
					link = "http://" + r.Host + r.URL.RequestURI()
				}
				w.Header().Set("Link", "<"+link+">; rel=\"next\"")
				_, _ = fmt.Fprint(w, `[]`)
			})
			if _, err := contributionWindow(t, c); err == nil {
				t.Fatal("unsafe pagination accepted")
			}
			if requests > 2 {
				t.Fatalf("pagination did not stop: %d requests", requests)
			}
		})
	}
}

func TestCollectSourceKeepsMissingObjectOperation(t *testing.T) {
	for _, tc := range []struct{ scope, operation string }{{"pull:4", "pulls/get"}, {"issue:6", "issues/get"}, {"comment:51", "issues/get-comment"}, {"review_comment:51", "pulls/get-review-comment"}} {
		t.Run(tc.scope, func(t *testing.T) {
			c, _ := contributionClient(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusNotFound)
				_, _ = fmt.Fprint(w, `{"message":"Not Found"}`)
			})
			emitted := false
			err := CollectSource(t.Context(), c.Installation(42), 99, "org", "repo", testWindow(t), models.ContributionCursor{}, tc.scope, Options{}, func(models.ContributionPage) error { emitted = true; return nil })
			var apiErr *github.APIError
			if !errors.As(err, &apiErr) || apiErr.Status != http.StatusNotFound || apiErr.Operation != tc.operation || emitted {
				t.Fatalf("source error not preserved: err=%v emitted=%v", err, emitted)
			}
		})
	}
}

func TestCollectPreservesCacheFailure(t *testing.T) {
	c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/commits"):
			_, _ = fmt.Fprint(w, "["+commitA+"]")
		case r.URL.Path == "/graphql": // The page's facts are read before the durable lookup fails.
			_, _ = fmt.Fprint(w, graphQLCommitFacts(t, r, map[string]string{"a": commitFactsJSON("a", 1, 0, true)}))
		default:
			t.Errorf("request after cache error: %s", r.URL)
		}
	})
	failure := errors.New("cache unavailable")
	err := Collect(t.Context(), c.Installation(42), 99, "org", "repo", testWindow(t), models.ContributionCursor{}, Options{CommitDetail: func(context.Context, string) (models.ContributionCommitDetail, bool, error) {
		return models.ContributionCommitDetail{}, false, failure
	}}, func(models.ContributionPage) error { t.Error("staged failed fact"); return nil })
	if !errors.Is(err, failure) {
		t.Fatalf("cache error swallowed: %v", err)
	}
}
