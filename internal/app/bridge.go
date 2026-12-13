package app

import (
	"context"
	"crypto/sha256"
	"errors"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/backup"
	"github.com/popcan-app/popcan/internal/codes"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/signals"
)

var (
	errKeyGone  = errors.New("app: the notification is not on the device")
	errNoAction = errors.New("app: the notification has no such action")
)

const (
	resyncEvery   = 5 * time.Minute
	resyncFresh   = 10 * time.Minute
	replyStart    = 3 * time.Minute
	replyKeyWait  = 45 * time.Second
	replyKeyPoll  = 2 * time.Second
	removedReason = "notification.removed"
)

type bridge struct {
	a       *App
	now     func() time.Time
	mu      sync.Mutex
	watched map[string]bool
}

func (a *App) wireBridge(ctx context.Context) {
	b := &bridge{a: a, now: time.Now, watched: map[string]bool{}}
	a.Surfaces.Inbox.SetDevices(notifyActions{m: a.Fleet, start: replyStart, keyWait: replyKeyWait, poll: replyKeyPoll})
	a.Surfaces.Backups.SetDevices(snapshots{m: a.Fleet, ready: snapshotReadyWait})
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
		b.watch(ctx, d, ch, time.Tick(resyncEvery))
	}()
}

func (b *bridge) watch(ctx context.Context, d fleet.Device, ch <-chan deviceapi.Event, tick <-chan time.Time) {
	b.resync(ctx, d)
	if p := b.a.presence.Load(); p != nil {
		p.refresh(ctx, d.ID)
	}
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				return
			}
			b.event(ctx, d, ev)
		case <-tick:
			b.resync(ctx, d)
		}
	}
}

func (b *bridge) event(ctx context.Context, d fleet.Device, ev deviceapi.Event) {
	if p := b.a.presence.Load(); p != nil {
		if ev.Name == fleet.EventReconnected {
			p.refresh(ctx, d.ID)
		}
		p.event(ctx, d.ID, ev)
	}
	switch ev.Name {
	case "notification.posted":
		n, err := deviceapi.DecodeNotification(ev.Data)
		if err != nil || n.Ongoing {
			return
		}
		b.post(ctx, d, n, true)
	case removedReason:
		if key, err := deviceapi.DecodeNotificationRemoved(ev.Data); err == nil {
			b.a.Surfaces.Inbox.Removed(ctx, d.ID, key)
		}
	case fleet.EventReconnected, deviceapi.EventDeviceReady, deviceapi.EventNotificationReady:
		b.resync(ctx, d)
	}
}

func (b *bridge) resync(ctx context.Context, d fleet.Device) {
	var list []deviceapi.Notification
	err := b.a.Fleet.Do(ctx, d.ID, func(c *deviceapi.Client) error {
		var err error
		list, err = c.Notifications(ctx)
		return err
	})
	if err != nil {
		return
	}
	keys := make([]string, 0, len(list))
	for _, n := range list {
		if n.Key == "" || n.Ongoing {
			continue
		}
		keys = append(keys, n.Key)
		b.post(ctx, d, n, b.fresh(n))
	}
	b.a.Surfaces.Inbox.Resynced(ctx, d.ID, keys)
}

func (b *bridge) fresh(n deviceapi.Notification) bool {
	return n.PostTime == 0 || b.now().Sub(time.UnixMilli(n.PostTime)) < resyncFresh
}

func (b *bridge) release(id string) {
	b.mu.Lock()
	delete(b.watched, id)
	b.mu.Unlock()
}

func notificationHash(n deviceapi.Notification, body string) []byte {
	h := sha256.New()
	h.Write([]byte(n.Title + "\x00" + body))
	for _, m := range n.Messages {
		h.Write([]byte("\x00" + m.Sender + "\x00" + m.Text))
	}
	for _, a := range n.Actions {
		h.Write([]byte("\x01" + a.Title))
		if len(a.Inputs) > 0 {
			h.Write([]byte("\x02"))
		}
	}
	return h.Sum(nil)
}

// post hands a notification to the Inbox, codes and signals. fresh is false for one a resync
// found that was posted long ago: it still reaches the Inbox, but not codes and signals,
// which would take an old code or link for a new one.
func (b *bridge) post(ctx context.Context, d fleet.Device, n deviceapi.Notification, fresh bool) {
	body := n.BigText
	if body == "" {
		body = n.Text
	}
	ib := b.a.Surfaces.Inbox
	hash := notificationHash(n, body)
	if ib.Seen(ctx, d.ID, n.Key, hash) {
		ib.Present(ctx, d.ID, n.Key)
		return
	}
	b.a.Fleet.Noted(d.ID)
	if !b.a.Notify.AppNotifications(ctx) {
		ib.MarkSeen(ctx, d.ID, n.Key, hash)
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
	if _, err := ib.Notify(ctx, in); err != nil && !errors.Is(err, inbox.ErrInvalid) {
		return
	}
	ib.MarkSeen(ctx, d.ID, n.Key, hash)
	if !fresh {
		return
	}
	if b.a.Surfaces.Codes != nil {
		b.a.Surfaces.Codes.FromNotification(ctx, codes.Notification{DeviceID: d.ID, Device: d.Name, App: n.Package, AppLabel: n.AppLabel, Key: n.Key, Title: n.Title, Body: body})
	}
	if b.a.Signals != nil {
		b.a.Signals.FromNotification(ctx, signals.Notification{Device: d.ID, App: n.Package, AppLabel: n.AppLabel, Key: n.Key, Title: n.Title, Body: body})
	}
}

type notifyFleet interface {
	Get(ctx context.Context, id string) (fleet.Device, error)
	StartReady(ctx context.Context, id string, wait time.Duration) error
	Do(ctx context.Context, id string, f func(*deviceapi.Client) error) error
	Touch(id string)
	Asleep(ctx context.Context, id string) bool
}

type notifyActions struct {
	m       notifyFleet
	start   time.Duration
	keyWait time.Duration
	poll    time.Duration
}

func running(d fleet.Device) bool { return d.State == devices.Running && d.Connected && d.Ready }

func (n notifyActions) Asleep(ctx context.Context, deviceID string) bool {
	return n.m.Asleep(ctx, deviceID)
}

// live runs f on a device, starting it first when it is stopped. A notification that is not
// on a device it just started gets keyWait to show up, since apps post again after a boot;
// one that is there without the action answers ErrNoAction at once.
func (n notifyActions) live(ctx context.Context, deviceID string, f func(*deviceapi.Client) error) error {
	d, err := n.m.Get(ctx, deviceID)
	if err != nil {
		return err
	}
	n.m.Touch(deviceID)
	started := false
	if !running(d) {
		if err := n.m.StartReady(ctx, deviceID, n.start); err != nil {
			return err
		}
		started = true
	}
	deadline := time.Now().Add(n.keyWait)
	for {
		err := n.m.Do(ctx, deviceID, f)
		switch {
		case errors.Is(err, errNoAction):
			return inbox.ErrNoAction
		case !errors.Is(err, errKeyGone):
			return err
		case !started || time.Now().After(deadline):
			return inbox.ErrGone
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(n.poll):
		}
	}
}

func lookup(ctx context.Context, c *deviceapi.Client, ref string) (deviceapi.Notification, error) {
	list, err := c.Notifications(ctx)
	if err != nil {
		return deviceapi.Notification{}, err
	}
	for _, x := range list {
		if ref != "" && inbox.NotificationRef(x.Key) == ref {
			return x, nil
		}
	}
	return deviceapi.Notification{}, errKeyGone
}

func (n notifyActions) find(ctx context.Context, c *deviceapi.Client, ref string, pick func(deviceapi.NotificationAction) bool) (string, deviceapi.NotificationAction, error) {
	x, err := lookup(ctx, c, ref)
	if err != nil {
		return "", deviceapi.NotificationAction{}, err
	}
	for _, a := range x.Actions {
		if pick(a) {
			return x.Key, a, nil
		}
	}
	return "", deviceapi.NotificationAction{}, errNoAction
}

func (n notifyActions) Reply(ctx context.Context, deviceID, ref, text string) error {
	return n.live(ctx, deviceID, func(c *deviceapi.Client) error {
		key, a, err := n.find(ctx, c, ref, func(a deviceapi.NotificationAction) bool { return len(a.Inputs) > 0 })
		if err != nil {
			return err
		}
		return c.NotificationAction(ctx, key, a.Index, map[string]string{a.Inputs[0].Key: text})
	})
}

func (n notifyActions) Act(ctx context.Context, deviceID, ref, action string) error {
	return n.live(ctx, deviceID, func(c *deviceapi.Client) error {
		key, a, err := n.find(ctx, c, ref, func(a deviceapi.NotificationAction) bool { return a.Title == action })
		if err != nil {
			return err
		}
		return c.NotificationAction(ctx, key, a.Index, nil)
	})
}

func (n notifyActions) Open(ctx context.Context, deviceID, ref, pkg string) error {
	o := n
	o.keyWait = 0
	return o.live(ctx, deviceID, func(c *deviceapi.Client) error {
		if ref != "" {
			if x, err := lookup(ctx, c, ref); err == nil && c.OpenNotification(ctx, x.Key) == nil {
				return nil
			}
		}
		_, err := c.Launch(ctx, deviceapi.LaunchRequest{Package: pkg, NewTask: true})
		return err
	})
}

type snapshotFleet interface {
	List(ctx context.Context) ([]fleet.Device, error)
	Get(ctx context.Context, id string) (fleet.Device, error)
	Stop(ctx context.Context, id string) error
	Start(ctx context.Context, id string) error
	CreateSnapshot(ctx context.Context, id, name string) (devices.Snapshot, error)
	RestoreSnapshot(ctx context.Context, id, snap string) error
	DeleteSnapshot(ctx context.Context, id, snap string) error
	Hold(id string) func()
}

type snapshots struct {
	m     snapshotFleet
	ready time.Duration
}

const snapshotReadyWait = 3 * time.Minute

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
		out = append(out, backup.BackupDeviceSnapshot{Device: d.ID, Name: d.Name, Ref: snap.ID})
	}
	return out, nil
}

func (s snapshots) stopped(ctx context.Context, id string, f func() error) error {
	defer s.m.Hold(id)()
	d, err := s.m.Get(ctx, id)
	if err != nil {
		return err
	}
	wasRunning := d.State == devices.Running || d.State == devices.Starting || d.Desired == "running"
	if wasRunning {
		if err := s.m.Stop(ctx, id); err != nil {
			return err
		}
	}
	err = f()
	if wasRunning {
		bg := context.WithoutCancel(ctx)
		if serr := s.m.Start(bg, id); serr != nil {
			return errors.Join(err, serr)
		}
		err = errors.Join(err, s.connected(ctx, id))
	}
	return err
}

func (s snapshots) connected(ctx context.Context, id string) error {
	ctx, cancel := context.WithTimeout(ctx, s.ready)
	defer cancel()
	t := time.NewTicker(500 * time.Millisecond)
	defer t.Stop()
	for {
		if d, err := s.m.Get(ctx, id); err == nil && d.Connected && d.Ready && d.State == devices.Running {
			return nil
		}
		select {
		case <-ctx.Done():
			return fleet.ErrNotRunning
		case <-t.C:
		}
	}
}

func (s snapshots) SnapshotDevice(ctx context.Context, device, backupID string) (backup.BackupDeviceSnapshot, error) {
	var out backup.BackupDeviceSnapshot
	err := s.stopped(ctx, device, func() error {
		d, err := s.m.Get(ctx, device)
		if err != nil {
			return err
		}
		snap, err := s.m.CreateSnapshot(ctx, device, "backup-"+backupID)
		if err != nil {
			return err
		}
		out = backup.BackupDeviceSnapshot{Device: device, Name: d.Name, Ref: snap.ID}
		return nil
	})
	if err != nil && out.Ref != "" {
		_ = s.m.DeleteSnapshot(context.WithoutCancel(ctx), device, out.Ref)
		return backup.BackupDeviceSnapshot{}, err
	}
	return out, err
}

func (s snapshots) Restore(ctx context.Context, snaps []backup.BackupDeviceSnapshot) error {
	var errs []error
	for _, x := range snaps {
		errs = append(errs, s.stopped(ctx, x.Device, func() error { return s.m.RestoreSnapshot(ctx, x.Device, x.Ref) }))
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

func (a *App) backupBeforeUpdate(ctx context.Context, device, what string) error {
	if a.Surfaces.Backups == nil || !a.Settings.Bool(ctx, "backups.beforeUpdates") {
		return nil
	}
	_, err := a.Surfaces.Backups.CreateDevice(ctx, device, what)
	return err
}
