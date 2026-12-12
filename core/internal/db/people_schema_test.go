package db_test

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

func TestPeopleSchemaRejectsCrossInstallationAssociations(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()
	_, err := pool.Exec(ctx, `
		INSERT INTO accounts (github_id, login, type) VALUES (1, 'org-a', 'Organization'), (2, 'org-b', 'Organization');
		INSERT INTO installations (github_id, account_id, repository_selection) VALUES (11, 1, 'all'), (22, 2, 'all');
		INSERT INTO repositories (github_id, installation_id, owner_id, name, full_name, private, fork, archived, synced_at)
		    VALUES (101, 11, 1, 'repo', 'org-a/repo', false, false, false, now()),
		           (202, 22, 2, 'repo', 'org-b/repo', false, false, false, now());
		INSERT INTO teams (installation_id, github_id, slug, name, description, privacy)
		    VALUES (11, 1001, 'team-a', 'Team A', '', 'closed'), (22, 2002, 'team-b', 'Team B', '', 'closed');
		INSERT INTO organization_invitations (installation_id, github_id, role, invited_at, team_count)
		    VALUES (11, 3003, 'direct_member', now(), 0);
	`)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		sql  string
	}{
		{"foreign_repository", `INSERT INTO team_repositories (installation_id, team_id, repository_id) VALUES (11, 1001, 202)`},
		{"foreign_team", `INSERT INTO team_repositories (installation_id, team_id, repository_id) VALUES (11, 2002, 101)`},
		{"foreign_team_membership", `INSERT INTO team_memberships (installation_id, team_id, github_user_id, login, role) VALUES (11, 2002, 99, 'member', 'member')`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := pool.Exec(ctx, tc.sql)
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.Code != "23503" {
				t.Fatalf("expected foreign-key rejection, got %v", err)
			}
		})
	}
	if _, err := pool.Exec(ctx, `INSERT INTO team_repositories (installation_id, team_id, repository_id) VALUES (11, 1001, 101)`); err != nil {
		t.Fatalf("same-installation association: %v", err)
	}
}
