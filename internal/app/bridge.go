package app

import (
	"cmp"
	"context"
	"crypto/sha256"
	"errors"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/backup"
	"github.com/popcan-app/popcan/internal/codes"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/signals"
	"github.com/popcan-app/popcan/internal/stats"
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
	a.Surfaces.Inbox.SetDevices(notifyActions{opened: a.ownerOpened, m: a.Fleet, hide: a.hideText, start: replyStart, keyWait: replyKeyWait, poll: replyKeyPoll})
	a.watchNotifications = b.ensure
	a.background(ctx, a.watchOff)
	a.background(ctx, a.watchCopies)
	a.wireZone(ctx)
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
	if b.a.Workspaces != nil {
		b.a.Workspaces.Forget("")
	}
	b.a.wakeFiles()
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
			b.a.wakeFiles()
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
	case deviceapi.EventAppStarted:
		if s, err := deviceapi.DecodeAppStarted(ev.Data); err == nil && b.a.Workspaces != nil {
			b.a.Workspaces.Forget(s.Target())
		}
	case deviceapi.EventAppEnded:
		if c, err := deviceapi.DecodeAppEnded(ev.Data); err == nil && b.a.Workspaces != nil && !b.a.starts.byPopcan(c.Target()) {
			b.a.starts.closed(c)
			b.a.Workspaces.Closed(ctx, c)
		}
	case deviceapi.EventFilesSaved:
		b.a.wakeFiles()
	case fleet.EventReconnected, deviceapi.EventDeviceReady, deviceapi.EventNotificationReady:
		if ev.Name == deviceapi.EventDeviceReady && b.a.Workspaces != nil {
			b.a.Workspaces.Forget("")
		}
		b.a.wakeFiles()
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
	in := inbox.Notification{App: n.Target(), AppLabel: hide(n.AppLabel), Key: n.Key, Title: hide(n.Title), Body: hide(body), Color: n.Color, Call: n.Category == "call" && n.Ongoing, Old: !fresh}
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
	b.a.Stats.Mark(stats.AppNote)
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
	opened  func(ctx context.Context, target string)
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
	if n.opened != nil {
		n.opened(ctx, pkg)
	}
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
	DataUsage(ctx context.Context) (int64, error)
	ReadData(ctx context.Context, f func(fleet.PhoneData) error) error
	Make(ctx context.Context) error
	Want(ctx context.Context) error
	EmptySnapshot(ctx context.Context, name string, peer *uint32) (devices.Snapshot, string, error)
	RoomThere(ctx context.Context, more int64) (elsewhere bool, err error)
	FreeThere(ctx context.Context) (free int64, elsewhere bool, err error)
	Replace(ctx context.Context, snap string, first func(fleet.PhoneData) error) error
	OrderRestore(ctx context.Context, snap string) error
	DeleteSnapshot(ctx context.Context, snap string) error
	Snapshots(ctx context.Context) ([]devices.Snapshot, error)
}

// phoneCopies lets the backups reach the phone's data.
type phoneCopies struct {
	m     snapshotFleet
	ready time.Duration
}

const snapshotReadyWait = 3 * time.Minute

func (s phoneCopies) Size(ctx context.Context) (int64, error) { return s.m.DataUsage(ctx) }

func (s phoneCopies) Volumes(ctx context.Context) ([]backup.PhoneVolume, error) {
	list, err := s.m.Snapshots(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]backup.PhoneVolume, 0, len(list))
	for _, x := range list {
		out = append(out, backup.PhoneVolume{Ref: x.ID, Created: x.Created, Update: fleet.UpdateCopy(x)})
	}
	return out, nil
}

// back waits for a phone the owner wants on.
func (s phoneCopies) back(ctx context.Context) error {
	if d, err := s.m.Get(ctx); err != nil || d.Desired != "running" {
		return err
	}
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

func (s phoneCopies) Read(ctx context.Context, f func(backup.PhoneData) error) error {
	if err := s.m.ReadData(ctx, func(d fleet.PhoneData) error { return f(backup.PhoneData(d)) }); err != nil {
		return err
	}
	return s.back(ctx)
}

func (s phoneCopies) RoomThere(ctx context.Context, more int64) (bool, error) {
	return s.m.RoomThere(ctx, more)
}

func (s phoneCopies) FreeThere(ctx context.Context) (int64, bool, error) { return s.m.FreeThere(ctx) }

func (s phoneCopies) Make(ctx context.Context) error { return s.m.Make(ctx) }
func (s phoneCopies) Want(ctx context.Context) error { return s.m.Want(ctx) }

func (s phoneCopies) Empty(ctx context.Context, name string, peer *uint32) (ref, volume string, err error) {
	x, volume, err := s.m.EmptySnapshot(ctx, name, peer)
	return x.ID, volume, err
}

func (s phoneCopies) Restore(ctx context.Context, ref string, first func(backup.PhoneData) error) error {
	var hand func(fleet.PhoneData) error
	if first != nil {
		hand = func(d fleet.PhoneData) error { return first(backup.PhoneData(d)) }
	}
	if err := s.m.Replace(ctx, ref, hand); err != nil {
		return err
	}
	return s.back(ctx)
}

func (s phoneCopies) OrderRestore(ctx context.Context, ref string) error {
	return s.m.OrderRestore(ctx, ref)
}

func (s phoneCopies) Drop(ctx context.Context, ref string) error {
	if err := s.m.DeleteSnapshot(ctx, ref); err != nil && !errors.Is(err, devices.ErrNotFound) {
		return err
	}
	return nil
}

func (a *App) resumeRestore(ctx context.Context) {
	if err := a.Surfaces.Own.ResumePhone(ctx); err != nil {
		a.Log.WarnContext(ctx, "the restore of the phone that the last server began is not taken up", "err", err)
	}
}

func (a *App) phoneRestored(ctx context.Context, snap string, err error) {
	if a.Surfaces.Own != nil {
		a.Surfaces.Own.RestoreEnded(ctx, snap, err)
	}
	if err == nil {
		a.Stats.Add(stats.BackupsRestored, 1)
	}
}

func (a *App) phoneComing() bool { return a.Surfaces.Own != nil && a.Surfaces.Own.Coming() }

func (a *App) phoneUpdated(ctx context.Context) { a.phoneImageThere(ctx) }

func (a *App) backupBeforeUpdate(ctx context.Context, what string) error {
	if a.Surfaces.Own == nil || !a.Settings.Bool(ctx, "backups.beforeUpdates") {
		return nil
	}
	_, err := a.Surfaces.Own.CreatePhone(ctx, what)
	return err
}
