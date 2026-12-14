// Package notifications runs notification fan-out, release polling, the weekly digest, and retention.
package notifications

import (
	"context"
	"errors"
	"log/slog"
	gosync "sync"
	"time"

	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/push"
	storenotifications "github.com/upayanmazumder/gitorgasm/core/internal/store/notifications"
)

const (
	sendConcurrency = 4
	sendTimeout     = 10 * time.Second
)

// Delivery holds what every fan-out worker needs. A nil Push skips sending; the inbox row is the record.
type Delivery struct {
	Notifications *storenotifications.System
	Push          *push.Sender
	Log           *slog.Logger
}

// send pushes p to every subscription of the recipients that allow push. Send failures never fail the
// job: a retry would insert no inbox row but would push again to everyone who already got it.
func (d Delivery) send(ctx context.Context, recipients []storenotifications.Recipient, p push.Payload) {
	if d.Push == nil {
		return
	}
	ids := make([]int64, 0, len(recipients))
	for _, r := range recipients {
		if r.Push {
			ids = append(ids, r.UserID)
		}
	}
	if len(ids) == 0 {
		return
	}
	subs, err := d.Notifications.Subscriptions(ctx, ids)
	if err != nil {
		d.Log.WarnContext(ctx, "push subscriptions unavailable", "error", err)
		return
	}
	var (
		mu                 gosync.Mutex
		sent, gone, failed int
		wg                 gosync.WaitGroup
	)
	slots := make(chan struct{}, sendConcurrency)
	for _, s := range subs {
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			sendCtx, cancel := context.WithTimeout(ctx, sendTimeout)
			err := d.Push.Send(sendCtx, push.Subscription{Endpoint: s.Endpoint, P256dh: s.P256dh, Auth: s.Auth}, p)
			cancel()
			if recordErr := d.Notifications.RecordSend(context.WithoutCancel(ctx), s.Endpoint, err); recordErr != nil {
				d.Log.WarnContext(ctx, "push outcome not recorded", "error", recordErr)
			}
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				sent++
			case errors.Is(err, push.ErrGone):
				gone++
			default:
				failed++
			}
		})
	}
	wg.Wait()
	d.Log.InfoContext(ctx, "push delivered", "tag", p.Tag, "sent", sent, "gone", gone, "failed", failed)
}

// InstallationWorker delivers one organization event.
type InstallationWorker struct {
	river.WorkerDefaults[queue.NotifyInstallation]
	Delivery
}

func (w *InstallationWorker) Work(ctx context.Context, job *river.Job[queue.NotifyInstallation]) error {
	a := job.Args
	if !storenotifications.IsOrgCategory(a.Category) {
		return river.JobCancel(errors.New("notify_installation: not an organization category"))
	}
	recipients, err := w.Notifications.FanOutInstallation(ctx, storenotifications.InstallationFanOut{
		InstallationID: a.InstallationID, Category: a.Category, DedupeKey: a.DedupeKey,
		Title: a.Title, Body: a.Body, URL: a.URL})
	if err != nil {
		return err
	}
	w.send(ctx, recipients, push.Payload{Title: a.Title, Body: a.Body, URL: a.URL, Tag: a.DedupeKey})
	return nil
}

// AnnouncementWorker delivers a stored announcement to every user.
type AnnouncementWorker struct {
	river.WorkerDefaults[queue.NotifyAnnouncement]
	Delivery
}

func (w *AnnouncementWorker) Work(ctx context.Context, job *river.Job[queue.NotifyAnnouncement]) error {
	recipients, err := w.Notifications.FanOutAnnouncement(ctx, job.Args.AnnouncementID)
	if err != nil {
		return err
	}
	a, err := w.Notifications.Announcement(ctx, job.Args.AnnouncementID)
	if err != nil {
		return err
	}
	w.send(ctx, recipients, push.Payload{Title: a.Title, Body: a.Body, URL: a.URL, Tag: "announcement:" + a.Key})
	return nil
}

// UserWorker delivers a notification the user asked for.
type UserWorker struct {
	river.WorkerDefaults[queue.NotifyUser]
	Delivery
}

func (w *UserWorker) Work(ctx context.Context, job *river.Job[queue.NotifyUser]) error {
	a := job.Args
	inserted, err := w.Notifications.NotifyUser(ctx, a.UserID, storenotifications.Message{
		DedupeKey: a.DedupeKey, Title: a.Title, Body: a.Body, URL: a.URL})
	if err != nil || !inserted {
		return err
	}
	w.send(ctx, []storenotifications.Recipient{{UserID: a.UserID, Push: true}},
		push.Payload{Title: a.Title, Body: a.Body, URL: a.URL, Tag: a.DedupeKey})
	return nil
}
