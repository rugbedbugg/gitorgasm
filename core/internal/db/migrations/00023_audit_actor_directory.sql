-- +goose Up
-- Audit entries name their actor. user_installations RLS hides other users' grants from the
-- api role, so a users policy could only ever match the caller. This definer helper returns the
-- login and GitHub ID of users granted on one installation, keyed by users.id for the join, and
-- returns nothing unless the calling app.user_id is itself granted there. No users policy changes.
-- +goose StatementBegin
CREATE FUNCTION public.app_installation_actors(target_installation bigint)
RETURNS TABLE (user_id bigint, login text, github_id bigint)
LANGUAGE sql STABLE SECURITY DEFINER
SET search_path = pg_catalog, public, pg_temp
AS $function$
    SELECT u.id, u.login, u.github_id
    FROM public.users u
    JOIN public.user_installations theirs ON theirs.user_id = u.id AND theirs.installation_id = target_installation
    WHERE EXISTS (SELECT FROM public.user_installations mine
                  WHERE mine.installation_id = target_installation
                    AND mine.user_id = NULLIF(current_setting('app.user_id', true), '')::bigint)
$function$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION public.app_installation_actors(bigint) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION public.app_installation_actors(bigint) TO gitorgasm_api;

-- +goose Down
DROP FUNCTION public.app_installation_actors(bigint);
