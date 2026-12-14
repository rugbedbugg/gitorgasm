package notifications

import (
	"context"
	"slices"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/notifications/notificationsdb"
)

// Categories lists every notification category, inbox order.
var Categories = []string{"product_update", "release_note", "org_sync_failed",
	"org_scores_ready", "org_access_changed", "org_repositories_changed", "org_weekly_digest"}

// OrgCategories lists the categories an organization override may set.
var OrgCategories = Categories[2:]

// IsCategory reports whether s is a notification category.
func IsCategory(s string) bool { return slices.Contains(Categories, s) }

// IsOrgCategory reports whether s may take an organization override.
func IsOrgCategory(s string) bool { return slices.Contains(OrgCategories, s) }

// CategoryPreference is one category's push and inbox choice.
type CategoryPreference struct {
	Category string
	Push     bool
	Inbox    bool
}

// OrganizationPreference holds the overrides of one organization.
type OrganizationPreference struct {
	Login          string
	InstallationID int64
	Overrides      []CategoryPreference
}

// Preferences is a user's whole preference set. Defaults always holds every category.
type Preferences struct {
	Defaults      []CategoryPreference
	Organizations []OrganizationPreference
}

// LoadPreferences reads the caller's rows and fills a missing default with push and inbox on.
// Overrides for organizations the caller can no longer access are left out.
func LoadPreferences(ctx context.Context, q store.DBTX, userID int64) (Preferences, error) {
	rows, err := queries.ListPreferences(ctx, q, userID)
	if err != nil {
		return Preferences{}, err
	}
	out := Preferences{Defaults: make([]CategoryPreference, len(Categories)), Organizations: []OrganizationPreference{}}
	for i, c := range Categories {
		out.Defaults[i] = CategoryPreference{Category: c, Push: true, Inbox: true}
	}
	for _, r := range rows {
		pref := CategoryPreference{Category: r.Category, Push: r.Push, Inbox: r.Inbox}
		switch {
		case r.InstallationID == nil:
			if i := slices.Index(Categories, r.Category); i >= 0 {
				out.Defaults[i] = pref
			}
		case r.Login != nil:
			n := len(out.Organizations)
			if n == 0 || out.Organizations[n-1].InstallationID != *r.InstallationID {
				out.Organizations = append(out.Organizations, OrganizationPreference{
					Login: *r.Login, InstallationID: *r.InstallationID, Overrides: []CategoryPreference{}})
				n++
			}
			out.Organizations[n-1].Overrides = append(out.Organizations[n-1].Overrides, pref)
		}
	}
	return out, nil
}

// ReplacePreferences makes p the caller's whole preference set. The caller validates categories
// and resolves each organization to an installation it can access, in the same transaction.
func ReplacePreferences(ctx context.Context, q store.DBTX, userID int64, p Preferences) error {
	if err := queries.DeletePreferences(ctx, q, userID); err != nil {
		return err
	}
	var arg notificationsdb.InsertPreferencesParams
	arg.UserID = userID
	add := func(installationID int64, c CategoryPreference) {
		arg.InstallationIds = append(arg.InstallationIds, installationID)
		arg.Categories = append(arg.Categories, c.Category)
		arg.Pushes = append(arg.Pushes, c.Push)
		arg.Inboxes = append(arg.Inboxes, c.Inbox)
	}
	for _, c := range p.Defaults {
		add(0, c)
	}
	for _, o := range p.Organizations {
		for _, c := range o.Overrides {
			add(o.InstallationID, c)
		}
	}
	if len(arg.Categories) == 0 {
		return nil
	}
	return queries.InsertPreferences(ctx, q, arg)
}
