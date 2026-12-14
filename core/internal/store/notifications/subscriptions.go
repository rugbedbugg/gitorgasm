package notifications

import (
	"context"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/notifications/notificationsdb"
)

// PushSubscription is one browser's Web Push endpoint and receiver keys.
type PushSubscription struct {
	Endpoint  string
	P256dh    string
	Auth      string
	UserAgent *string
}

// SaveSubscription stores s for the caller. Run System.ReleaseEndpoint first: RLS hides a row
// that another user owns, so the upsert cannot take it over.
func SaveSubscription(ctx context.Context, q store.DBTX, userID int64, s PushSubscription) error {
	return queries.UpsertPushSubscription(ctx, q, notificationsdb.UpsertPushSubscriptionParams{
		Endpoint: s.Endpoint, UserID: userID, P256dh: s.P256dh, Auth: s.Auth, UserAgent: s.UserAgent})
}

// RemoveSubscription deletes one of the caller's subscriptions. An unknown endpoint changes nothing.
func RemoveSubscription(ctx context.Context, q store.DBTX, userID int64, endpoint string) error {
	return queries.DeletePushSubscription(ctx, q, notificationsdb.DeletePushSubscriptionParams{
		Endpoint: endpoint, UserID: userID})
}
