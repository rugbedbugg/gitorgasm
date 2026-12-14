package notifications

import (
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
	storenotifications "github.com/upayanmazumder/gitorgasm/core/internal/store/notifications"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
)

const maxOrganizations = 200

type categoryPreference struct {
	Category string `json:"category"`
	Push     bool   `json:"push"`
	Inbox    bool   `json:"inbox"`
}

type organizationPreference struct {
	Login          string               `json:"login"`
	InstallationID int64                `json:"installation_id"`
	Overrides      []categoryPreference `json:"overrides"`
}

type preferencesResponse struct {
	PushSupported bool                     `json:"push_supported"`
	Defaults      []categoryPreference     `json:"defaults"`
	Organizations []organizationPreference `json:"organizations"`
}

type organizationInput struct {
	Login     string               `json:"login"`
	Overrides []categoryPreference `json:"overrides"`
}

type preferencesInput struct {
	Defaults      []categoryPreference `json:"defaults"`
	Organizations []organizationInput  `json:"organizations"`
}

var errOrganization = errors.New("organization not found")

func (h *Handler) preferencesBody(p storenotifications.Preferences) preferencesResponse {
	out := preferencesResponse{PushSupported: h.VAPIDPublicKey != "",
		Defaults:      make([]categoryPreference, len(p.Defaults)),
		Organizations: make([]organizationPreference, len(p.Organizations))}
	for i, d := range p.Defaults {
		out.Defaults[i] = categoryPreference(d)
	}
	for i, o := range p.Organizations {
		out.Organizations[i] = organizationPreference{Login: o.Login, InstallationID: o.InstallationID,
			Overrides: make([]categoryPreference, len(o.Overrides))}
		for j, c := range o.Overrides {
			out.Organizations[i].Overrides[j] = categoryPreference(c)
		}
	}
	return out
}

// Preferences returns the caller's preferences with built-in defaults filled in.
func (h *Handler) Preferences(w http.ResponseWriter, r *http.Request, u *identity.SessionUser) {
	var prefs storenotifications.Preferences
	err := store.WithUser(r.Context(), h.Pool, u.UserID, func(tx pgx.Tx) error {
		var err error
		prefs, err = storenotifications.LoadPreferences(r.Context(), tx, u.UserID)
		return err
	})
	if err != nil {
		response.InternalError(h.Log, w, r, err)
		return
	}
	if err := response.CachedJSON(w, r, h.preferencesBody(prefs)); err != nil {
		response.InternalError(h.Log, w, r, err)
	}
}

// categories validates one list of preferences against allowed and rejects repeats.
func categories(in []categoryPreference, allowed func(string) bool) ([]storenotifications.CategoryPreference, bool) {
	out := make([]storenotifications.CategoryPreference, 0, len(in))
	seen := make(map[string]bool, len(in))
	for _, c := range in {
		if !allowed(c.Category) || seen[c.Category] {
			return nil, false
		}
		seen[c.Category] = true
		out = append(out, storenotifications.CategoryPreference(c))
	}
	return out, true
}

// SavePreferences replaces the caller's preferences with the payload.
func (h *Handler) SavePreferences(w http.ResponseWriter, r *http.Request, u *identity.SessionUser) {
	var in preferencesInput
	if !decode(w, r, &in) {
		return
	}
	if in.Defaults == nil || in.Organizations == nil || len(in.Organizations) > maxOrganizations {
		response.Error(w, r, http.StatusBadRequest, "invalid_request", "send defaults and at most 200 organizations")
		return
	}
	var want storenotifications.Preferences
	var ok bool
	if want.Defaults, ok = categories(in.Defaults, storenotifications.IsCategory); !ok {
		response.Error(w, r, http.StatusBadRequest, "invalid_category", "defaults hold unknown or repeated categories")
		return
	}
	logins := make(map[string]bool, len(in.Organizations))
	for _, o := range in.Organizations {
		key := strings.ToLower(o.Login)
		if o.Login == "" || len(o.Login) > 39 || logins[key] {
			response.Error(w, r, http.StatusBadRequest, "invalid_request", "organization logins must be present and unique")
			return
		}
		logins[key] = true
		overrides, ok := categories(o.Overrides, storenotifications.IsOrgCategory)
		if !ok {
			response.Error(w, r, http.StatusBadRequest, "invalid_category", "organization overrides take only org_* categories, once each")
			return
		}
		want.Organizations = append(want.Organizations, storenotifications.OrganizationPreference{Login: o.Login, Overrides: overrides})
	}
	var saved storenotifications.Preferences
	err := store.WithUser(r.Context(), h.Pool, u.UserID, func(tx pgx.Tx) error {
		for i := range want.Organizations {
			o := &want.Organizations[i]
			id, err := tenancy.AccessibleInstallation(r.Context(), tx, u.UserID, o.Login)
			if errors.Is(err, store.ErrNotFound) {
				return errOrganization
			}
			if err != nil {
				return err
			}
			o.InstallationID = id
		}
		if err := storenotifications.ReplacePreferences(r.Context(), tx, u.UserID, want); err != nil {
			return err
		}
		var err error
		saved, err = storenotifications.LoadPreferences(r.Context(), tx, u.UserID)
		return err
	})
	switch {
	case errors.Is(err, errOrganization):
		response.Error(w, r, http.StatusNotFound, "organization_not_found", "organization not found")
	case err != nil:
		response.InternalError(h.Log, w, r, err)
	default:
		response.JSON(w, http.StatusOK, h.preferencesBody(saved))
	}
}
