package notifications

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
)

// Organization events. Producers insert the returned job in the transaction that records the change,
// so a rolled-back change never notifies.

func organizationPath(login string) string { return "/organizations/" + url.PathEscape(login) }

// permanentSyncFailures need a person to act; other codes notify only after the last attempt.
var permanentSyncFailures = map[string]bool{
	"installation_not_found": true, "installation_suspended": true, "github_invalid": true, "github_forbidden": true,
}

// SyncFailureFinal reports whether a failed sync pass should notify now.
func SyncFailureFinal(code string, lastAttempt bool) bool {
	return code != "" && (lastAttempt || permanentSyncFailures[code])
}

func syncFailureBody(code string) string {
	switch code {
	case "installation_not_found":
		return "GitHub no longer reports the Gitorgasm app on this organization. Reinstall it to resume updates."
	case "installation_suspended":
		return "The Gitorgasm app is suspended on this organization. Data stays as of the last sync."
	case "github_forbidden":
		return "GitHub refused access. Check the app's permissions on this organization."
	case "github_rate_limited":
		return "GitHub rate limits stopped the sync. It runs again automatically."
	case "github_unavailable":
		return "GitHub was unavailable. The sync runs again automatically."
	case "github_invalid":
		return "GitHub returned data the sync could not use. It runs again on the next schedule."
	case "interrupted":
		return "The sync stopped before it finished. It runs again on the next schedule."
	default:
		return "The sync stopped with an internal error. It runs again on the next schedule."
	}
}

// SyncFailed notifies the members of a failed sync, at most once per code and UTC day.
func SyncFailed(installationID int64, login, code string, now time.Time) queue.NotifyInstallation {
	return queue.NotifyInstallation{
		InstallationID: installationID,
		Category:       "org_sync_failed",
		DedupeKey:      fmt.Sprintf("sync_failed:%d:%s:%s", installationID, code, now.UTC().Format(time.DateOnly)),
		Title:          "Sync failed for " + login,
		Body:           syncFailureBody(code),
		URL:            organizationPath(login),
	}
}

// RepositoriesChanged notifies the members that a sync pass added or removed repositories.
func RepositoriesChanged(installationID int64, login string, added, removed int64, passStarted time.Time) queue.NotifyInstallation {
	return queue.NotifyInstallation{
		InstallationID: installationID,
		Category:       "org_repositories_changed",
		DedupeKey:      fmt.Sprintf("repos:%d:%s", installationID, passStarted.UTC().Format(time.RFC3339)),
		Title:          "Repositories changed in " + login,
		Body:           fmt.Sprintf("%s added, %d removed.", count(added, "repository", "repositories"), removed),
		URL:            organizationPath(login) + "/repositories",
	}
}

// ScoresReady notifies the members that a scoring generation is final.
func ScoresReady(installationID int64, login string, generation int64) queue.NotifyInstallation {
	return queue.NotifyInstallation{
		InstallationID: installationID,
		Category:       "org_scores_ready",
		DedupeKey:      fmt.Sprintf("scores:%d:%d", installationID, generation),
		Title:          "New scores for " + login,
		Body:           "Contributor, repository and team scores are up to date.",
		URL:            organizationPath(login) + "/scores",
	}
}

// AccessChanged notifies the members of a GitHub installation event. ok is false for actions that
// do not notify.
func AccessChanged(installationID int64, login, action string, now time.Time) (queue.NotifyInstallation, bool) {
	var body string
	switch action {
	case "suspend":
		body = "An owner suspended the Gitorgasm app. Data stays as of the last sync until it resumes."
	case "unsuspend":
		body = "An owner resumed the Gitorgasm app. Syncing starts again."
	case "new_permissions_accepted":
		body = "An owner accepted new app permissions. The next sync uses them."
	default:
		return queue.NotifyInstallation{}, false
	}
	return queue.NotifyInstallation{
		InstallationID: installationID,
		Category:       "org_access_changed",
		DedupeKey:      fmt.Sprintf("access:%d:%s:%s", installationID, action, now.UTC().Format(time.DateOnly)),
		Title:          "Access changed for " + login,
		Body:           body,
		URL:            organizationPath(login) + "/access",
	}, true
}

// Enqueue inserts the job that build returns inside tx, an installation-bound worker transaction.
// build receives the organization login; returning false skips the notification. An installation
// with no account row notifies nobody.
func Enqueue(ctx context.Context, tx pgx.Tx, client *river.Client[pgx.Tx], installationID int64,
	build func(login string) (queue.NotifyInstallation, bool),
) error {
	login, err := tenancy.WorkerAccountLogin(ctx, tx, installationID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	job, ok := build(login)
	if !ok {
		return nil
	}
	_, err = client.InsertTx(ctx, tx, job, nil)
	return err
}
