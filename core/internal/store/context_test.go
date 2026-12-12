package store_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

// These are genuine authenticated logins, not owner connections with SET ROLE.
// Each attack has a visible source row; a silent zero-row INSERT cannot pass.
func TestTenantPoliciesAcrossRuntimeTables(t *testing.T) {
	owner := testdb.New(t)
	seedIsolation(t, owner)
	worker := testdb.Worker(t, owner)
	ctx := t.Context()
	cases := []struct {
		table, own, foreign string
		patch               map[string]any
	}{
		{"repositories", "github_id=101", "github_id=201", map[string]any{"installation_id": 20}},
		{"sync_state", "installation_id=10", "installation_id=20", map[string]any{"installation_id": 20}},
		{"contribution_runs", "id=1", "id=2", map[string]any{"installation_id": 20}},
		{"scoring_state", "installation_id=10", "installation_id=20", map[string]any{"installation_id": 20}},
		{"scoring_presets", "installation_id=10", "installation_id=20", map[string]any{"installation_id": 20}},
		{"score_snapshots", "installation_id=10", "installation_id=20", map[string]any{"installation_id": 20}},
		{"contribution_dirty_sources", "installation_id=10", "installation_id=20", map[string]any{"installation_id": 20}},
		{"contribution_commit_details", "installation_id=10", "installation_id=20", map[string]any{"installation_id": 20}},
		{"teams", "installation_id=10", "installation_id=20", map[string]any{"installation_id": 20}},
		{"organization_members", "installation_id=10", "installation_id=20", map[string]any{"installation_id": 20}},
		{"team_memberships", "installation_id=10", "installation_id=20", map[string]any{"installation_id": 20}},
		{"team_repositories", "installation_id=10", "installation_id=20", map[string]any{"installation_id": 20}},
		{"organization_invitations", "installation_id=10", "installation_id=20", map[string]any{"installation_id": 20}},
		{"people_sync_state", "installation_id=10", "installation_id=20", map[string]any{"installation_id": 20}},
		{"people_sync_runs", "id=1", "id=2", map[string]any{"installation_id": 20}},
		{"contribution_daily_rollups", "installation_id=10", "installation_id=20", map[string]any{"installation_id": 20}},
		{"contribution_events", "installation_id=10", "installation_id=20", map[string]any{"installation_id": 20}},
		{"contribution_events", "installation_id=10", "installation_id=20", map[string]any{"repository_id": 201}},
		{"contribution_run_repositories", "run_id=1", "run_id=2", map[string]any{"run_id": 2}},
		{"contribution_run_repositories", "run_id=1", "run_id=2", map[string]any{"repository_id": 201}},
		{"staged_contributions", "run_id=1", "run_id=2", map[string]any{"run_id": 2}},
		{"staged_contributions", "run_id=1", "run_id=2", map[string]any{"repository_id": 201}},
		{"repository_ingest_state", "repository_id=101", "repository_id=201", map[string]any{"repository_id": 201}},
		{"people_sync_pages", "run_id=1", "run_id=2", map[string]any{"run_id": 2}},
	}
	for _, tc := range cases {
		t.Run(tc.table+fmt.Sprint(tc.patch), func(t *testing.T) {
			name := pgx.Identifier{"public", tc.table}.Sanitize()
			assertCount(t, worker, "SELECT count(*) FROM "+name, 0)
			if err := store.WithWorker(ctx, worker, 10, func(tx pgx.Tx) error {
				var own, foreign int
				if err := tx.QueryRow(ctx, "SELECT count(*) FROM "+name+" WHERE "+tc.own).Scan(&own); err != nil {
					return err
				}
				if err := tx.QueryRow(ctx, "SELECT count(*) FROM "+name+" WHERE "+tc.foreign).Scan(&foreign); err != nil {
					return err
				}
				if own < 1 || foreign != 0 {
					return fmt.Errorf("visible own=%d foreign=%d", own, foreign)
				}
				tag, err := tx.Exec(ctx, "DELETE FROM "+name+" WHERE "+tc.foreign)
				if err == nil && tag.RowsAffected() != 0 {
					return errors.New("deleted another tenant's row")
				}
				return err
			}); err != nil {
				t.Fatal(err)
			}
			patch, err := json.Marshal(tc.patch)
			if err != nil {
				t.Fatal(err)
			}
			err = store.WithWorker(ctx, worker, 10, func(tx pgx.Tx) error {
				query := "INSERT INTO " + name + " OVERRIDING SYSTEM VALUE SELECT (jsonb_populate_record(NULL::" + name + ",to_jsonb(seed)||$1::jsonb)).* FROM " + name + " seed WHERE " + tc.own + " LIMIT 1"
				tag, err := tx.Exec(ctx, query, patch)
				if err == nil && tag.RowsAffected() != 1 {
					return errors.New("attack had no source row")
				}
				return err
			})
			assertDenied(t, err)
		})
	}
}

func TestAPIIdentityActorAndTenantBoundaries(t *testing.T) {
	owner := testdb.New(t)
	seedIsolation(t, owner)
	api := testdb.API(t, owner)
	ctx := t.Context()
	if err := store.WithUser(ctx, api, 1, func(tx pgx.Tx) error {
		for _, table := range []string{"users", "sessions", "user_installations", "installations", "accounts"} {
			assertCount(t, tx, "SELECT count(*) FROM public."+table, 1)
		}
		assertCount(t, tx, "SELECT count(*) FROM repositories", 0)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.WithInstallation(ctx, api, 1, 20, func(tx pgx.Tx) error {
		for _, table := range []string{"installations", "accounts", "repositories", "score_snapshots", "audit_events"} {
			assertCount(t, tx, "SELECT count(*) FROM public."+table, 0)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// User 3 has both grants. The installation binding still narrows every tenant
	// row, while receipt history remains limited to the original actor.
	if err := store.WithInstallation(ctx, api, 3, 10, func(tx pgx.Tx) error {
		assertCount(t, tx, "SELECT count(*) FROM repositories WHERE github_id=101", 1)
		assertCount(t, tx, "SELECT count(*) FROM repositories WHERE github_id=201", 0)
		assertCount(t, tx, "SELECT count(*) FROM administration_operations", 1)
		assertCount(t, tx, "SELECT count(*) FROM administration_targets", 1)
		assertCount(t, tx, "SELECT count(*) FROM audit_events", 2)
		_, err := tx.Exec(ctx, "UPDATE scoring_presets SET query='{"+`"period":{"days":7}`+"}' WHERE installation_id=10")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.WithInstallation(ctx, api, 1, 10, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE scoring_presets SET query='{"period":{"days":99}}' WHERE installation_id=20`)
		if err == nil && tag.RowsAffected() != 0 {
			return errors.New("updated a foreign preset")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var days int
	if err := owner.QueryRow(ctx, "SELECT (query->'period'->>'days')::integer FROM scoring_presets WHERE installation_id=10").Scan(&days); err != nil || days != 7 {
		t.Fatalf("own write days=%d err=%v", days, err)
	}
	if err := owner.QueryRow(ctx, "SELECT (query->'period'->>'days')::integer FROM scoring_presets WHERE installation_id=20").Scan(&days); err != nil || days != 30 {
		t.Fatalf("foreign write days=%d err=%v", days, err)
	}
	assertDenied(t, store.WithInstallation(ctx, api, 1, 10, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO audit_events(actor_user_id,installation_id,action) VALUES(2,10,'organization.forged')`)
		return err
	}))
	for _, attack := range []string{
		`INSERT INTO audit_events(actor_user_id,installation_id,action) VALUES(1,20,'organization.foreign')`,
		`INSERT INTO administration_operations SELECT (jsonb_populate_record(NULL::administration_operations,to_jsonb(o)||'{"installation_id":20}'::jsonb)).* FROM administration_operations o WHERE id='operation_a'`,
		`INSERT INTO administration_targets SELECT (jsonb_populate_record(NULL::administration_targets,to_jsonb(t)||'{"operation_id":"operation_b"}'::jsonb)).* FROM administration_targets t WHERE operation_id='operation_a'`,
	} {
		assertDenied(t, store.WithInstallation(ctx, api, 1, 10, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, attack)
			return err
		}))
	}
	// The privileged role is tested through its own login; raw inbox access has
	// no runtime RLS policy and remains exclusive to its system-store purpose.
	assertCount(t, testdb.System(t, owner), "SELECT count(*) FROM webhook_deliveries", 2)
}

func TestContextPoolReuseAndRoleEscalation(t *testing.T) {
	owner := testdb.New(t)
	seedIsolation(t, owner)
	ctx := t.Context()
	cfg := testdb.API(t, owner).Config()
	cfg.MaxConns = 1
	api, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(api.Close)
	for _, scope := range []struct{ user, installation, repository int64 }{{1, 10, 101}, {2, 20, 201}, {1, 10, 101}} {
		if err := store.WithInstallation(ctx, api, scope.user, scope.installation, func(tx pgx.Tx) error {
			var id int64
			if err := tx.QueryRow(ctx, "SELECT github_id FROM repositories").Scan(&id); err != nil {
				return err
			}
			if id != scope.repository {
				return fmt.Errorf("connection leaked repository %d", id)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		assertCount(t, api, "SELECT count(*) FROM repositories", 0)
	}
	rollback := errors.New("rollback binding")
	if err := store.WithInstallation(ctx, api, 1, 10, func(pgx.Tx) error { return rollback }); !errors.Is(err, rollback) {
		t.Fatal(err)
	}
	assertCount(t, api, "SELECT count(*) FROM repositories", 0)
	for _, role := range []string{"gitorgasm_worker", "gitorgasm_system", "gitorgasm"} {
		_, err := api.Exec(ctx, "SET ROLE "+pgx.Identifier{role}.Sanitize())
		assertDenied(t, err)
	}
	if err := store.WithWorker(ctx, api, 10, func(pgx.Tx) error { return nil }); err == nil {
		t.Fatal("API login became a worker")
	}
	tx, err := api.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SELECT set_config('app.worker','true',true),set_config('app.installation_id','20',true)"); err != nil {
		t.Fatal(err)
	}
	assertCount(t, tx, "SELECT count(*) FROM repositories", 0)
}

var errPublicRolledBack = errors.New("public transaction rolled back")

func TestPublicBindExposesOnlyPublicRepositoryData(t *testing.T) {
	owner := testdb.New(t)
	seedIsolation(t, owner)
	if _, err := owner.Exec(t.Context(), `
INSERT INTO repositories(github_id,installation_id,owner_id,name,full_name,private,fork,archived,synced_at)
VALUES(102,10,100,'secret','alpha/secret',true,false,false,now());
INSERT INTO contribution_events(installation_id,repository_id,event_id,user_id,user_login,kind,occurred_at,is_bot)
VALUES(10,102,'p',1,'alice','commit',now(),false);
INSERT INTO score_snapshots(installation_id,generation,query_key,result) VALUES(10,0,'public','{}'),(20,0,'public','{}');`); err != nil {
		t.Fatal(err)
	}
	api := testdb.API(t, owner)
	ctx := t.Context()
	if err := store.WithPublic(ctx, api, 0, time.Second, func(pgx.Tx) error { return nil }); err == nil {
		t.Fatal("expected rejection of a non-positive installation")
	}
	err := store.WithPublic(ctx, api, 10, 5*time.Second, func(tx pgx.Tx) error {
		assertCount(t, tx, "SELECT count(*) FROM repositories", 1)
		assertCount(t, tx, "SELECT count(*) FROM repositories WHERE github_id=102", 0)
		assertCount(t, tx, "SELECT count(*) FROM contribution_events", 1)
		assertCount(t, tx, "SELECT count(*) FROM contribution_events WHERE repository_id=102", 0)
		assertCount(t, tx, "SELECT count(*) FROM organization_members", 0)
		assertCount(t, tx, "SELECT count(*) FROM teams", 0)
		assertCount(t, tx, "SELECT count(*) FROM score_snapshots", 1)
		assertCount(t, tx, "SELECT count(*) FROM score_snapshots WHERE query_key='public' AND installation_id=10", 1)
		assertCount(t, tx, "SELECT count(*) FROM scoring_state", 1)
		assertCount(t, tx, "SELECT count(*) FROM installations", 1)
		assertCount(t, tx, "SELECT count(*) FROM accounts", 1)
		// The failed statement aborts the transaction; roll it back via the sentinel.
		if _, err := tx.Exec(ctx, "UPDATE scoring_state SET generation = generation + 1 WHERE installation_id=10"); err == nil {
			return errors.New("public transaction updated scoring_state")
		}
		return errPublicRolledBack
	})
	if !errors.Is(err, errPublicRolledBack) {
		t.Fatal(err)
	}
	// The binding does not outlive the transaction on a pooled connection.
	assertCount(t, api, "SELECT count(*) FROM repositories", 0)
}

func assertCount(t *testing.T, q store.DBTX, query string, want int) {
	t.Helper()
	var got int
	if err := q.QueryRow(t.Context(), query).Scan(&got); err != nil || got != want {
		t.Fatalf("%s: got=%d want=%d err=%v", query, got, want, err)
	}
}

func assertDenied(t *testing.T, err error) {
	t.Helper()
	var pgerr *pgconn.PgError
	if !errors.As(err, &pgerr) || pgerr.Code != "42501" {
		t.Fatalf("expected row/role permission denial, got %v", err)
	}
}

func seedIsolation(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	_, err := pool.Exec(t.Context(), `
INSERT INTO users(id,github_id,login) OVERRIDING SYSTEM VALUE VALUES(1,1,'alice'),(2,2,'bob'),(3,3,'dual');
INSERT INTO accounts(github_id,login,type) VALUES(100,'alpha','Organization'),(200,'beta','Organization');
INSERT INTO installations(github_id,account_id,repository_selection) VALUES(10,100,'all'),(20,200,'all');
INSERT INTO user_installations(user_id,installation_id) VALUES(1,10),(2,20),(3,10),(3,20);
INSERT INTO sessions(id_hash,user_id,key_version,github_token_sealed,expires_at)
VALUES(decode(repeat('01',32),'hex'),1,1,decode('01','hex'),now()+interval '1 day'),
      (decode(repeat('02',32),'hex'),2,1,decode('02','hex'),now()+interval '1 day');
INSERT INTO repositories(github_id,installation_id,owner_id,name,full_name,private,fork,archived,synced_at)
VALUES(101,10,100,'repo','alpha/repo',false,false,false,now()),(201,20,200,'repo','beta/repo',false,false,false,now());
INSERT INTO sync_state(installation_id) VALUES(10),(20);
INSERT INTO contribution_runs(id,installation_id,window_end) OVERRIDING SYSTEM VALUE VALUES(1,10,now()),(2,20,now());
INSERT INTO contribution_run_repositories(run_id,repository_id,commits_since,activity_since,phase)
VALUES(1,101,now(),now(),'commits'),(2,201,now(),now(),'commits');
INSERT INTO staged_contributions(run_id,repository_id,event_id,user_id,user_login,kind,occurred_at,is_bot)
VALUES(1,101,'a',1,'alice','commit',now(),false),(2,201,'b',2,'bob','commit',now(),false);
INSERT INTO contribution_events(installation_id,repository_id,event_id,user_id,user_login,kind,occurred_at,is_bot)
VALUES(10,101,'a',1,'alice','commit',now(),false),(20,201,'b',2,'bob','commit',now(),false);
INSERT INTO repository_ingest_state(repository_id,ingested_until) VALUES(101,now()),(201,now());
INSERT INTO scoring_state(installation_id) VALUES(10),(20);
INSERT INTO scoring_presets(installation_id,name,query) VALUES(10,'Default','{"period":{"days":30}}'),(20,'Default','{"period":{"days":30}}');
INSERT INTO score_snapshots(installation_id,generation,query_key,result) VALUES(10,0,'default','{}'),(20,0,'default','{}');
INSERT INTO contribution_dirty_sources(installation_id,repository_id,source_scope,event_time) VALUES(10,101,'commits',now()),(20,201,'commits',now());
INSERT INTO contribution_commit_details(installation_id,repository_id,sha,additions,deletions) VALUES(10,101,'a',1,0),(20,201,'b',1,0);
INSERT INTO teams(installation_id,github_id,slug,name,privacy) VALUES(10,50,'team','Team A','closed'),(20,60,'team','Team B','closed');
INSERT INTO organization_members(installation_id,github_user_id,login,role) VALUES(10,1,'alice','admin'),(20,2,'bob','admin');
INSERT INTO team_memberships(installation_id,team_id,github_user_id,login,role) VALUES(10,50,1,'alice','maintainer'),(20,60,2,'bob','maintainer');
INSERT INTO team_repositories(installation_id,team_id,repository_id) VALUES(10,50,101),(20,60,201);
INSERT INTO organization_invitations(installation_id,github_id,role,invited_at,team_count) VALUES(10,80,'direct_member',now(),0),(20,90,'direct_member',now(),0);
INSERT INTO people_sync_state(installation_id) VALUES(10),(20);
INSERT INTO people_sync_runs(id,installation_id) OVERRIDING SYSTEM VALUE VALUES(1,10),(2,20);
INSERT INTO people_sync_pages(run_id,resource,page_number,rows) VALUES(1,'teams',1,'[]'),(2,'teams',1,'[]');
INSERT INTO contribution_daily_rollups(installation_id,repository_id,user_id,day,kind,is_bot,event_count,additions,deletions)
VALUES(10,101,1,current_date,'commit',false,1,1,0),(20,201,2,current_date,'commit',false,1,1,0);
INSERT INTO administration_operations(id,installation_id,account_id,actor_user_id,session_hash,idempotency_key,fingerprint,kind,target_count)
VALUES('operation_a',10,100,1,decode(repeat('01',32),'hex'),'00000000-0000-0000-0000-000000000001',decode(repeat('01',32),'hex'),'invite',1),
('operation_b',20,200,2,decode(repeat('02',32),'hex'),'00000000-0000-0000-0000-000000000002',decode(repeat('02',32),'hex'),'invite',1),
('operation_other',10,100,3,decode(repeat('03',32),'hex'),'00000000-0000-0000-0000-000000000003',decode(repeat('03',32),'hex'),'invite',1);
INSERT INTO administration_targets(operation_id,position,target_kind,target_ref,login) VALUES('operation_a',0,'login','alice','alice'),('operation_b',0,'login','bob','bob'),('operation_other',0,'login','dual','dual');
INSERT INTO audit_events(actor_user_id,installation_id,action) VALUES(1,10,'organization.test'),(2,20,'organization.test'),(3,10,'organization.test');
INSERT INTO webhook_deliveries(delivery_id,event,payload) VALUES('a','ping',decode('01','hex')),('b','ping',decode('02','hex'));
`)
	if err != nil {
		t.Fatal(err)
	}
}
