package people

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/internal/execution"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	peoplestore "github.com/upayanmazumder/gitorgasm/core/internal/store/people"
)

// Worker publishes a directory only after every organization and team page succeeds.
type Worker struct {
	river.WorkerDefaults[queue.SyncPeople]
	Pool   *pgxpool.Pool
	GitHub *github.Client
	Now    func() time.Time
}

const (
	peopleTimeout = 50 * time.Minute
	peopleBudget  = 40 * time.Minute
	peopleLockKey = `hashtextextended('gitorgasm:sync_people:' || $1::bigint::text, 0)`
)

func (w *Worker) Timeout(*river.Job[queue.SyncPeople]) time.Duration { return peopleTimeout }

func (w *Worker) Work(ctx context.Context, job *river.Job[queue.SyncPeople]) error {
	id := job.Args.InstallationID
	return execution.WithSessionLock(ctx, w.Pool, peopleLockKey, id, func(conn *pgxpool.Conn) error {
		err := w.sync(ctx, conn, id)
		var snooze *river.JobSnoozeError
		if err == nil || errors.As(err, &snooze) {
			return err
		}
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if ferr := execution.WithWorkerConn(cleanup, conn, id, func(tx pgx.Tx) error {
			return peoplestore.RecordFailure(cleanup, tx, id, execution.GitHubFailureCode(err), w.Now().UTC())
		}); ferr != nil {
			return errors.Join(execution.RetryDecision(err), ferr)
		}
		return execution.RetryDecision(err)
	})
}

func (w *Worker) sync(ctx context.Context, conn *pgxpool.Conn, id int64) error {
	var inst peoplestore.Installation
	err := execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
		var err error
		inst, err = peoplestore.InstallationIdentity(ctx, tx, id)
		return err
	})
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("people sync: load installation: %w", err)
	}
	started := w.Now().UTC()
	var run peoplestore.Run
	err = execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
		var err error
		run, err = peoplestore.StartRun(ctx, tx, id, started)
		return err
	})
	if err != nil {
		return fmt.Errorf("people sync: start run: %w", err)
	}
	if inst.AccountType != "Organization" && run.Cursor.Resource != peoplestore.ResourceComplete {
		if err := execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
			return peoplestore.StagePage(ctx, tx, run.ID, "teams", 0, 1, []peoplestore.Team{},
				peoplestore.Cursor{Resource: peoplestore.ResourceComplete})
		}); err != nil {
			return fmt.Errorf("people sync: skip teams: %w", err)
		}
		run.Cursor = peoplestore.Cursor{Resource: peoplestore.ResourceComplete}
	}
	var teams []peoplestore.Team
	teamsLoaded := false
	restarted := false
	for run.Cursor.Resource != peoplestore.ResourceComplete {
		if w.Now().Sub(started) >= peopleBudget {
			return river.JobSnooze(time.Second)
		}
		rows, nextURL, err := w.readPage(ctx, id, inst.Login, run.Cursor)
		if err != nil {
			if !restarted && isTeamResource(run.Cursor.Resource) && github.IsKind(err, github.KindNotFound) {
				if err := execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
					if err := peoplestore.DiscardRun(ctx, tx, id, run.ID); err != nil {
						return err
					}
					run, err = peoplestore.StartRun(ctx, tx, id, started)
					return err
				}); err != nil {
					return fmt.Errorf("people sync: restart run: %w", err)
				}
				teams = nil
				teamsLoaded = false
				restarted = true
				continue
			}
			return fmt.Errorf("people sync: read %s page: %w", run.Cursor.Resource, err)
		}
		if !teamsLoaded && nextURL == "" && (run.Cursor.Resource == "owners" || run.Cursor.Resource == "team_repositories") {
			err = execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
				var err error
				teams, err = peoplestore.RunTeams(ctx, tx, run.ID)
				return err
			})
			if err != nil {
				return fmt.Errorf("people sync: load teams: %w", err)
			}
			teamsLoaded = true
		}
		next, err := advance(run.Cursor, nextURL, teams)
		if err != nil {
			return err
		}
		if err := execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
			return peoplestore.StagePage(ctx, tx, run.ID, run.Cursor.Resource,
				run.Cursor.TeamID, run.Cursor.PageNumber, rows, next)
		}); err != nil {
			return fmt.Errorf("people sync: stage %s page: %w", run.Cursor.Resource, err)
		}
		run.Cursor = next
	}
	client, err := execution.InsertClient(ctx, w.Pool)
	if err != nil {
		return err
	}
	return execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
		generation, err := peoplestore.Publish(ctx, tx, id, run.ID, w.Now().UTC())
		if err != nil || generation == 0 {
			return err
		}
		_, err = client.InsertTx(ctx, tx, queue.ScoreOrganization{InstallationID: id, Generation: generation}, nil)
		return err
	})
}

func isTeamResource(resource string) bool {
	return resource == peoplestore.ResourceTeamMembers ||
		resource == peoplestore.ResourceTeamMaintainers ||
		resource == peoplestore.ResourceTeamRepositories
}
