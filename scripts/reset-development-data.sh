#!/usr/bin/env bash
# Operator-only; never called by deploys. See docs/local-development.md.
set -euo pipefail

refuse() { printf 'Reset refused: %s\n' "$*" >&2; exit 1; }
usage() {
  printf '%s\n' 'Usage: bash scripts/reset-development-data.sh --context CONTEXT --confirm "RESET gitorgasm DEVELOPMENT DATA on CONTEXT"'
}
context=''
confirmation=''
while (($#)); do
  case "$1" in
    --context)
      (($# >= 2)) && [[ -z "$context" && -n "$2" ]] || refuse 'missing or duplicate --context'
      context=$2; shift 2 ;;
    --confirm)
      (($# >= 2)) && [[ -z "$confirmation" && -n "$2" ]] || refuse 'missing or duplicate --confirm'
      confirmation=$2; shift 2 ;;
    --help) (($# == 1)) && [[ -z "$context$confirmation" ]] || refuse 'unexpected --help'; usage; exit 0 ;;
    *) refuse 'unknown argument (namespace and database are not configurable)' ;;
  esac
done
[[ "$context" =~ ^[[:alnum:]][[:alnum:].:/@_-]*$ ]] || refuse 'an explicit valid --context is required'
[[ "$confirmation" == "RESET gitorgasm DEVELOPMENT DATA on $context" ]] || refuse 'exact context-bound destructive confirmation is required'
command -v kubectl >/dev/null || refuse 'kubectl is required'
command -v jq >/dev/null || refuse 'jq is required'
kube=(kubectl --context "$context" --namespace gitorgasm --request-timeout=20s)

# List all namespace Pods, not just ready/running Pods or one current ReplicaSet.
deployments=$("${kube[@]}" get deployments api worker --output=json)
jq -e '
  (.items | length == 2) and
  ([.items[].metadata.name] | sort == ["api", "worker"]) and
  all(.items[];
    .metadata.namespace == "gitorgasm" and .spec.replicas == 0 and
    .spec.selector.matchLabels["app.kubernetes.io/name"] == .metadata.name)
' <<<"$deployments" >/dev/null || refuse 'api and worker must both have GitOps desired replicas 0 in gitorgasm'
pods=$("${kube[@]}" get pods --output=json)
jq -e '
  (.items | type == "array") and
  all(.items[]; .metadata.namespace == "gitorgasm") and
  all(.items[];
    (.metadata.labels["app.kubernetes.io/name"] != "api") and
    (.metadata.labels["app.kubernetes.io/name"] != "worker") and
    (.metadata.name | test("^(api|worker)-") | not) and
    (any(.metadata.ownerReferences[]?; .kind == "ReplicaSet" and (.name | test("^(api|worker)-"))) | not))
' <<<"$pods" >/dev/null || refuse 'API/worker Pods still exist (including terminating Pods); keep GitOps maintenance active'

# Password stays inside postgres-0; neither a Secret read nor a host DB connection.
# shellcheck disable=SC2016
"${kube[@]}" exec -i postgres-0 --container postgres -- sh -eu -c '
  [ "${POSTGRES_DB:-}" = gitorgasm ] && [ "${POSTGRES_USER:-}" = gitorgasm ] || {
    echo "Reset refused: unexpected container database identity" >&2; exit 1;
  }
  [ -n "${POSTGRES_PASSWORD:-}" ] || { echo "Reset refused: missing container credential" >&2; exit 1; }
  unset PGOPTIONS PGSERVICE PGSERVICEFILE PGHOSTADDR PGPASSFILE
  export PGPASSWORD="$POSTGRES_PASSWORD" PGHOST=/var/run/postgresql PGPORT=5432
  export PGAPPNAME=gitorgasm-development-reset
  exec psql -X -w --username=gitorgasm --dbname=gitorgasm --set=ON_ERROR_STOP=1 --quiet
' <<'SQL'
BEGIN;
SET LOCAL search_path = pg_catalog;
SET LOCAL lock_timeout = '5s';
SET LOCAL statement_timeout = '30s';
DO $reset$
DECLARE
  -- App migrations 1..24; River v0.51.1 main migrations 1..8.
  -- River migration 7 dropped river_client / river_client_queue.
  data_tables constant text[] := ARRAY[
    'accounts', 'administration_operations', 'administration_targets', 'announcements', 'audit_events',
    'contribution_commit_details', 'contribution_daily_rollups', 'contribution_dirty_sources',
    'contribution_events', 'contribution_run_repositories', 'contribution_runs',
    'installation_graphql_budgets', 'installation_request_budgets', 'installations',
    'notification_preferences', 'notifications', 'organization_invitations', 'organization_members',
    'people_sync_pages', 'people_sync_runs', 'people_sync_state', 'public_reports', 'push_subscriptions',
    'repositories', 'repository_ingest_state',
    'river_job', 'river_leader', 'river_notification', 'river_queue',
    'score_snapshots', 'scoring_presets', 'scoring_state', 'sessions',
    'staged_contributions', 'sync_state', 'team_memberships', 'team_repositories', 'teams',
    'user_installations', 'users', 'webhook_deliveries'
  ];
  metadata_tables constant text[] := ARRAY['goose_db_version', 'river_migration'];
  sequence_names constant text[] := ARRAY[
    'announcements_id_seq', 'audit_events_id_seq', 'contribution_runs_id_seq', 'goose_db_version_id_seq',
    'notifications_id_seq', 'people_sync_runs_id_seq', 'river_job_id_seq', 'river_notification_id_seq',
    'users_id_seq'
  ];
  helper_hashes constant jsonb := '{"app_installation_allowed":"6563c541c691229f00bed132c3827a87","app_tenant_allowed":"f6f4560e5c6d6eefd90292b6aeaa2168","app_account_allowed":"53ef7106bbc36b1fa87351e6da627111","app_administration_has_capacity":"77bbe98c38e2c15fb9e8b5158c3a1a16","app_public_installation_allowed":"23da935e06dc116c5f08cae4b247b8d3","app_release_transferred_repositories":"6b1bd993fee4d748cb931adffaf4664c","app_installation_actors":"8872af6e8afaf778595d95422c22263b"}';
  trigger_hashes constant jsonb := '{
    "staged_contributions.count_staged_checkpoint_events":"fa9c0d0a8a7f156449eedac9ca1fbe1e",
    "score_snapshots.require_provisional_snapshot":"0d54a577e59596576aa12878698750ad",
    "contribution_runs.require_repository_publication_finalization":"9be1929902819ddde91a950a4ce18865",
    "contribution_run_repositories.stamp_repository_checkpoint":"04ad375fcb48e18fee584163ecc6d658"
  }';
  trigger_function_hashes constant jsonb := '{
    "count_staged_checkpoint_events":"0e1b096c7e4d659b5349a6037d6acb87",
    "require_provisional_snapshot":"266fddd752afc6ccec0517571e8e901a",
    "require_repository_publication_finalization":"167f5a3e65b2927f524d8767becfc3a2",
    "stamp_repository_checkpoint":"7af3efeb815810f1f430044bc6279afe"
  }';
  policy_groups constant jsonb := '[
  {
    "tables": [
      "accounts"
    ],
    "polname": "account_scope",
    "check_hash": "e577e862c22a4ec615b1459f65f7e5db",
    "using_hash": "e577e862c22a4ec615b1459f65f7e5db"
  },
  {
    "tables": [
      "administration_operations"
    ],
    "polname": "actor_tenant_scope",
    "check_hash": "e96d629c4d5658136703219f74b4e2ef",
    "using_hash": "b88029161a592d490532aaaae7493156"
  },
  {
    "tables": [
      "installations"
    ],
    "polname": "installation_scope",
    "check_hash": "b54d4e20fe4a080fb3f31fc3e020a8d7",
    "using_hash": "b54d4e20fe4a080fb3f31fc3e020a8d7"
  },
  {
    "tables": [
      "repository_ingest_state"
    ],
    "polname": "parent_scope",
    "check_hash": "6c62b241dbdbc10ea17c1a78ef8bc1f8",
    "using_hash": "6c62b241dbdbc10ea17c1a78ef8bc1f8"
  },
  {
    "tables": [
      "people_sync_pages"
    ],
    "polname": "parent_scope",
    "check_hash": "6fd4eccdbe6cc4c973ae636063e423c7",
    "using_hash": "6fd4eccdbe6cc4c973ae636063e423c7"
  },
  {
    "tables": [
      "administration_targets"
    ],
    "polname": "parent_scope",
    "check_hash": "9886578a59371dd4f09bd124916e91e3",
    "using_hash": "9886578a59371dd4f09bd124916e91e3"
  },
  {
    "tables": [
      "staged_contributions"
    ],
    "polname": "parent_scope",
    "check_hash": "db32276578ad7178131beb3488a1968c",
    "using_hash": "db32276578ad7178131beb3488a1968c"
  },
  {
    "tables": [
      "contribution_run_repositories"
    ],
    "polname": "parent_scope",
    "check_hash": "fdd55b04ce433c9f61e8c641deeef030",
    "using_hash": "fdd55b04ce433c9f61e8c641deeef030"
  },
  {
    "tables": [
      "contribution_commit_details",
      "contribution_daily_rollups",
      "contribution_dirty_sources",
      "contribution_runs",
      "organization_invitations",
      "organization_members",
      "people_sync_runs",
      "people_sync_state",
      "repositories",
      "score_snapshots",
      "scoring_presets",
      "scoring_state",
      "sync_state",
      "team_memberships",
      "team_repositories",
      "teams"
    ],
    "polname": "tenant_scope",
    "check_hash": "4f078b3c4367d9b72b58ff00a71845ab",
    "using_hash": "4f078b3c4367d9b72b58ff00a71845ab"
  },
  {
    "tables": [
      "audit_events"
    ],
    "polname": "tenant_scope",
    "check_hash": "b88029161a592d490532aaaae7493156",
    "using_hash": "4f078b3c4367d9b72b58ff00a71845ab"
  },
  {
    "tables": [
      "contribution_events"
    ],
    "polname": "tenant_scope",
    "check_hash": "51177f9e4c1bd9a531c5041ce8784dc8",
    "using_hash": "51177f9e4c1bd9a531c5041ce8784dc8"
  },
  {
    "tables": [
      "notification_preferences",
      "notifications",
      "push_subscriptions",
      "sessions",
      "user_installations"
    ],
    "polname": "user_scope",
    "check_hash": "1889b1aff6be2c0e2e10d3a9275da834",
    "using_hash": "1889b1aff6be2c0e2e10d3a9275da834"
  },
  {
    "tables": [
      "users"
    ],
    "polname": "user_scope",
    "check_hash": "1cc6f4fb43fff19eb500e048a7fd6ed2",
    "using_hash": "1cc6f4fb43fff19eb500e048a7fd6ed2"
  },
  {
    "tables": [
      "accounts"
    ],
    "polname": "public_read",
    "check_hash": "68934a3e9455fa72420237eb05902327",
    "using_hash": "c575470f07e12fd09381ffd6b6fd0b83"
  },
  {
    "tables": [
      "contribution_events"
    ],
    "polname": "public_read",
    "check_hash": "68934a3e9455fa72420237eb05902327",
    "using_hash": "86ad1ac4fdd88213ed007b8bbc6d2f2a"
  },
  {
    "tables": [
      "installations"
    ],
    "polname": "public_read",
    "check_hash": "68934a3e9455fa72420237eb05902327",
    "using_hash": "59b7ac383cfbb242a84d8f99d18bbd25"
  },
  {
    "tables": [
      "repositories"
    ],
    "polname": "public_read",
    "check_hash": "68934a3e9455fa72420237eb05902327",
    "using_hash": "7223f2ad31e16492d39946e8ec0a7368"
  },
  {
    "tables": [
      "score_snapshots"
    ],
    "polname": "public_read",
    "check_hash": "68934a3e9455fa72420237eb05902327",
    "using_hash": "790deddc812ab567072be4e16f9269f9"
  },
  {
    "tables": [
      "scoring_state"
    ],
    "polname": "public_read",
    "check_hash": "68934a3e9455fa72420237eb05902327",
    "using_hash": "55480cd310eec360cf0004cd841c8412"
  },
  {
    "tables": [
      "public_reports"
    ],
    "polname": "public_report_scope",
    "check_hash": "b326b5062b2f0e69046810717534cb09",
    "using_hash": "b326b5062b2f0e69046810717534cb09"
  }
]';
  all_tables text[] := data_tables || metadata_tables;
  table_sql text;
  actual text[];
BEGIN
  IF current_database() <> 'gitorgasm' OR current_user <> 'gitorgasm'
     OR (SELECT pg_get_userbyid(datdba) FROM pg_database WHERE datname = current_database()) <> 'gitorgasm'
     OR pg_is_in_recovery() THEN
    RAISE EXCEPTION 'Reset refused: unexpected database, role, owner, or recovery state';
  END IF;
  IF EXISTS (SELECT FROM pg_stat_activity WHERE datid = (SELECT oid FROM pg_database WHERE datname = current_database())
             AND pid <> pg_backend_pid())
     OR EXISTS (SELECT FROM pg_prepared_xacts WHERE database = current_database()) THEN
    RAISE EXCEPTION 'Reset refused: other database sessions or prepared transactions exist';
  END IF;
  IF EXISTS (SELECT FROM pg_namespace WHERE nspname NOT IN ('public', 'pg_catalog', 'information_schema', 'pg_toast')
             AND nspname !~ '^pg_(toast_)?temp_[0-9]+$') THEN
    RAISE EXCEPTION 'Reset refused: unexpected schema';
  END IF;
  IF NOT EXISTS (SELECT FROM pg_namespace WHERE nspname = 'public'
                 AND pg_get_userbyid(nspowner) IN ('gitorgasm', 'pg_database_owner')) THEN
    RAISE EXCEPTION 'Reset refused: unexpected public schema owner';
  END IF;
  SELECT array_agg(c.relname::text ORDER BY c.relname) INTO actual
    FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
    WHERE n.nspname = 'public' AND c.relkind IN ('r', 'p', 'v', 'm', 'f');
  IF actual IS DISTINCT FROM (SELECT array_agg(name ORDER BY name) FROM unnest(all_tables) name)
     OR EXISTS (SELECT FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
                WHERE n.nspname = 'public' AND c.relname = ANY(all_tables)
                AND (c.relkind <> 'r' OR c.relowner <> (SELECT oid FROM pg_roles WHERE rolname = 'gitorgasm'))) THEN
    RAISE EXCEPTION 'Reset refused: unknown, missing, nonordinary, or foreign-owned tables';
  END IF;
  SELECT string_agg(format('public.%I', name), ', ' ORDER BY name) INTO table_sql FROM unnest(all_tables) name;
  EXECUTE 'LOCK TABLE ' || table_sql || ' IN ACCESS EXCLUSIVE MODE';
  IF EXISTS (SELECT FROM pg_inherits WHERE inhrelid IN (SELECT oid FROM pg_class WHERE relnamespace = 'public'::regnamespace)
             OR inhparent IN (SELECT oid FROM pg_class WHERE relnamespace = 'public'::regnamespace))
     OR (SELECT jsonb_object_agg(c.relname || '.' || t.tgname, md5(pg_get_triggerdef(t.oid)))
         FROM pg_trigger t JOIN pg_class c ON c.oid = t.tgrelid
         WHERE c.relnamespace = 'public'::regnamespace AND NOT t.tgisinternal AND t.tgenabled = 'O')
         IS DISTINCT FROM trigger_hashes
     OR EXISTS (SELECT FROM pg_trigger t JOIN pg_class c ON c.oid = t.tgrelid
                WHERE c.relnamespace = 'public'::regnamespace AND NOT t.tgisinternal AND t.tgenabled <> 'O')
     OR EXISTS (SELECT FROM pg_depend d JOIN pg_class c ON c.oid = d.objid
                WHERE d.classid = 'pg_class'::regclass AND d.deptype = 'e' AND c.relnamespace = 'public'::regnamespace) THEN
    RAISE EXCEPTION 'Reset refused: inheritance, missing or modified triggers, or extension-owned relations';
  END IF;
  IF (SELECT array_agg(extname::text ORDER BY extname) FROM pg_extension)
        IS DISTINCT FROM ARRAY['pg_trgm', 'plpgsql']::text[]
     OR EXISTS (
        SELECT FROM pg_proc p WHERE p.pronamespace = 'public'::regnamespace
        AND NOT EXISTS (
            SELECT FROM pg_depend d JOIN pg_extension e ON e.oid = d.refobjid
            WHERE d.classid = 'pg_proc'::regclass AND d.objid = p.oid
              AND d.refclassid = 'pg_extension'::regclass AND d.deptype = 'e' AND e.extname = 'pg_trgm')
        AND NOT (
            (p.oid = 'public.river_job_state_in_bitmask(bit,public.river_job_state)'::regprocedure
             AND p.proowner = (SELECT oid FROM pg_roles WHERE rolname = 'gitorgasm')
             AND p.provolatile = 'i' AND NOT p.prosecdef)
            OR (p.prokind = 'f' AND p.prorettype = 'trigger'::regtype AND
                p.proowner = (SELECT oid FROM pg_roles WHERE rolname = 'gitorgasm') AND
                CASE WHEN p.prokind = 'f'
                    THEN md5(pg_get_functiondef(p.oid)) IS NOT DISTINCT FROM (trigger_function_hashes->>p.proname)
                    ELSE false END)
            OR (
                p.oid = ANY(ARRAY[
                    to_regprocedure('public.app_installation_allowed(bigint)'),
                    to_regprocedure('public.app_tenant_allowed()'),
                    to_regprocedure('public.app_account_allowed(bigint)'),
                    to_regprocedure('public.app_administration_has_capacity(bigint,bigint,text)'),
                    to_regprocedure('public.app_public_installation_allowed(bigint)')])
                AND md5(p.prosrc) = helper_hashes->>p.proname
                AND p.proowner = (SELECT oid FROM pg_roles WHERE rolname = 'gitorgasm')
                AND p.prolang = (SELECT oid FROM pg_language WHERE lanname = 'sql')
                AND p.provolatile = 's' AND p.prosecdef AND NOT p.proleakproof
                AND NOT p.proretset AND NOT p.proisstrict AND p.prokind = 'f'
                AND p.proparallel = 'u' AND p.prorettype = 'boolean'::regtype
                AND p.proargmodes IS NULL AND p.pronargdefaults = 0 AND p.prosqlbody IS NULL
                AND p.proargnames IS NOT DISTINCT FROM CASE
                    WHEN p.proname = 'app_tenant_allowed' THEN NULL::text[]
                    WHEN p.proname = 'app_administration_has_capacity' THEN ARRAY['actor','installation','self']
                    ELSE ARRAY['wanted'] END
                AND p.proconfig = ARRAY['search_path=pg_catalog, public, pg_temp']
                AND (SELECT count(DISTINCT acl.grantee) FROM aclexplode(p.proacl) acl) = 3
                AND NOT EXISTS (
                    SELECT FROM aclexplode(p.proacl) acl
                    WHERE acl.grantor <> p.proowner OR acl.is_grantable OR acl.privilege_type <> 'EXECUTE'
                       OR acl.grantee NOT IN (SELECT oid FROM pg_roles
                           WHERE rolname IN ('gitorgasm', 'gitorgasm_api', 'gitorgasm_worker'))
                )
            )
            OR (
                p.oid = to_regprocedure('public.app_release_transferred_repositories(bigint,bigint[])')
                AND md5(p.prosrc) = helper_hashes->>p.proname
                AND p.proowner = (SELECT oid FROM pg_roles WHERE rolname = 'gitorgasm')
                AND p.prolang = (SELECT oid FROM pg_language WHERE lanname = 'plpgsql')
                AND p.provolatile = 'v' AND p.prosecdef AND NOT p.proleakproof
                AND NOT p.proretset AND NOT p.proisstrict AND p.prokind = 'f'
                AND p.proparallel = 'u' AND p.prorettype = 'bigint[]'::regtype
                AND p.proargmodes IS NULL AND p.pronargdefaults = 0 AND p.prosqlbody IS NULL
                AND p.proargnames IS NOT DISTINCT FROM ARRAY['target_installation','repo_ids']
                AND p.proconfig = ARRAY['search_path=pg_catalog, public, pg_temp']
                AND (SELECT count(DISTINCT acl.grantee) FROM aclexplode(p.proacl) acl) = 2
                AND NOT EXISTS (
                    SELECT FROM aclexplode(p.proacl) acl
                    WHERE acl.grantor <> p.proowner OR acl.is_grantable OR acl.privilege_type <> 'EXECUTE'
                       OR acl.grantee NOT IN (SELECT oid FROM pg_roles
                           WHERE rolname IN ('gitorgasm', 'gitorgasm_worker'))
                )
            )
            OR (
                p.oid = to_regprocedure('public.app_installation_actors(bigint)')
                AND md5(p.prosrc) = helper_hashes->>p.proname
                AND p.proowner = (SELECT oid FROM pg_roles WHERE rolname = 'gitorgasm')
                AND p.prolang = (SELECT oid FROM pg_language WHERE lanname = 'sql')
                AND p.provolatile = 's' AND p.prosecdef AND NOT p.proleakproof
                AND p.proretset AND NOT p.proisstrict AND p.prokind = 'f'
                AND p.proparallel = 'u' AND p.prorettype = 'record'::regtype
                AND p.proargmodes = ARRAY['i','t','t','t']::"char"[]
                AND p.pronargdefaults = 0 AND p.prosqlbody IS NULL
                AND p.proargnames IS NOT DISTINCT FROM ARRAY['target_installation','user_id','login','github_id']
                AND p.proconfig = ARRAY['search_path=pg_catalog, public, pg_temp']
                AND (SELECT count(DISTINCT acl.grantee) FROM aclexplode(p.proacl) acl) = 2
                AND NOT EXISTS (
                    SELECT FROM aclexplode(p.proacl) acl
                    WHERE acl.grantor <> p.proowner OR acl.is_grantable OR acl.privilege_type <> 'EXECUTE'
                       OR acl.grantee NOT IN (SELECT oid FROM pg_roles
                           WHERE rolname IN ('gitorgasm', 'gitorgasm_api'))
                )
            ))) THEN
    RAISE EXCEPTION 'Reset refused: unexpected extension or modified function';
  END IF;
  IF (SELECT count(*) FROM pg_proc p WHERE p.oid = ANY(ARRAY[
        to_regprocedure('public.app_installation_allowed(bigint)'),
        to_regprocedure('public.app_tenant_allowed()'),
        to_regprocedure('public.app_account_allowed(bigint)'),
        to_regprocedure('public.app_administration_has_capacity(bigint,bigint,text)'),
        to_regprocedure('public.app_public_installation_allowed(bigint)'),
        to_regprocedure('public.app_release_transferred_repositories(bigint,bigint[])'),
        to_regprocedure('public.app_installation_actors(bigint)')])) <> 7 THEN
    RAISE EXCEPTION 'Reset refused: missing tenant isolation helper';
  END IF;
  IF EXISTS (
      WITH expected AS (
          SELECT relation, spec->>'polname' AS policy,
                 spec->>'using_hash' AS using_hash, spec->>'check_hash' AS check_hash
          FROM jsonb_array_elements(policy_groups) spec
          CROSS JOIN LATERAL jsonb_array_elements_text(spec->'tables') relation
      ), observed AS (
          SELECT c.relname::text AS relation, p.polname::text AS policy,
                 md5(pg_get_expr(p.polqual,p.polrelid)) AS using_hash,
                 md5(pg_get_expr(p.polwithcheck,p.polrelid)) AS check_hash,
                 p.polcmd, p.polpermissive, p.polroles
          FROM pg_policy p JOIN pg_class c ON c.oid = p.polrelid
          WHERE c.relnamespace = 'public'::regnamespace
      )
      SELECT FROM expected e FULL JOIN observed o USING (relation,policy)
      WHERE e.relation IS NULL OR o.relation IS NULL
         OR e.using_hash IS DISTINCT FROM o.using_hash OR e.check_hash IS DISTINCT FROM o.check_hash
         OR o.polcmd <> '*' OR NOT o.polpermissive
         OR (SELECT array_agg(role ORDER BY role) FROM unnest(o.polroles) role)
            IS DISTINCT FROM (SELECT array_agg(oid ORDER BY oid) FROM pg_roles
                              WHERE rolname IN ('gitorgasm_api','gitorgasm_worker'))
  ) OR EXISTS (
      SELECT FROM pg_class c WHERE c.relnamespace = 'public'::regnamespace AND c.relname = ANY(all_tables)
      AND (c.relforcerowsecurity OR c.relrowsecurity IS DISTINCT FROM
          (c.relname = ANY(data_tables) AND c.relname NOT LIKE 'river_%'))
  ) THEN
    RAISE EXCEPTION 'Reset refused: missing, modified, or unexpected tenant isolation policy';
  END IF;
  IF (SELECT array_agg(version_id ORDER BY id) FROM public.goose_db_version) IS DISTINCT FROM ARRAY[0,1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16,17,18,19,20,21,22,23,24]::bigint[]
     OR EXISTS (SELECT FROM public.goose_db_version WHERE NOT is_applied)
     OR (SELECT array_agg(version ORDER BY version) FROM public.river_migration WHERE line = 'main') IS DISTINCT FROM ARRAY[1,2,3,4,5,6,7,8]::bigint[]
     OR EXISTS (SELECT FROM public.river_migration WHERE line <> 'main') THEN
    RAISE EXCEPTION 'Reset refused: unexpected goose or River migration history; review table policy for this release';
  END IF;
  SELECT array_agg(c.relname::text ORDER BY c.relname) INTO actual
    FROM pg_class c WHERE c.relnamespace = 'public'::regnamespace AND c.relkind = 'S';
  IF actual IS DISTINCT FROM sequence_names THEN
    RAISE EXCEPTION 'Reset refused: unknown or missing sequences';
  END IF;
  -- Every sequence must still be owned by its original table.id column.
  IF EXISTS (
    SELECT FROM pg_class s
    WHERE s.relnamespace = 'public'::regnamespace AND s.relkind = 'S'
      AND NOT EXISTS (
        SELECT FROM pg_depend d JOIN pg_class t ON t.oid = d.refobjid
          JOIN pg_attribute a ON a.attrelid = t.oid AND a.attnum = d.refobjsubid
        WHERE d.classid = 'pg_class'::regclass AND d.objid = s.oid AND d.objsubid = 0
          AND d.refclassid = 'pg_class'::regclass AND d.deptype IN ('a', 'i')
          AND t.relnamespace = 'public'::regnamespace AND a.attname = 'id'
          AND s.relname = t.relname || '_id_seq' AND t.relname = ANY(all_tables))) THEN
    RAISE EXCEPTION 'Reset refused: unexpected sequence ownership';
  END IF;
  -- A retained object must not share a data sequence, even through a default.
  IF EXISTS (
    SELECT FROM pg_depend d JOIN pg_class s ON s.oid = d.refobjid
      LEFT JOIN pg_attrdef a ON d.classid = 'pg_attrdef'::regclass AND a.oid = d.objid
      LEFT JOIN pg_class t ON t.oid = a.adrelid
    WHERE d.refclassid = 'pg_class'::regclass AND s.relnamespace = 'public'::regnamespace
      AND s.relkind = 'S' AND s.relname <> 'goose_db_version_id_seq'
      AND NOT (d.classid = 'pg_attrdef'::regclass AND t.relnamespace = 'public'::regnamespace
               AND t.relname = ANY(data_tables) AND s.relname = t.relname || '_id_seq')) THEN
    RAISE EXCEPTION 'Reset refused: data sequence has an unexpected dependent object';
  END IF;
  -- RESTRICT is deliberate: never cascade into retained metadata or any other table.
  SELECT string_agg(format('public.%I', name), ', ' ORDER BY name) INTO table_sql FROM unnest(data_tables) name;
  EXECUTE 'TRUNCATE TABLE ' || table_sql || ' RESTART IDENTITY RESTRICT';
END
$reset$;
COMMIT;
SQL
printf '%s\n' 'Development data reset committed in gitorgasm only. Keep maintenance active until reviewed GitOps scale-up.'
