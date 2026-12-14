package webhook

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	notifyjobs "github.com/upayanmazumder/gitorgasm/core/internal/jobs/notifications"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
)

// webhookPayload holds the fields Gitorgasm reads from supported events.
type webhookPayload struct {
	Action       string               `json:"action"`
	Installation *models.Installation `json:"installation"`
	Sender       *struct {
		ID int64 `json:"id"`
	} `json:"sender"`
	Repository *struct {
		ID int64 `json:"id"`
	} `json:"repository"`
	Ref         string         `json:"ref"`
	Forced      bool           `json:"forced"`
	PullRequest *webhookObject `json:"pull_request"`
	Issue       *webhookObject `json:"issue"`
	Comment     *webhookObject `json:"comment"`
}

// apply commits state and follow-up jobs together; subsequent syncs resolve duplicate or reordered webhooks.
func (w *Worker) apply(ctx context.Context, event string, p *webhookPayload, receivedAt time.Time) error {
	if event == "github_app_authorization" {
		if p.Action == "revoked" && p.Sender != nil {
			return w.Deliveries.RevokeGitHubUser(ctx, p.Sender.ID)
		}
		return nil
	}
	if p.Installation == nil || p.Installation.ID <= 0 {
		if event == "installation" {
			return errors.New("installation event without installation")
		}
		return nil
	}
	if event == "installation" {
		if p.Action == "deleted" {
			w.GitHub.ForgetInstallation(p.Installation.ID)
			return w.Deliveries.RevokeInstallation(ctx, p.Installation.ID)
		}
		if err := w.Deliveries.BootstrapInstallation(ctx, p.Installation, river.ClientFromContext[pgx.Tx](ctx)); err != nil {
			return err
		}
	}
	if err := store.WithWorker(ctx, w.Pool, p.Installation.ID, func(tx pgx.Tx) error {
		client := river.ClientFromContext[pgx.Tx](ctx)
		enqueueSync := func(id int64) error {
			if err := tenancy.SyncRequested(ctx, tx, id); err != nil {
				return err
			}
			_, err := client.InsertTx(ctx, tx, queue.SyncInstallation{InstallationID: id}, nil)
			return err
		}
		switch event {
		case "installation":
			// ADR 0009: a payload may only narrow access. An old created or unsuspend body must not undo an
			// uninstall or suspension, so the sync re-reads the installation from GitHub instead.
			if p.Action == "suspend" {
				at := receivedAt
				if p.Installation.SuspendedAt != nil {
					at = *p.Installation.SuspendedAt
				}
				if err := tenancy.SuspendInstallation(ctx, tx, p.Installation.ID, at); err != nil {
					return err
				}
			}
			if err := notifyjobs.Enqueue(ctx, tx, client, p.Installation.ID, func(login string) (queue.NotifyInstallation, bool) {
				return notifyjobs.AccessChanged(p.Installation.ID, login, p.Action, receivedAt)
			}); err != nil {
				return err
			}
			return enqueueSync(p.Installation.ID)
		case "installation_repositories", "repository":
			return enqueueSync(p.Installation.ID)
		case "organization":
			if err := enqueueSync(p.Installation.ID); err != nil {
				return err
			}
			_, err := client.InsertTx(ctx, tx, queue.SyncPeople{InstallationID: p.Installation.ID}, nil)
			return err
		case "membership", "member", "team", "team_add":
			if _, err := tenancy.WorkerInstallationLogin(ctx, tx, p.Installation.ID); errors.Is(err, store.ErrNotFound) {
				return nil
			} else if err != nil {
				return err
			}
			_, err := client.InsertTx(ctx, tx, queue.SyncPeople{InstallationID: p.Installation.ID}, nil)
			return err
		case "push", "pull_request", "pull_request_review", "pull_request_review_comment", "issues", "issue_comment":
			return w.dirtyContribution(ctx, tx, client, event, p, receivedAt)
		default:
			return nil // ping and unsubscribed events are acknowledged without action.
		}
	}); err != nil {
		return err
	}
	// The installer's next request re-reads their GitHub grants, so a new org shows without re-login.
	if p.Sender != nil && p.Sender.ID > 0 && grantsChanged(event, p.Action) {
		return w.Deliveries.ExpireUserGrants(ctx, p.Sender.ID)
	}
	return nil
}

func grantsChanged(event, action string) bool {
	switch event {
	case "installation":
		return action == "created" || action == "new_permissions_accepted" || action == "unsuspend"
	case "installation_repositories":
		return true
	default:
		return false
	}
}
