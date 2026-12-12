package administration

import (
	"context"
	"errors"
	"strconv"

	"github.com/upayanmazumder/gitorgasm/core/internal/administration"
)

func (w *Worker) precheckInvitation(ctx context.Context, access *administration.Access, ref string, p preparedTarget) (preparedTarget, targetOutcome, error) {
	id, err := strconv.ParseInt(ref, 10, 64)
	if err != nil || id <= 0 {
		return p, targetOutcome{}, failed(errors.New("invalid invitation reference"))
	}
	found := false
	// Exhaust the live list before trusting absence or issuing a write. Email-only
	// invitations have null logins and are identified solely by this org-scoped ID.
	for page := 1; ; page++ {
		invitations, next, err := w.GitHub.OrganizationInvitationsPage(ctx, access.Token, access.Organization, page)
		if err != nil {
			return p, precheckFailure(err, "organization_not_found"), nil
		}
		for _, invitation := range invitations {
			if invitation.ID <= 0 {
				return p, unavailable(), nil
			}
			if invitation.ID == id {
				found = true
			}
		}
		if !next {
			break
		}
	}
	if !found {
		return p, terminal("unchanged", "invitation_absent"), nil
	}
	p.invitationID = id
	p.prediction = terminal("succeeded", "invitation_cancelled")
	return p, targetOutcome{}, nil
}
