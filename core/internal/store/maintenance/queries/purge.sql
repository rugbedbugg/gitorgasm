-- name: PurgeExpiredSessions :execrows
DELETE FROM sessions WHERE id_hash IN (
  SELECT id_hash FROM sessions WHERE expires_at < sqlc.arg(before)::timestamptz LIMIT sqlc.arg(batch)::bigint);

-- name: PurgeWebhookDeliveries :execrows
DELETE FROM webhook_deliveries WHERE delivery_id IN (
  SELECT delivery_id FROM webhook_deliveries
   WHERE received_at < sqlc.arg(processed_before)::timestamptz
     AND (processed_at IS NOT NULL OR received_at < sqlc.arg(unprocessed_before)::timestamptz)
   LIMIT sqlc.arg(batch)::bigint);

-- name: PurgeStalePublicReports :execrows
-- The outer age check is re-evaluated against a row a concurrent re-request refreshed, so it survives.
DELETE FROM public_reports WHERE requested_at < sqlc.arg(before)::timestamptz AND login_key IN (
  SELECT login_key FROM public_reports WHERE requested_at < sqlc.arg(before)::timestamptz LIMIT sqlc.arg(batch)::bigint);

-- name: LiveInstallations :many
-- Suspended installations stay listed: only a live GitHub read can lift a stored suspension.
SELECT github_id, (suspended_at IS NOT NULL)::boolean AS suspended FROM installations WHERE deleted_at IS NULL ORDER BY github_id;

-- name: InstallationSyncFreshness :one
-- sqlc types aggregate timestamps as interface{}: min() over no rows is NULL.
SELECT min(s.last_succeeded_at) AS oldest_success,
       min(coalesce(s.last_succeeded_at, i.created_at)) AS oldest_anchor,
       count(*) FILTER (WHERE s.last_succeeded_at IS NULL)::bigint AS never_synced
  FROM installations i
  LEFT JOIN sync_state s ON s.installation_id = i.github_id
 WHERE i.deleted_at IS NULL AND i.suspended_at IS NULL;
