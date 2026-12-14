package sync

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/internal/execution"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
)

func (w *Worker) persistPage(ctx context.Context, conn *pgxpool.Conn, id int64, client *river.Client[pgx.Tx], started time.Time, seen *int, delta *tenancy.RepositorySyncDelta, page []models.Repository) error {
	*seen += len(page)
	if err := execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
		pageDelta, err := tenancy.SyncRepositoriesPage(ctx, tx, id, page, started)
		if err != nil {
			return err
		}
		delta.ScoreAffected = delta.ScoreAffected || pageDelta.ScoreAffected
		delta.PublicExposed = delta.PublicExposed || pageDelta.PublicExposed
		delta.Added += pageDelta.Added
		if !pageDelta.PublicExposed {
			return nil
		}
		// Fence and drop public snapshots with the page: a later failure retries against rows already
		// updated, and a scoring job for the old generation can no longer republish them.
		update, changed, err := tenancy.InvalidateMetadataSnapshots(ctx, tx, id, pageDelta)
		if err != nil {
			return err
		}
		if changed && update.InputProvisional && update.ProvisionalBucket != nil {
			_, err = client.InsertTx(ctx, tx, queue.ScoreProvisional{InstallationID: id, Bucket: *update.ProvisionalBucket}, nil)
		}
		return err
	}); err != nil {
		return err
	}
	return w.resolveForkParents(ctx, conn, id, page)
}

// resolveForkParents looks up each newly seen fork's parent once; an inaccessible parent is stored as "".
func (w *Worker) resolveForkParents(ctx context.Context, conn *pgxpool.Conn, id int64, page []models.Repository) error {
	ids := make([]int64, 0, len(page))
	for _, r := range page {
		if r.Fork {
			ids = append(ids, r.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	var forks []tenancy.ForkWithoutParent
	if err := execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
		var err error
		forks, err = tenancy.ForksWithoutParent(ctx, tx, id, ids)
		return err
	}); err != nil {
		return err
	}
	for _, fork := range forks {
		owner, name, ok := strings.Cut(fork.FullName, "/")
		if !ok {
			continue
		}
		parentName, parentBranch := "", ""
		repo, err := w.GitHub.GetRepository(ctx, id, owner, name)
		switch {
		case github.IsKind(err, github.KindNotFound), github.IsKind(err, github.KindForbidden):
		case err != nil:
			return err
		case repo.Parent != nil:
			parentName, parentBranch = repo.Parent.FullName, repo.Parent.DefaultBranch
		}
		if err := execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
			return tenancy.SetRepositoryParent(ctx, tx, id, fork.ID, parentName, parentBranch)
		}); err != nil {
			return err
		}
	}
	return nil
}
