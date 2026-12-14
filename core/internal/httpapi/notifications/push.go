package notifications

import (
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
	storenotifications "github.com/upayanmazumder/gitorgasm/core/internal/store/notifications"
)

const (
	maxEndpoint  = 1024
	maxUserAgent = 255
)

// pushServices are the browser push services the worker may POST to. A subscription elsewhere would
// turn the worker into a request proxy into other networks.
var pushServices = []string{
	"fcm.googleapis.com", "android.googleapis.com", // Chrome and Chromium-based browsers
	"push.services.mozilla.com", // Firefox (updates.push.services.mozilla.com)
	"notify.windows.com",        // Edge (*.notify.windows.com)
	"push.apple.com",            // Safari (web.push.apple.com)
}

func pushServiceEndpoint(raw string) bool {
	if len(raw) > maxEndpoint {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return slices.ContainsFunc(pushServices, func(s string) bool { return host == s || strings.HasSuffix(host, "."+s) })
}

// receiverKey decodes a base64url key; browsers omit padding, but a padded value is accepted.
func receiverKey(s string, size int) bool {
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(s, "="))
	return err == nil && len(b) == size
}

type pushSubscriptionInput struct {
	Endpoint string `json:"endpoint"`
	Keys     struct {
		P256dh string `json:"p256dh"`
		Auth   string `json:"auth"`
	} `json:"keys"`
	UserAgent *string `json:"user_agent"`
}

// PushKey returns the VAPID public key.
func (h *Handler) PushKey(w http.ResponseWriter, r *http.Request, _ *identity.SessionUser) {
	if !h.pushEnabled(w, r) {
		return
	}
	response.JSON(w, http.StatusOK, map[string]string{"public_key": h.VAPIDPublicKey})
}

// Subscribe saves this browser's push subscription for the caller.
func (h *Handler) Subscribe(w http.ResponseWriter, r *http.Request, u *identity.SessionUser) {
	if !h.pushEnabled(w, r) {
		return
	}
	var in pushSubscriptionInput
	if !decode(w, r, &in) {
		return
	}
	p256dh, auth := strings.TrimRight(in.Keys.P256dh, "="), strings.TrimRight(in.Keys.Auth, "=")
	if !pushServiceEndpoint(in.Endpoint) || !receiverKey(p256dh, 65) || !receiverKey(auth, 16) {
		response.Error(w, r, http.StatusBadRequest, "invalid_subscription",
			"endpoint must be an https URL of a browser push service; p256dh must be a 65-byte P-256 point and auth 16 bytes")
		return
	}
	if raw, _ := base64.RawURLEncoding.DecodeString(p256dh); raw[0] != 0x04 {
		response.Error(w, r, http.StatusBadRequest, "invalid_subscription", "p256dh must be an uncompressed P-256 point")
		return
	}
	var agent *string
	if in.UserAgent != nil && *in.UserAgent != "" {
		a := storenotifications.Clip(strings.ToValidUTF8(*in.UserAgent, ""), maxUserAgent)
		agent = &a
	}
	if err := h.Notifications.ReleaseEndpoint(r.Context(), in.Endpoint, u.UserID); err != nil {
		response.InternalError(h.Log, w, r, err)
		return
	}
	err := store.WithUser(r.Context(), h.Pool, u.UserID, func(tx pgx.Tx) error {
		return storenotifications.SaveSubscription(r.Context(), tx, u.UserID, storenotifications.PushSubscription{
			Endpoint: in.Endpoint, P256dh: p256dh, Auth: auth, UserAgent: agent})
	})
	if err != nil {
		response.InternalError(h.Log, w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Unsubscribe removes one of the caller's push subscriptions.
func (h *Handler) Unsubscribe(w http.ResponseWriter, r *http.Request, u *identity.SessionUser) {
	var in struct {
		Endpoint string `json:"endpoint"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Endpoint == "" || len(in.Endpoint) > maxEndpoint {
		response.Error(w, r, http.StatusBadRequest, "invalid_subscription", "endpoint must hold 1 to 1024 characters")
		return
	}
	err := store.WithUser(r.Context(), h.Pool, u.UserID, func(tx pgx.Tx) error {
		return storenotifications.RemoveSubscription(r.Context(), tx, u.UserID, in.Endpoint)
	})
	if err != nil {
		response.InternalError(h.Log, w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Test queues a test notification for the caller.
func (h *Handler) Test(w http.ResponseWriter, r *http.Request, u *identity.SessionUser) {
	if !h.pushEnabled(w, r) {
		return
	}
	key := strconv.FormatInt(u.UserID, 10)
	if ok, retry := h.Tests.Allow(key); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(max(1, int((retry+time.Second-1)/time.Second))))
		response.Error(w, r, http.StatusTooManyRequests, "too_many_test_notifications",
			"at most 3 test notifications per hour")
		return
	}
	_, err := h.Jobs.Insert(r.Context(), queue.NotifyUser{
		UserID: u.UserID, DedupeKey: "test:" + rand.Text(), Title: "Test notification",
		Body: "Push notifications are working on this device.", URL: "/settings/notifications",
	}, nil)
	if err != nil {
		h.Tests.Refund(key)
		response.InternalError(h.Log, w, r, err)
		return
	}
	response.JSON(w, http.StatusAccepted, map[string]bool{"queued": true})
}

type announcementInput struct {
	Key   string `json:"key"`
	Title string `json:"title"`
	Body  string `json:"body"`
	URL   string `json:"url"`
}

func printable(s string, maxRunes int) bool {
	n := utf8.RuneCountInString(strings.TrimSpace(s))
	return utf8.ValidString(s) && n >= 1 && n <= maxRunes &&
		!strings.ContainsFunc(s, func(c rune) bool { return unicode.IsControl(c) && c != '\n' })
}

// linkTarget accepts an in-app path or an absolute https URL.
func linkTarget(s string) bool {
	if len(s) > 2048 {
		return false
	}
	if strings.HasPrefix(s, "/") {
		return !strings.HasPrefix(s, "//") && !strings.Contains(s, `\`)
	}
	u, err := url.Parse(s)
	return err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil
}

// Announce stores a product announcement and queues its delivery. Non-operators get 404.
func (h *Handler) Announce(w http.ResponseWriter, r *http.Request, u *identity.SessionUser) {
	if !slices.Contains(h.AdminGitHubIDs, u.GitHubID) {
		response.Error(w, r, http.StatusNotFound, "not_found", "not found")
		return
	}
	var in announcementInput
	if !decode(w, r, &in) {
		return
	}
	if !printable(in.Key, 100) || !printable(in.Title, storenotifications.MaxTitle) ||
		!printable(in.Body, storenotifications.MaxBody) || !linkTarget(in.URL) {
		response.Error(w, r, http.StatusBadRequest, "invalid_announcement",
			"key 1-100, title 1-120 and body 1-400 printable characters; url an in-app path or https URL")
		return
	}
	id, created, err := h.Notifications.InsertAnnouncement(r.Context(), storenotifications.Announcement{
		Kind: "product_update", Key: strings.TrimSpace(in.Key), Title: strings.TrimSpace(in.Title),
		Body: strings.TrimSpace(in.Body), URL: in.URL, PublishedAt: h.Now()}, h.Jobs)
	if err != nil {
		response.InternalError(h.Log, w, r, err)
		return
	}
	h.Log.InfoContext(r.Context(), "announcement stored", "announcement_id", id, "created", created)
	response.JSON(w, http.StatusAccepted, map[string]any{"id": id, "duplicate": !created})
}
