package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/riverqueue/river/rivertype"

	"github.com/upayanmazumder/gitorgasm/core/internal/config"
	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/maintenance"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/notifications"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/webhooks"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

func TestWorkerSignalShutdown(t *testing.T) {
	for _, tc := range []struct {
		name     string
		budget   time.Duration
		escalate bool
	}{
		{name: "drains active sync", budget: 750 * time.Millisecond},
		{name: "cancels sync after budget", budget: 150 * time.Millisecond, escalate: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			owner := testdb.New(t)
			workerPool := testdb.Worker(t, owner)
			systemPool := testdb.System(t, owner)
			key, err := rsa.GenerateKey(rand.Reader, 2048)
			if err != nil {
				t.Fatal(err)
			}

			// Use a suspended installation so periodic reconciliation doesn't
			// enqueue its own sync. The explicit job still fetches and updates it.
			suspendedAt := time.Now().UTC()
			installation := &models.Installation{
				ID: 42, RepositorySelection: "all", SuspendedAt: &suspendedAt,
				Account: &models.Account{ID: 123, Login: "acme", Type: "Organization"},
			}
			if err := tenancy.UpsertInstallation(t.Context(), owner, installation); err != nil {
				t.Fatal(err)
			}
			path := fmt.Sprintf("/app/installations/%d", installation.ID)
			started, release := make(chan struct{}), make(chan struct{})
			markStarted := sync.OnceFunc(func() { close(started) })
			interrupted := make(chan time.Time, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != path {
					t.Errorf("unexpected GitHub request: %s %s", r.Method, r.URL.Path)
					http.NotFound(w, r)
					return
				}
				markStarted()
				select {
				case <-r.Context().Done():
					select {
					case interrupted <- time.Now():
					default:
					}
				case <-release:
					w.Header().Set("Content-Type", "application/json")
					if err := json.NewEncoder(w).Encode(installation); err != nil {
						t.Errorf("send installation: %v", err)
					}
				}
			}))
			t.Cleanup(server.Close)

			gh := github.New(&config.GitHub{AppID: 42, PrivateKey: key, APIBaseURL: server.URL, RequestTimeout: 10 * time.Second})
			client, err := jobs.NewWorkerClient(workerPool, gh, jobs.WorkerOptions{
				Concurrency: 1, ReconcileEvery: time.Hour, SoftStopTimeout: tc.budget,
				Logger:        slog.New(slog.DiscardHandler),
				Deliveries:    webhooks.NewSystem(systemPool),
				Maintenance:   maintenance.NewSystem(systemPool),
				Notifications: notifications.NewSystem(systemPool),
			})
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			inserted, err := client.Insert(ctx, queue.SyncInstallation{InstallationID: installation.ID}, nil)
			if err != nil {
				t.Fatal(err)
			}
			// Cancelling Start's parent is how main delivers a shutdown signal.
			signalCtx, stopSignal := context.WithCancel(ctx)
			defer stopSignal()
			if err := client.Start(signalCtx); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				select {
				case <-client.Stopped():
					return
				default:
				}
				stopCtx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 2*time.Second)
				defer cancel()
				if err := client.StopAndCancel(stopCtx); err != nil {
					t.Errorf("stop worker after test: %v", err)
				}
			})

			select {
			case <-started:
			case <-ctx.Done():
				t.Fatal("sync did not reach GitHub")
			}
			signalledAt := time.Now()
			stopSignal()
			if tc.escalate {
				select {
				case at := <-interrupted:
					if elapsed := at.Sub(signalledAt); elapsed < tc.budget {
						t.Errorf("sync cancelled after %v, before the %v drain budget", elapsed, tc.budget)
					}
				case <-ctx.Done():
					t.Fatal("worker did not cancel the blocked GitHub request")
				}
			} else {
				close(release)
			}
			select {
			case <-client.Stopped():
			case <-ctx.Done():
				t.Fatal("worker did not stop after the signal")
			}

			job, err := client.JobGet(ctx, inserted.Job.ID)
			if err != nil {
				t.Fatal(err)
			}
			if tc.escalate {
				if job.State == rivertype.JobStateCompleted {
					t.Error("interrupted sync was marked completed")
				}
			} else if job.State != rivertype.JobStateCompleted {
				t.Errorf("drained sync state = %s, want completed", job.State)
			}
		})
	}
}
