package app

import (
	"cmp"
	"context"
	"crypto/sha256"
	"errors"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/backup"
	"github.com/popcan-app/popcan/internal/codes"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/signals"
	"github.com/popcan-app/popcan/internal/textcap"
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
	watched bool
	calls   map[string]bool
	names   map[int]string
}

func (a *App) wireBridge(ctx context.Context) {
	b := &bridge{a: a, now: time.Now}
	a.Surfaces.Inbox.SetDevices(notifyActions{m: a.Fleet, hide: a.hideText, start: replyStart, keyWait: replyKeyWait, poll: replyKeyPoll})
	a.watchNotifications = b.ensure
	a.background(ctx, a.watchOff)
	a.wireZone(ctx)
	a.background(ctx, func(ctx context.Context) {
		adoptBackups(ctx, a.Surfaces.Backups.Adopt, adoptAgain, a.Log)
	})
}

// adoptAgain is when archives are looked at again that could not be read, or whose snapshots the engine did not tell.
var adoptAgain = []time.Duration{time.Minute, 10 * time.Minute, time.Hour}

func adoptBackups(ctx context.Context, adopt func(context.Context) error, again []time.Duration, log *slog.Logger) {
	for i := 0; ; i++ {
		err := adopt(ctx)
		if err == nil || ctx.Err() != nil {
			return
		}
		log.Warn("archives of backups could not all be listed", "err", err)
		if i == len(again) {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(again[i]):
		}
	}
}

func (b *bridge) ensure(ctx context.Context, _ fleet.Device) {
	b.mu.Lock()
	if b.watched {
		b.mu.Unlock()
		return
	}
	b.watched = true
	b.mu.Unlock()
	ch, stop, err := b.a.Fleet.Subscribe(ctx)
	if err != nil {
		b.release()
		return
	}
	go func() {
		defer b.release()
		defer stop()
		b.watch(ctx, ch, time.Tick(resyncEvery))
	}()
}

func (b *bridge) watch(ctx context.Context, ch <-chan deviceapi.Event, tick <-chan time.Time) {
	b.resync(ctx)
	if p := b.a.presence.Load(); p != nil {
		p.refresh(ctx)
	}
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				return
			}
			b.event(ctx, ev)
		case <-tick:
			b.resync(ctx)
		}
	}
}

func (b *bridge) event(ctx context.Context, ev deviceapi.Event) {
	if b.a.Services != nil {
		b.a.Services.Event(ev)
		b.a.GoogleAccounts.Event(ev)
	}
	if p := b.a.presence.Load(); p != nil {
		if ev.Name == fleet.EventReconnected {
			p.refresh(ctx)
		}
		p.event(ctx, ev)
	}
	switch ev.Name {
	case "notification.posted":
		n, err := deviceapi.DecodeNotification(ev.Data)
		if err != nil {
			return
		}
		b.name(ctx, &n)
		if b.a.alerts != nil && b.a.Settings.Bool(ctx, "a11y.visualAlerts") {
			b.a.alerts.notice(n)
		}
		if stays(n) {
			if n.Category == "call" {
				b.ended(ctx, n.Key)
			}
			return
		}
		if n.Category == "call" {
			if b.calls == nil {
				b.calls = map[string]bool{}
			}
			b.calls[n.Key] = true
		}
		b.post(ctx, n, true)
	case removedReason:
		if key, err := deviceapi.DecodeNotificationRemoved(ev.Data); err == nil {
			if b.a.alerts != nil {
				b.a.alerts.removed(key)
			}
			b.ended(ctx, key)
		}
	case fleet.EventReconnected, deviceapi.EventDeviceReady, deviceapi.EventNotificationReady:
		b.resync(ctx)
	}
}

// ended closes the item of a notification. A call that rings again with the same words is another call.
func (b *bridge) ended(ctx context.Context, key string) {
	b.a.Surfaces.Inbox.Removed(ctx, key)
	if b.calls[key] {
		delete(b.calls, key)
		b.a.Surfaces.Inbox.MarkSeen(ctx, key, []byte{})
	}
}

func (b *bridge) resync(ctx context.Context) {
	b.a.giveZone(ctx)
	var list []deviceapi.Notification
	err := b.a.Fleet.Do(ctx, func(c *deviceapi.Client) error {
		var err error
		list, err = c.Notifications(ctx)
		return err
	})
	if err != nil {
		return
	}
	b.names = nil
	keys := make([]string, 0, len(list))
	for _, n := range list {
		if n.Key == "" || stays(n) {
			continue
		}
		keys = append(keys, n.Key)
		b.name(ctx, &n)
		b.post(ctx, n, b.fresh(n))
	}
	b.a.Surfaces.Inbox.Resynced(ctx, keys)
}

// name puts the profile of a copy into the label of its app, which is how the owner tells the copies apart everywhere.
func (b *bridge) name(ctx context.Context, n *deviceapi.Notification) {
	if n.User == 0 {
		return
	}
	if _, ok := b.names[n.User]; !ok {
		if b.names == nil {
			b.names = map[int]string{}
		}
		b.names[n.User] = cmp.Or(b.a.profileNamed(ctx, n.User), "profile "+strconv.Itoa(n.User))
	}
	n.AppLabel = textcap.Line(cmp.Or(n.AppLabel, n.Package), 120) + " (" + b.names[n.User] + ")"
}

// stays is an ongoing notification that asks nothing, as of music or a download. Apps mark a ringing call as ongoing
// too; once it is answered it neither opens a screen nor pops up.
func stays(n deviceapi.Notification) bool {
	return n.Ongoing && (n.Category != "call" || !n.FullScreen && n.Importance < importantAt)
}

func (b *bridge) fresh(n deviceapi.Notification) bool {
	return n.PostTime == 0 || b.now().Sub(time.UnixMilli(n.PostTime)) < resyncFresh
}

func (b *bridge) release() {
	b.mu.Lock()
	b.watched = false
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

func (b *bridge) post(ctx context.Context, n deviceapi.Notification, fresh bool) {
	body := n.BigText
	if body == "" {
		body = n.Text
	}
	ib := b.a.Surfaces.Inbox
	hash := notificationHash(n, body)
	if ib.Seen(ctx, n.Key, hash) {
		ib.Present(ctx, n.Key)
		return
	}
	if !b.a.Notify.AppNotifications(ctx) {
		ib.MarkSeen(ctx, n.Key, hash)
		if fresh {
			b.a.hookNotification(ctx, n, body, false)
		}
		return
	}
	hide := b.a.hideText
	in := inbox.Notification{App: n.Target(), AppLabel: hide(n.AppLabel), Key: n.Key, Title: hide(n.Title), Body: hide(body), Color: n.Color}
	for _, m := range n.Messages {
		in.Thread = append(in.Thread, inbox.InboxMessage{Out: m.Sender == "", Sender: hide(m.Sender), Text: hide(m.Text)})
	}
	for _, a := range n.Actions {
		if len(a.Inputs) > 0 {
			in.Reply = true
			continue
		}
		in.Actions = append(in.Actions, hide(a.Title))
	}
	if _, err := ib.Notify(ctx, in); err != nil && !errors.Is(err, inbox.ErrInvalid) {
		return
	}
	ib.MarkSeen(ctx, n.Key, hash)
	if !fresh {
		return
	}
	if b.a.Surfaces.Codes != nil {
		b.a.Surfaces.Codes.FromNotification(ctx, codes.Notification{App: n.Target(), AppLabel: n.AppLabel, Key: n.Key, Title: n.Title, Body: body})
	}
	if b.a.Signals != nil && !slices.Contains(b.a.keptApps(ctx), n.Package) {
		b.a.Signals.FromNotification(ctx, signals.Notification{App: n.Target(), AppLabel: n.AppLabel, Key: n.Key, Title: n.Title, Body: body})
	}
	b.a.hookNotification(ctx, n, body, true)
}

type notifyFleet interface {
	Get(ctx context.Context) (fleet.Device, error)
	WaitReady(ctx context.Context, wait time.Duration) error
	Do(ctx context.Context, f func(*deviceapi.Client) error) error
	Touch()
	Off(ctx context.Context) bool
}

type notifyActions struct {
	m       notifyFleet
	hide    func(string) string
	start   time.Duration
	keyWait time.Duration
	poll    time.Duration
}

func running(d fleet.Device) bool { return d.State == devices.Running && d.Connected && d.Ready }

func (n notifyActions) Off(ctx context.Context) bool {
	return n.m.Off(ctx)
}

func (n notifyActions) live(ctx context.Context, f func(*deviceapi.Client) error) error {
	d, err := n.m.Get(ctx)
	if err != nil {
		return err
	}
	n.m.Touch()
	started := false
	if !running(d) {
		if err := n.m.WaitReady(ctx, n.start); err != nil {
			if errors.Is(err, fleet.ErrOff) {
				return inbox.ErrOff
			}
			return err
		}
		started = true
	}
	deadline := time.Now().Add(n.keyWait)
	for {
		err := n.m.Do(ctx, f)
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

func (n notifyActions) find(ctx context.Context, c *deviceapi.Client, ref string, pick func(deviceapi.NotificationAction) bool) (deviceapi.Notification, deviceapi.NotificationAction, error) {
	x, err := lookup(ctx, c, ref)
	if err != nil {
		return x, deviceapi.NotificationAction{}, err
	}
	for _, a := range x.Actions {
		if pick(a) {
			return x, a, nil
		}
	}
	return x, deviceapi.NotificationAction{}, errNoAction
}

func (n notifyActions) Reply(ctx context.Context, ref, text string) error {
	return n.live(ctx, func(c *deviceapi.Client) error {
		x, a, err := n.find(ctx, c, ref, func(a deviceapi.NotificationAction) bool { return len(a.Inputs) > 0 })
		if err != nil {
			return err
		}
		return c.NotificationAction(ctx, x.Key, x.User, a.Index, map[string]string{a.Inputs[0].Key: text})
	})
}

func (n notifyActions) Act(ctx context.Context, ref, action string) error {
	return n.live(ctx, func(c *deviceapi.Client) error {
		x, a, err := n.find(ctx, c, ref, func(a deviceapi.NotificationAction) bool {
			return len(a.Inputs) == 0 && (a.Title == action || n.hide != nil && n.hide(a.Title) == action)
		})
		if err != nil {
			return err
		}
		return c.NotificationAction(ctx, x.Key, x.User, a.Index, nil)
	})
}

func (n notifyActions) Open(ctx context.Context, ref, pkg string) error {
	o := n
	o.keyWait = 0
	return o.live(ctx, func(c *deviceapi.Client) error {
		if ref != "" {
			if x, err := lookup(ctx, c, ref); err == nil && c.OpenNotification(ctx, x.Key, x.User) == nil {
				return nil
			}
		}
		app, user, ok := deviceapi.ParseAppTarget(pkg)
		if !ok {
			return deviceapi.ErrInvalid
		}
		_, err := c.Launch(ctx, deviceapi.LaunchRequest{Package: app, User: user, NewTask: true})
		return err
	})
}

type snapshotFleet interface {
	Get(ctx context.Context) (fleet.Device, error)
	Room(ctx context.Context) error
	Paused(ctx context.Context, kind fleet.WorkKind, f func() error) error
	CreateSnapshot(ctx context.Context, name string) (devices.Snapshot, error)
	RestoreSnapshot(ctx context.Context, snap string) error
	OrderRestore(ctx context.Context, snap string) error
	DeleteSnapshot(ctx context.Context, snap string) error
	Snapshots(ctx context.Context) ([]devices.Snapshot, error)
}

type snapshots struct {
	m     snapshotFleet
	ready time.Duration
	log   *slog.Logger
}

const snapshotReadyWait = 3 * time.Minute

func snapshotOf(backupID string) string { return "backup-" + backupID }

func (s snapshots) Taken(ctx context.Context, backupID string) ([]string, error) {
	list, err := s.m.Snapshots(ctx)
	if err != nil {
		return nil, err
	}
	var refs []string
	for _, x := range list {
		if x.Name == snapshotOf(backupID) {
			refs = append(refs, x.ID)
		}
	}
	return refs, nil
}

// Copies answers nil while a copy is made: the engine lists it before it is whole.
func (s snapshots) Copies(ctx context.Context) ([]backup.PhoneCopy, error) {
	if d, err := s.m.Get(ctx); err == nil && d.Work != nil {
		return nil, nil
	}
	list, err := s.m.Snapshots(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]backup.PhoneCopy, 0, len(list))
	for _, x := range list {
		out = append(out, copyOf(x))
	}
	return out, nil
}

func (s snapshots) stopped(ctx context.Context, kind fleet.WorkKind, f func() error) error {
	if err := s.m.Paused(ctx, kind, f); err != nil {
		return err
	}
	return s.back(ctx)
}

// back waits for a phone the owner wants on.
func (s snapshots) back(ctx context.Context) error {
	if d, err := s.m.Get(ctx); err != nil || d.Desired != "running" {
		return err
	}
	return s.connected(ctx)
}

func (s snapshots) connected(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, s.ready)
	defer cancel()
	t := time.NewTicker(500 * time.Millisecond)
	defer t.Stop()
	for {
		if d, err := s.m.Get(ctx); err == nil && d.Connected && d.Ready && d.State == devices.Running {
			return nil
		}
		select {
		case <-ctx.Done():
			return fleet.ErrNotRunning
		case <-t.C:
		}
	}
}

func (s snapshots) SnapshotPhone(ctx context.Context, backupID string) (backup.BackupDeviceSnapshot, error) {
	var out backup.BackupDeviceSnapshot
	if err := s.m.Room(ctx); err != nil {
		return out, err
	}
	err := s.stopped(ctx, fleet.WorkCopy, func() error {
		d, err := s.m.Get(ctx)
		if err != nil {
			return err
		}
		snap, err := s.m.CreateSnapshot(ctx, snapshotOf(backupID))
		if err != nil {
			return err
		}
		out = backup.BackupDeviceSnapshot{Device: d.ID, Name: d.Name, Ref: snap.ID, Size: snap.Size}
		return nil
	})
	if err != nil && out.Ref != "" {
		s.log.WarnContext(ctx, "the phone is copied but not back yet", "backup", backupID, "err", err)
		if !errors.Is(err, fleet.ErrNotRunning) {
			err = errors.Join(fleet.ErrNotRunning, err)
		}
	}
	return out, err
}

func (s snapshots) Restore(ctx context.Context, snaps []backup.BackupDeviceSnapshot) error {
	var errs []error
	for _, x := range snaps {
		err := s.m.RestoreSnapshot(ctx, x.Ref)
		if err == nil {
			err = s.back(ctx)
		}
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func (s snapshots) OrderRestore(ctx context.Context, snap backup.BackupDeviceSnapshot) error {
	return s.m.OrderRestore(ctx, snap.Ref)
}

func (s snapshots) Drop(ctx context.Context, snaps []backup.BackupDeviceSnapshot) error {
	var errs []error
	for _, x := range snaps {
		errs = append(errs, s.m.DeleteSnapshot(ctx, x.Ref))
	}
	return errors.Join(errs...)
}

func (a *App) keepsCopy(ctx context.Context, snap string) bool {
	return a.Surfaces.Backups != nil && a.Surfaces.Backups.KeepsCopy(ctx, snap)
}

func (a *App) resumeRestore(ctx context.Context) {
	if err := a.Surfaces.Backups.Resume(ctx); err != nil {
		a.Log.WarnContext(ctx, "the restore of the phone that the last server began is not taken up", "err", err)
	}
}

func (a *App) phoneRestored(ctx context.Context, snap string, err error) {
	if a.Surfaces.Backups != nil {
		a.Surfaces.Backups.RestoreEnded(ctx, snap, err)
	}
}

func (a *App) phoneCopied(ctx context.Context, s devices.Snapshot) {
	if a.Surfaces.Backups == nil {
		return
	}
	if err := a.Surfaces.Backups.AddCopy(ctx, copyOf(s)); err != nil {
		a.Log.WarnContext(ctx, "the copy of the phone's update is not listed yet", "err", err)
	}
}

func copyOf(x devices.Snapshot) backup.PhoneCopy {
	c := backup.PhoneCopy{Ref: x.ID, Name: x.Name, Created: x.Created, Size: x.Size, Update: fleet.UpdateCopy(x)}
	if id, ok := strings.CutPrefix(x.Name, snapshotOf("")); ok {
		c.Backup = id
	}
	return c
}

func (a *App) phoneUpdated(ctx context.Context) {
	a.phoneImageThere(ctx)
	if a.Surfaces.Backups == nil {
		return
	}
	if err := a.Surfaces.Backups.AdoptCopies(ctx); err != nil {
		a.Log.WarnContext(ctx, "the copy of the phone's update is not listed yet", "err", err)
	}
}

func (a *App) backupBeforeUpdate(ctx context.Context, what string) error {
	if a.Surfaces.Backups == nil || !a.Settings.Bool(ctx, "backups.beforeUpdates") {
		return nil
	}
	_, err := a.Surfaces.Backups.CreatePhone(ctx, what)
	return err
}
