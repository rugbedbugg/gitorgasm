-- Apply only after both application and River migrations have completed.
BEGIN;
REVOKE CREATE ON SCHEMA public FROM PUBLIC, gitorgasm_api, gitorgasm_worker, gitorgasm_system;
GRANT USAGE ON SCHEMA public TO gitorgasm_api, gitorgasm_worker, gitorgasm_system;
REVOKE ALL ON ALL TABLES IN SCHEMA public FROM gitorgasm_api, gitorgasm_worker, gitorgasm_system;
REVOKE ALL ON ALL SEQUENCES IN SCHEMA public FROM gitorgasm_api, gitorgasm_worker, gitorgasm_system;

GRANT SELECT ON public.users, public.sessions, public.user_installations,
    public.accounts, public.installations, public.repositories, public.sync_state,
    public.contribution_runs,
    public.contribution_events, public.repository_ingest_state, public.scoring_state,
    public.scoring_presets, public.score_snapshots, public.contribution_dirty_sources,
    public.teams, public.organization_members,
    public.team_memberships, public.team_repositories, public.organization_invitations,
    public.people_sync_state,
    public.contribution_daily_rollups, public.administration_operations, public.administration_targets
    TO gitorgasm_api;
GRANT SELECT (run_id, repository_id, phase, events_collected, checkpoint_at, river_job_id)
    ON public.contribution_run_repositories TO gitorgasm_api;
GRANT UPDATE ON public.sessions, public.installations, public.scoring_state TO gitorgasm_api;
GRANT INSERT, UPDATE, DELETE ON public.scoring_presets, public.score_snapshots TO gitorgasm_api;
GRANT INSERT, UPDATE ON public.sync_state, public.administration_operations,
    public.administration_targets TO gitorgasm_api;
GRANT SELECT, INSERT ON public.audit_events TO gitorgasm_api;
GRANT USAGE ON SEQUENCE public.audit_events_id_seq TO gitorgasm_api;
GRANT SELECT, INSERT, UPDATE ON public.public_reports TO gitorgasm_api;
GRANT SELECT, UPDATE ON public.notifications TO gitorgasm_api;
GRANT SELECT, INSERT, UPDATE, DELETE ON public.notification_preferences,
    public.push_subscriptions TO gitorgasm_api;

GRANT SELECT ON public.users, public.sessions, public.accounts, public.installations,
    public.user_installations TO gitorgasm_worker;
GRANT UPDATE ON public.sessions TO gitorgasm_worker;
GRANT INSERT, UPDATE ON public.accounts, public.installations TO gitorgasm_worker;
GRANT SELECT, INSERT, UPDATE, DELETE ON public.repositories, public.sync_state,
    public.contribution_runs, public.contribution_run_repositories, public.staged_contributions,
    public.contribution_events, public.repository_ingest_state, public.scoring_state,
    public.scoring_presets, public.score_snapshots, public.contribution_dirty_sources,
    public.contribution_commit_details, public.teams, public.organization_members,
    public.team_memberships, public.team_repositories, public.organization_invitations,
    public.people_sync_state, public.people_sync_runs, public.people_sync_pages,
    public.contribution_daily_rollups TO gitorgasm_worker;
GRANT SELECT, UPDATE ON public.administration_operations, public.administration_targets TO gitorgasm_worker;
GRANT INSERT ON public.audit_events TO gitorgasm_worker;
GRANT USAGE ON SEQUENCE public.contribution_runs_id_seq, public.people_sync_runs_id_seq,
    public.audit_events_id_seq TO gitorgasm_worker;
GRANT SELECT, UPDATE ON public.public_reports TO gitorgasm_worker;

GRANT SELECT, INSERT, UPDATE ON public.users, public.accounts, public.installations,
    public.scoring_presets, public.sync_state TO gitorgasm_system;
GRANT SELECT, INSERT, UPDATE, DELETE ON public.sessions, public.user_installations,
    public.webhook_deliveries TO gitorgasm_system;
GRANT SELECT (id, installation_id, completed_at, source_scope) ON public.contribution_runs TO gitorgasm_system;
GRANT SELECT (run_id, repository_id, phase, checkpoint_at, river_job_id, collection_started_at)
    ON public.contribution_run_repositories TO gitorgasm_system;
GRANT SELECT, INSERT, UPDATE ON public.installation_request_budgets, public.installation_graphql_budgets
    TO gitorgasm_system;
GRANT INSERT ON public.audit_events TO gitorgasm_system;
GRANT USAGE ON SEQUENCE public.users_id_seq, public.audit_events_id_seq TO gitorgasm_system;
GRANT SELECT, DELETE ON public.public_reports TO gitorgasm_system;
GRANT SELECT, INSERT, DELETE ON public.notifications TO gitorgasm_system;
GRANT SELECT ON public.notification_preferences TO gitorgasm_system;
GRANT SELECT, UPDATE, DELETE ON public.push_subscriptions TO gitorgasm_system;
GRANT SELECT, INSERT ON public.announcements TO gitorgasm_system;
GRANT USAGE ON SEQUENCE public.notifications_id_seq, public.announcements_id_seq TO gitorgasm_system;
-- The weekly digest reads rollup counts.
GRANT SELECT (installation_id, repository_id, day, kind, is_bot, event_count)
    ON public.contribution_daily_rollups
    TO gitorgasm_system;

-- River's queue is deliberately outside tenant RLS; runtime roles may not migrate it.
GRANT SELECT, INSERT, UPDATE ON public.river_job TO gitorgasm_api, gitorgasm_system;
GRANT USAGE ON SEQUENCE public.river_job_id_seq TO gitorgasm_api, gitorgasm_worker, gitorgasm_system;
GRANT SELECT, INSERT, UPDATE, DELETE ON public.river_job, public.river_queue,
    public.river_leader, public.river_notification TO gitorgasm_worker;
GRANT SELECT ON public.river_job, public.river_queue TO gitorgasm_system;
GRANT USAGE ON SEQUENCE public.river_notification_id_seq TO gitorgasm_worker;
COMMIT;
