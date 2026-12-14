package queue

import (
	"time"

	"github.com/riverqueue/river"
)

// SyncInstallation requests a full repository sync of one installation.
type SyncInstallation struct {
	InstallationID int64 `json:"installation_id"`
	// Refresh marks a request that store.SyncGap limits: Sync now and the reconcile job. The worker
	// skips it when a recent sync already covers it. Events that change what GitHub reports, such as
	// a webhook or a sign-in, leave it false and always run.
	Refresh bool `json:"refresh,omitempty"`
}

func (SyncInstallation) Kind() string { return "sync_installation" }

// InsertOpts coalesces live jobs within a minute; completed passes never absorb new requests.
func (SyncInstallation) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: GitHub, MaxAttempts: 8, UniqueOpts: liveUniqueOpts()}
}

// IngestionTimeout bounds one full or incremental ingestion attempt.
const IngestionTimeout = 50 * time.Minute

type IngestContributions struct {
	InstallationID int64 `json:"installation_id"`
}

func (IngestContributions) Kind() string { return "ingest_contributions" }

// Sync coalesces queued work transactionally, without dropping requests behind a running job.
func (IngestContributions) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: GitHub, MaxAttempts: 8}
}

// IngestIncremental drains durable dirty contribution sources for one installation.
type IngestIncremental struct {
	InstallationID int64 `json:"installation_id"`
}

func (IngestIncremental) Kind() string { return "ingest_incremental" }

// Dirty revisions coalesce work; job deduplication could lose a request racing worker exit.
func (IngestIncremental) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: GitHub, MaxAttempts: 8}
}

// IngestRepository collects one resumable slice of a repository in a full installation pass.
type IngestRepository struct {
	InstallationID int64 `json:"installation_id"`
	RunID          int64 `json:"run_id"`
	RepositoryID   int64 `json:"repository_id"`
}

func (IngestRepository) Kind() string { return "ingest_repository" }

func (IngestRepository) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: RepositoryIngestion, MaxAttempts: 8}
}

// SyncPeople requests a complete, resumable installation directory refresh.
type SyncPeople struct {
	InstallationID int64 `json:"installation_id"`
}

func (SyncPeople) Kind() string { return "sync_people" }

// InsertOpts coalesces live jobs within a minute; completed passes never absorb new changes.
func (SyncPeople) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: GitHub, MaxAttempts: 8, UniqueOpts: liveUniqueOpts()}
}

// AdministerOrganization references durable state; credentials never enter River arguments.
type AdministerOrganization struct {
	OperationID    string `json:"operation_id"`
	InstallationID int64  `json:"installation_id"`
}

func (AdministerOrganization) Kind() string { return "administer_organization" }

// A discarded or ambiguous write must be reviewed, never automatically replayed.
func (AdministerOrganization) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: Administration, MaxAttempts: 1}
}

// ScoringTimeout bounds one score job attempt.
const ScoringTimeout = 10 * time.Minute

type ScoreOrganization struct {
	InstallationID int64 `json:"installation_id"`
	Generation     int64 `json:"generation"`
}

func (ScoreOrganization) Kind() string { return "score_organization" }
func (ScoreOrganization) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: Scoring, MaxAttempts: 8, UniqueOpts: river.UniqueOpts{ByArgs: true}}
}

const provisionalScoreInterval = 5 * time.Minute

// ProvisionalScoreBucketEnd is the end of the UTC interval that contains now.
func ProvisionalScoreBucketEnd(now time.Time) time.Time {
	return now.UTC().Truncate(provisionalScoreInterval).Add(provisionalScoreInterval)
}

type ScoreProvisional struct {
	InstallationID int64     `json:"installation_id"`
	Bucket         time.Time `json:"bucket"`
}

func (ScoreProvisional) Kind() string { return "score_provisional" }

func (j ScoreProvisional) InsertOpts() river.InsertOpts {
	return river.InsertOpts{
		Queue: Scoring, MaxAttempts: 8, ScheduledAt: j.Bucket,
		UniqueOpts: river.UniqueOpts{ByArgs: true},
	}
}

// PublicReportTimeout bounds one public report attempt.
const PublicReportTimeout = 15 * time.Minute

// CollectPublicReport builds the report for one organization login, lower-cased.
type CollectPublicReport struct {
	Login string `json:"login"`
}

func (CollectPublicReport) Kind() string { return "collect_public_report" }
func (CollectPublicReport) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: Public, MaxAttempts: 3, UniqueOpts: liveUniqueOpts()}
}

// Reconcile periodically repairs installations missed by webhooks.
type Reconcile struct{}

func (Reconcile) Kind() string { return "reconcile_installations" }

// PurgeSessions deletes expired sessions and the sealed GitHub tokens they hold.
type PurgeSessions struct{}

func (PurgeSessions) Kind() string { return "purge_sessions" }

// PurgeWebhookDeliveries deletes stored webhook payloads after their retention window.
type PurgeWebhookDeliveries struct{}

func (PurgeWebhookDeliveries) Kind() string { return "purge_webhook_deliveries" }

// PurgePublicReports deletes public reports after their retention window.
type PurgePublicReports struct{}

func (PurgePublicReports) Kind() string { return "purge_public_reports" }

// NotifyInstallation delivers one organization event to every member of an installation.
type NotifyInstallation struct {
	InstallationID int64  `json:"installation_id"`
	Category       string `json:"category"`
	DedupeKey      string `json:"dedupe_key"`
	Title          string `json:"title"`
	Body           string `json:"body"`
	URL            string `json:"url"`
}

func (NotifyInstallation) Kind() string { return "notify_installation" }

func (NotifyInstallation) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: 5}
}

// NotifyAnnouncement delivers a stored announcement to every user.
type NotifyAnnouncement struct {
	AnnouncementID int64 `json:"announcement_id"`
}

func (NotifyAnnouncement) Kind() string { return "notify_announcement" }

func (NotifyAnnouncement) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: 5}
}

// NotifyUser delivers a notification the user asked for, such as a test.
type NotifyUser struct {
	UserID    int64  `json:"user_id"`
	DedupeKey string `json:"dedupe_key"`
	Title     string `json:"title"`
	Body      string `json:"body"`
	URL       string `json:"url"`
}

func (NotifyUser) Kind() string { return "notify_user" }

func (NotifyUser) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: 3}
}

// PollReleases turns new GitHub Releases into release notes.
type PollReleases struct{}

func (PollReleases) Kind() string { return "poll_releases" }

func (PollReleases) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: 3}
}

// WeeklyDigest queues last week's summary for every live installation on Mondays.
type WeeklyDigest struct{}

func (WeeklyDigest) Kind() string { return "weekly_digest" }

func (WeeklyDigest) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: 3}
}

// PurgeNotifications deletes old notifications and dead push subscriptions.
type PurgeNotifications struct{}

func (PurgeNotifications) Kind() string { return "purge_notifications" }

// ProcessWebhook points at a stored webhook delivery.
type ProcessWebhook struct {
	DeliveryID string `json:"delivery_id"`
}

func (ProcessWebhook) Kind() string { return "process_webhook" }

func (ProcessWebhook) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: 10, UniqueOpts: river.UniqueOpts{ByArgs: true}}
}
