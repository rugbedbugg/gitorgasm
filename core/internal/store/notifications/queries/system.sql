-- System queries. They run on the BYPASSRLS system pool and only through System's fixed methods.

-- name: FanOutInstallation :many
-- Preference order: the organization override, then the account default, then on.
-- Only new inbox rows push, so a repeated job pushes nothing twice.
WITH members AS (
	SELECT ui.user_id,
		coalesce(
			(SELECT p.inbox FROM notification_preferences p
			  WHERE p.user_id = ui.user_id AND p.category = sqlc.arg(category)::text
			    AND p.installation_id = sqlc.arg(installation_id)::bigint),
			(SELECT p.inbox FROM notification_preferences p
			  WHERE p.user_id = ui.user_id AND p.category = sqlc.arg(category)::text AND p.installation_id IS NULL),
			true)::boolean AS inbox,
		coalesce(
			(SELECT p.push FROM notification_preferences p
			  WHERE p.user_id = ui.user_id AND p.category = sqlc.arg(category)::text
			    AND p.installation_id = sqlc.arg(installation_id)::bigint),
			(SELECT p.push FROM notification_preferences p
			  WHERE p.user_id = ui.user_id AND p.category = sqlc.arg(category)::text AND p.installation_id IS NULL),
			true)::boolean AS push
	FROM user_installations ui
	JOIN installations i ON i.github_id = ui.installation_id AND i.deleted_at IS NULL
	WHERE ui.installation_id = sqlc.arg(installation_id)::bigint
), inserted AS (
	INSERT INTO notifications (user_id, installation_id, category, title, body, url, dedupe_key)
	SELECT m.user_id, sqlc.arg(installation_id)::bigint, sqlc.arg(category)::text, sqlc.arg(title)::text,
		sqlc.arg(body)::text, sqlc.arg(url)::text, sqlc.arg(dedupe_key)::text
	FROM members m WHERE m.inbox
	ON CONFLICT (user_id, dedupe_key) DO NOTHING
	RETURNING user_id
)
SELECT inserted.user_id, m.push FROM inserted JOIN members m ON m.user_id = inserted.user_id;

-- name: FanOutAnnouncement :many
-- Announcements are global categories, so only the account default applies.
WITH a AS (
	SELECT id, kind, title, body, url FROM announcements WHERE id = sqlc.arg(announcement_id)::bigint
), members AS (
	SELECT u.id AS user_id,
		coalesce((SELECT p.inbox FROM notification_preferences p, a
		           WHERE p.user_id = u.id AND p.category = a.kind AND p.installation_id IS NULL), true)::boolean AS inbox,
		coalesce((SELECT p.push FROM notification_preferences p, a
		           WHERE p.user_id = u.id AND p.category = a.kind AND p.installation_id IS NULL), true)::boolean AS push
	FROM users u
), inserted AS (
	INSERT INTO notifications (user_id, installation_id, category, title, body, url, dedupe_key)
	SELECT m.user_id, NULL, a.kind, a.title, a.body, a.url, 'announcement:' || a.id
	FROM members m, a WHERE m.inbox
	ON CONFLICT (user_id, dedupe_key) DO NOTHING
	RETURNING user_id
)
SELECT inserted.user_id, m.push FROM inserted JOIN members m ON m.user_id = inserted.user_id;

-- name: NotifyUser :execrows
-- A notification the user asked for ignores preferences.
INSERT INTO notifications (user_id, category, title, body, url, dedupe_key)
SELECT u.id, 'product_update', sqlc.arg(title)::text, sqlc.arg(body)::text, sqlc.arg(url)::text,
	sqlc.arg(dedupe_key)::text
FROM users u WHERE u.id = sqlc.arg(user_id)::bigint
ON CONFLICT (user_id, dedupe_key) DO NOTHING;

-- name: SubscriptionsForUsers :many
SELECT endpoint, user_id, p256dh, auth FROM push_subscriptions
WHERE user_id = ANY(sqlc.arg(user_ids)::bigint[])
ORDER BY user_id, endpoint;

-- name: RecordSendSuccess :exec
UPDATE push_subscriptions SET last_sent_at = now(), failures = 0 WHERE endpoint = sqlc.arg(endpoint)::text;

-- name: RecordSendFailure :exec
UPDATE push_subscriptions SET failures = failures + 1 WHERE endpoint = sqlc.arg(endpoint)::text;

-- name: DeleteSubscription :exec
DELETE FROM push_subscriptions WHERE endpoint = sqlc.arg(endpoint)::text;

-- name: ReleaseEndpoint :exec
-- One browser keeps its endpoint across sign-ins; the newest owner takes it.
DELETE FROM push_subscriptions WHERE endpoint = sqlc.arg(endpoint)::text AND user_id <> sqlc.arg(user_id)::bigint;

-- name: InsertAnnouncement :one
-- A repeated key keeps the stored row; created is false then.
WITH ins AS (
	INSERT INTO announcements (kind, key, title, body, url, published_at)
	VALUES (sqlc.arg(kind)::text, sqlc.arg(key)::text, sqlc.arg(title)::text, sqlc.arg(body)::text,
		sqlc.arg(url)::text, sqlc.arg(published_at)::timestamptz)
	ON CONFLICT (key) DO NOTHING
	RETURNING id
)
SELECT id, true AS created FROM ins
UNION ALL
SELECT id, false AS created FROM announcements WHERE key = sqlc.arg(key)::text AND NOT EXISTS (SELECT FROM ins);

-- name: NewestRelease :one
SELECT key, published_at FROM announcements WHERE kind = 'release_note'
ORDER BY published_at DESC, id DESC LIMIT 1;

-- name: InstallationDigest :one
-- Bot activity is left out. Days are UTC calendar days, from inclusive, to exclusive.
SELECT a.login,
	coalesce(sum(r.event_count) FILTER (WHERE r.kind = 'commit'), 0)::bigint AS commits,
	coalesce(sum(r.event_count) FILTER (WHERE r.kind = 'pr_merge'), 0)::bigint AS merged,
	coalesce(sum(r.event_count) FILTER (WHERE r.kind = 'review'), 0)::bigint AS reviews,
	count(DISTINCT r.repository_id)::bigint AS repositories
FROM installations i
JOIN accounts a ON a.github_id = i.account_id
LEFT JOIN contribution_daily_rollups r ON r.installation_id = i.github_id AND NOT r.is_bot
	AND r.day >= sqlc.arg(from_day)::date AND r.day < sqlc.arg(to_day)::date
WHERE i.github_id = sqlc.arg(installation_id)::bigint AND i.deleted_at IS NULL AND i.suspended_at IS NULL
GROUP BY a.login;

-- name: PurgeNotifications :execrows
DELETE FROM notifications WHERE id IN (
	SELECT id FROM notifications
	 WHERE (read_at IS NOT NULL AND created_at < sqlc.arg(read_before)::timestamptz)
	    OR created_at < sqlc.arg(any_before)::timestamptz
	 LIMIT sqlc.arg(batch)::bigint);

-- name: PurgePushSubscriptions :execrows
DELETE FROM push_subscriptions WHERE endpoint IN (
	SELECT endpoint FROM push_subscriptions
	 WHERE last_seen_at < sqlc.arg(idle_before)::timestamptz OR failures >= sqlc.arg(max_failures)::integer
	 LIMIT sqlc.arg(batch)::bigint);

-- name: GetAnnouncement :one
SELECT id, kind, key, title, body, url, published_at FROM announcements WHERE id = sqlc.arg(id)::bigint;
