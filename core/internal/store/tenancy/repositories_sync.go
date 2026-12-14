package tenancy

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy/tenancydb"
)

// RepositorySyncDelta summarizes repository metadata changes that affect snapshots.
type RepositorySyncDelta struct {
	ScoreAffected bool
	PublicExposed bool
	Added         int64 // repositories that were not live in this installation before the pass
	Removed       int64 // repositories the pass tombstoned
}

// MetadataScoreUpdate describes a scoring generation bumped by repository metadata changes.
type MetadataScoreUpdate struct {
	Generation        int64
	InputProvisional  bool
	ProvisionalBucket *time.Time
}

// UpsertRepositories writes one page of repositories in a single statement.
func UpsertRepositories(ctx context.Context, q store.DBTX, installationID int64, repos []models.Repository, syncedAt time.Time) error {
	_, err := SyncRepositoriesPage(ctx, q, installationID, repos, syncedAt)
	return err
}

// SyncRepositoriesPage writes one page of repositories, releases any rows transferred from
// another installation under RLS, and reports whether score-visible metadata changed.
func SyncRepositoriesPage(ctx context.Context, q store.DBTX, installationID int64, repos []models.Repository, syncedAt time.Time) (RepositorySyncDelta, error) {
	if len(repos) == 0 {
		return RepositorySyncDelta{}, nil
	}
	n := len(repos)
	ids, owners, stars := make([]int64, n), make([]int64, n), make([]int32, n)
	names, fulls, vis, branches := make([]string, n), make([]string, n), make([]string, n), make([]string, n)
	descs, langs := make([]*string, n), make([]*string, n)
	priv, fork, arch := make([]bool, n), make([]bool, n), make([]bool, n)
	sizes := make([]*int64, n)
	pushed, updated, created := make([]*time.Time, n), make([]*time.Time, n), make([]*time.Time, n)
	for i, r := range repos {
		ids[i], owners[i], stars[i] = r.ID, r.Owner.ID, int32(min(r.StargazersCount, math.MaxInt32)) //nolint:gosec // clamped
		names[i], fulls[i], vis[i], branches[i] = r.Name, r.FullName, r.Visibility, r.DefaultBranch
		descs[i], langs[i] = r.Description, r.Language
		priv[i], fork[i], arch[i] = r.Private, r.Fork, r.Archived
		sizes[i] = r.Size
		pushed[i], updated[i], created[i] = r.PushedAt, r.UpdatedAt, r.CreatedAt
	}
	// Release any repository transferred from another installation before ON CONFLICT under tenant RLS.
	if _, err := q.Exec(ctx, `SELECT public.app_release_transferred_repositories($1, $2)`, installationID, ids); err != nil {
		return RepositorySyncDelta{}, err
	}
	var delta RepositorySyncDelta
	// sqlc cannot express: unnest over arrays with NULL elements (nullable text/bigint/timestamptz[]); generated slices cannot hold NULL
	err := q.QueryRow(ctx, `
		WITH existing AS (
			SELECT github_id, full_name, private, deleted_at
			FROM repositories
			WHERE installation_id = $1 AND github_id = ANY($3::bigint[])
		), upserted AS (
			INSERT INTO repositories (github_id, installation_id, owner_id, name, full_name, description, private, fork,
			                          archived, visibility, default_branch, language, stargazers, pushed_at,
			                          github_updated_at, synced_at, deleted_at, github_size, github_created_at)
			SELECT t.id, $1, t.owner, t.name, t.fullname, t.descr, t.priv, t.fork, t.arch, NULLIF(t.vis, ''),
			       NULLIF(t.branch, ''), t.lang, t.stars, t.pushed, t.updated, $2, NULL, t.size, t.created
			  FROM unnest($3::bigint[], $4::bigint[], $5::text[], $6::text[], $7::text[], $8::bool[], $9::bool[],
			              $10::bool[], $11::text[], $12::text[], $13::text[], $14::int[], $15::timestamptz[],
			              $16::timestamptz[], $17::bigint[], $18::timestamptz[])
			       AS t(id, owner, name, fullname, descr, priv, fork, arch, vis, branch, lang, stars, pushed, updated, size, created)
			ON CONFLICT (github_id) DO UPDATE
			   SET installation_id = EXCLUDED.installation_id, owner_id = EXCLUDED.owner_id, name = EXCLUDED.name,
			       full_name = EXCLUDED.full_name, description = EXCLUDED.description, private = EXCLUDED.private,
			       fork = EXCLUDED.fork, archived = EXCLUDED.archived, visibility = EXCLUDED.visibility,
			       default_branch = EXCLUDED.default_branch, language = EXCLUDED.language,
			       stargazers = EXCLUDED.stargazers, pushed_at = EXCLUDED.pushed_at,
			       github_updated_at = EXCLUDED.github_updated_at, synced_at = EXCLUDED.synced_at, deleted_at = NULL,
			       github_size = COALESCE(EXCLUDED.github_size, repositories.github_size),
			       github_created_at = COALESCE(EXCLUDED.github_created_at, repositories.github_created_at)
			RETURNING github_id, full_name, private
		)
		SELECT COALESCE(bool_or(e.full_name IS DISTINCT FROM u.full_name OR e.private IS DISTINCT FROM u.private OR e.deleted_at IS NOT NULL), false),
		       COALESCE(bool_or(NOT e.private AND e.deleted_at IS NULL AND u.private), false),
		       (SELECT count(*) FROM upserted n
		         WHERE NOT EXISTS (SELECT FROM existing x WHERE x.github_id = n.github_id AND x.deleted_at IS NULL))::bigint
		FROM upserted u
		JOIN existing e ON e.github_id = u.github_id`,
		installationID, syncedAt, ids, owners, names, fulls, descs, priv, fork, arch, vis, branches, langs, stars,
		pushed, updated, sizes, created).Scan(&delta.ScoreAffected, &delta.PublicExposed, &delta.Added)
	return delta, err
}

// ForkWithoutParent is a fork whose parent repository has not been looked up yet.
type ForkWithoutParent struct {
	ID       int64
	FullName string
}

// ForksWithoutParent returns the forks among ids whose parent was never resolved.
func ForksWithoutParent(ctx context.Context, q store.DBTX, installationID int64, ids []int64) ([]ForkWithoutParent, error) {
	rows, err := queries.ListForksWithoutParent(ctx, q, tenancydb.ListForksWithoutParentParams{InstallationID: installationID, Ids: ids})
	if err != nil {
		return nil, err
	}
	forks := make([]ForkWithoutParent, len(rows))
	for i, row := range rows {
		forks[i] = ForkWithoutParent{ID: row.GithubID, FullName: row.FullName}
	}
	return forks, nil
}

// SetRepositoryParent records a fork's parent; an empty parentFullName means no accessible parent.
func SetRepositoryParent(ctx context.Context, q store.DBTX, installationID, repoID int64, parentFullName, parentDefaultBranch string) error {
	return queries.SetRepositoryParent(ctx, q, tenancydb.SetRepositoryParentParams{
		InstallationID: installationID, RepositoryID: repoID, ParentFullName: parentFullName, ParentDefaultBranch: parentDefaultBranch,
	})
}

// TombstoneUnseenRepositoriesWithDelta tombstones unseen repositories and reports whether any public repository was deleted.
func TombstoneUnseenRepositoriesWithDelta(ctx context.Context, q store.DBTX, installationID int64, syncStartedAt time.Time) (RepositorySyncDelta, error) {
	row, err := queries.TombstoneUnseenRepositoriesWithDelta(ctx, q, tenancydb.TombstoneUnseenRepositoriesWithDeltaParams{
		InstallationID: installationID, SyncStartedAt: syncStartedAt,
	})
	if err != nil {
		return RepositorySyncDelta{}, err
	}
	return RepositorySyncDelta{ScoreAffected: row.Total > 0, PublicExposed: row.PublicDeleted, Removed: row.Total}, nil
}

// InvalidateMetadataSnapshots bumps the scoring generation when score-visible metadata changed or a
// public repository was exposed, then deletes the public snapshots when one was exposed. The bump
// comes first: it takes the scoring_state row lock, so a scoring job that read the old rows either
// commits before the delete or fails the generation check afterward and cannot republish them.
func InvalidateMetadataSnapshots(ctx context.Context, q store.DBTX, installationID int64, delta RepositorySyncDelta) (MetadataScoreUpdate, bool, error) {
	var update MetadataScoreUpdate
	changed := false
	if delta.PublicExposed || delta.ScoreAffected {
		row, err := queries.BumpMetadataScoringGeneration(ctx, q, installationID)
		switch {
		case err == nil:
			update = MetadataScoreUpdate{
				Generation:        row.Generation,
				InputProvisional:  row.InputProvisional,
				ProvisionalBucket: row.ProvisionalBucket,
			}
			changed = true
		case !errors.Is(err, pgx.ErrNoRows):
			return MetadataScoreUpdate{}, false, err
		}
	}
	if delta.PublicExposed {
		if err := queries.DeletePublicSnapshots(ctx, q, installationID); err != nil {
			return MetadataScoreUpdate{}, false, err
		}
	}
	return update, changed, nil
}

func SyncStarted(ctx context.Context, q store.DBTX, installationID int64, at time.Time) error {
	return queries.StartSync(ctx, q, tenancydb.StartSyncParams{InstallationID: installationID, At: at})
}

// SyncFinished preserves the last success on failure.
func SyncFinished(ctx context.Context, q store.DBTX, installationID int64, seen int, code string) error {
	return queries.FinishSync(ctx, q, tenancydb.FinishSyncParams{
		InstallationID: installationID, Seen: int32(min(seen, math.MaxInt32)), Code: code, //nolint:gosec // clamped
	})
}
