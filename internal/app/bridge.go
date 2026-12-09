package app

import (
	"context"
	"crypto/sha256"
	"errors"
	"sync"

	"github.com/popcan-app/popcan/internal/backup"
	"github.com/popcan-app/popcan/internal/codes"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/inbox"
)

var errNoAction = errors.New("app: the notification has no such action")

type bridge struct {
	a       *App
	mu      sync.Mutex
	watched map[string]bool
	seen    map[string][32]byte
}

func (a *App) wireBridge(ctx context.Context) {
	b := &bridge{a: a, watched: map[string]bool{}, seen: map[string][32]byte{}}
	a.Surfaces.Inbox.SetDevices(notifyActions{a.Fleet})
	a.Surfaces.Backups.SetDevices(snapshots{a.Fleet})
	a.watchNotifications = b.ensure
	_ = ctx
}

func (b *bridge) ensure(ctx context.Context, d fleet.Device) {
	b.mu.Lock()
	if b.watched[d.ID] {
		b.mu.Unlock()
		return
	}
	b.watched[d.ID] = true
	b.mu.Unlock()
	ch, stop, err := b.a.Fleet.Subscribe(ctx, d.ID)
	if err != nil {
		b.release(d.ID)
		return
	}
	go func() {
		defer b.release(d.ID)
		defer stop()
		for ev := range ch {
			if ev.Name != "notification.posted" {
				continue
			}
			n, err := deviceapi.DecodeNotification(ev.Data)
			if err != nil || n.Ongoing {
				continue
			}
			b.post(ctx, d, n)
		}
	}()
}

func (b *bridge) release(id string) {
	b.mu.Lock()
	delete(b.watched, id)
	b.mu.Unlock()
}

func (b *bridge) post(ctx context.Context, d fleet.Device, n deviceapi.Notification) {
	body := n.BigText
	if body == "" {
		body = n.Text
	}
	h := sha256.New()
	h.Write([]byte(n.Title + "\x00" + body))
	for _, m := range n.Messages {
		h.Write([]byte("\x00" + m.Sender + "\x00" + m.Text))
	}
	var sum [32]byte
	h.Sum(sum[:0])
	k := d.ID + "\x00" + n.Key
	b.mu.Lock()
	if b.seen[k] == sum {
		b.mu.Unlock()
		return
	}
	if len(b.seen) > 4096 {
		clear(b.seen)
	}
	b.seen[k] = sum
	b.mu.Unlock()
	if !b.a.Notify.AppNotifications(ctx) {
		return
	}
	in := inbox.Notification{DeviceID: d.ID, Device: d.Name, App: n.Package, AppLabel: n.AppLabel, Key: n.Key, Title: n.Title, Body: body, Color: n.Color}
	for _, m := range n.Messages {
		in.Thread = append(in.Thread, inbox.InboxMessage{Out: m.Sender == "", Sender: m.Sender, Text: m.Text})
	}
	for _, a := range n.Actions {
		if len(a.Inputs) > 0 {
			in.Reply = true
			continue
		}
		in.Actions = append(in.Actions, a.Title)
	}
	_, _ = b.a.Surfaces.Inbox.Notify(ctx, in)
	if b.a.Surfaces.Codes != nil {
		b.a.Surfaces.Codes.FromNotification(ctx, codes.Notification{DeviceID: d.ID, Device: d.Name, App: n.Package, AppLabel: n.AppLabel, Key: n.Key, Title: n.Title, Body: body})
	}
}

type notifyActions struct{ m *fleet.Manager }

func (n notifyActions) find(ctx context.Context, c *deviceapi.Client, key string, pick func(deviceapi.NotificationAction) bool) (deviceapi.NotificationAction, error) {
	list, err := c.Notifications(ctx)
	if err != nil {
		return deviceapi.NotificationAction{}, err
	}
	for _, x := range list {
		if x.Key != key {
			continue
		}
		for _, a := range x.Actions {
			if pick(a) {
				return a, nil
			}
		}
	}
	return deviceapi.NotificationAction{}, errNoAction
}

func (n notifyActions) Reply(ctx context.Context, deviceID, key, text string) error {
	return n.m.Do(ctx, deviceID, func(c *deviceapi.Client) error {
		a, err := n.find(ctx, c, key, func(a deviceapi.NotificationAction) bool { return len(a.Inputs) > 0 })
		if err != nil {
			return err
		}
		return c.NotificationAction(ctx, key, a.Index, map[string]string{a.Inputs[0].Key: text})
	})
}

func (n notifyActions) Act(ctx context.Context, deviceID, key, action string) error {
	return n.m.Do(ctx, deviceID, func(c *deviceapi.Client) error {
		a, err := n.find(ctx, c, key, func(a deviceapi.NotificationAction) bool { return a.Title == action })
		if err != nil {
			return err
		}
		return c.NotificationAction(ctx, key, a.Index, nil)
	})
}

type snapshots struct{ m *fleet.Manager }

func (s snapshots) Snapshot(ctx context.Context, backupID string) ([]backup.BackupDeviceSnapshot, error) {
	list, err := s.m.List(ctx)
	if err != nil {
		return nil, err
	}
	var out []backup.BackupDeviceSnapshot
	for _, d := range list {
		if d.State != devices.Stopped {
			continue
		}
		snap, err := s.m.CreateSnapshot(ctx, d.ID, "backup-"+backupID)
		if err != nil {
			continue
		}
		out = append(out, backup.BackupDeviceSnapshot{Device: d.ID, Ref: snap.ID})
	}
	return out, nil
}

func (s snapshots) Restore(ctx context.Context, snaps []backup.BackupDeviceSnapshot) error {
	var errs []error
	for _, x := range snaps {
		errs = append(errs, s.m.RestoreSnapshot(ctx, x.Device, x.Ref))
	}
	return errors.Join(errs...)
}

func (s snapshots) Drop(ctx context.Context, snaps []backup.BackupDeviceSnapshot) error {
	var errs []error
	for _, x := range snaps {
		errs = append(errs, s.m.DeleteSnapshot(ctx, x.Device, x.Ref))
	}
	return errors.Join(errs...)
}
