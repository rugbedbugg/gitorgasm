package administration

import (
	"context"
	"errors"

	"github.com/upayanmazumder/gitorgasm/core/internal/administration"
	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	adminstore "github.com/upayanmazumder/gitorgasm/core/internal/store/administration"
)

type targetOutcome struct {
	status, code, remainingCode string
	stop                        bool
	resultID                    *int64
	resultSlug                  *string
}

type preparedTarget struct {
	login                string
	userID, invitationID int64
	team                 *models.TeamResource
	changes              models.TeamChanges
	prediction           targetOutcome
}

// precheck is strictly read-only. Plans and executions use this same live preparation;
// a prepared write never carries authorization across pacing or the final owner recheck.
func (w *Worker) precheck(ctx context.Context, op *adminstore.Execution, access *administration.Access, target adminstore.TargetResult) (preparedTarget, targetOutcome, error) {
	var p preparedTarget
	if target.TargetKind == administration.TargetLogin {
		if target.Login == nil {
			return p, targetOutcome{}, failed(errors.New("login target has no login"))
		}
		user, err := w.GitHub.UserByLogin(ctx, access.Token, *target.Login)
		if err != nil {
			return p, precheckFailure(err, "user_not_found"), nil
		}
		if user == nil || user.ID <= 0 || user.Login == "" {
			return p, unavailable(), nil
		}
		if user.Type != "User" {
			return p, terminal("failed", "not_a_user"), nil
		}
		p.login, p.userID = user.Login, user.ID
	}
	switch op.Kind {
	case administration.KindInvite, administration.KindMemberRemoval, administration.KindOrganizationRole:
		return w.precheckMember(ctx, op, access, p)
	case administration.KindTeamMembership, administration.KindTeamMemberRemoval:
		return w.precheckTeamMembership(ctx, op, access, p)
	case administration.KindInvitationCancellation:
		return w.precheckInvitation(ctx, access, target.TargetRef, p)
	case administration.KindTeamCreate, administration.KindTeamUpdate, administration.KindTeamDelete:
		return w.precheckTeam(ctx, op, access, target.TargetRef, p)
	default:
		return p, targetOutcome{}, failed(errors.New("unknown operation kind"))
	}
}
