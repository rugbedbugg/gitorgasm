package main

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/upayanmazumder/gitorgasm/core/internal/config"
	"github.com/upayanmazumder/gitorgasm/core/internal/db"
	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/obs"
	"github.com/upayanmazumder/gitorgasm/core/internal/scorer"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/webhooks"
)

const (
	// tracingFlushTimeout fits inside the pod grace period after SHUTDOWN_TIMEOUT (35s vs 25s+5s).
	tracingFlushTimeout = 5 * time.Second
	apiScorerSlots      = 2
	apiScorerWait       = 2 * time.Second
)

func runAPI(ctx context.Context, log *slog.Logger) error {
	cfg, err := config.Load(config.ModeAPI)
	if err != nil {
		return err
	}
	shutdownTracing, err := obs.InitTracing(ctx, "api", cfg.OTLPEndpoint)
	if err != nil {
		return err
	}
	pool, err := db.Open(ctx, cfg.DatabaseURL, dbLimits(cfg, cfg.DBMaxConns))
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := db.ValidateRuntimeRole(ctx, pool, "gitorgasm_api"); err != nil {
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
	if err := registerPoolMetrics(map[string]*pgxpool.Pool{"api": pool, "system": systemPool}); err != nil {
		return err
	}
	jobClient, err := queue.NewInsertClient(pool)
	if err != nil {
		return err
	}
	keyring, err := cfg.NewKeyring()
	if err != nil {
		return err
	}
	draining, drain := context.WithCancel(context.Background())
	defer drain()
	srv := &httpapi.Server{
		Draining: draining,
		Pool:     pool, SystemPool: systemPool, Jobs: jobClient, Keyring: keyring, Cfg: cfg, Log: log, Now: time.Now,
		Identity: identity.NewSystem(systemPool), Deliveries: webhooks.NewSystem(systemPool),
		Scorer: scorer.New(cfg.ScoringBin, apiScorerSlots, apiScorerWait),
	}
	if cfg.GitHub != nil {
		srv.GitHub = github.New(cfg.GitHub)
	} else {
		log.Warn("GitHub App is not configured; auth, sync, and webhook routes return 503")
	}

	httpServer := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    64 << 10,
	}
	httpServer.RegisterOnShutdown(drain)
	metrics := obs.MetricsServer(cfg.MetricsAddr, nil)
	return serve(ctx, log, cfg.ShutdownTimeout, []*http.Server{httpServer, metrics}, nil, func(c context.Context) error {
		// The HTTP drain may use the whole shared deadline, so tracing gets its own short flush.
		flush, cancel := context.WithTimeout(context.WithoutCancel(c), tracingFlushTimeout)
		defer cancel()
		return shutdownTracing(flush)
	})
}
