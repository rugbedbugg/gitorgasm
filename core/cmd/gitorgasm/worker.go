package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/upayanmazumder/gitorgasm/core/internal/config"
	"github.com/upayanmazumder/gitorgasm/core/internal/db"
	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs"
	"github.com/upayanmazumder/gitorgasm/core/internal/obs"
	"github.com/upayanmazumder/gitorgasm/core/internal/push"
	"github.com/upayanmazumder/gitorgasm/core/internal/scorer"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/githubbudget"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/maintenance"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/notifications"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/webhooks"
)

func runWorker(ctx context.Context, log *slog.Logger) error {
	cfg, err := config.Load(config.ModeWorker)
	if err != nil {
		return err
	}
	if cfg.GitHub == nil {
		return errors.New("the worker requires the GitHub App configuration (GITHUB_* variables)")
	}
	shutdownTracing, err := obs.InitTracing(ctx, "worker", cfg.OTLPEndpoint)
	if err != nil {
		return err
	}
	pool, err := db.Open(ctx, cfg.DatabaseURL, dbLimits(cfg, cfg.DBMaxConns))
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := db.ValidateRuntimeRole(ctx, pool, "gitorgasm_worker"); err != nil {
		return err
	}
	systemPool, err := db.Open(ctx, cfg.SystemDatabaseURL, dbLimits(cfg, 2))
	if err != nil {
		return err
	}
	defer systemPool.Close()
	if err := db.ValidateRuntimeRole(ctx, systemPool, "gitorgasm_system"); err != nil {
		return err
	}
	if err := registerPoolMetrics(map[string]*pgxpool.Pool{"worker": pool, "system": systemPool}); err != nil {
		return err
	}
	maintenanceStore := maintenance.NewSystem(systemPool)
	var sender *push.Sender
	if cfg.VAPID != nil {
		if sender, err = push.NewSender(cfg.VAPID, 10*time.Second); err != nil {
			return err
		}
	}
	keyring, err := cfg.NewKeyring()
	if err != nil {
		return err
	}
	// The worker has no public port. Its metrics port also answers liveness and readiness.
	// It listens before River starts, so the startup probe sees a live process.
	metrics := obs.MetricsServer(cfg.MetricsAddr, func(r *http.Request) error {
		return db.PingPools(r.Context(), pool, systemPool)
	})
	// Reserve a fifth of the shutdown budget for River's own stop sequence, so
	// active jobs drain without overrunning the pod's termination grace period.
	softStop := cfg.ShutdownTimeout - cfg.ShutdownTimeout/5
	gh := github.New(cfg.GitHub)
	gh.SetInstallationRequestBudget(githubbudget.New(systemPool))
	client, err := jobs.NewWorkerClient(pool, gh, jobs.WorkerOptions{
		Concurrency: cfg.WorkerCount, ReconcileEvery: cfg.ReconcileEvery, Logger: log,
		Scorer:  scorer.New(cfg.ScoringBin, 2, time.Minute),
		Keyring: keyring, TokenRefreshSkew: cfg.TokenRefreshSkew,
		Deliveries: webhooks.NewSystem(systemPool), Maintenance: maintenanceStore,
		SoftStopTimeout: softStop, PublicToken: cfg.GitHubPublicToken,
		Notifications: notifications.NewSystem(systemPool), Push: sender, ReleaseRepository: cfg.ReleaseRepository,
	})
	if err != nil {
		return err
	}
	stopObserving, err := obs.ObserveJobs(context.WithoutCancel(ctx), client, maintenanceStore, log)
	if err != nil {
		return err
	}
	defer stopObserving()
	return serve(ctx, log, cfg.ShutdownTimeout, []*http.Server{metrics}, client.Start, func(c context.Context) error {
		stopErr := client.Stop(c)
		stopObserving()
		return errors.Join(stopErr, shutdownTracing(c))
	})
}
