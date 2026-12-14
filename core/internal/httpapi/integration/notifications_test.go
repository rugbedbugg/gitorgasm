package integration_test

import (
	"encoding/json"
	"net/http"
	"strconv"
	"testing"

	"github.com/upayanmazumder/gitorgasm/core/internal/config"
)

type notificationPage struct {
	Data []struct {
		ID           int64   `json:"id"`
		Category     string  `json:"category"`
		Organization *string `json:"organization"`
		Title        string  `json:"title"`
		ReadAt       *string `json:"read_at"`
	} `json:"data"`
	Page        pageInfo `json:"page"`
	UnreadCount int64    `json:"unread_count"`
}

type notificationPreferences struct {
	PushSupported bool `json:"push_supported"`
	Defaults      []struct {
		Category string `json:"category"`
		Push     bool   `json:"push"`
		Inbox    bool   `json:"inbox"`
	} `json:"defaults"`
	Organizations []struct {
		Login     string `json:"login"`
		Overrides []struct {
			Category string `json:"category"`
			Push     bool   `json:"push"`
		} `json:"overrides"`
	} `json:"organizations"`
}

type apiError struct {
	Error struct {
		Code string `json:"code"`
	} `json:"error"`
}

func jsonHeaders() map[string]string {
	return map[string]string{"Origin": appOrigin, "Content-Type": "application/json"}
}

// RFC 8291 section 5 receiver keys: a real P-256 point and auth secret.
const (
	testP256dh = "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4" // gitleaks:allow (public RFC 8291 example)
	testAuth   = "BTBZMqHH6r4Tts7J_aSIgg"                                                                  // gitleaks:allow (public RFC 8291 example)
)

func TestNotificationsAreUserScoped(t *testing.T) {
	h := newHarness(t)
	alice := h.seedTenant(1, "acme", 100, 10, "api")
	bob := h.seedTenant(2, "globex", 200, 20, "web")
	var aliceID, bobID int64
	if err := h.pool.QueryRow(t.Context(), `SELECT id FROM users WHERE github_id = 1`).Scan(&aliceID); err != nil {
		t.Fatal(err)
	}
	if err := h.pool.QueryRow(t.Context(), `SELECT id FROM users WHERE github_id = 2`).Scan(&bobID); err != nil {
		t.Fatal(err)
	}
	h.exec(`INSERT INTO notifications (user_id, installation_id, category, title, body, url, dedupe_key)
		VALUES ($1, 10, 'org_scores_ready', 'New scores for acme', 'b', '/organizations/acme/scores', 'k1'),
		       ($1, NULL, 'product_update', 'Hello', 'b', '/', 'k2'),
		       ($2, 20, 'org_sync_failed', 'Sync failed for globex', 'b', '/organizations/globex', 'k3')`, aliceID, bobID)

	rec := h.do("GET", "/v1/notifications", alice, nil, nil)
	got := decode[notificationPage](t, rec)
	if rec.Code != http.StatusOK || len(got.Data) != 2 || got.UnreadCount != 2 || got.Page.TotalItems != 2 {
		t.Fatalf("alice inbox = %d %s", rec.Code, rec.Body)
	}
	var acmeID, bobRow int64
	for _, n := range got.Data {
		if n.Category == "org_scores_ready" {
			if n.Organization == nil || *n.Organization != "acme" {
				t.Fatalf("organization = %v, want acme", n.Organization)
			}
			acmeID = n.ID
		}
	}
	if err := h.pool.QueryRow(t.Context(), `SELECT id FROM notifications WHERE dedupe_key = 'k3'`).Scan(&bobRow); err != nil {
		t.Fatal(err)
	}

	// Bob cannot read or mark Alice's rows, and Alice cannot mark Bob's.
	if got := decode[notificationPage](t, h.do("GET", "/v1/notifications", bob, nil, nil)); len(got.Data) != 1 || got.Data[0].Title != "Sync failed for globex" {
		t.Fatalf("bob inbox = %+v", got)
	}
	if rec := h.do("POST", "/v1/notifications/"+itoa(bobRow)+"/read", alice, nil, map[string]string{"Origin": appOrigin}); rec.Code != http.StatusNotFound {
		t.Fatalf("cross-user read = %d, want 404", rec.Code)
	}
	if rec := h.do("POST", "/v1/notifications/"+itoa(acmeID)+"/read", alice, nil, map[string]string{"Origin": appOrigin}); rec.Code != http.StatusNoContent {
		t.Fatalf("mark read = %d %s", rec.Code, rec.Body)
	}
	if got := decode[notificationPage](t, h.do("GET", "/v1/notifications?unread=true", alice, nil, nil)); got.UnreadCount != 1 || len(got.Data) != 1 {
		t.Fatalf("unread after mark = %+v", got)
	}
	if rec := h.do("POST", "/v1/notifications/read-all", alice, nil, map[string]string{"Origin": appOrigin}); rec.Code != http.StatusNoContent {
		t.Fatalf("read all = %d", rec.Code)
	}
	if got := decode[notificationPage](t, h.do("GET", "/v1/notifications", alice, nil, nil)); got.UnreadCount != 0 {
		t.Fatalf("unread after read-all = %d", got.UnreadCount)
	}
	if got := decode[notificationPage](t, h.do("GET", "/v1/notifications", bob, nil, nil)); got.UnreadCount != 1 {
		t.Fatalf("alice's read-all touched bob: unread = %d", got.UnreadCount)
	}

	// Preferences: Bob cannot name Alice's organization; the error does not reveal that it exists.
	body := []byte(`{"defaults":[],"organizations":[{"login":"acme","overrides":[{"category":"org_scores_ready","push":false,"inbox":true}]}]}`)
	rec = h.do("PUT", "/v1/notifications/preferences", bob, body, jsonHeaders())
	if rec.Code != http.StatusNotFound || decode[apiError](t, rec).Error.Code != "organization_not_found" {
		t.Fatalf("bob names acme = %d %s", rec.Code, rec.Body)
	}
	rec = h.do("PUT", "/v1/notifications/preferences", alice, body, jsonHeaders())
	prefs := decode[notificationPreferences](t, rec)
	if rec.Code != http.StatusOK || len(prefs.Defaults) != 7 || len(prefs.Organizations) != 1 ||
		prefs.Organizations[0].Login != "acme" || prefs.Organizations[0].Overrides[0].Push {
		t.Fatalf("alice saves = %d %s", rec.Code, rec.Body)
	}
	bad := []byte(`{"defaults":[],"organizations":[{"login":"acme","overrides":[{"category":"product_update","push":false,"inbox":true}]}]}`)
	if rec := h.do("PUT", "/v1/notifications/preferences", alice, bad, jsonHeaders()); rec.Code != http.StatusBadRequest ||
		decode[apiError](t, rec).Error.Code != "invalid_category" {
		t.Fatalf("global category override = %d %s", rec.Code, rec.Body)
	}
	if got := decode[notificationPreferences](t, h.do("GET", "/v1/notifications/preferences", bob, nil, nil)); len(got.Organizations) != 0 {
		t.Fatalf("bob sees alice's overrides: %+v", got)
	}

	// Push routes answer 503 until VAPID keys are configured.
	if rec := h.do("GET", "/v1/notifications/push-key", alice, nil, nil); rec.Code != http.StatusServiceUnavailable ||
		decode[apiError](t, rec).Error.Code != "push_not_configured" {
		t.Fatalf("push-key without VAPID = %d %s", rec.Code, rec.Body)
	}
	h.server.Cfg.VAPID = &config.VAPID{PublicKey: "BP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A8"}
	h.srv = h.server.Handler()

	sub := func(endpoint string) []byte {
		b, err := json.Marshal(map[string]any{"endpoint": endpoint, "keys": map[string]string{"p256dh": testP256dh, "auth": testAuth}})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	if rec := h.do("POST", "/v1/notifications/subscriptions", alice, sub("https://internal.example.test/hook"), jsonHeaders()); rec.Code != http.StatusBadRequest {
		t.Fatalf("non-push-service endpoint = %d, want 400", rec.Code)
	}
	endpoint := "https://fcm.googleapis.com/fcm/send/alice-device"
	if rec := h.do("POST", "/v1/notifications/subscriptions", alice, sub(endpoint), jsonHeaders()); rec.Code != http.StatusNoContent {
		t.Fatalf("subscribe = %d %s", rec.Code, rec.Body)
	}
	// Bob cannot remove Alice's subscription, and RLS hides it from Bob's connection.
	remove, err := json.Marshal(map[string]string{"endpoint": endpoint})
	if err != nil {
		t.Fatal(err)
	}
	if rec := h.do("POST", "/v1/notifications/subscriptions/remove", bob, remove, jsonHeaders()); rec.Code != http.StatusNoContent {
		t.Fatalf("bob remove = %d", rec.Code)
	}
	var owner int64
	if err := h.pool.QueryRow(t.Context(), `SELECT user_id FROM push_subscriptions WHERE endpoint = $1`, endpoint).Scan(&owner); err != nil || owner != aliceID {
		t.Fatalf("alice's subscription after bob's remove: owner %d, err %v", owner, err)
	}
	var visible int
	tx, err := h.api.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	if _, err := tx.Exec(t.Context(), `SELECT set_config('app.user_id', $1, true)`, itoa(bobID)); err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRow(t.Context(), `SELECT count(*) FROM push_subscriptions`).Scan(&visible); err != nil || visible != 0 {
		t.Fatalf("bob's connection sees %d subscriptions, err %v", visible, err)
	}
	// The same browser signed in as Bob takes the endpoint over.
	if rec := h.do("POST", "/v1/notifications/subscriptions", bob, sub(endpoint), jsonHeaders()); rec.Code != http.StatusNoContent {
		t.Fatalf("bob subscribes shared endpoint = %d %s", rec.Code, rec.Body)
	}
	if err := h.pool.QueryRow(t.Context(), `SELECT user_id FROM push_subscriptions WHERE endpoint = $1`, endpoint).Scan(&owner); err != nil || owner != bobID {
		t.Fatalf("shared endpoint owner = %d, want bob; err %v", owner, err)
	}

	// Test notifications queue a job and stop at three per hour.
	for i := range 3 {
		if rec := h.do("POST", "/v1/notifications/test", alice, nil, map[string]string{"Origin": appOrigin}); rec.Code != http.StatusAccepted {
			t.Fatalf("test %d = %d %s", i, rec.Code, rec.Body)
		}
	}
	rec = h.do("POST", "/v1/notifications/test", alice, nil, map[string]string{"Origin": appOrigin})
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("fourth test = %d", rec.Code)
	}
	var queued int
	if err := h.pool.QueryRow(t.Context(), `SELECT count(*) FROM river_job WHERE kind = 'notify_user' AND (args->>'user_id')::bigint = $1`, aliceID).Scan(&queued); err != nil || queued != 3 {
		t.Fatalf("queued test jobs = %d, err %v", queued, err)
	}

	// Announcements are invisible to non-operators.
	announce := []byte(`{"key":"launch","title":"Hello","body":"News","url":"/"}`)
	if rec := h.do("POST", "/v1/announcements", alice, announce, jsonHeaders()); rec.Code != http.StatusNotFound {
		t.Fatalf("non-admin announce = %d, want 404", rec.Code)
	}
	h.server.Cfg.AdminGitHubIDs = []int64{1}
	h.srv = h.server.Handler()
	for _, duplicate := range []bool{false, true} {
		rec := h.do("POST", "/v1/announcements", alice, announce, jsonHeaders())
		got := decode[struct {
			Duplicate bool `json:"duplicate"`
		}](t, rec)
		if rec.Code != http.StatusAccepted || got.Duplicate != duplicate {
			t.Fatalf("admin announce = %d %s, want duplicate %v", rec.Code, rec.Body, duplicate)
		}
	}
	if err := h.pool.QueryRow(t.Context(), `SELECT count(*) FROM river_job WHERE kind = 'notify_announcement'`).Scan(&queued); err != nil || queued != 1 {
		t.Fatalf("announcement jobs = %d, err %v", queued, err)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
