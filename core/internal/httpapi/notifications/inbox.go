package notifications

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/internal/paging"
	urlquery "github.com/upayanmazumder/gitorgasm/core/internal/httpapi/internal/query"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
	storenotifications "github.com/upayanmazumder/gitorgasm/core/internal/store/notifications"
)

type notification struct {
	ID           int64      `json:"id"`
	Category     string     `json:"category"`
	Organization *string    `json:"organization"`
	Title        string     `json:"title"`
	Body         string     `json:"body"`
	URL          string     `json:"url"`
	CreatedAt    time.Time  `json:"created_at"`
	ReadAt       *time.Time `json:"read_at"`
}

type notificationPage struct {
	Data        []notification  `json:"data"`
	Page        paging.PageInfo `json:"page"`
	UnreadCount int64           `json:"unread_count"`
}

// List returns one page of the caller's inbox.
func (h *Handler) List(w http.ResponseWriter, r *http.Request, u *identity.SessionUser) {
	q, err := urlquery.Allowed(r.URL.RawQuery, "page", "per_page", "unread")
	if err != nil {
		response.Error(w, r, http.StatusBadRequest, "invalid_query", err.Error())
		return
	}
	page, err := paging.Parse(q)
	if err != nil {
		paging.WriteError(w, r)
		return
	}
	unread := false
	if q.Has("unread") {
		switch q.Get("unread") {
		case "true":
			unread = true
		case "false":
		default:
			response.Error(w, r, http.StatusBadRequest, "invalid_query", "unread must be true or false")
			return
		}
	}
	var result storenotifications.Page
	err = store.WithUser(r.Context(), h.Pool, u.UserID, func(tx pgx.Tx) error {
		var err error
		result, err = storenotifications.List(r.Context(), tx, u.UserID, unread, page.Offset(), page.PerPage)
		return err
	})
	if err != nil {
		response.InternalError(h.Log, w, r, err)
		return
	}
	out := notificationPage{Data: make([]notification, len(result.Items)), Page: paging.Info(page, result.Total),
		UnreadCount: result.Unread}
	for i, n := range result.Items {
		out.Data[i] = notification(n)
	}
	if err := response.CachedJSON(w, r, out); err != nil {
		response.InternalError(h.Log, w, r, err)
	}
}

// Read marks one notification read.
func (h *Handler) Read(w http.ResponseWriter, r *http.Request, u *identity.SessionUser) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		response.Error(w, r, http.StatusBadRequest, "invalid_notification_id", "id must be a positive integer")
		return
	}
	err = store.WithUser(r.Context(), h.Pool, u.UserID, func(tx pgx.Tx) error {
		return storenotifications.MarkRead(r.Context(), tx, u.UserID, id)
	})
	switch {
	case errors.Is(err, store.ErrNotFound):
		response.Error(w, r, http.StatusNotFound, "notification_not_found", "notification not found")
	case err != nil:
		response.InternalError(h.Log, w, r, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// ReadAll marks every notification of the caller read.
func (h *Handler) ReadAll(w http.ResponseWriter, r *http.Request, u *identity.SessionUser) {
	err := store.WithUser(r.Context(), h.Pool, u.UserID, func(tx pgx.Tx) error {
		return storenotifications.MarkAllRead(r.Context(), tx, u.UserID)
	})
	if err != nil {
		response.InternalError(h.Log, w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
