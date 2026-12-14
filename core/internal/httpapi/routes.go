package httpapi

import (
	"net/http"

	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/administration"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/analytics"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/auth"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/middleware/admission"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/notifications"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/organization"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/publicdata"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/scores"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/webhook"
	storenotifications "github.com/upayanmazumder/gitorgasm/core/internal/store/notifications"
)

func (s *Server) routes() *http.ServeMux {
	sessions := &auth.Handler{
		Pool: s.Pool, Identity: s.Identity, Jobs: s.Jobs, GitHub: s.GitHub, Keyring: s.Keyring,
		Cfg: s.Cfg, Log: s.Log, Now: s.Now,
	}
	organizations := &organization.Handler{Pool: s.Pool, Jobs: s.Jobs, GitHub: s.GitHub, Log: s.Log}
	scoring := &scores.Handler{
		Pool: s.Pool, Jobs: s.Jobs, GitHub: s.GitHub, Keyring: s.Keyring, TokenRefreshSkew: s.Cfg.TokenRefreshSkew,
		Scorer: s.Scorer, Runs: scores.NewScoreGuard(s.Now), Log: s.Log, Now: s.Now,
	}
	activity := &analytics.Handler{Pool: s.Pool, Log: s.Log, Now: s.Now}
	webhooks := &webhook.Handler{Deliveries: s.Deliveries, Jobs: s.Jobs, Cfg: s.Cfg, Log: s.Log}
	administration := &administration.Handler{
		Pool: s.Pool, Jobs: s.Jobs, GitHub: s.GitHub, Keyring: s.Keyring, TokenRefreshSkew: s.Cfg.TokenRefreshSkew, Log: s.Log, Now: s.Now,
		Search: administration.NewSearchGuard(s.Now), Draining: s.Draining,
	}

	public := &publicdata.Handler{
		Pool: s.Pool, SystemPool: s.SystemPool, Jobs: s.Jobs, ReportsEnabled: s.Cfg.GitHubPublicToken != "",
		Limiter:          admission.NewWindowLimiter(publicdata.ReportLimit, publicdata.ReportWindow, s.Now),
		Sources:          admission.NewWindowLimiter(publicdata.ReportSourceLimit, publicdata.ReportWindow, s.Now),
		TrustForwardedIP: s.Cfg.TrustForwardedClientIP,
		Log:              s.Log, Now: s.Now,
	}

	inbox := &notifications.Handler{
		Pool: s.Pool, Jobs: s.Jobs, Notifications: storenotifications.NewSystem(s.SystemPool),
		AdminGitHubIDs: s.Cfg.AdminGitHubIDs, Tests: admission.NewWindowLimiter(notifications.TestLimit, notifications.TestWindow, s.Now),
		Log: s.Log, Now: s.Now,
	}
	if s.Cfg.VAPID != nil {
		inbox.VAPIDPublicKey = s.Cfg.VAPID.PublicKey
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.healthz)
	mux.HandleFunc("GET /readyz", s.readyz)

	mux.HandleFunc("GET /v1/auth/login", s.requireGitHub(sessions.Login))
	mux.HandleFunc("GET /v1/auth/callback", s.requireGitHub(sessions.Callback))
	mux.HandleFunc("GET /v1/auth/install", s.requireGitHub(sessions.Install))
	mux.HandleFunc("POST /v1/auth/logout", sessions.Logout)
	mux.HandleFunc("GET /v1/me", sessions.RequireSession(sessions.Me))
	mux.HandleFunc("GET /v1/organizations", sessions.RequireSession(organizations.List))
	mux.HandleFunc("GET /v1/organizations/{login}/repositories", sessions.RequireSession(organizations.Repositories))
	mux.HandleFunc("POST /v1/organizations/{login}/sync", sessions.RequireSession(organizations.Sync))
	mux.HandleFunc("GET /v1/organizations/{login}/access", sessions.RequireSession(organizations.Access))
	mux.HandleFunc("GET /v1/organizations/{login}/sync", sessions.RequireSession(organizations.SyncStatus))
	mux.HandleFunc("GET /v1/organizations/{login}/scores", sessions.RequireSession(scoring.Get))
	mux.HandleFunc("POST /v1/organizations/{login}/scores/query", sessions.RequireSession(scoring.Query))
	mux.HandleFunc("POST /v1/organizations/{login}/scores/export", sessions.RequireSession(scoring.Export))
	mux.HandleFunc("GET /v1/organizations/{login}/analytics/overview", sessions.RequireSession(activity.Overview))
	mux.HandleFunc("GET /v1/organizations/{login}/contributors/{userID}", sessions.RequireSession(activity.Contributor))
	mux.HandleFunc("GET /v1/organizations/{login}/contributors/{userID}/heatmap", sessions.RequireSession(activity.Heatmap))
	mux.HandleFunc("GET /v1/organizations/{login}/scores/presets", sessions.RequireSession(scoring.ListPresets))
	mux.HandleFunc("PUT /v1/organizations/{login}/scores/presets/{name}", sessions.RequireSession(scoring.SavePreset))
	mux.HandleFunc("DELETE /v1/organizations/{login}/scores/presets/{name}", sessions.RequireSession(scoring.DeletePreset))
	mux.HandleFunc("PUT /v1/organizations/{login}/scores/presets/{name}/active", sessions.RequireSession(scoring.ActivatePreset))
	mux.HandleFunc("GET /v1/organizations/{login}/administration", sessions.RequireSession(administration.Capabilities))
	mux.HandleFunc("GET /v1/organizations/{login}/administration/users", sessions.RequireSession(administration.SearchUsers))
	mux.HandleFunc("GET /v1/organizations/{login}/administration/teams", sessions.RequireSession(administration.Teams))
	mux.HandleFunc("GET /v1/organizations/{login}/administration/members", sessions.RequireSession(administration.Members))
	mux.HandleFunc("GET /v1/organizations/{login}/administration/invitations", sessions.RequireSession(administration.Invitations))
	mux.HandleFunc("GET /v1/organizations/{login}/administration/audit", sessions.RequireSession(administration.Audit))
	mux.HandleFunc("POST /v2/organizations/{login}/administration/operations", sessions.RequireSession(administration.Submit))
	mux.HandleFunc("GET /v2/organizations/{login}/administration/operations", sessions.RequireSession(administration.ListOperations))
	mux.HandleFunc("GET /v2/organizations/{login}/administration/operations/{id}", sessions.RequireSession(administration.GetOperation))
	mux.HandleFunc("POST /v2/organizations/{login}/administration/operations/{id}/execute", sessions.RequireSession(administration.ExecutePlan))
	mux.HandleFunc("POST /v2/organizations/{login}/administration/operations/{id}/cancel", sessions.RequireSession(administration.CancelOperation))
	mux.HandleFunc("GET /v2/organizations/{login}/administration/operations/{id}/events", sessions.RequireSession(administration.Events))

	mux.HandleFunc("GET /v1/notifications", sessions.RequireSession(inbox.List))
	mux.HandleFunc("POST /v1/notifications/{id}/read", sessions.RequireSession(inbox.Read))
	mux.HandleFunc("POST /v1/notifications/read-all", sessions.RequireSession(inbox.ReadAll))
	mux.HandleFunc("GET /v1/notifications/preferences", sessions.RequireSession(inbox.Preferences))
	mux.HandleFunc("PUT /v1/notifications/preferences", sessions.RequireSession(inbox.SavePreferences))
	mux.HandleFunc("GET /v1/notifications/push-key", sessions.RequireSession(inbox.PushKey))
	mux.HandleFunc("POST /v1/notifications/subscriptions", sessions.RequireSession(inbox.Subscribe))
	mux.HandleFunc("POST /v1/notifications/subscriptions/remove", sessions.RequireSession(inbox.Unsubscribe))
	mux.HandleFunc("POST /v1/notifications/test", sessions.RequireSession(inbox.Test))
	mux.HandleFunc("POST /v1/announcements", sessions.RequireSession(inbox.Announce))

	// Anonymous callers share a few database connections, so they cannot starve signed-in requests.
	anonymous := admission.NewConcurrency(publicdata.MaxConcurrent)
	mux.HandleFunc("GET /v1/public/organizations/{login}", anonymous.Limit(public.Organization))
	mux.HandleFunc("POST /v1/public/organizations/{login}/report", anonymous.Limit(public.RequestReport))
	mux.HandleFunc("GET /v1/public/organizations/{login}/overview", anonymous.Limit(public.Overview))
	mux.HandleFunc("GET /v1/public/organizations/{login}/scores", anonymous.Limit(public.Scores))
	mux.HandleFunc("GET /v1/public/organizations/{login}/repositories", anonymous.Limit(public.Repositories))

	mux.HandleFunc("POST /webhooks/github", s.requireGitHub(webhooks.Handler()))
	return mux
}

func (s *Server) requireGitHub(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.GitHub == nil {
			response.Error(w, r, http.StatusServiceUnavailable, "github_not_configured", "the GitHub App is not configured on this deployment")
			return
		}
		next(w, r)
	}
}
