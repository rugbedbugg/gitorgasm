package notifications

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	storenotifications "github.com/upayanmazumder/gitorgasm/core/internal/store/notifications"
)

const (
	releasesPerPass = 5
	releaseBodyMax  = 300
)

// ReleasesWorker turns new GitHub Releases of Repository into release notes.
type ReleasesWorker struct {
	river.WorkerDefaults[queue.PollReleases]
	Delivery
	GitHub     *github.Client
	Token      string // read-only public token; empty skips polling
	Repository string // owner/repo
}

func (w *ReleasesWorker) Work(ctx context.Context, _ *river.Job[queue.PollReleases]) error {
	if w.Token == "" {
		w.Log.InfoContext(ctx, "release polling skipped: GITHUB_PUBLIC_TOKEN is not set")
		return nil
	}
	owner, repo, _ := strings.Cut(w.Repository, "/")
	releases, err := w.GitHub.WithToken(w.Token).Releases(ctx, owner, repo, 20)
	if err != nil {
		return err
	}
	newestKey, newestAt, err := w.Notifications.NewestReleaseKey(ctx)
	if err != nil {
		return err
	}
	fresh := newReleases(releases, newestKey != "", newestAt)
	jobs := river.ClientFromContext[pgx.Tx](ctx)
	for _, r := range fresh {
		_, created, err := w.Notifications.InsertAnnouncement(ctx, releaseAnnouncement(r), jobs)
		if err != nil {
			return err
		}
		if created {
			w.Log.InfoContext(ctx, "release note queued", "tag", r.TagName)
		}
	}
	return nil
}

// newReleases keeps published, non-draft, non-prerelease releases newer than the stored newest one,
// oldest first, at most releasesPerPass. With nothing stored it keeps only the newest release, so a
// first deployment does not announce the project's history.
func newReleases(all []models.Release, stored bool, newestAt time.Time) []models.Release {
	var out []models.Release
	for _, r := range all {
		if r.Draft || r.Prerelease || r.PublishedAt == nil || !strings.HasPrefix(r.HTMLURL, "https://") {
			continue
		}
		// Equal times stay in: the announcement key drops the one already stored.
		if stored && r.PublishedAt.Before(newestAt) {
			continue
		}
		out = append(out, r)
	}
	// Newest first, then keep the newest few and deliver them oldest first.
	slices.SortFunc(out, func(a, b models.Release) int { return b.PublishedAt.Compare(*a.PublishedAt) })
	limit := releasesPerPass
	if !stored {
		limit = 1
	}
	out = out[:min(len(out), limit)]
	slices.Reverse(out)
	return out
}

var (
	markdownHeading = regexp.MustCompile(`^#{1,6}\s+(.+)$`)
	markdownBullet  = regexp.MustCompile(`^[-*+]\s+`)
	markdownLink    = regexp.MustCompile(`\[([^\]]+)\]\([^)]+\)`)
)

// plainNotes flattens CHANGELOG.md release notes ("### Added" then "- " bullets) into one line of
// text a push notification can show: "Added: First entry. Second entry."
func plainNotes(md string) string {
	parts := make([]string, 0, 8)
	for line := range strings.SplitSeq(md, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if m := markdownHeading.FindStringSubmatch(line); m != nil {
			line = m[1] + ":"
		}
		line = markdownBullet.ReplaceAllString(line, "")
		line = markdownLink.ReplaceAllString(line, "$1")
		line = strings.NewReplacer("**", "", "__", "", "`", "").Replace(line)
		parts = append(parts, line)
	}
	return strings.Join(strings.Fields(strings.Join(parts, " ")), " ")
}

func releaseAnnouncement(r models.Release) storenotifications.Announcement {
	title := r.TagName
	if r.Name != nil && strings.TrimSpace(*r.Name) != "" {
		title = strings.TrimSpace(*r.Name)
	}
	body := ""
	if r.Body != nil {
		body = plainNotes(*r.Body)
	}
	if body == "" {
		body = "Release " + r.TagName + " is out."
	}
	return storenotifications.Announcement{
		Kind: "release_note", Key: storenotifications.Clip("release:"+r.TagName, 100),
		Title: title, Body: storenotifications.Clip(body, releaseBodyMax), URL: r.HTMLURL,
		PublishedAt: *r.PublishedAt,
	}
}
