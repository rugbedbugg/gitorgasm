import assert from 'node:assert/strict';
import { spawn, spawnSync } from 'node:child_process';
import { mkdtempSync, readFileSync, rmSync, symlinkSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import test from 'node:test';
import { setTimeout as delay } from 'node:timers/promises';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '../..');
const image = 'index.docker.io/library/postgres:18.7-alpine@sha256:4239b4eefbca93fc6c8acc998198c6fdccfdf74d1c05f4aebf882998bdc01411';
const confirmation = 'RESET gitorgasm DEVELOPMENT DATA on reset-smoke';
const dataTables = [
  'accounts', 'administration_operations', 'administration_targets', 'announcements', 'audit_events',
  'contribution_commit_details', 'contribution_daily_rollups', 'contribution_dirty_sources',
  'contribution_events', 'contribution_run_repositories', 'contribution_runs',
  'installation_graphql_budgets', 'installation_request_budgets', 'installations',
  'notification_preferences', 'notifications', 'organization_invitations', 'organization_members',
  'people_sync_pages', 'people_sync_runs', 'people_sync_state', 'public_reports', 'push_subscriptions',
  'repositories', 'repository_ingest_state', 'river_job', 'river_leader',
  'river_notification', 'river_queue', 'score_snapshots', 'scoring_presets', 'scoring_state',
  'sessions', 'staged_contributions', 'sync_state', 'team_memberships', 'team_repositories', 'teams',
  'user_installations', 'users', 'webhook_deliveries',
];
const dataSequences = ['announcements_id_seq', 'audit_events_id_seq', 'contribution_runs_id_seq', 'notifications_id_seq', 'people_sync_runs_id_seq', 'river_job_id_seq', 'river_notification_id_seq', 'users_id_seq'];

function run(command, args, options = {}) {
  const result = spawnSync(command, args, { cwd: root, encoding: 'utf8', maxBuffer: 16 * 1024 * 1024, timeout: 300_000, killSignal: 'SIGKILL', ...options });
  assert.equal(result.status, 0, `${command} failed: ${result.error ?? ''}\n${result.stderr}\n${result.stdout}`);
  return result.stdout.trim();
}

// No real kubeconfig is ever loaded: PATH contains a strict fake kubectl which
// transports only exec to this test's disposable Docker container.
test('development reset: real PostgreSQL 18 atomicity and destructive safety', { timeout: 600_000 }, async t => {
  const temporary = mkdtempSync(join(tmpdir(), 'gitorgasm-reset-smoke-'));
  const container = `gitorgasm-reset-smoke-${process.pid}-${Date.now()}`;
  const statePath = join(temporary, 'state.json');
  const logPath = join(temporary, 'kubectl.jsonl');
  const env = {
    ...process.env,
    PATH: `${temporary}:${process.env.PATH}`,
    KUBECONFIG: join(temporary, 'nonexistent-kubeconfig'),
    RESET_TEST_CONTAINER: container,
    RESET_TEST_STATE: statePath,
    RESET_TEST_LOG: logPath,
  };
  symlinkSync(join(root, 'tests/development-reset/kubectl.mjs'), join(temporary, 'kubectl'));
  const psql = (sql, options = {}) => run('docker', ['exec', '-i', container, 'psql', '-X', '-qAt', '-U', 'gitorgasm', '-d', 'gitorgasm', '--set=ON_ERROR_STOP=1'], { input: sql, ...options });
  const schema = () => run('docker', ['exec', container, 'pg_dump', '-U', 'gitorgasm', '-d', 'gitorgasm', '--schema-only', '--no-owner', '--no-privileges'])
    .split('\n').filter(line => !/^\\(un)?restrict /.test(line)).join('\n');
  const privileges = () => psql(`SELECT jsonb_agg(item ORDER BY item::text) FROM (
    SELECT jsonb_build_object('object',c.relname,'kind',c.relkind,'owner',pg_get_userbyid(c.relowner),'acl',c.relacl) item
      FROM pg_class c WHERE c.relnamespace='public'::regnamespace
    UNION ALL
    SELECT jsonb_build_object('function',p.proname,'owner',pg_get_userbyid(p.proowner),'acl',p.proacl)
      FROM pg_proc p WHERE p.pronamespace='public'::regnamespace
    UNION ALL
    SELECT jsonb_build_object('schema',nspname,'acl',nspacl) FROM pg_namespace WHERE nspname='public'
  ) objects;`);
  const metadata = () => psql(`SELECT jsonb_build_object(
    'goose', (SELECT jsonb_agg(to_jsonb(g) ORDER BY id) FROM public.goose_db_version g),
    'river', (SELECT jsonb_agg(to_jsonb(r) ORDER BY line, version) FROM public.river_migration r),
    'goose_sequence', (SELECT jsonb_build_object('last_value', last_value, 'log_cnt', log_cnt, 'is_called', is_called)
      FROM public.goose_db_version_id_seq));`);
  const snapshot = () => ({
    // Synthetic fixture only. Never query a real database or print its data.
    rows: psql(psql(`SELECT format('SELECT %L, coalesce(jsonb_agg(to_jsonb(t) ORDER BY to_jsonb(t)::text), ''[]'') FROM %I.%I t;',
      schemaname || '.' || tablename, schemaname, tablename)
      FROM pg_tables WHERE schemaname NOT IN ('pg_catalog', 'information_schema')
      AND schemaname !~ '^pg_(toast_)?temp_' ORDER BY schemaname, tablename;`)),
    sequences: psql(dataSequences.map(name => `SELECT '${name}', last_value, is_called FROM public.${name};`).join('\n')),
    metadata: metadata(), schema: schema(), privileges: privileges(),
  });
  function reset(state = {}, args = ['--context', 'reset-smoke', '--confirm', confirmation]) {
    writeFileSync(statePath, JSON.stringify(state));
    writeFileSync(logPath, '');
    const result = spawnSync('bash', ['scripts/reset-development-data.sh', ...args], { cwd: root, env, encoding: 'utf8', timeout: 120_000, killSignal: 'SIGKILL' });
    return { ...result, calls: readFileSync(logPath, 'utf8').trim().split('\n').filter(Boolean).map(JSON.parse) };
  }
  function refused(state = {}, args, beforeExec = false) {
    const before = snapshot();
    const result = reset(state, args);
    assert.notEqual(result.status, 0, `Reset unexpectedly succeeded: ${result.stdout}`);
    if (beforeExec) assert.equal(result.calls.some(call => call.includes('exec')), false);
    assert.deepEqual(snapshot(), before, `Refusal changed database state: ${result.stderr}`);
    return result;
  }
  try {
    run('docker', ['run', '--detach', '--name', container, '--label', 'io.gitorgasm.test=development-reset',
      '--publish', '127.0.0.1::5432', '--env', 'POSTGRES_USER=gitorgasm', '--env', 'POSTGRES_DB=gitorgasm',
      '--env', 'POSTGRES_PASSWORD=reset-smoke-only', image]);
    let ready = false;
    for (let attempt = 0; attempt < 90; attempt++) {
      const result = spawnSync('docker', ['exec', container, 'pg_isready', '-U', 'gitorgasm', '-d', 'gitorgasm'], { timeout: 10_000, killSignal: 'SIGKILL' });
      if (result.status === 0) { ready = true; break; }
      await delay(1000);
    }
    assert.equal(ready, true, 'disposable PostgreSQL did not become ready');
    const port = run('docker', ['port', container, '5432/tcp']).match(/^127\.0\.0\.1:(\d+)$/)?.[1];
    assert.ok(port, 'Docker must bind the test database to loopback only');
    const migrate = () => run('go', ['run', './cmd/gitorgasm', 'migrate'], {
      cwd: join(root, 'core'),
      env: { ...process.env, GITORGASM_ENV: 'development', DATABASE_URL: `postgres://gitorgasm:reset-smoke-only@127.0.0.1:${port}/gitorgasm?sslmode=disable` },
      timeout: 300_000,
    });
    migrate();
    psql(`
      INSERT INTO users (github_id, login) VALUES (101, 'reset-user');
      INSERT INTO accounts (github_id, login, type) VALUES (201, 'reset-org', 'Organization');
      INSERT INTO installations (github_id, account_id, repository_selection) VALUES (301, 201, 'all');
      INSERT INTO installation_request_budgets (installation_id) VALUES (301);
      INSERT INTO installation_graphql_budgets (installation_id) VALUES (301);
      INSERT INTO user_installations (user_id, installation_id) VALUES (1, 301);
      INSERT INTO sessions (id_hash, user_id, key_version, github_token_sealed, expires_at)
        VALUES (decode(repeat('ab',32),'hex'), 1, 1, decode('ab','hex'), now() + interval '1 day');
      INSERT INTO repositories (github_id, installation_id, owner_id, name, full_name, private, fork, archived, synced_at)
        VALUES (401, 301, 201, 'fixture', 'reset-org/fixture', false, false, false, now());
      INSERT INTO sync_state (installation_id) VALUES (301);
      INSERT INTO public_reports (login_key, login, status) VALUES ('reset-org', 'reset-org', 'queued');
      INSERT INTO webhook_deliveries (delivery_id, event, payload) VALUES ('fixture-delivery', 'push', decode('ab','hex'));
      INSERT INTO audit_events (actor_user_id, action) VALUES (1, 'reset.fixture');
      INSERT INTO notifications (user_id, installation_id, category, title, body, url, dedupe_key)
        VALUES (1, 301, 'org_scores_ready', 'fixture', 'fixture', '/organizations/reset-org', 'fixture');
      INSERT INTO notification_preferences (user_id, installation_id, category) VALUES (1, 301, 'org_scores_ready');
      INSERT INTO push_subscriptions (endpoint, user_id, p256dh, auth)
        VALUES ('https://fcm.googleapis.com/fcm/send/fixture', 1, 'fixture', 'fixture');
      INSERT INTO announcements (kind, key, title, body, url, published_at)
        VALUES ('release_note', 'fixture', 'fixture', 'fixture', '/', now());
      INSERT INTO contribution_runs (installation_id, window_end) VALUES (301, now());
      INSERT INTO contribution_run_repositories (run_id, repository_id, commits_since, activity_since, phase)
        VALUES (1, 401, now(), now(), 'commits');
      INSERT INTO staged_contributions (run_id, repository_id, event_id, user_id, user_login, kind, occurred_at, is_bot)
        VALUES (1, 401, 'fixture', 101, 'reset-user', 'commit', now(), false);
      INSERT INTO contribution_events (installation_id, repository_id, event_id, user_id, user_login, kind, occurred_at, is_bot)
        VALUES (301, 401, 'fixture', 101, 'reset-user', 'commit', now(), false);
      INSERT INTO contribution_commit_details (installation_id, repository_id, sha, additions, deletions)
        VALUES (301, 401, repeat('a',40), 5, 2);
      INSERT INTO contribution_dirty_sources (installation_id, repository_id, source_scope, revision, requested_at, event_time)
        VALUES (301, 401, 'commits', 1, now(), now());
      INSERT INTO contribution_daily_rollups (installation_id, repository_id, user_id, day, kind, is_bot, event_count, additions, deletions)
        VALUES (301, 401, 101, current_date, 'commit', false, 1, 5, 2);
      INSERT INTO teams (installation_id, github_id, slug, name, description, privacy)
        VALUES (301, 501, 'fixture-team', 'Fixture Team', '', 'closed');
      INSERT INTO organization_members (installation_id, github_user_id, login, role)
        VALUES (301, 101, 'reset-user', 'admin');
      INSERT INTO team_memberships (installation_id, team_id, github_user_id, login, role)
        VALUES (301, 501, 101, 'reset-user', 'maintainer');
      INSERT INTO team_repositories (installation_id, team_id, repository_id) VALUES (301, 501, 401);
      INSERT INTO organization_invitations (installation_id, github_id, role, invited_at, team_count)
        VALUES (301, 601, 'direct_member', now(), 0);
      INSERT INTO people_sync_state (installation_id) VALUES (301);
      INSERT INTO people_sync_runs (installation_id) VALUES (301);
      INSERT INTO people_sync_pages (run_id, resource, parent_id, page_number, rows)
        VALUES (1, 'teams', 0, 1, '[]');
      INSERT INTO repository_ingest_state (repository_id, ingested_until) VALUES (401, now());
      INSERT INTO scoring_state (installation_id) VALUES (301);
      INSERT INTO scoring_presets (installation_id, name, query) VALUES (301, 'fixture', '{}');
      INSERT INTO score_snapshots (installation_id, generation, query_key, result) VALUES (301, 0, 'fixture', '{}');
      INSERT INTO administration_operations (id, installation_id, account_id, actor_user_id, session_hash,
        idempotency_key, fingerprint, kind, target_count)
        VALUES ('fixture', 301, 201, 1, decode(repeat('ab',32),'hex'), '12345678-1234-1234-1234-123456789abc',
          decode(repeat('cd',32),'hex'), 'invite', 1);
      INSERT INTO administration_targets (operation_id, position, login) VALUES ('fixture', 0, 'reset-target');
      INSERT INTO river_job (state, kind, args, finalized_at)
        SELECT state, 'reset_fixture', '{}', CASE WHEN state IN ('cancelled','completed','discarded') THEN now() END
        FROM unnest(enum_range(NULL::river_job_state)) state;
      INSERT INTO river_queue (name, paused_at) VALUES ('default', now());
      INSERT INTO river_leader (elected_at, expires_at, leader_id) VALUES (now(), now() + interval '1 day', 'fixture');
      INSERT INTO river_notification (payload, topic) VALUES ('fixture', 'fixture');
      ${dataSequences.map(name => `SELECT setval('public.${name}', 42, true);`).join('\n')}
    `);
    const originalMetadata = metadata();
    const originalSchema = schema();
    const originalPrivileges = privileges();
    await t.test('requires exact explicit context and confirmation, rejects unknown arguments', () => {
      for (const args of [[], ['--context'], ['--confirm'], ['--context', 'reset-smoke'],
        ['--confirm', confirmation], ['--context', 'reset-smoke', '--confirm', 'RESET'],
        ['--context', 'reset-smoke', '--confirm', 'RESET gitorgasm DEVELOPMENT DATA on other'],
        ['--context', '-bad', '--confirm', confirmation],
        ['--context', 'reset-smoke', '--context', 'reset-smoke', '--confirm', confirmation],
        ['--context', 'reset-smoke', '--confirm', confirmation, '--confirm', confirmation],
        ['--context', 'reset-smoke', '--confirm', confirmation, '--namespace', 'other'],
        ['--context', 'reset-smoke', '--confirm', confirmation, '--database', 'other']]) {
        const result = refused({}, args, true);
        assert.equal(result.calls.length, 0);
      }
    });
    await t.test('refuses replicas, missing deployments, wrong namespaces, and every remaining Pod phase', () => {
      for (const state of [{ apiReplicas: 1 }, { workerReplicas: 1 }, { missingDeployment: 'worker' },
        { namespace: 'other' }, { getFailure: true },
        ...['api', 'worker'].flatMap(name => [
          { pods: [{ metadata: { name: `${name}-old`, namespace: 'gitorgasm', deletionTimestamp: '2026-01-01T00:00:00Z' }, status: { phase: 'Succeeded' } }] },
          { pods: [{ metadata: { name: 'unusual-name', namespace: 'gitorgasm', labels: { 'app.kubernetes.io/name': name } }, status: { phase: 'Pending' } }] },
          { pods: [{ metadata: { name: 'unlabelled', namespace: 'gitorgasm', ownerReferences: [{ kind: 'ReplicaSet', name: `${name}-old` }] } }] },
        ])]) refused(state, undefined, true);
    });
    await t.test('refuses unexpected container DB/role without changing rows', () => {
      refused({ database: 'other' });
      refused({ user: 'other' });
    });
    async function databaseBoundary(name, setup, cleanup) {
      await t.test(name, () => {
        psql(setup);
        try { refused(); } finally { psql(cleanup); }
      });
    }
    await databaseBoundary('refuses a wrong actual database owner',
      'CREATE ROLE reset_other; ALTER DATABASE gitorgasm OWNER TO reset_other;',
      'ALTER DATABASE gitorgasm OWNER TO gitorgasm; DROP ROLE reset_other;');
    await databaseBoundary('refuses unknown public tables',
      'CREATE TABLE public.reset_unexpected (id bigint);', 'DROP TABLE public.reset_unexpected;');
    await databaseBoundary('refuses missing expected tables',
      'ALTER TABLE public.users RENAME TO reset_users_old;', 'ALTER TABLE public.reset_users_old RENAME TO users;');
    await databaseBoundary('refuses other schemas and cross-schema FKs',
      'CREATE SCHEMA reset_other; CREATE TABLE reset_other.retained (id bigint REFERENCES public.users(id)); INSERT INTO reset_other.retained VALUES (1);',
      'DROP TABLE reset_other.retained; DROP SCHEMA reset_other;');
    await databaseBoundary('RESTRICT protects migration tables with a new FK into data',
      'ALTER TABLE public.goose_db_version ADD COLUMN reset_ref bigint REFERENCES public.users(id);',
      'ALTER TABLE public.goose_db_version DROP COLUMN reset_ref;');
    await databaseBoundary('refuses retained metadata sharing a data sequence',
      "ALTER TABLE public.goose_db_version ADD COLUMN reset_ref bigint DEFAULT nextval('public.users_id_seq');",
      'ALTER TABLE public.goose_db_version DROP COLUMN reset_ref;');
    await databaseBoundary('refuses unexpected migration versions',
      'UPDATE public.river_migration SET version = 9 WHERE version = 8;',
      'UPDATE public.river_migration SET version = 8 WHERE version = 9;');
    await databaseBoundary('refuses new sequences',
      'CREATE SEQUENCE public.reset_unexpected_seq;', 'DROP SEQUENCE public.reset_unexpected_seq;');
    await databaseBoundary('refuses detached data sequence ownership',
      'ALTER SEQUENCE public.river_job_id_seq OWNED BY NONE;', 'ALTER SEQUENCE public.river_job_id_seq OWNED BY public.river_job.id;');
    await databaseBoundary('refuses extension-owned application tables',
      'ALTER EXTENSION plpgsql ADD TABLE public.users;', 'ALTER EXTENSION plpgsql DROP TABLE public.users;');
    await databaseBoundary('refuses unexpected functions',
      'CREATE FUNCTION public.reset_unexpected() RETURNS boolean LANGUAGE sql AS $$ SELECT true $$;',
      'DROP FUNCTION public.reset_unexpected();');
    await databaseBoundary('refuses unexpected RLS policies',
      'CREATE POLICY reset_unexpected ON public.users USING (true);',
      'DROP POLICY reset_unexpected ON public.users;');
    const tenantFunction = psql("SELECT pg_get_functiondef('public.app_tenant_allowed()'::regprocedure);");
    await databaseBoundary('refuses modified tenant helper bodies',
      'CREATE OR REPLACE FUNCTION public.app_tenant_allowed() RETURNS boolean LANGUAGE sql STABLE SECURITY DEFINER SET search_path=pg_catalog,public,pg_temp AS $$ SELECT true $$;',
      tenantFunction);
    await databaseBoundary('refuses unsafe helper search paths',
      'ALTER FUNCTION public.app_tenant_allowed() SET search_path=public,pg_catalog;',
      'ALTER FUNCTION public.app_tenant_allowed() SET search_path=pg_catalog,public,pg_temp;');
    await databaseBoundary('refuses public helper execution',
      'GRANT EXECUTE ON FUNCTION public.app_tenant_allowed() TO PUBLIC;',
      'REVOKE ALL ON FUNCTION public.app_tenant_allowed() FROM PUBLIC;');
    const repositoryPolicy = psql("SELECT pg_get_expr(polqual,polrelid) FROM pg_policy WHERE polrelid='public.repositories'::regclass AND polname='tenant_scope';");
    await databaseBoundary('refuses broadened tenant USING policies',
      'ALTER POLICY tenant_scope ON public.repositories USING(true);',
      `ALTER POLICY tenant_scope ON public.repositories USING(${repositoryPolicy});`);
    await databaseBoundary('refuses broadened tenant WITH CHECK policies',
      'ALTER POLICY tenant_scope ON public.repositories WITH CHECK(true);',
      `ALTER POLICY tenant_scope ON public.repositories WITH CHECK(${repositoryPolicy});`);
    await databaseBoundary('refuses unexpected tenant policy roles',
      'ALTER POLICY tenant_scope ON public.repositories TO PUBLIC;',
      'ALTER POLICY tenant_scope ON public.repositories TO gitorgasm_api,gitorgasm_worker;');
    await databaseBoundary('refuses disabled row security',
      'ALTER TABLE public.repositories DISABLE ROW LEVEL SECURITY;',
      'ALTER TABLE public.repositories ENABLE ROW LEVEL SECURITY;');
    await databaseBoundary('refuses missing tenant policies',
      'DROP POLICY tenant_scope ON public.repositories;',
      `CREATE POLICY tenant_scope ON public.repositories TO gitorgasm_api,gitorgasm_worker USING(${repositoryPolicy}) WITH CHECK(${repositoryPolicy});`);
    await databaseBoundary('refuses user-defined TRUNCATE triggers',
      `CREATE FUNCTION public.reset_trigger() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RETURN NULL; END $$;
       CREATE TRIGGER reset_trigger BEFORE TRUNCATE ON public.users EXECUTE FUNCTION public.reset_trigger();`,
      'DROP TRIGGER reset_trigger ON public.users; DROP FUNCTION public.reset_trigger();');
    await databaseBoundary('refuses disabled checkpoint triggers',
      'ALTER TABLE public.contribution_run_repositories DISABLE TRIGGER stamp_repository_checkpoint;',
      'ALTER TABLE public.contribution_run_repositories ENABLE TRIGGER stamp_repository_checkpoint;');
    await t.test('refuses another DB session without terminating it', async () => {
      const writer = spawn('docker', ['exec', '--env', 'PGAPPNAME=reset-test-writer', container,
        'psql', '-X', '-qAt', '-U', 'gitorgasm', '-d', 'gitorgasm', '-c', 'SELECT pg_sleep(60);'], { stdio: 'ignore', timeout: 90_000, killSignal: 'SIGKILL' });
      const exited = new Promise(resolveExit => {
        writer.once('close', resolveExit);
        writer.once('error', resolveExit);
      });
      try {
        let found = false;
        for (let attempt = 0; attempt < 30; attempt++) {
          if (psql("SELECT count(*) FROM pg_stat_activity WHERE application_name = 'reset-test-writer';") === '1') { found = true; break; }
          await delay(100);
        }
        assert.equal(found, true);
        refused();
        assert.equal(psql("SELECT count(*) FROM pg_stat_activity WHERE application_name = 'reset-test-writer';"), '1');
      } finally {
        try {
          psql("SELECT pg_cancel_backend(pid) FROM pg_stat_activity WHERE application_name = 'reset-test-writer';", { timeout: 10_000 });
        } finally {
          let timer;
          try {
            await Promise.race([exited, new Promise((_, reject) => {
              timer = setTimeout(() => {
                writer.kill('SIGKILL');
                reject(new Error('Disposable writer transport did not exit after cancellation'));
              }, 10_000);
            })]);
          } finally {
            clearTimeout(timer);
          }
        }
      }
    });
    await t.test('a failure after TRUNCATE rolls back rows and sequence restarts atomically', () => {
      const result = refused({ failBeforeCommit: true });
      assert.match(result.stderr, /division by zero/);
    });
    await t.test('clears every intended table, resets only data sequences, retains schema/history, and remigrates', () => {
      assert.equal(psql(dataTables.map(name => `SELECT count(*) > 0 FROM public.${name};`).join('\n')).split('\n').every(value => value === 't'), true);
      const result = reset();
      assert.equal(result.status, 0, result.stderr);
      assert.match(result.stdout, /reset committed/);
      assert.equal(psql(dataTables.map(name => `SELECT count(*) FROM public.${name};`).join('\n')).split('\n').every(value => value === '0'), true);
      assert.equal(psql(dataSequences.map(name => `SELECT last_value = 1 AND NOT is_called FROM public.${name};`).join('\n')).split('\n').every(value => value === 't'), true);
      assert.equal(metadata(), originalMetadata);
      assert.equal(schema(), originalSchema);
      assert.equal(privileges(), originalPrivileges);
      migrate();
      assert.equal(metadata(), originalMetadata);
      assert.equal(schema(), originalSchema);
      assert.equal(privileges(), originalPrivileges);
      assert.equal(psql("INSERT INTO public.users (github_id, login) VALUES (999, 'after-reset') RETURNING id;"), '1');
      assert.equal(psql("INSERT INTO public.river_job (kind, args) VALUES ('after_reset', '{}') RETURNING id;"), '1');
    });
  } finally {
    // Only the uniquely named disposable test container and its anonymous volume.
    spawnSync('docker', ['rm', '--force', '--volumes', container], { stdio: 'ignore', timeout: 30_000, killSignal: 'SIGKILL' });
    rmSync(temporary, { recursive: true, force: true });
  }
});
