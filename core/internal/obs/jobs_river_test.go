package obs

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertype"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/maintenance"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

type delayedRetry struct{}

func (delayedRetry) NextRetry(*rivertype.JobRow) time.Time { return time.Now().Add(time.Hour) }

func TestObserveJobsRealRiverAttempts(t *testing.T) {
	pool := testdb.New(t)
	worker := testdb.Worker(t, pool)
	system := maintenance.NewSystem(testdb.System(t, pool))
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	interruptedStarted := make(chan struct{})
	workers := river.NewWorkers()
	river.AddWorker(workers, river.WorkFunc(func(ctx context.Context, job *river.Job[queue.SyncInstallation]) error {
		time.Sleep(2 * time.Millisecond)
		switch job.Args.InstallationID {
		case 1:
			return nil
		case 2, 3:
			return errors.New("fixture failure")
		case 4:
			return river.JobSnooze(time.Hour)
		case 5:
			return river.JobCancel(errors.New("fixture cancellation"))
		case 6:
			close(interruptedStarted)
			<-ctx.Done()
			return ctx.Err()
		default:
			return errors.New("unexpected fixture job")
		}
	}))
	log := slog.New(slog.DiscardHandler)
	client, err := river.NewClient(riverpgxv5.New(worker), &river.Config{
		Workers: workers, Logger: log, RetryPolicy: delayedRetry{},
		Queues: map[string]river.QueueConfig{queue.GitHub: {MaxWorkers: 1}},
	})
	if err != nil {
		t.Fatal(err)
	}
	reg := prometheus.NewRegistry()
	stop, err := observeJobs(ctx, client, func(ctx context.Context) (maintenance.JobMetricsSnapshot, error) {
		return system.JobMetrics(ctx, knownJobKinds, knownJobQueues)
	}, log, reg)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	events, unsubscribe := client.Subscribe(river.EventKindJobCompleted, river.EventKindJobFailed, river.EventKindJobSnoozed, river.EventKindJobCancelled, river.EventKindJobInterrupted)
	defer unsubscribe()
	if err := client.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.WithoutCancel(t.Context()), 10*time.Second)
		defer cleanupCancel()
		if err := client.StopAndCancel(cleanupCtx); err != nil {
			t.Errorf("stop River: %v", err)
		}
	})
	for id := int64(1); id <= 6; id++ {
		attempts := 8
		if id == 3 {
			attempts = 1
		}
		if _, err := client.Insert(ctx, queue.SyncInstallation{InstallationID: id}, &river.InsertOpts{MaxAttempts: attempts}); err != nil {
			t.Fatal(err)
		}
	}
	var observed []*river.Event
	for len(observed) < 5 {
		select {
		case event := <-events:
			if event == nil {
				t.Fatal("River subscription closed early")
			}
			observed = append(observed, event)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	select {
	case <-interruptedStarted:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err := client.StopAndCancel(ctx); err != nil {
		t.Fatal(err)
	}
	for event := range events {
		observed = append(observed, event)
	}
	stop()
	if len(observed) != 6 {
		t.Fatalf("River events = %d, want six attempts", len(observed))
	}
	for _, event := range observed {
		outcome := map[river.EventKind]string{
			river.EventKindJobCompleted: "completed", river.EventKindJobSnoozed: "snoozed",
			river.EventKindJobCancelled: "cancelled", river.EventKindJobInterrupted: "interrupted",
		}[event.Kind]
		if event.Kind == river.EventKindJobFailed {
			outcome = "retryable"
			if event.Job.State == rivertype.JobStateDiscarded {
				outcome = "discarded"
			}
		}
		labels := map[string]string{"kind": "sync_installation", "queue": queue.GitHub, "outcome": outcome}
		if got := metric(t, reg, "gitorgasm_jobs_total", labels).GetCounter().GetValue(); got != 1 {
			t.Fatalf("%s attempts = %v", outcome, got)
		}
		if event.JobStats == nil {
			t.Fatalf("missing River statistics for %s", outcome)
		}
		for name, want := range map[string]float64{
			"gitorgasm_job_run_duration_seconds":        event.JobStats.RunDuration.Seconds(),
			"gitorgasm_job_queue_wait_duration_seconds": event.JobStats.QueueWaitDuration.Seconds(),
		} {
			hist := metric(t, reg, name, labels).GetHistogram()
			if hist.GetSampleCount() != 1 || hist.GetSampleSum() != want || want < 0 {
				t.Fatalf("%s %s histogram count/sum = %d/%v, want 1/%v", outcome, name, hist.GetSampleCount(), hist.GetSampleSum(), want)
			}
		}
	}
}
