package db_test

import (
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/upayanmazumder/gitorgasm/core/internal/db"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

func TestRuntimeLoginsCannotEscalateOrRotateAcrossTenants(t *testing.T) {
	owner := testdb.New(t)
	ctx := t.Context()
	for _, tc := range []struct {
		role string
		pool *pgxpool.Pool
	}{
		{"gitorgasm_api", testdb.API(t, owner)},
		{"gitorgasm_worker", testdb.Worker(t, owner)},
		{"gitorgasm_system", testdb.System(t, owner)},
	} {
		t.Run(tc.role, func(t *testing.T) {
			if err := db.ValidateRuntimeRole(ctx, tc.pool, tc.role); err != nil {
				t.Fatal(err)
			}
			if err := db.ValidateRuntimeRole(ctx, owner, tc.role); err == nil {
				t.Fatal("owner accepted as runtime login")
			}
			if _, err := tc.pool.Exec(ctx, "SET ROLE "+pgx.Identifier{owner.Config().ConnConfig.User}.Sanitize()); err == nil {
				t.Fatal("runtime login escalated to owner role")
			}
			if tc.role != "gitorgasm_system" {
				if _, err := tc.pool.Exec(ctx, "SET ROLE gitorgasm_system"); err == nil {
					t.Fatal("tenant login escalated to system role")
				}
				if err := db.ValidateRotationRole(ctx, tc.pool); err == nil {
					t.Fatal("tenant login accepted for unrestricted credential rotation")
				}
			} else if err := db.ValidateRotationRole(ctx, tc.pool); err != nil {
				t.Fatal(err)
			}
			var migrationWrite, schemaCreate bool
			if err := tc.pool.QueryRow(ctx, `SELECT
                has_table_privilege(current_user, 'public.goose_db_version', 'INSERT'),
                has_schema_privilege(current_user, 'public', 'CREATE')`).Scan(&migrationWrite, &schemaCreate); err != nil {
				t.Fatal(err)
			}
			if migrationWrite || schemaCreate {
				t.Fatal("runtime login can modify the schema or migration history")
			}
		})
	}
}

func TestProvisionRolesSupportsExistingCluster(t *testing.T) {
	owner := testdb.New(t)
	ctx := t.Context()
	admin, err := pgx.Connect(ctx, os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = admin.Close(ctx) }()
	for range 2 {
		if err := db.ProvisionRoles(ctx, admin, db.RolePasswords{}); err != nil {
			t.Fatal(err)
		}
		if err := db.GrantRoles(ctx, owner); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.ValidateRuntimeRole(ctx, testdb.API(t, owner), "gitorgasm_api"); err != nil {
		t.Fatal(err)
	}
}
