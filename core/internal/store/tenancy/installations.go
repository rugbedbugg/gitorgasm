package tenancy

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy/tenancydb"
)

// UpsertInstallation mirrors an installation and its account.
func UpsertInstallation(ctx context.Context, q store.DBTX, inst *models.Installation) error {
	if inst.Account == nil {
		return errors.New("installation has no account")
	}
	perms := []byte("{}") // a nil map would marshal to JSON null, which the CHECK rejects
	if inst.Permissions != nil {
		var err error
		if perms, err = json.Marshal(inst.Permissions); err != nil {
			return err
		}
	}
	events := []byte("[]")
	if inst.Events != nil {
		var err error
		if events, err = json.Marshal(inst.Events); err != nil {
			return err
		}
	}
	return queries.UpsertInstallation(ctx, q, tenancydb.UpsertInstallationParams{
		AccountID: inst.Account.ID, Login: inst.Account.Name(), AccountType: inst.Account.Kind(),
		AvatarUrl: inst.Account.AvatarURL, InstallationID: inst.ID, RepositorySelection: inst.RepositorySelection,
		Permissions: perms, SuspendedAt: inst.SuspendedAt, Events: events,
	})
}

// SuspendInstallation marks a live installation suspended without touching any other field.
func SuspendInstallation(ctx context.Context, q store.DBTX, installationID int64, at time.Time) error {
	return queries.SuspendInstallation(ctx, q, tenancydb.SuspendInstallationParams{InstallationID: installationID, SuspendedAt: at})
}

// ReplaceUserInstallations removes stale grants while setting GitHub's current access list.
func ReplaceUserInstallations(ctx context.Context, q store.DBTX, userID int64, installationIDs []int64) error {
	if err := queries.DeleteStaleUserInstallations(ctx, q, tenancydb.DeleteStaleUserInstallationsParams{
		UserID: userID, InstallationIds: installationIDs,
	}); err != nil {
		return err
	}
	return queries.UpsertUserInstallations(ctx, q, tenancydb.UpsertUserInstallationsParams{
		UserID: userID, InstallationIds: installationIDs,
	})
}

// Organization is one entry of GET /v1/organizations.
type Organization struct {
	Login               string     `json:"login"`
	GitHubID            int64      `json:"github_id"`
	Type                string     `json:"type"`
	AvatarURL           *string    `json:"avatar_url"`
	InstallationID      int64      `json:"installation_id"`
	RepositorySelection string     `json:"repository_selection"`
	Suspended           bool       `json:"suspended"`
	RepositoryCount     int64      `json:"repository_count"`
	LastSyncedAt        *time.Time `json:"last_synced_at"`
}

// ListOrganizations first resolves current grants, then binds each installation
// before loading its directory metadata. It never widens repository RLS to an
// unscoped multi-installation read.
func ListOrganizations(ctx context.Context, q pgx.Tx, userID int64) ([]Organization, error) {
	rows, err := queries.ListUserOrganizations(ctx, q, userID)
	if err != nil {
		return nil, err
	}
	orgs := make([]Organization, len(rows))
	for i, row := range rows {
		orgs[i] = Organization{
			Login: row.Login, GitHubID: row.GithubID, Type: row.Type, AvatarURL: row.AvatarUrl,
			InstallationID: row.InstallationID, RepositorySelection: row.RepositorySelection, Suspended: row.Suspended,
		}
	}
	for idx := range orgs {
		o := &orgs[idx]
		if err := store.BindInstallation(ctx, q, userID, o.InstallationID); err != nil {
			return nil, err
		}
		summary, err := queries.GetOrganizationSyncSummary(ctx, q, tenancydb.GetOrganizationSyncSummaryParams{
			UserID: userID, InstallationID: o.InstallationID,
		})
		if err != nil {
			return nil, err
		}
		o.RepositoryCount, o.LastSyncedAt = summary.RepositoryCount, summary.LastSyncedAt
	}
	return orgs, nil
}

// AccessibleInstallation hides missing grants and chooses the newest account when a renamed login is reused.
func AccessibleInstallation(ctx context.Context, q store.DBTX, userID int64, login string) (int64, error) {
	id, err := queries.GetAccessibleInstallationID(ctx, q, tenancydb.GetAccessibleInstallationIDParams{UserID: userID, Login: login})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, store.ErrNotFound
	}
	return id, err
}

func InstallationLogin(ctx context.Context, q store.DBTX, installationID, userID int64) (string, error) {
	login, err := queries.GetInstallationLogin(ctx, q, tenancydb.GetInstallationLoginParams{UserID: userID, InstallationID: installationID})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", store.ErrNotFound
	}
	return login, err
}

// WorkerInstallationLogin requires an installation-bound worker transaction.
func WorkerInstallationLogin(ctx context.Context, q store.DBTX, installationID int64) (string, error) {
	login, err := queries.GetWorkerInstallationLogin(ctx, q, installationID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", store.ErrNotFound
	}
	return login, err
}

// WorkerAccountLogin returns the account login of an installation in any state. It requires an
// installation-bound worker transaction.
func WorkerAccountLogin(ctx context.Context, q store.DBTX, installationID int64) (string, error) {
	login, err := queries.GetWorkerAccountLogin(ctx, q, installationID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", store.ErrNotFound
	}
	return login, err
}

// PublicInstallation identifies an active organization installation by login.
type PublicInstallation struct {
	InstallationID int64
	Login          string
}

// GetPublicInstallation resolves an organization login to its active installation, returning
// only the installation ID and canonical login. Run it on the system pool; it is the single
// anonymous lookup that crosses tenants. It returns store.ErrNotFound when none exists.
func GetPublicInstallation(ctx context.Context, q store.DBTX, login string) (PublicInstallation, error) {
	row, err := queries.GetPublicInstallation(ctx, q, login)
	if errors.Is(err, pgx.ErrNoRows) {
		return PublicInstallation{}, store.ErrNotFound
	}
	return PublicInstallation{InstallationID: row.GithubID, Login: row.Login}, err
}
