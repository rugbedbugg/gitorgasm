// Package jobs uses River's transactional outbox for durable PostgreSQL-backed work.
package jobs

import (
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	adminjobs "github.com/upayanmazumder/gitorgasm/core/internal/jobs/administration"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/incremental"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/ingest"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/maintenance"
	notifyjobs "github.com/upayanmazumder/gitorgasm/core/internal/jobs/notifications"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/people"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/publicreport"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/scoring"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/sync"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/webhook"
	"github.com/upayanmazumder/gitorgasm/core/internal/obs"
	"github.com/upayanmazumder/gitorgasm/core/internal/push"
	"github.com/upayanmazumder/gitorgasm/core/internal/scorer"
	"github.com/upayanmazumder/gitorgasm/core/internal/secure"
	storemaintenance "github.com/upayanmazumder/gitorgasm/core/internal/store/maintenance"
	storenotifications "github.com/upayanmazumder/gitorgasm/core/internal/store/notifications"
	storewebhooks "github.com/upayanmazumder/gitorgasm/core/internal/store/webhooks"
)

// WorkerOptions configures the worker process.
type WorkerOptions struct {
	Concurrency      int
	ReconcileEvery   time.Duration
	Logger           *slog.Logger
	Scorer           *scorer.Runner
	Keyring          *secure.Keyring
	TokenRefreshSkew time.Duration
	Deliveries       *storewebhooks.System
	Maintenance      *storemaintenance.System
	// PublicToken is the read-only public GitHub token; empty makes public report jobs fail as disabled.
	PublicToken string
	// Notifications runs inbox fan-out on the system pool.
	Notifications *storenotifications.System
	// Push sends Web Push; nil when VAPID is not configured, and the inbox still fills.
	Push *push.Sender
	// ReleaseRepository is the owner/repo whose GitHub Releases become release notes.
	ReleaseRepository string
	// SoftStopTimeout lets running jobs finish before their contexts are cancelled.
	SoftStopTimeout time.Duration
}

// NewWorkerClient returns a River client that executes jobs.
func NewWorkerClient(pool *pgxpool.Pool, gh *github.Client, opts WorkerOptions) (*river.Client[pgx.Tx], error) {
	workers := river.NewWorkers()
	river.AddWorker(workers, &sync.Worker{Pool: pool, Revocations: opts.Deliveries, GitHub: gh, Now: time.Now})
	river.AddWorker(workers, &ingest.Worker{Pool: pool, Now: time.Now})
	river.AddWorker(workers, &ingest.RepositoryWorker{Pool: pool, GitHub: gh, Now: time.Now})
	river.AddWorker(workers, &incremental.Worker{Pool: pool, GitHub: gh, Now: time.Now})
	river.AddWorker(workers, &people.Worker{Pool: pool, GitHub: gh, Now: time.Now})
	river.AddWorker(workers, &scoring.Worker{Pool: pool, Scorer: opts.Scorer})
	river.AddWorker(workers, &scoring.ProvisionalWorker{Pool: pool, Scorer: opts.Scorer})
	river.AddWorker(workers, &publicreport.Worker{Pool: pool, GitHub: gh, Token: opts.PublicToken, Scorer: opts.Scorer, Now: time.Now})
	river.AddWorker(workers, &adminjobs.Worker{Pool: pool, GitHub: gh, Keyring: opts.Keyring, TokenRefreshSkew: opts.TokenRefreshSkew, Now: time.Now, Log: opts.Logger})
	river.AddWorker(workers, &webhook.Worker{Pool: pool, Deliveries: opts.Deliveries, GitHub: gh})
	river.AddWorker(workers, &maintenance.ReconcileWorker{Pool: pool, Maintenance: opts.Maintenance})
	river.AddWorker(workers, &maintenance.PurgeSessionsWorker{Maintenance: opts.Maintenance, Now: time.Now, Log: opts.Logger})
	river.AddWorker(workers, &maintenance.PurgeWebhookDeliveriesWorker{Maintenance: opts.Maintenance, Now: time.Now, Log: opts.Logger})
	river.AddWorker(workers, &maintenance.PurgePublicReportsWorker{Maintenance: opts.Maintenance, Now: time.Now, Log: opts.Logger})
	delivery := notifyjobs.Delivery{Notifications: opts.Notifications, Push: opts.Push, Log: opts.Logger}
	river.AddWorker(workers, &notifyjobs.InstallationWorker{Delivery: delivery})
	river.AddWorker(workers, &notifyjobs.AnnouncementWorker{Delivery: delivery})
	river.AddWorker(workers, &notifyjobs.UserWorker{Delivery: delivery})
	river.AddWorker(workers, &notifyjobs.ReleasesWorker{Delivery: delivery, GitHub: gh, Token: opts.PublicToken, Repository: opts.ReleaseRepository})
	river.AddWorker(workers, &notifyjobs.DigestWorker{Notifications: opts.Notifications, Maintenance: opts.Maintenance, Now: time.Now, Log: opts.Logger})
	river.AddWorker(workers, &notifyjobs.PurgeWorker{Notifications: opts.Notifications, Now: time.Now, Log: opts.Logger})
	var riverLog *slog.Logger
	if opts.Logger != nil {
		riverLog = slog.New(obs.QuietRiverHandler(opts.Logger.Handler()))
	}
	repositoryWorkers := min(2, max(1, opts.Concurrency-1))
	return river.NewClient(riverpgxv5.New(pool), &river.Config{
		Logger:          riverLog,
		Workers:         workers,
		SoftStopTimeout: opts.SoftStopTimeout,
		Queues: map[string]river.QueueConfig{
			river.QueueDefault:        {MaxWorkers: opts.Concurrency},
			queue.GitHub:              {MaxWorkers: max(1, opts.Concurrency-repositoryWorkers)},
			queue.RepositoryIngestion: {MaxWorkers: repositoryWorkers},
			queue.Scoring:             {MaxWorkers: 1},
			queue.Administration:      {MaxWorkers: 1},
			queue.Public:              {MaxWorkers: 1},
		},
		PeriodicJobs: []*river.PeriodicJob{
			river.NewPeriodicJob(river.PeriodicInterval(opts.ReconcileEvery),
				func() (river.JobArgs, *river.InsertOpts) { return queue.Reconcile{}, nil },
				&river.PeriodicJobOpts{RunOnStart: true}),
			river.NewPeriodicJob(river.PeriodicInterval(24*time.Hour),
				func() (river.JobArgs, *river.InsertOpts) { return queue.PurgeSessions{}, nil },
				&river.PeriodicJobOpts{RunOnStart: true}),
			river.NewPeriodicJob(river.PeriodicInterval(24*time.Hour),
				func() (river.JobArgs, *river.InsertOpts) { return queue.PurgeWebhookDeliveries{}, nil },
				&river.PeriodicJobOpts{RunOnStart: true}),
			river.NewPeriodicJob(river.PeriodicInterval(24*time.Hour),
				func() (river.JobArgs, *river.InsertOpts) { return queue.PurgePublicReports{}, nil },
				&river.PeriodicJobOpts{RunOnStart: true}),
			river.NewPeriodicJob(river.PeriodicInterval(6*time.Hour),
				func() (river.JobArgs, *river.InsertOpts) { return queue.PollReleases{}, nil },
				&river.PeriodicJobOpts{RunOnStart: true}),
			river.NewPeriodicJob(river.PeriodicInterval(24*time.Hour),
				func() (river.JobArgs, *river.InsertOpts) { return queue.WeeklyDigest{}, nil },
				&river.PeriodicJobOpts{RunOnStart: true}),
			river.NewPeriodicJob(river.PeriodicInterval(24*time.Hour),
				func() (river.JobArgs, *river.InsertOpts) { return queue.PurgeNotifications{}, nil },
				&river.PeriodicJobOpts{RunOnStart: true}),
		},
	})
}
