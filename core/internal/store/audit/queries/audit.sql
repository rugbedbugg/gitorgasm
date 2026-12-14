-- name: InsertAuditEvent :exec
INSERT INTO audit_events (actor_user_id, installation_id, action, target, request_id, metadata)
VALUES (sqlc.narg(actor_user_id), sqlc.narg(installation_id), sqlc.arg(action), NULLIF(sqlc.arg(target)::text, ''), NULLIF(sqlc.arg(request_id)::text, ''), sqlc.arg(metadata)::jsonb);

-- name: HasAuditAccess :one
SELECT true FROM installations i
JOIN user_installations ui ON ui.installation_id = i.github_id AND ui.user_id = sqlc.arg(actor_user_id)
WHERE i.github_id = sqlc.arg(installation_id) AND i.deleted_at IS NULL;

-- name: ListAuditEntries :many
-- Only actors granted on the audited installation are named: the definer helper returns no row otherwise.
WITH actors AS (
	SELECT a.user_id::bigint AS user_id, a.login::text AS login, a.github_id::bigint AS github_id
	FROM app_installation_actors(sqlc.arg(installation_id)::bigint) a)
SELECT e.id, e.occurred_at, e.actor_user_id, au.login AS actor_login, au.github_id AS actor_github_id,
	e.action, e.target, e.metadata, e.request_id, count(*) OVER () AS total
FROM audit_events e
JOIN installations i ON i.github_id = e.installation_id AND i.deleted_at IS NULL
JOIN user_installations ui ON ui.installation_id = i.github_id AND ui.user_id = sqlc.arg(actor_user_id)
LEFT JOIN actors au ON au.user_id = e.actor_user_id
WHERE e.installation_id = sqlc.arg(installation_id) AND (sqlc.arg(action)::text = '' OR e.action = sqlc.arg(action)::text)
ORDER BY
	CASE WHEN sqlc.arg(descending)::boolean THEN e.occurred_at END DESC,
	CASE WHEN NOT sqlc.arg(descending)::boolean THEN e.occurred_at END ASC,
	CASE WHEN sqlc.arg(descending)::boolean THEN e.id END DESC,
	CASE WHEN NOT sqlc.arg(descending)::boolean THEN e.id END ASC
OFFSET sqlc.arg(page_offset)::bigint LIMIT sqlc.arg(page_limit)::bigint;
