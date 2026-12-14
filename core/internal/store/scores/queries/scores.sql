-- name: ListScoringPresets :many
SELECT p.name, p.query, p.is_active FROM scoring_presets p
JOIN user_installations ui ON ui.installation_id = p.installation_id AND ui.user_id = sqlc.arg(user_id)
WHERE p.installation_id = sqlc.arg(installation_id) ORDER BY lower(p.name), p.name;

-- name: GetScoringPresetQuery :one
SELECT p.query FROM scoring_presets p
JOIN user_installations ui ON ui.installation_id = p.installation_id AND ui.user_id = sqlc.arg(user_id)
WHERE p.installation_id = sqlc.arg(installation_id) AND p.name = sqlc.arg(name);

-- name: ActiveRules :one
SELECT NULLIF(p.query->'rules', 'null'::jsonb)::jsonb AS rules FROM scoring_presets p
JOIN user_installations ui ON ui.installation_id = p.installation_id AND ui.user_id = sqlc.arg(user_id)
WHERE p.installation_id = sqlc.arg(installation_id) AND p.is_active;

-- name: WorkerActiveRules :one
SELECT NULLIF(p.query->'rules', 'null'::jsonb)::jsonb AS rules FROM scoring_presets p
JOIN installations i ON i.github_id = p.installation_id AND i.deleted_at IS NULL
WHERE p.installation_id = sqlc.arg(installation_id) AND p.is_active;

-- name: HasPresetAccess :one
SELECT EXISTS (SELECT 1 FROM user_installations ui
	JOIN installations i ON i.github_id = ui.installation_id AND i.deleted_at IS NULL
	WHERE ui.installation_id = sqlc.arg(installation_id) AND ui.user_id = sqlc.arg(user_id));

-- name: BumpChangedRulesGeneration :one
UPDATE scoring_state AS st SET generation = st.generation + 1
WHERE st.installation_id = sqlc.arg(installation_id) AND st.generation > 0
	AND sqlc.arg(before)::jsonb IS DISTINCT FROM (SELECT NULLIF(p.query->'rules', 'null'::jsonb)
		FROM scoring_presets p WHERE p.installation_id = sqlc.arg(installation_id) AND p.is_active)
RETURNING generation;

-- name: UpsertScoringPreset :one
INSERT INTO scoring_presets (installation_id, name, query)
SELECT sqlc.arg(installation_id)::bigint, sqlc.arg(name)::text, sqlc.arg(query)::jsonb
WHERE ((SELECT count(*) FROM scoring_presets WHERE installation_id = sqlc.arg(installation_id)) < sqlc.arg(max_presets)::bigint
	OR EXISTS (SELECT 1 FROM scoring_presets WHERE installation_id = sqlc.arg(installation_id) AND name = sqlc.arg(name)))
	-- A missing row means the preset limit, or a grant revoked after lockPresets; the caller tells them apart.
	AND EXISTS (SELECT 1 FROM user_installations ui
		WHERE ui.installation_id = sqlc.arg(installation_id)::bigint AND ui.user_id = sqlc.arg(user_id))
ON CONFLICT (installation_id, name) DO UPDATE SET query = EXCLUDED.query, updated_at = now()
RETURNING name, query, is_active;

-- name: GetScoringPreset :one
SELECT name, query, is_active FROM scoring_presets WHERE scoring_presets.installation_id = sqlc.arg(installation_id) AND scoring_presets.name = sqlc.arg(name)
	AND EXISTS (SELECT 1 FROM user_installations ui
		WHERE ui.installation_id = scoring_presets.installation_id AND ui.user_id = sqlc.arg(user_id));

-- name: GetScoringPresetActive :one
SELECT is_active FROM scoring_presets WHERE scoring_presets.installation_id = sqlc.arg(installation_id) AND scoring_presets.name = sqlc.arg(name)
	AND EXISTS (SELECT 1 FROM user_installations ui
		WHERE ui.installation_id = scoring_presets.installation_id AND ui.user_id = sqlc.arg(user_id));

-- name: DeleteScoringPreset :exec
DELETE FROM scoring_presets WHERE scoring_presets.installation_id = sqlc.arg(installation_id) AND scoring_presets.name = sqlc.arg(name)
	AND EXISTS (SELECT 1 FROM user_installations ui
		WHERE ui.installation_id = scoring_presets.installation_id AND ui.user_id = sqlc.arg(user_id));

-- name: DeactivateScoringPresets :exec
UPDATE scoring_presets SET is_active = false, updated_at = now()
WHERE scoring_presets.installation_id = sqlc.arg(installation_id) AND scoring_presets.is_active
	AND EXISTS (SELECT 1 FROM user_installations ui
		WHERE ui.installation_id = scoring_presets.installation_id AND ui.user_id = sqlc.arg(user_id));

-- name: ActivateScoringPreset :exec
UPDATE scoring_presets SET is_active = true, updated_at = now()
WHERE scoring_presets.installation_id = sqlc.arg(installation_id) AND scoring_presets.name = sqlc.arg(name)
	AND EXISTS (SELECT 1 FROM user_installations ui
		WHERE ui.installation_id = scoring_presets.installation_id AND ui.user_id = sqlc.arg(user_id));

-- name: GetScoringState :one
SELECT COALESCE(state.generation, 0)::bigint AS generation, COALESCE(state.scored_generation, 0)::bigint AS scored_generation,
	state.last_ingested_at, state.last_scored_at, (state.last_failed_at IS NOT NULL)::boolean AS ingestion_failed,
	COALESCE(state.input_version, 0)::smallint AS input_version, state.data_as_of,
	(EXISTS (SELECT FROM contribution_runs cr WHERE cr.installation_id = i.github_id AND cr.completed_at IS NULL
	        AND (cr.source_repository_id IS NULL OR EXISTS (SELECT FROM repositories r WHERE r.github_id = cr.source_repository_id AND r.installation_id = cr.installation_id AND r.deleted_at IS NULL)))
	    OR EXISTS (SELECT FROM contribution_dirty_sources ds JOIN repositories r ON r.github_id = ds.repository_id AND r.installation_id = ds.installation_id AND r.deleted_at IS NULL WHERE ds.installation_id = i.github_id))::boolean AS pending_work,
	COALESCE(state.input_provisional, false)::boolean AS input_provisional,
	state.provisional_bucket
FROM installations i
LEFT JOIN scoring_state state ON state.installation_id = i.github_id
JOIN user_installations ui ON ui.installation_id = i.github_id AND ui.user_id = sqlc.arg(user_id)
WHERE i.github_id = sqlc.arg(installation_id) AND i.deleted_at IS NULL;

-- name: GetWorkerScoringState :one
SELECT COALESCE(state.generation, 0)::bigint AS generation, COALESCE(state.scored_generation, 0)::bigint AS scored_generation,
	state.last_ingested_at, state.last_scored_at, (state.last_failed_at IS NOT NULL)::boolean AS ingestion_failed,
	COALESCE(state.input_version, 0)::smallint AS input_version, state.data_as_of,
	(EXISTS (SELECT FROM contribution_runs cr WHERE cr.installation_id = i.github_id AND cr.completed_at IS NULL
	        AND (cr.source_repository_id IS NULL OR EXISTS (SELECT FROM repositories r WHERE r.github_id = cr.source_repository_id AND r.installation_id = cr.installation_id AND r.deleted_at IS NULL)))
	    OR EXISTS (SELECT FROM contribution_dirty_sources ds JOIN repositories r ON r.github_id = ds.repository_id AND r.installation_id = ds.installation_id AND r.deleted_at IS NULL WHERE ds.installation_id = i.github_id))::boolean AS pending_work,
	COALESCE(state.input_provisional, false)::boolean AS input_provisional,
	state.provisional_bucket
FROM installations i
LEFT JOIN scoring_state state ON state.installation_id = i.github_id
WHERE i.github_id = sqlc.arg(installation_id) AND i.deleted_at IS NULL;

-- name: GetUnpublishedGeneration :one
SELECT COALESCE((SELECT generation FROM scoring_state
	WHERE installation_id = sqlc.arg(installation_id) AND generation > scored_generation AND NOT input_provisional), 0)::bigint AS generation;

-- name: LockScoringGeneration :one
SELECT state.generation FROM scoring_state state
JOIN user_installations ui ON ui.installation_id = state.installation_id AND ui.user_id = sqlc.arg(user_id)
WHERE state.installation_id = sqlc.arg(installation_id) FOR UPDATE OF state;

-- name: LockWorkerScoringGeneration :one
SELECT generation FROM scoring_state WHERE installation_id = sqlc.arg(installation_id) FOR UPDATE;

-- name: LockProvisionalScoringState :one
SELECT provisional_bucket, provisional_claimed_until FROM scoring_state
WHERE installation_id = sqlc.arg(installation_id) AND input_provisional AND generation > scored_generation FOR UPDATE;

-- name: ClaimProvisionalScoringSlot :exec
UPDATE scoring_state SET provisional_claimed_until = sqlc.arg(claimed_until)::timestamptz WHERE installation_id = sqlc.arg(installation_id);

-- name: LockProvisionalEligibleGeneration :one
SELECT true FROM scoring_state
WHERE installation_id = sqlc.arg(installation_id) AND scored_generation < sqlc.arg(generation)::bigint AND generation >= sqlc.arg(generation)::bigint FOR UPDATE;

-- name: UpsertScoreSnapshot :exec
INSERT INTO score_snapshots (installation_id, generation, query_key, result, provisional, data_as_of)
VALUES (sqlc.arg(installation_id), sqlc.arg(generation), sqlc.arg(query_key), sqlc.arg(result)::jsonb, sqlc.arg(provisional)::boolean, sqlc.narg(data_as_of))
ON CONFLICT (installation_id, generation, query_key)
DO UPDATE SET result = EXCLUDED.result, created_at = now(), provisional = EXCLUDED.provisional, data_as_of = EXCLUDED.data_as_of;

-- name: MarkGenerationScored :exec
UPDATE scoring_state SET scored_generation = sqlc.arg(generation)::bigint, last_scored_at = now()
WHERE installation_id = sqlc.arg(installation_id);

-- name: DeleteOlderScoreSnapshots :exec
DELETE FROM score_snapshots WHERE installation_id = sqlc.arg(installation_id) AND generation < sqlc.arg(generation)::bigint
	AND (NOT sqlc.arg(keep_public)::boolean OR query_key <> 'public');

-- name: TrimQuerySnapshots :exec
DELETE FROM score_snapshots AS ss WHERE ss.installation_id = sqlc.arg(installation_id) AND ss.generation = sqlc.arg(generation)::bigint
	AND ss.query_key NOT IN ('default', 'public') AND ss.query_key NOT IN (
	  SELECT k.query_key FROM score_snapshots k WHERE k.installation_id = sqlc.arg(installation_id) AND k.generation = sqlc.arg(generation)::bigint AND k.query_key NOT IN ('default', 'public')
	   ORDER BY k.created_at DESC LIMIT sqlc.arg(keep)::bigint);

-- name: LoadSnapshot :one
WITH snap AS (
	SELECT ss.result FROM score_snapshots ss
	JOIN user_installations ui ON ui.installation_id = ss.installation_id AND ui.user_id = sqlc.arg(user_id)
	WHERE ss.installation_id = sqlc.arg(installation_id) AND ss.generation = sqlc.arg(generation) AND ss.query_key = sqlc.arg(query_key)
), visible_teams AS (
	SELECT t.slug FROM teams t
	WHERE t.installation_id = sqlc.arg(installation_id) AND (t.privacy <> 'secret'
		OR EXISTS (SELECT FROM team_memberships m WHERE m.installation_id = t.installation_id
			AND m.team_id = t.github_id AND m.github_user_id = sqlc.arg(viewer_github_id))
		OR EXISTS (SELECT FROM organization_members o WHERE o.installation_id = t.installation_id
			AND o.github_user_id = sqlc.arg(viewer_github_id) AND o.role = 'admin'))
)
SELECT jsonb_set(snap.result, '{teams}', COALESCE((
	SELECT jsonb_agg(v.value ORDER BY v.ord)
	FROM jsonb_array_elements(COALESCE(snap.result->'teams', '[]'::jsonb)) WITH ORDINALITY AS v(value, ord)
	WHERE v.value->>'teamSlug' IN (SELECT slug FROM visible_teams)), '[]'::jsonb))::jsonb AS result
FROM snap;

-- name: VisibleTeamsDigest :one
SELECT COALESCE(md5(string_agg(t.slug, ',' ORDER BY t.slug)), '')::text AS digest
FROM teams t
JOIN user_installations ui ON ui.installation_id = t.installation_id AND ui.user_id = sqlc.arg(user_id)
WHERE t.installation_id = sqlc.arg(installation_id) AND (t.privacy <> 'secret'
	OR EXISTS (SELECT FROM team_memberships m WHERE m.installation_id = t.installation_id
		AND m.team_id = t.github_id AND m.github_user_id = sqlc.arg(viewer_github_id))
	OR EXISTS (SELECT FROM organization_members o WHERE o.installation_id = t.installation_id
		AND o.github_user_id = sqlc.arg(viewer_github_id) AND o.role = 'admin'));

-- name: SnapshotExists :one
SELECT EXISTS (SELECT FROM score_snapshots ss
	JOIN user_installations ui ON ui.installation_id = ss.installation_id AND ui.user_id = sqlc.arg(user_id)
	WHERE ss.installation_id = sqlc.arg(installation_id) AND ss.generation = sqlc.arg(generation) AND ss.query_key = sqlc.arg(query_key));

-- name: LoadSnapshotPage :one
WITH snap AS (
	SELECT ss.result, ss.provisional FROM score_snapshots ss
	JOIN user_installations ui ON ui.installation_id = ss.installation_id AND ui.user_id = sqlc.arg(user_id)
	WHERE ss.installation_id = sqlc.arg(installation_id) AND ss.generation = sqlc.arg(generation) AND ss.query_key = sqlc.arg(query_key)
), visible_teams AS (
	SELECT t.slug FROM teams t
	WHERE t.installation_id = sqlc.arg(installation_id) AND (t.privacy <> 'secret'
		OR EXISTS (SELECT FROM team_memberships m WHERE m.installation_id = t.installation_id
			AND m.team_id = t.github_id AND m.github_user_id = sqlc.arg(viewer_github_id))
		OR EXISTS (SELECT FROM organization_members o WHERE o.installation_id = t.installation_id
			AND o.github_user_id = sqlc.arg(viewer_github_id) AND o.role = 'admin'))
), matched AS (
	SELECT a.value, a.ord, count(*) OVER () AS total,
		CASE sqlc.arg(sort)::text
			WHEN 'commits' THEN (a.value->'counts'->>'commits')::numeric
			WHEN 'pull_requests' THEN (a.value->'counts'->>'pullRequests')::numeric
			WHEN 'reviews' THEN (a.value->'counts'->>'reviews')::numeric
			WHEN 'issues' THEN (a.value->'counts'->>'issues')::numeric
			WHEN 'lines' THEN (a.value->>'additions')::numeric + (a.value->>'deletions')::numeric
		END AS sort_num,
		lower(COALESCE(a.value->>'userLogin', a.value->>'repoName', a.value->>'teamName', a.value->>'teamSlug')) AS sort_text
	FROM snap, jsonb_array_elements(COALESCE(snap.result -> sqlc.arg(view)::text, '[]'::jsonb)) WITH ORDINALITY AS a(value, ord)
	WHERE (sqlc.arg(view)::text <> 'teams' OR a.value->>'teamSlug' IN (SELECT slug FROM visible_teams))
		AND (sqlc.arg(search)::text = '' OR CASE sqlc.arg(view)::text
		WHEN 'contributors' THEN a.value->>'userLogin' ILIKE sqlc.arg(search) ESCAPE '\'
		WHEN 'repositories' THEN a.value->>'repoName' ILIKE sqlc.arg(search) ESCAPE '\'
		ELSE a.value->>'teamName' ILIKE sqlc.arg(search) ESCAPE '\' OR a.value->>'teamSlug' ILIKE sqlc.arg(search) ESCAPE '\' END)
), ordered AS (
	SELECT m.value, m.total, row_number() OVER (ORDER BY
		CASE WHEN sqlc.arg(descending)::boolean THEN m.sort_num END DESC NULLS LAST,
		CASE WHEN NOT sqlc.arg(descending)::boolean THEN m.sort_num END ASC NULLS LAST,
		CASE WHEN sqlc.arg(sort)::text = 'name' AND sqlc.arg(descending)::boolean THEN m.sort_text END DESC,
		CASE WHEN sqlc.arg(sort)::text = 'name' AND NOT sqlc.arg(descending)::boolean THEN m.sort_text END ASC,
		CASE WHEN sqlc.arg(sort)::text = 'rank' AND sqlc.arg(descending)::boolean THEN m.ord END DESC,
		m.ord) AS pos
	FROM matched m
)
SELECT COALESCE((SELECT jsonb_agg(p.value ORDER BY p.pos)
		FROM (SELECT value, pos FROM ordered ORDER BY pos OFFSET sqlc.arg(page_offset)::bigint LIMIT sqlc.arg(page_limit)::bigint) p), '[]'::jsonb)::jsonb AS board_rows,
	COALESCE((SELECT total FROM matched LIMIT 1), 0)::bigint AS total,
	COALESCE(jsonb_array_length(snap.result->'contributors'), 0)::bigint AS contributors,
	COALESCE(jsonb_array_length(snap.result->'repositories'), 0)::bigint AS repositories,
	(SELECT count(*) FROM jsonb_array_elements(COALESCE(snap.result->'teams', '[]'::jsonb)) AS v(value)
		WHERE v.value->>'teamSlug' IN (SELECT slug FROM visible_teams))::bigint AS teams,
	snap.provisional
FROM snap;

-- name: GetPublicScoringState :one
SELECT COALESCE(pub.generation, 0)::bigint AS scored_generation,
	pub.data_as_of AS public_data_as_of,
	st.data_as_of AS state_data_as_of,
	st.input_provisional,
	(st.scored_generation > 0)::boolean AS state_scored
FROM scoring_state st
LEFT JOIN LATERAL (
	SELECT ss.generation, ss.data_as_of FROM score_snapshots ss
	WHERE ss.installation_id = st.installation_id AND ss.query_key = 'public'
	ORDER BY ss.generation DESC LIMIT 1
) pub ON true
WHERE st.installation_id = sqlc.arg(installation_id)::bigint;

-- name: LoadPublicSnapshotPage :one
WITH snap AS (
	SELECT ss.result FROM score_snapshots ss
	WHERE ss.installation_id = sqlc.arg(installation_id) AND ss.generation = sqlc.arg(generation) AND ss.query_key = 'public'
), matched AS (
	SELECT a.value, a.ord, count(*) OVER () AS total,
		CASE sqlc.arg(sort)::text
			WHEN 'commits' THEN (a.value->'counts'->>'commits')::numeric
			WHEN 'pull_requests' THEN (a.value->'counts'->>'pullRequests')::numeric
			WHEN 'reviews' THEN (a.value->'counts'->>'reviews')::numeric
			WHEN 'issues' THEN (a.value->'counts'->>'issues')::numeric
			WHEN 'lines' THEN (a.value->>'additions')::numeric + (a.value->>'deletions')::numeric
		END AS sort_num,
		lower(COALESCE(a.value->>'userLogin', a.value->>'repoName')) AS sort_text
	FROM snap, jsonb_array_elements(COALESCE(snap.result -> sqlc.arg(view)::text, '[]'::jsonb)) WITH ORDINALITY AS a(value, ord)
	WHERE sqlc.arg(search)::text = '' OR CASE sqlc.arg(view)::text
		WHEN 'contributors' THEN a.value->>'userLogin' ILIKE sqlc.arg(search) ESCAPE '\'
		ELSE a.value->>'repoName' ILIKE sqlc.arg(search) ESCAPE '\' END
), ordered AS (
	SELECT m.value, m.total, row_number() OVER (ORDER BY
		CASE WHEN sqlc.arg(descending)::boolean THEN m.sort_num END DESC NULLS LAST,
		CASE WHEN NOT sqlc.arg(descending)::boolean THEN m.sort_num END ASC NULLS LAST,
		CASE WHEN sqlc.arg(sort)::text = 'name' AND sqlc.arg(descending)::boolean THEN m.sort_text END DESC,
		CASE WHEN sqlc.arg(sort)::text = 'name' AND NOT sqlc.arg(descending)::boolean THEN m.sort_text END ASC,
		CASE WHEN sqlc.arg(sort)::text = 'rank' AND sqlc.arg(descending)::boolean THEN m.ord END DESC,
		m.ord) AS pos
	FROM matched m
)
SELECT COALESCE((SELECT jsonb_agg(p.value ORDER BY p.pos)
		FROM (SELECT value, pos FROM ordered ORDER BY pos OFFSET sqlc.arg(page_offset)::bigint LIMIT sqlc.arg(page_limit)::bigint) p), '[]'::jsonb)::jsonb AS board_rows,
	COALESCE((SELECT total FROM matched LIMIT 1), 0)::bigint AS total,
	COALESCE(jsonb_array_length(snap.result->'contributors'), 0)::bigint AS contributors,
	COALESCE(jsonb_array_length(snap.result->'repositories'), 0)::bigint AS repositories
FROM snap;
