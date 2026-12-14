-- name: UpsertInstallation :exec
WITH account AS (
	INSERT INTO accounts (github_id, login, type, avatar_url)
	VALUES (sqlc.arg(account_id)::bigint, sqlc.arg(login)::text, sqlc.arg(account_type)::text, sqlc.arg(avatar_url)::text)
	ON CONFLICT (github_id) DO UPDATE
	   SET login = EXCLUDED.login, type = EXCLUDED.type, avatar_url = EXCLUDED.avatar_url, updated_at = now()
	RETURNING github_id
), installation AS (
	INSERT INTO installations (github_id, account_id, repository_selection, permissions, suspended_at, events)
	SELECT sqlc.arg(installation_id)::bigint, account.github_id, sqlc.arg(repository_selection)::text,
		sqlc.arg(permissions)::jsonb, sqlc.narg(suspended_at)::timestamptz, sqlc.arg(events)::jsonb FROM account
	ON CONFLICT (github_id) DO UPDATE
	   SET account_id = EXCLUDED.account_id, repository_selection = EXCLUDED.repository_selection,
	       permissions = EXCLUDED.permissions, suspended_at = EXCLUDED.suspended_at, events = EXCLUDED.events,
	       deleted_at = NULL, updated_at = now()
	RETURNING github_id
)
INSERT INTO scoring_presets (installation_id, name, query, is_active)
SELECT installation.github_id, 'Default', '{}'::jsonb,
	NOT EXISTS (SELECT 1 FROM scoring_presets p WHERE p.installation_id = installation.github_id AND p.is_active)
FROM installation
ON CONFLICT (installation_id, name) DO UPDATE SET is_active = true
	WHERE NOT scoring_presets.is_active AND EXCLUDED.is_active;

-- name: DeleteStaleUserInstallations :exec
DELETE FROM user_installations
WHERE user_id = sqlc.arg(user_id)::bigint
AND NOT (installation_id = ANY(coalesce(sqlc.arg(installation_ids)::bigint[], '{}'::bigint[])));

-- name: UpsertUserInstallations :exec
INSERT INTO user_installations (user_id, installation_id)
SELECT sqlc.arg(user_id)::bigint, unnest(sqlc.arg(installation_ids)::bigint[])
ON CONFLICT (user_id, installation_id) DO UPDATE SET verified_at = now();

-- name: ListUserOrganizations :many
SELECT a.login, a.github_id, a.type, a.avatar_url, i.github_id AS installation_id, i.repository_selection,
	(i.suspended_at IS NOT NULL)::boolean AS suspended
FROM user_installations ui
JOIN installations i ON i.github_id = ui.installation_id AND i.deleted_at IS NULL
JOIN accounts a ON a.github_id = i.account_id
WHERE ui.user_id = sqlc.arg(user_id)::bigint
ORDER BY lower(a.login);

-- name: GetOrganizationSyncSummary :one
SELECT
	(SELECT count(*) FROM repositories r
	 JOIN user_installations ui ON ui.installation_id = r.installation_id AND ui.user_id = sqlc.arg(user_id)::bigint
	 WHERE r.installation_id = sqlc.arg(installation_id)::bigint AND r.deleted_at IS NULL)::bigint AS repository_count,
	(SELECT s.last_succeeded_at FROM sync_state s
	 JOIN user_installations ui ON ui.installation_id = s.installation_id AND ui.user_id = sqlc.arg(user_id)::bigint
	 WHERE s.installation_id = sqlc.arg(installation_id)::bigint) AS last_synced_at;

-- name: GetAccessibleInstallationID :one
SELECT i.github_id
FROM accounts a
JOIN installations i ON i.account_id = a.github_id AND i.deleted_at IS NULL
JOIN user_installations ui ON ui.installation_id = i.github_id AND ui.user_id = sqlc.arg(user_id)::bigint
WHERE lower(a.login) = lower(sqlc.arg(login)::text)
ORDER BY a.updated_at DESC
LIMIT 1;

-- name: GetInstallationLogin :one
SELECT a.login FROM installations i
JOIN accounts a ON a.github_id = i.account_id
JOIN user_installations ui ON ui.installation_id = i.github_id AND ui.user_id = sqlc.arg(user_id)::bigint
WHERE i.github_id = sqlc.arg(installation_id)::bigint AND i.deleted_at IS NULL AND i.suspended_at IS NULL;

-- name: GetWorkerInstallationLogin :one
SELECT a.login FROM installations i
JOIN accounts a ON a.github_id = i.account_id
WHERE i.github_id = sqlc.arg(installation_id)::bigint AND i.deleted_at IS NULL AND i.suspended_at IS NULL;

-- name: GetWorkerAccountLogin :one
-- Unlike GetWorkerInstallationLogin, a suspended or deleted installation keeps its login here.
SELECT a.login FROM installations i
JOIN accounts a ON a.github_id = i.account_id
WHERE i.github_id = sqlc.arg(installation_id)::bigint;

-- name: GetPublicInstallation :one
SELECT i.github_id, a.login FROM accounts a JOIN installations i ON i.account_id = a.github_id
WHERE lower(a.login) = lower(sqlc.arg(login)::text) AND a.type = 'Organization'
	AND i.deleted_at IS NULL AND i.suspended_at IS NULL
ORDER BY i.github_id DESC LIMIT 1;

-- name: SuspendInstallation :exec
-- A suspension webhook only narrows access: it never clears deleted_at, and a sync re-reads GitHub for the rest.
UPDATE installations SET suspended_at = coalesce(suspended_at, sqlc.arg(suspended_at)::timestamptz), updated_at = now()
WHERE github_id = sqlc.arg(installation_id)::bigint AND deleted_at IS NULL;
