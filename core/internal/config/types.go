package config

import (
	"crypto/rsa"
	"net/url"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/secure"
)

// GitHub holds GitHub App settings. The integration is enabled only when every field is set.
type GitHub struct {
	AppID          int64
	ClientID       string
	ClientSecret   string
	PrivateKey     *rsa.PrivateKey
	WebhookSecret  []byte
	APIBaseURL     string // https://api.github.com
	WebBaseURL     string // https://github.com
	OAuthCallback  string // public URL of /v1/auth/callback
	InstallURL     string // https://github.com/apps/<slug>/installations/new
	RequestTimeout time.Duration
}

// VAPID holds the Web Push application server keys (RFC 8292).
type VAPID struct {
	PublicKey  string // base64url, uncompressed P-256 point, 65 bytes
	PrivateKey string // base64url, 32-byte scalar
	Subject    string // mailto: or https: URL
}

// Config is the full validated configuration.
type Config struct {
	Env                string
	HTTPAddr           string
	MetricsAddr        string
	DatabaseURL        string
	SystemDatabaseURL  string
	DBMaxConns         int32
	DBStatementTimeout time.Duration // cancels one statement that runs longer
	DBLockTimeout      time.Duration // fails a statement that waits longer for a lock
	DBIdleInTxTimeout  time.Duration // ends sessions idle inside an open transaction
	AppOrigin          *url.URL      // frontend origin used for redirects and Origin checks
	CookieSecure       bool
	SessionTTL         time.Duration
	TokenKey           []byte // 32-byte AES-256-GCM key for GitHub tokens at rest
	TokenKeyVersion    int16
	TokenKeyPrevious   map[int16][]byte
	TokenRefreshSkew   time.Duration
	OTLPEndpoint       string // empty disables trace export
	WorkerCount        int
	ReconcileEvery     time.Duration
	ShutdownTimeout    time.Duration
	ScoringBin         string  // Rust score binary run by the api and worker
	GitHub             *GitHub // nil when the integration is not configured
	GitHubPublicToken  string  // fine-grained PAT with read-only public access; empty disables public reports
	VAPID              *VAPID  // nil when Web Push is off; the inbox still works
	AdminGitHubIDs     []int64 // GitHub user ids that may publish announcements
	ReleaseRepository  string  // owner/repo whose GitHub Releases become release notes

	TrustForwardedClientIP bool // leftmost X-Forwarded-For is the visitor; set only when every proxy in front of the API overwrites it
}

// Mode selects which settings are required.
type Mode int

const (
	ModeAPI Mode = iota
	ModeWorker
	ModeMigrate
	ModeRotateKey
)

// NewKeyring constructs the validated active and previous token encryption keys.
func (c *Config) NewKeyring() (*secure.Keyring, error) {
	return secure.NewKeyring(c.TokenKeyVersion, c.TokenKey, c.TokenKeyPrevious)
}
