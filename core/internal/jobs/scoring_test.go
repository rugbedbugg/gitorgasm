package jobs_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/ingest"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/scoring"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/sync"
	"github.com/upayanmazumder/gitorgasm/core/internal/scorer"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/scores"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/webhooks"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

func eventCount(t *testing.T, pool *pgxpool.Pool) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM contribution_events WHERE installation_id = $1`, instID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func assertTransientIngestionFailure(t *testing.T, pool *pgxpool.Pool, err error) {
	t.Helper()
	var apiErr *github.APIError
	if !errors.As(err, &apiErr) || apiErr.Kind != github.KindTransient || apiErr.Status != http.StatusBadGateway || apiErr.Message != privateContributionError {
		t.Fatalf("worker error = %v, want transient GitHub 502", err)
	}
	var code string
	if err := pool.QueryRow(t.Context(), `SELECT last_error FROM scoring_state WHERE installation_id = $1`, instID).Scan(&code); err != nil {
		t.Fatal(err)
	}
	if code != "github_unavailable" {
		t.Errorf("stored failure = %q, want github_unavailable without upstream text", code)
	}
}

func scoringState(t *testing.T, pool *pgxpool.Pool) scores.ScoringState {
	t.Helper()
	ctx := t.Context()
	var state scores.ScoringState
	err := store.WithWorker(ctx, testdb.Worker(t, pool), instID, func(tx pgx.Tx) error {
		var err error
		state, err = scores.WorkerScoringState(ctx, tx, instID)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func scoringSnapshot(ctx context.Context, pool *pgxpool.Pool, generation int64) (json.RawMessage, error) {
	var result json.RawMessage
	err := pool.QueryRow(ctx, `SELECT result FROM score_snapshots WHERE installation_id = $1 AND generation = $2 AND query_key = 'default'`, instID, generation).Scan(&result)
	return result, err
}

// Drive real dispatched jobs without waiting for River's scheduler or changing production timeouts.
func drainRepositoryJobs(t *testing.T, pool *pgxpool.Pool, coordinator *ingest.Worker, collector *ingest.RepositoryWorker, coordinatorID int64) error {
	t.Helper()
	ctx := t.Context()
	parent := &river.Job[queue.IngestContributions]{
		JobRow: &rivertype.JobRow{ID: coordinatorID},
		Args:   queue.IngestContributions{InstallationID: instID},
	}
	for range 10 {
		err := coordinator.Work(ctx, parent)
		var snooze *river.JobSnoozeError
		if !errors.As(err, &snooze) {
			return err
		}
		rows, err := pool.Query(ctx, `SELECT id, args FROM river_job WHERE kind = $1 AND state = 'available' ORDER BY id`,
			queue.IngestRepository{}.Kind())
		if err != nil {
			t.Fatal(err)
		}
		jobs, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*river.Job[queue.IngestRepository], error) {
			job := &river.Job[queue.IngestRepository]{JobRow: &rivertype.JobRow{}}
			return job, row.Scan(&job.ID, &job.Args)
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(jobs) == 0 {
			return snooze
		}
		for _, job := range jobs {
			if err := collector.Work(ctx, job); err != nil {
				return err
			}
			if _, err := pool.Exec(ctx, `UPDATE river_job SET state='completed', finalized_at=now() WHERE id=$1`, job.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Fatal("repository jobs did not settle")
	return nil
}

func expireRepositoryDeferrals(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), `UPDATE contribution_run_repositories
		SET dispatch_not_before=now()-interval '1 second' WHERE dispatch_not_before IS NOT NULL`); err != nil {
		t.Fatal(err)
	}
}

func TestIngestionSkipsGoneRepositoriesAndPublishesCompletedCheckpoints(t *testing.T) {
	f := &fakeGitHub{contributions: true}
	pool, gh := setup(t, f)
	worker := testdb.Worker(t, pool)
	ctx := t.Context()
	seedStale(t, pool)
	if err := work(t, &sync.Worker{Pool: worker, GitHub: gh, Now: time.Now, Revocations: webhooks.NewSystem(testdb.System(t, pool))}); err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC()
	ingester := &ingest.Worker{Pool: worker, Now: func() time.Time { return at }}
	collector := &ingest.RepositoryWorker{Pool: worker, GitHub: gh, Now: func() time.Time { return at }}
	score := &scoring.Worker{Pool: worker, Scorer: scorer.New(os.Getenv("SCORING_BIN"), 1, time.Minute)}

	// A repository GitHub no longer serves is skipped instead of blocking the organization.
	f.setRepoStatus("web", http.StatusNotFound)
	if err := drainRepositoryJobs(t, pool, ingester, collector, 1); err != nil {
		t.Fatalf("initial ingestion: %v", err)
	}
	initial := scoringState(t, pool)
	if initial.Generation == 0 || initial.InputProvisional || !initial.IngestionFailed || eventCount(t, pool) != 2 {
		t.Fatalf("after skip: state=%+v events=%d", initial, eventCount(t, pool))
	}
	if err := score.Work(ctx, &river.Job[queue.ScoreOrganization]{Args: queue.ScoreOrganization{InstallationID: instID, Generation: initial.Generation}}); err != nil {
		t.Fatalf("score: %v", err)
	}
	original, err := scoringSnapshot(ctx, pool, initial.Generation)
	if err != nil || original == nil {
		t.Fatalf("stored scores = %s, %v", original, err)
	}
	var data struct {
		Contributors []json.RawMessage `json:"contributors"`
	}
	if err := json.Unmarshal(original, &data); err != nil || len(data.Contributors) != 1 {
		t.Fatalf("contributors = %s, %v", original, err)
	}

	// Incomplete coverage does not reopen the pass: the next full pass waits for the gap like any other.
	if err := drainRepositoryJobs(t, pool, ingester, collector, 2); err != nil {
		t.Fatalf("retry inside the gap: %v", err)
	}
	retried := scoringState(t, pool)
	if retried.Generation != initial.Generation || retried.InputVersion != 0 || eventCount(t, pool) != 2 {
		t.Fatalf("a full pass started inside the gap: %+v events=%d", retried, eventCount(t, pool))
	}

	// Next day: "web" is back, "infra" hits a rate limit. The run snoozes while
	// the other repositories become visible, without claiming installation coverage.
	if _, err := pool.Exec(ctx, `DELETE FROM contribution_events e USING repositories r
		WHERE e.installation_id=$1 AND e.repository_id=r.github_id AND r.name='api'`, instID); err != nil {
		t.Fatal(err)
	}
	ingester.Now = func() time.Time { return at.Add(25 * time.Hour) }
	f.setRepoStatus("web", 0)
	f.setRepoStatus("infra", http.StatusForbidden)
	apiCalls := f.calls("api")
	err = drainRepositoryJobs(t, pool, ingester, collector, 3)
	if _, ok := errors.AsType[*river.JobSnoozeError](err); !ok {
		t.Fatalf("rate limit: err = %v, want snooze", err)
	}
	partial := scoringState(t, pool)
	if partial.Generation <= retried.Generation || !partial.InputProvisional || !partial.IngestionFailed || eventCount(t, pool) != 3 {
		t.Fatalf("rate-limited run did not expose other finished repositories: state=%+v events=%d", partial, eventCount(t, pool))
	}

	// A permanent GitHub error is recorded; published scores stay unchanged.
	f.setRepoStatus("infra", http.StatusUnprocessableEntity)
	expireRepositoryDeferrals(t, pool)
	if err := drainRepositoryJobs(t, pool, ingester, collector, 4); err != nil {
		t.Fatalf("collecting another repository after GitHub 422: %v", err)
	}
	var code string
	if err := pool.QueryRow(ctx, `SELECT last_error FROM scoring_state WHERE installation_id=$1`, instID).Scan(&code); err != nil || code != "github_invalid" {
		t.Fatalf("last failure code = %q, %v", code, err)
	}
	if state := scoringState(t, pool); state.Generation != partial.Generation || !state.InputProvisional || !state.IngestionFailed {
		t.Fatalf("after failure: %+v", state)
	}
	if unchanged, _ := scoringSnapshot(ctx, pool, initial.Generation); string(unchanged) != string(original) {
		t.Fatal("failed ingestion changed scores")
	}

	// The retry resumes: "api" finished in the first attempt and is not fetched again.
	f.setRepoStatus("infra", 0)
	expireRepositoryDeferrals(t, pool)
	if err := drainRepositoryJobs(t, pool, ingester, collector, 5); err != nil {
		t.Fatalf("resumed ingestion: %v", err)
	}
	if got := f.calls("api") - apiCalls; got != 1 {
		t.Fatalf("api fetched %d times across resumed attempts, want 1", got)
	}
	state := scoringState(t, pool)
	if state.Generation <= partial.Generation || state.InputProvisional || state.IngestionFailed || state.InputVersion != contributions.InputVersion {
		t.Fatalf("after resume: %+v", state)
	}
	var finalScheduled bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT FROM river_job WHERE kind=$1 AND state='available'
		AND args->>'installation_id'=$2::bigint::text AND args->>'generation'=$3::bigint::text)`,
		queue.ScoreOrganization{}.Kind(), instID, state.Generation).Scan(&finalScheduled); err != nil || !finalScheduled {
		t.Fatalf("final score was not queued immediately: available=%t err=%v", finalScheduled, err)
	}
	// "web" was skipped yesterday, so it has no watermark and is claimed fresh in this run.
	if n := eventCount(t, pool); n != 3 {
		t.Fatalf("events = %d, want 3 (idempotent per repository)", n)
	}
	if err := score.Work(ctx, &river.Job[queue.ScoreOrganization]{Args: queue.ScoreOrganization{InstallationID: instID, Generation: state.Generation}}); err != nil {
		t.Fatalf("second score: %v", err)
	}
	if state := scoringState(t, pool); state.ScoredGeneration != state.Generation {
		t.Fatalf("scored generation = %d", state.ScoredGeneration)
	}
	wantKey := fmt.Sprintf("scores:%d:%d", instID, state.Generation)
	if got := notifyJobs(t, pool, "org_scores_ready"); len(got) == 0 {
		t.Fatal("a final score queued no notification")
	} else if _, ok := got[wantKey]; !ok {
		t.Fatalf("scores notifications %v lack %q", got, wantKey)
	}
}

func TestTransientRepositoryFailuresRetryWithinRun(t *testing.T) {
	f := &fakeGitHub{contributions: true}
	pool, gh := setup(t, f)
	worker := testdb.Worker(t, pool)
	seedStale(t, pool)
	if err := work(t, &sync.Worker{Pool: worker, GitHub: gh, Now: time.Now, Revocations: webhooks.NewSystem(testdb.System(t, pool))}); err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC()
	ingester := &ingest.Worker{Pool: worker, Now: func() time.Time { return at }}
	collector := &ingest.RepositoryWorker{Pool: worker, GitHub: gh, Now: func() time.Time { return at }}
	const coordinatorID = 1
	f.setRepoStatus("api", http.StatusBadGateway)
	for attempt := range 2 {
		err := drainRepositoryJobs(t, pool, ingester, collector, coordinatorID)
		if _, ok := errors.AsType[*river.JobSnoozeError](err); !ok {
			t.Fatalf("502 attempt %d: err = %v, want the coordinator to snooze and retry", attempt, err)
		}
		var blocked bool
		if err := pool.QueryRow(t.Context(), `SELECT EXISTS (SELECT FROM contribution_run_repositories WHERE dispatch_failed_at IS NOT NULL)`).Scan(&blocked); err != nil || blocked {
			t.Fatalf("transient failure blocked the repository: %t, %v", blocked, err)
		}
		expireRepositoryDeferrals(t, pool)
	}
	f.setRepoStatus("api", 0)
	if err := drainRepositoryJobs(t, pool, ingester, collector, coordinatorID); err != nil {
		t.Fatalf("run after recovery: %v", err)
	}
	if state := scoringState(t, pool); state.Generation == 0 || state.InputProvisional || state.IngestionFailed {
		t.Fatalf("run did not complete: %+v", state)
	}
	if calls := f.calls("api"); calls != 3 {
		t.Fatalf("api fetched %d times, want 3", calls)
	}
}
