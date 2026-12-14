package notifications

import (
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
	storenotifications "github.com/upayanmazumder/gitorgasm/core/internal/store/notifications"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

func TestFanOutResolvesPreferencesAndRepeatsSafely(t *testing.T) {
	owner := testdb.New(t)
	ctx := t.Context()
	system := storenotifications.NewSystem(testdb.System(t, owner))
	inst := &models.Installation{ID: 10, RepositorySelection: "all", Account: &models.Account{ID: 100, Login: "acme", Type: "Organization"}}
	if err := tenancy.UpsertInstallation(ctx, owner, inst); err != nil {
		t.Fatal(err)
	}
	other := &models.Installation{ID: 20, RepositorySelection: "all", Account: &models.Account{ID: 200, Login: "globex", Type: "Organization"}}
	if err := tenancy.UpsertInstallation(ctx, owner, other); err != nil {
		t.Fatal(err)
	}
	users := map[string]int64{}
	for i, name := range []string{"builtin", "muted", "override", "noinbox", "outsider"} {
		id, err := identity.UpsertUser(ctx, owner, &models.User{ID: int64(i + 1), Login: name})
		if err != nil {
			t.Fatal(err)
		}
		users[name] = id
		installation := int64(10)
		if name == "outsider" {
			installation = 20
		}
		if err := tenancy.ReplaceUserInstallations(ctx, owner, id, []int64{installation}); err != nil {
			t.Fatal(err)
		}
	}
	// muted: account default push off. override: account default push off, organization push on.
	// noinbox: account default on, organization inbox off. builtin: no rows.
	if _, err := owner.Exec(ctx, `INSERT INTO notification_preferences (user_id, installation_id, category, push, inbox) VALUES
		($1, NULL, 'org_scores_ready', false, true),
		($2, NULL, 'org_scores_ready', false, true), ($2, 10, 'org_scores_ready', true, true),
		($3, NULL, 'org_scores_ready', true, true), ($3, 10, 'org_scores_ready', true, false),
		($3, NULL, 'org_sync_failed', false, false)`,
		users["muted"], users["override"], users["noinbox"]); err != nil {
		t.Fatal(err)
	}

	worker := &InstallationWorker{Notifications: system, Log: slog.New(slog.DiscardHandler)}
	args := ScoresReady(10, "acme", 7)
	job := &river.Job[queue.NotifyInstallation]{JobRow: &rivertype.JobRow{}, Args: args}
	if err := worker.Work(ctx, job); err != nil {
		t.Fatal(err)
	}
	var inboxes []int64
	rows, err := owner.Query(ctx, `SELECT user_id FROM notifications WHERE dedupe_key = $1 ORDER BY user_id`, args.DedupeKey)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		inboxes = append(inboxes, id)
	}
	want := []int64{users["builtin"], users["muted"], users["override"]}
	slices.Sort(want)
	if !slices.Equal(inboxes, want) {
		t.Fatalf("inbox rows for %v, want %v (noinbox and outsider excluded)", inboxes, want)
	}
	// The same job again inserts nothing and so pushes to nobody.
	if err := worker.Work(ctx, job); err != nil {
		t.Fatal(err)
	}
	var total int
	if err := owner.QueryRow(ctx, `SELECT count(*) FROM notifications`).Scan(&total); err != nil || total != 3 {
		t.Fatalf("after repeat: %d rows, err %v", total, err)
	}

	// Push resolution: organization row, then account default, then on.
	recipients, err := system.FanOutInstallation(ctx, storenotifications.InstallationFanOut{
		InstallationID: 10, Category: "org_scores_ready", DedupeKey: "scores:10:8", Title: "t", Body: "b", URL: "/"})
	if err != nil {
		t.Fatal(err)
	}
	push := map[int64]bool{}
	for _, r := range recipients {
		push[r.UserID] = r.Push
	}
	if len(push) != 3 || !push[users["builtin"]] || push[users["muted"]] || !push[users["override"]] {
		t.Fatalf("push choices = %v", push)
	}
	again, err := system.FanOutInstallation(ctx, storenotifications.InstallationFanOut{
		InstallationID: 10, Category: "org_scores_ready", DedupeKey: "scores:10:8", Title: "t", Body: "b", URL: "/"})
	if err != nil || len(again) != 0 {
		t.Fatalf("repeated fan-out returned %v, err %v", again, err)
	}
	// An account default inbox off applies when no organization row exists.
	failed, err := system.FanOutInstallation(ctx, storenotifications.InstallationFanOut{
		InstallationID: 10, Category: "org_sync_failed", DedupeKey: "sync_failed:10:x", Title: "t", Body: "b", URL: "/"})
	if err != nil || len(failed) != 3 || slices.ContainsFunc(failed, func(r storenotifications.Recipient) bool { return r.UserID == users["noinbox"] }) {
		t.Fatalf("sync failure recipients = %v, err %v", failed, err)
	}
}

func TestDigestJobUsesSingularCountsAndSkipsQuietWeeks(t *testing.T) {
	if _, ok := digestJob(10, storenotifications.Digest{Login: "acme", Repositories: 2}, 2026, 3); ok {
		t.Fatal("a week with no activity produced a digest")
	}
	job, ok := digestJob(10, storenotifications.Digest{Login: "acme", Commits: 1, Merged: 2, Reviews: 1, Repositories: 1}, 2026, 3)
	if !ok || job.Body != "1 commit, 2 pull requests merged, 1 review across 1 repository." ||
		job.DedupeKey != "digest:10:2026-W03" || job.Title != "Last week in acme" || job.URL != "/organizations/acme" {
		t.Fatalf("digest = %+v", job)
	}
}

func TestReleaseNotesFromTheChangelogReadAsPlainText(t *testing.T) {
	notes := "### Added\n\n- Install Gitorgasm as an app.\n  Pages work **offline**.\n\n" +
		"### Fixed\n\n- The [bell](https://example.com) count after `Mark all as read`.\n"
	want := "Added: Install Gitorgasm as an app. Pages work offline. Fixed: The bell count after Mark all as read."
	if got := plainNotes(notes); got != want {
		t.Fatalf("plainNotes =\n%q\nwant\n%q", got, want)
	}
}

func TestNewReleasesAnnouncesOnlyTheNewestOnFirstRunAndOldestFirstAfter(t *testing.T) {
	at := func(day int) *time.Time {
		v := time.Date(2026, 1, day, 0, 0, 0, 0, time.UTC)
		return &v
	}
	rel := func(tag string, day int) models.Release {
		return models.Release{TagName: tag, HTMLURL: "https://github.com/o/r/releases/" + tag, PublishedAt: at(day)}
	}
	all := []models.Release{rel("v4", 4), rel("v3", 3), {TagName: "draft", Draft: true, HTMLURL: "https://x", PublishedAt: at(5)},
		{TagName: "rc", Prerelease: true, HTMLURL: "https://x", PublishedAt: at(5)}, rel("v2", 2), rel("v1", 1)}
	tags := func(rs []models.Release) []string {
		out := make([]string, len(rs))
		for i, r := range rs {
			out[i] = r.TagName
		}
		return out
	}
	if got := tags(newReleases(all, false, time.Time{})); !slices.Equal(got, []string{"v4"}) {
		t.Fatalf("first run = %v", got)
	}
	if got := tags(newReleases(all, true, *at(2))); !slices.Equal(got, []string{"v2", "v3", "v4"}) {
		t.Fatalf("after v2 = %v", got)
	}
}
