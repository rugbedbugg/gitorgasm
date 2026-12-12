package administration

import (
	"context"
	"errors"

	"github.com/upayanmazumder/gitorgasm/core/internal/administration"
	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	adminstore "github.com/upayanmazumder/gitorgasm/core/internal/store/administration"
)

func (w *Worker) precheckMember(ctx context.Context, op *adminstore.Execution, access *administration.Access, p preparedTarget) (preparedTarget, targetOutcome, error) {
	if op.Kind == administration.KindMemberRemoval && p.userID == access.Actor.GitHubID {
		return p, terminal("failed", "self_removal_forbidden"), nil
	}
	if op.Kind == administration.KindOrganizationRole && op.Role != nil && *op.Role == administration.RoleMember && p.userID == access.Actor.GitHubID {
		return p, terminal("failed", "self_demotion_forbidden"), nil
	}
	m, err := w.GitHub.MemberMembership(ctx, access.Token, access.Organization, p.login)
	if err != nil && !github.IsKind(err, github.KindNotFound) {
		return p, precheckFailure(err, "user_not_found"), nil
	}
	if err == nil && (m == nil || (m.State != "active" && m.State != "pending")) {
		return p, unavailable(), nil
	}
	switch op.Kind {
	case administration.KindInvite:
		if m != nil && m.State == "active" {
			return p, terminal("unchanged", "already_member"), nil
		}
		if m != nil && m.State == "pending" {
			return p, terminal("unchanged", "already_invited"), nil
		}
		p.prediction = terminal("invited", "invitation_sent")
	case administration.KindMemberRemoval:
		if m == nil {
			return p, terminal("unchanged", "not_member"), nil
		}
		if m.User != nil && m.User.ID == access.Actor.GitHubID {
			return p, terminal("failed", "self_removal_forbidden"), nil
		}
		p.prediction = terminal("succeeded", "member_removed")
	case administration.KindOrganizationRole:
		if op.Role == nil {
			return p, targetOutcome{}, failed(errors.New("role change has no role"))
		}
		if m == nil || m.State != "active" {
			return p, terminal("failed", "active_member_required"), nil
		}
		if *op.Role == administration.RoleMember && m.User != nil && m.User.ID == access.Actor.GitHubID {
			return p, terminal("failed", "self_demotion_forbidden"), nil
		}
		if m.Role == *op.Role {
			return p, terminal("unchanged", "role_unchanged"), nil
		}
		p.prediction = terminal("succeeded", "role_changed")
	}
	return p, targetOutcome{}, nil
}
