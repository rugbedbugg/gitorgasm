-- +goose Up
-- In-app notifications, Web Push subscriptions, per-user preferences, and the
-- product announcements and release notes that fan out to every user. Fan-out
-- runs on the BYPASSRLS system role; the api role reaches only its own rows. The policies name the
-- worker too, like every user_scope policy, but the worker has no grant on these tables.
CREATE TABLE notification_preferences (
    user_id         BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    installation_id BIGINT REFERENCES installations(github_id) ON DELETE CASCADE,
    category        TEXT NOT NULL CHECK (category IN ('product_update','release_note',
                        'org_sync_failed','org_scores_ready','org_access_changed',
                        'org_repositories_changed','org_weekly_digest')),
    push            BOOLEAN NOT NULL DEFAULT true,
    inbox           BOOLEAN NOT NULL DEFAULT true,
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- Global categories never take an organization override.
    CHECK (installation_id IS NULL OR category LIKE 'org\_%')
);
CREATE UNIQUE INDEX notification_preferences_scope_idx
    ON notification_preferences (user_id, category, COALESCE(installation_id, 0));

CREATE TABLE push_subscriptions (
    endpoint     TEXT PRIMARY KEY CHECK (endpoint LIKE 'https://%' AND length(endpoint) <= 1024),
    user_id      BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    p256dh       TEXT NOT NULL CHECK (length(p256dh) BETWEEN 1 AND 255),
    auth         TEXT NOT NULL CHECK (length(auth) BETWEEN 1 AND 255),
    user_agent   TEXT CHECK (user_agent IS NULL OR length(user_agent) <= 255),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_sent_at TIMESTAMPTZ,
    failures     INTEGER NOT NULL DEFAULT 0 CHECK (failures >= 0)
);
CREATE INDEX push_subscriptions_user_idx ON push_subscriptions (user_id);

CREATE TABLE notifications (
    id              BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id         BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    installation_id BIGINT REFERENCES installations(github_id) ON DELETE CASCADE,
    category        TEXT NOT NULL CHECK (category IN ('product_update','release_note',
                        'org_sync_failed','org_scores_ready','org_access_changed',
                        'org_repositories_changed','org_weekly_digest')),
    title           TEXT NOT NULL CHECK (length(title) BETWEEN 1 AND 120),
    body            TEXT NOT NULL CHECK (length(body) BETWEEN 1 AND 400),
    -- An in-app path, or an absolute GitHub link for a release.
    url             TEXT NOT NULL CHECK (url LIKE '/%' OR url LIKE 'https://%'),
    dedupe_key      TEXT NOT NULL CHECK (length(dedupe_key) BETWEEN 1 AND 200),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    read_at         TIMESTAMPTZ,
    UNIQUE (user_id, dedupe_key)
);
CREATE INDEX notifications_user_time_idx ON notifications (user_id, created_at DESC);
CREATE INDEX notifications_unread_idx ON notifications (user_id) WHERE read_at IS NULL;

CREATE TABLE announcements (
    id           BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    kind         TEXT NOT NULL CHECK (kind IN ('product_update','release_note')),
    key          TEXT NOT NULL UNIQUE CHECK (length(key) BETWEEN 1 AND 100),
    title        TEXT NOT NULL CHECK (length(title) BETWEEN 1 AND 120),
    body         TEXT NOT NULL CHECK (length(body) BETWEEN 1 AND 400),
    url          TEXT NOT NULL CHECK (url LIKE '/%' OR url LIKE 'https://%'),
    published_at TIMESTAMPTZ NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX announcements_published_idx ON announcements (published_at DESC);

ALTER TABLE notification_preferences ENABLE ROW LEVEL SECURITY;
CREATE POLICY user_scope ON notification_preferences TO gitorgasm_api, gitorgasm_worker
    USING (user_id = (SELECT NULLIF(current_setting('app.user_id', true), '')::bigint))
    WITH CHECK (user_id = (SELECT NULLIF(current_setting('app.user_id', true), '')::bigint));
ALTER TABLE push_subscriptions ENABLE ROW LEVEL SECURITY;
CREATE POLICY user_scope ON push_subscriptions TO gitorgasm_api, gitorgasm_worker
    USING (user_id = (SELECT NULLIF(current_setting('app.user_id', true), '')::bigint))
    WITH CHECK (user_id = (SELECT NULLIF(current_setting('app.user_id', true), '')::bigint));
ALTER TABLE notifications ENABLE ROW LEVEL SECURITY;
CREATE POLICY user_scope ON notifications TO gitorgasm_api, gitorgasm_worker
    USING (user_id = (SELECT NULLIF(current_setting('app.user_id', true), '')::bigint))
    WITH CHECK (user_id = (SELECT NULLIF(current_setting('app.user_id', true), '')::bigint));
-- No policy: only the BYPASSRLS system role reaches announcements, like webhook_deliveries.
ALTER TABLE announcements ENABLE ROW LEVEL SECURITY;

-- +goose Down
DROP TABLE announcements;
DROP TABLE notifications;
DROP TABLE push_subscriptions;
DROP TABLE notification_preferences;
