package db_test

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

func TestInstallationActorsNeedsTheCallersOwnGrant(t *testing.T) {
	owner := testdb.New(t)
	ctx := t.Context()
	if _, err := owner.Exec(ctx, `
		INSERT INTO accounts (github_id, login, type) VALUES (1, 'org-a', 'Organization'), (2, 'org-b', 'Organization');
		INSERT INTO installations (github_id, account_id, repository_selection) VALUES (11, 1, 'all'), (22, 2, 'all');
		INSERT INTO users (id, github_id, login) OVERRIDING SYSTEM VALUE VALUES (1, 101, 'alice'), (2, 102, 'bob'), (3, 103, 'carol');
		INSERT INTO user_installations (user_id, installation_id) VALUES (1, 11), (2, 11), (3, 22);
	`); err != nil {
		t.Fatal(err)
	}
	api := testdb.API(t, owner)
	read := func(caller, installation int64) []string {
		t.Helper()
		var logins []string
		err := pgx.BeginFunc(ctx, api, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `SELECT set_config('app.user_id', $1::bigint::text, true)`, caller); err != nil {
				return err
			}
			rows, err := tx.Query(ctx, `SELECT login || ':' || github_id FROM app_installation_actors($1) ORDER BY user_id`, installation)
			if err != nil {
				return err
			}
			logins, err = pgx.CollectRows(rows, pgx.RowTo[string])
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return logins
	}
	if got := read(1, 11); len(got) != 2 || got[0] != "alice:101" || got[1] != "bob:102" {
		t.Fatalf("granted caller = %q, want alice and bob", got)
	}
	if got := read(3, 11); len(got) != 0 {
		t.Fatalf("caller without a grant on 11 = %q, want nothing", got)
	}
	if got := read(1, 22); len(got) != 0 {
		t.Fatalf("caller reading another installation = %q, want nothing", got)
	}
	_, err := testdb.Worker(t, owner).Exec(ctx, `SELECT * FROM app_installation_actors(11)`)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
		t.Fatalf("worker call = %v, want permission denied", err)
	}
}
