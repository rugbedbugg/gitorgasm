package administration

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/upayanmazumder/gitorgasm/core/internal/administration"
	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	adminstore "github.com/upayanmazumder/gitorgasm/core/internal/store/administration"
)

func (w *Worker) precheckTeamMembership(ctx context.Context, op *adminstore.Execution, access *administration.Access, p preparedTarget) (preparedTarget, targetOutcome, error) {
	if op.TeamSlug == nil {
		return p, targetOutcome{}, failed(errors.New("team operation has no team"))
	}
	team, err := w.GitHub.OrganizationTeam(ctx, access.Token, access.Organization, *op.TeamSlug)
	if err != nil {
		out := precheckFailure(err, "team_not_found")
		out.stop = true
		return p, out, nil
	}
	if !validTeam(team) || team.Slug != *op.TeamSlug {
		return p, unavailable(), nil
	}
	p.team = team
	m, err := w.GitHub.TeamMembership(ctx, access.Token, access.Organization, team.Slug, p.login)
	if err != nil && !github.IsKind(err, github.KindNotFound) {
		return p, precheckFailure(err, "user_not_found"), nil
	}
	if err == nil && (m == nil || (m.State != "active" && m.State != "pending")) {
		return p, unavailable(), nil
	}
	if op.Kind == administration.KindTeamMemberRemoval {
		if m == nil {
			return p, terminal("unchanged", "not_team_member"), nil
		}
		// Explicit removal includes maintainers; unlike member-add it never rewrites their role.
		p.prediction = terminal("succeeded", "team_member_removed")
	} else {
		if m != nil {
			return p, terminal("unchanged", "already_team_member"), nil
		}
		member, err := w.GitHub.MemberMembership(ctx, access.Token, access.Organization, p.login)
		if err != nil && !github.IsKind(err, github.KindNotFound) {
			return p, precheckFailure(err, "user_not_found"), nil
		}
		if err == nil && (member == nil || (member.State != "active" && member.State != "pending")) {
			return p, unavailable(), nil
		}
		p.prediction = terminal("invited", "team_invitation_sent")
		if member != nil && member.State == "active" {
			p.prediction = terminal("succeeded", "team_member_added")
		}
	}
	return p, targetOutcome{}, nil
}

func (w *Worker) precheckTeam(ctx context.Context, op *adminstore.Execution, access *administration.Access, ref string, p preparedTarget) (preparedTarget, targetOutcome, error) {
	if op.Kind != administration.KindTeamCreate {
		team, err := w.GitHub.OrganizationTeam(ctx, access.Token, access.Organization, ref)
		if github.IsKind(err, github.KindNotFound) && op.Kind == administration.KindTeamDelete {
			return p, terminal("unchanged", "team_not_found"), nil
		}
		if err != nil {
			return p, precheckFailure(err, "team_not_found"), nil
		}
		if !validTeam(team) || team.Slug != ref {
			return p, unavailable(), nil
		}
		p.team = team
	}
	if op.Kind == administration.KindTeamDelete {
		p.prediction = terminal("succeeded", "team_deleted")
		return p, targetOutcome{}, nil
	}
	var payload administration.TeamPayload
	if json.Unmarshal(op.Payload, &payload) != nil {
		return p, targetOutcome{}, failed(errors.New("invalid team payload"))
	}
	p.changes = models.TeamChanges{Name: payload.Name, Description: payload.Description, Privacy: payload.Privacy}
	if payload.Name != nil {
		for page := 1; ; page++ {
			teams, next, err := w.GitHub.OrganizationTeamsPage(ctx, access.Token, access.Organization, page)
			if err != nil {
				return p, precheckFailure(err, "team_not_found"), nil
			}
			for _, team := range teams {
				if team.ID <= 0 || team.Name == "" || team.Slug == "" {
					return p, unavailable(), nil
				}
				if strings.EqualFold(team.Name, *payload.Name) && (p.team == nil || team.ID != p.team.ID) {
					return p, terminal("failed", "team_conflict"), nil
				}
			}
			if !next {
				break
			}
		}
	}
	if op.Kind == administration.KindTeamCreate {
		p.prediction = terminal("succeeded", "team_created")
		return p, targetOutcome{}, nil
	}
	description := ""
	if p.team.Description != nil {
		description = *p.team.Description
	}
	if (payload.Name == nil || *payload.Name == p.team.Name) && (payload.Description == nil || *payload.Description == description) &&
		(payload.Privacy == nil || *payload.Privacy == p.team.Privacy) {
		out := terminal("unchanged", "team_unchanged")
		out.resultID, out.resultSlug = &p.team.ID, &p.team.Slug
		return p, out, nil
	}
	p.prediction = terminal("succeeded", "team_updated")
	return p, targetOutcome{}, nil
}
