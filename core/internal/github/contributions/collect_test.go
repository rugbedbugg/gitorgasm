package contributions

import (
	"crypto/rand"
	"crypto/rsa"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/config"
	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
)

const contributionSince = "2026-10-26T00:00:00Z"
const contributionUntil = "2026-10-27T00:00:00Z"

func contributionClient(t *testing.T, handler http.HandlerFunc) (*github.Client, string) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/app/installations/42/access_tokens" {
			_, _ = fmt.Fprintf(w, `{"token":"installation-token","expires_at":%q}`, time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
			return
		}
		if r.Header.Get("Authorization") != "Bearer installation-token" || r.Header.Get("X-GitHub-Api-Version") != github.APIVersion {
			t.Error("missing installation authentication")
		}
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	return github.New(&config.GitHub{AppID: 1, PrivateKey: key, APIBaseURL: srv.URL, RequestTimeout: time.Second}), srv.URL
}

func mustTime(t *testing.T, text string) time.Time {
	t.Helper()
	at, err := time.Parse(time.RFC3339, text)
	if err != nil {
		t.Fatal(err)
	}
	return at
}

func testWindow(t *testing.T) models.ContributionWindow {
	t.Helper()
	return models.ContributionWindow{CommitsSince: mustTime(t, contributionSince), ActivitySince: mustTime(t, contributionSince), Until: mustTime(t, contributionUntil)}
}

func collect(t *testing.T, c *github.Client, from models.ContributionCursor) ([]models.Contribution, []models.ContributionCursor, error) {
	t.Helper()
	events := map[string]models.Contribution{}
	var cursors []models.ContributionCursor
	err := Collect(t.Context(), c.Installation(42), 99, "org", "repo", testWindow(t), from, Options{}, func(page models.ContributionPage) error {
		for _, event := range page.Events {
			events[event.EventID] = event
		}
		cursors = append(cursors, page.Next)
		return nil
	})
	var got []models.Contribution
	for _, event := range events {
		got = append(got, event)
	}
	return got, cursors, err
}

func contributionWindow(t *testing.T, c *github.Client) ([]models.Contribution, error) {
	t.Helper()
	got, _, err := collect(t, c, models.ContributionCursor{})
	return got, err
}

const commitA = `{"sha":"a","author":{"id":1,"login":"alice"},"commit":{"committer":{"date":"2026-10-26T01:00:00Z"}}}`
const mergedPull = `{"id":8,"number":3,"user":{"id":1,"login":"alice"},"created_at":"2009-01-01T00:00:00Z","updated_at":"2026-10-26T17:00:00Z","closed_at":"2026-10-26T17:00:00Z","merged_at":"2026-10-26T17:00:00Z","merged_by":{"id":1,"login":"alice"},"merge_commit_sha":"a","state":"closed"}`
const closedPull = `{"id":9,"number":4,"user":{"id":2,"login":"bob"},"created_at":"2026-10-26T02:00:00Z","updated_at":"2026-10-26T19:00:00Z","closed_at":"2026-10-26T19:00:00Z","state":"closed"}`
const issueSix = `{"id":18,"number":6,"user":{"id":2,"login":"bob"},"created_at":"2009-01-01T00:00:00Z","updated_at":"2026-10-26T20:00:00Z","state":"closed"}`

func TestCollectAllKindsMetadataAndCompleteHistory(t *testing.T) {
	visits := map[string]int{}
	var kinds []string
	c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		visits[path]++
		if r.URL.Query().Get("page") == "" && (path == "/repos/org/repo/commits/a/pulls" || path == "/repos/org/repo/issues/3/timeline" || path == "/repos/org/repo/issues/6/timeline") {
			w.Header().Set("Link", fmt.Sprintf(`<http://%s%s?page=2>; rel="next"`, r.Host, path))
		}
		body := "[]"
		switch path {
		case "/repos/org/repo/commits":
			if r.URL.Query().Get("sha") != "" {
				t.Error("commit collection left default branch")
			}
			body = `[{"sha":"unlinked","author":{},"commit":{"committer":{"date":"2026-10-26T00:00:00Z"}}},` +
				commitA + `,{"sha":"without-login","author":{"id":2},"commit":{"committer":{"date":"2026-10-26T02:00:00Z"}}},` +
				`{"sha":"orphan","author":null},{"sha":"late","author":{"id":1,"login":"alice"},"commit":{"committer":{"date":"2026-10-27T00:00:00Z"}}}]`
		case "/graphql":
			// The association list continues on a REST page, so association pagination stays covered.
			body = graphQLCommitFacts(t, r, map[string]string{"a": commitFactsJSON("a", 3, 2, true)})
		case "/repos/org/repo/commits/a/pulls":
			if r.URL.Query().Get("page") == "2" {
				body = "[" + mergedPull + "]"
			}
		case "/repos/org/repo/pulls":
			body = "[" + mergedPull + "," + closedPull + "]"
		case "/repos/org/repo/pulls/3":
			body = mergedPull
		case "/repos/org/repo/pulls/4":
			body = closedPull
		case "/repos/org/repo/pulls/3/reviews":
			body = `[{"id":12,"user":{"id":2,"login":"bob"},"state":"APPROVED","submitted_at":"2026-10-26T13:00:00Z"},{"id":13,"user":{"id":1,"login":"alice","type":"Bot"},"state":"COMMENTED","submitted_at":"2026-10-26T14:00:00Z"},{"id":14,"user":{"id":2,"login":"bob"},"state":"PENDING"},{"id":15,"user":null,"state":"APPROVED","submitted_at":"2026-10-26T14:00:00Z"},{"id":16,"user":{"id":2,"login":"bob"},"state":"DISMISSED","submitted_at":"2026-10-26T14:00:00Z"}]`
		case "/repos/org/repo/issues/3/timeline":
			if r.URL.Query().Get("page") == "2" {
				body = `[{"event":"cross-referenced","created_at":"2009-02-01T00:00:00Z","source":{"type":"issue","issue":{}}}]`
			} else {
				body = `[{"event":"connected","source":{"type":"issue","issue":{"pull_request":{}}}}]`
			}
		case "/repos/org/repo/issues":
			body = "[" + issueSix + `,{"id":8,"number":3,"pull_request":{},"updated_at":"2026-10-26T20:00:00Z"}]`
		case "/repos/org/repo/issues/6":
			body = issueSix
		case "/repos/org/repo/issues/6/timeline":
			if r.URL.Query().Get("page") == "2" {
				body = `[{"event":"cross-referenced","created_at":"2009-02-01T00:00:00Z","source":{"type":"issue","issue":{"pull_request":{}}}}]`
			} else {
				body = `[{"id":31,"event":"closed","actor":{"id":4,"login":"closer"},"created_at":"2026-10-26T21:00:00Z"},{"id":32,"event":"closed","actor":null,"created_at":"2026-10-26T22:00:00Z"}]`
			}
		case "/repos/org/repo/issues/comments", "/repos/org/repo/pulls/comments":
			if r.URL.RawQuery != "per_page=100" {
				t.Errorf("comment history was window-filtered: %s", r.URL)
			}
			body = `[{"id":51,"user":{"id":2,"login":"bob"},"created_at":"2009-01-01T00:00:00Z","updated_at":"2026-10-26T22:00:00Z","body":"private content never persisted"},{"id":52,"user":null,"created_at":"2026-10-26T22:00:00Z"}]`
		case "/repos/org/repo/pulls/4/reviews", "/repos/org/repo/issues/4/timeline":
		default:
			t.Errorf("unexpected request %s", r.URL)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = fmt.Fprint(w, body)
	})
	got := map[string]models.Contribution{}
	err := Collect(t.Context(), c.Installation(42), 99, "org", "repo", testWindow(t), models.ContributionCursor{}, Options{}, func(page models.ContributionPage) error {
		for _, event := range page.Events {
			got[event.EventID] = event
		}
		kinds = append(kinds, page.CompletedKinds...)
		if strings.Contains(string(page.Next.NestedState), "private content") {
			t.Fatal("raw content entered durable state")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	wantKinds := map[string]bool{"commit": false, "pr_open": false, "pr_merge": false, "pr_close_no_merge": false, "review": false, "review_comment": false, "comment": false, "issue_open": false, "issue_close": false}
	for _, event := range got {
		if _, ok := wantKinds[event.Kind]; !ok {
			t.Errorf("unexpected kind %s", event.Kind)
		}
		wantKinds[event.Kind] = true
		if event.SourceScope == "" {
			t.Error("missing refresh scope")
		}
	}
	for kind, found := range wantKinds {
		if !found {
			t.Errorf("missing %s", kind)
		}
	}
	if len(got) != 11 {
		t.Fatalf("events=%+v", got)
	}
	commit := got["99:commit:a"]
	if !commit.Metadata.IsInMergedPR || commit.Metadata.Additions == nil || *commit.Metadata.Additions != 3 || *commit.Metadata.Deletions != 2 {
		t.Errorf("commit facts=%+v", commit)
	}
	merge := got["99:pr_merge:8"]
	if merge.UserID != 1 || !merge.Metadata.IsSelfMerge || !merge.Metadata.HasLinkedIssue || merge.Metadata.HasLinkedPR {
		t.Errorf("merge attribution/typed flags=%+v", merge)
	}
	if _, ok := got["99:pr_close_no_merge:8"]; ok {
		t.Error("merged PR also emitted unmerged close")
	}
	if review := got["99:review:12"]; review.Metadata.State != "approved" || review.Metadata.IsSelfReview {
		t.Errorf("review=%+v", review)
	}
	if review := got["99:review:13"]; !review.Metadata.IsSelfReview || !review.Metadata.IsBot || !review.IsBot {
		t.Errorf("self/bot review=%+v", review)
	}
	if close := got["99:issue_close:31"]; close.UserID != 4 || !close.Metadata.HasLinkedPR || close.Metadata.HasLinkedIssue {
		t.Errorf("close actor/typed flags=%+v", close)
	}
	if visits["/graphql"] != 2 {
		t.Errorf("commit facts must be read once per commit pass, not per commit: %v", visits)
	}
	if visits["/repos/org/repo/commits/a/pulls"] != 4 {
		t.Errorf("association pagination/refresh missed: %v", visits)
	}
	if strings.Join(kinds, ",") != "comment,review_comment" {
		t.Errorf("full comment replacement markers=%v", kinds)
	}
}
