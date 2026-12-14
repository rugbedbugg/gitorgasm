// Package config loads and validates process configuration from environment variables.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"time"
)

// Load reads configuration for the given mode and returns every validation problem at once.
func Load(mode Mode) (*Config, error) {
	if mode == ModeRotateKey {
		return loadRotation()
	}
	var errs []error
	get := func(k, def string) string {
		if v, ok := os.LookupEnv(k); ok && v != "" {
			return v
		}
		return def
	}
	req := func(k string) string {
		v := os.Getenv(k)
		if v == "" {
			errs = append(errs, fmt.Errorf("%s is required", k))
		}
		return v
	}
	dur := func(k, def string) time.Duration {
		d, err := time.ParseDuration(get(k, def))
		if err != nil || d <= 0 {
			errs = append(errs, fmt.Errorf("%s must be a positive duration", k))
		}
		return d
	}
	integer := func(k string, def int) int {
		n, err := strconv.Atoi(get(k, strconv.Itoa(def)))
		if err != nil || n <= 0 {
			errs = append(errs, fmt.Errorf("%s must be a positive integer", k))
		}
		return n
	}

	workers := integer("WORKER_CONCURRENCY", 4)
	defaultConns := 10
	if mode == ModeWorker {
		defaultConns = minWorkerConns(workers)
	}
	c := &Config{
		Env:                get("GITORGASM_ENV", "development"),
		HTTPAddr:           get("HTTP_ADDR", ":8080"),
		MetricsAddr:        get("METRICS_ADDR", ":9090"),
		DatabaseURL:        req("DATABASE_URL"),
		DBMaxConns:         int32(min(integer("DB_MAX_CONNS", defaultConns), 1000)), //nolint:gosec // clamped to 1000 above
		DBStatementTimeout: dur("DB_STATEMENT_TIMEOUT", "15s"),
		DBLockTimeout:      dur("DB_LOCK_TIMEOUT", "5s"),
		DBIdleInTxTimeout:  dur("DB_IDLE_IN_TX_TIMEOUT", "30s"),
		CookieSecure:       get("COOKIE_SECURE", "true") != "false",
		SessionTTL:         dur("SESSION_TTL", "168h"),
		OTLPEndpoint:       get("OTEL_EXPORTER_OTLP_ENDPOINT", ""),
		WorkerCount:        workers,
		ReconcileEvery:     dur("RECONCILE_INTERVAL", "6h"),
		ShutdownTimeout:    dur("SHUTDOWN_TIMEOUT", "25s"),
		GitHubPublicToken:  get("GITHUB_PUBLIC_TOKEN", ""),
	}
	if mode == ModeMigrate {
		return c, errors.Join(errs...)
	}
	c.SystemDatabaseURL = req("SYSTEM_DATABASE_URL")
	if mode == ModeWorker && workers > 0 && int(c.DBMaxConns) < minWorkerConns(workers) {
		errs = append(errs, fmt.Errorf("DB_MAX_CONNS must be at least %d for WORKER_CONCURRENCY=%d (default and GitHub queues, 1 scoring job, 1 public report job, 2 administration connections, and %d for River)",
			minWorkerConns(workers), workers, riverConns))
	}
	c.ScoringBin = get("SCORING_BIN", "/gitorgasm-score")
	if info, err := os.Stat(c.ScoringBin); err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
		errs = append(errs, fmt.Errorf("SCORING_BIN must name an executable file, got %q", c.ScoringBin))
	}

	if mode == ModeAPI {
		origin, err := url.Parse(req("APP_ORIGIN"))
		if err != nil || origin.Scheme == "" || origin.Host == "" {
			errs = append(errs, errors.New("APP_ORIGIN must be an absolute URL such as https://gitorgasm.upayan.dev"))
		} else if c.Env == "production" && origin.Scheme != "https" {
			errs = append(errs, errors.New("APP_ORIGIN must use https when GITORGASM_ENV=production"))
		}
		c.AppOrigin = origin
		if c.Env == "production" && !c.CookieSecure {
			errs = append(errs, errors.New("COOKIE_SECURE must be true when GITORGASM_ENV=production"))
		}
		c.TrustForwardedClientIP = get("TRUST_FORWARDED_CLIENT_IP", "false") == "true"
	}
	errs = append(errs, c.loadTokenKeys(get, req)...)
	if err := c.loadTokenRefreshSkew(get); err != nil {
		errs = append(errs, err)
	}

	gh, ghErrs := loadGitHub(get, c.Env == "production")
	errs = append(errs, ghErrs...)
	c.GitHub = gh
	vapid, vapidErrs := loadVAPID(get)
	errs = append(errs, vapidErrs...)
	c.VAPID = vapid
	admins, err := parseAdminIDs(get("ADMIN_GITHUB_IDS", ""))
	if err != nil {
		errs = append(errs, err)
	}
	c.AdminGitHubIDs = admins
	c.ReleaseRepository = get("RELEASE_REPOSITORY", "upayanmazumder/gitorgasm")
	if err := validRepository(c.ReleaseRepository); err != nil {
		errs = append(errs, err)
	}
	return c, errors.Join(errs...)
}

// riverConns reserves connections for River's listener, fetching, completion, election, and maintenance.
const riverConns = 4

// minWorkerConns reserves a slot for metadata and one for repository collection even at concurrency one.
func minWorkerConns(workers int) int { return workers + max(2, workers) + 4 + riverConns }
