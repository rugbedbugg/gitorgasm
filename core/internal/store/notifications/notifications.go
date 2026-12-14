// Package notifications stores the in-app inbox, notification preferences, and Web Push
// subscriptions. API functions take a user-bound transaction; System runs global fan-out.
package notifications

import (
	"context"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/notifications/notificationsdb"
)

var queries = notificationsdb.New()

// Notification is one inbox row as its owner sees it.
type Notification struct {
	ID           int64
	Category     string
	Organization *string // nil for global categories and organizations the owner can no longer access
	Title        string
	Body         string
	URL          string
	CreatedAt    time.Time
	ReadAt       *time.Time
}

// Page is one page of the inbox with the totals the API reports.
type Page struct {
	Items  []Notification
	Total  int64
	Unread int64
}

// List returns one page of the caller's notifications, newest first.
func List(ctx context.Context, q store.DBTX, userID int64, unreadOnly bool, offset, limit int) (Page, error) {
	if offset < 0 || limit < 1 || limit > store.MaxPageLimit {
		return Page{}, store.ErrInvalidPage
	}
	rows, err := queries.ListNotifications(ctx, q, notificationsdb.ListNotificationsParams{
		UserID: userID, UnreadOnly: unreadOnly, PageOffset: int64(offset), PageLimit: int64(limit)})
	if err != nil {
		return Page{}, err
	}
	out := Page{Items: make([]Notification, len(rows))}
	for i, r := range rows {
		out.Items[i] = Notification{ID: r.ID, Category: r.Category, Organization: r.Organization, Title: r.Title,
			Body: r.Body, URL: r.Url, CreatedAt: r.CreatedAt, ReadAt: r.ReadAt}
	}
	if out.Total, err = queries.CountNotifications(ctx, q, notificationsdb.CountNotificationsParams{
		UserID: userID, UnreadOnly: unreadOnly}); err != nil {
		return Page{}, err
	}
	if unreadOnly {
		out.Unread = out.Total
		return out, nil
	}
	out.Unread, err = queries.CountUnread(ctx, q, userID)
	return out, err
}

// MarkRead marks one notification read. It returns store.ErrNotFound when the caller has no such row.
func MarkRead(ctx context.Context, q store.DBTX, userID, id int64) error {
	n, err := queries.MarkNotificationRead(ctx, q, notificationsdb.MarkNotificationReadParams{ID: id, UserID: userID})
	if err != nil {
		return err
	}
	if n == 0 {
		return store.ErrNotFound
	}
	return nil
}

// MarkAllRead marks every unread notification of the caller read.
func MarkAllRead(ctx context.Context, q store.DBTX, userID int64) error {
	return queries.MarkAllNotificationsRead(ctx, q, userID)
}
