package app

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/codes"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/store"
)

func bridgeApp(t *testing.T) *App {
	t.Helper()
	a, err := Build(context.Background(), config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	return a
}

func notifications(t *testing.T, a *App) []inbox.InboxItem {
	t.Helper()
	items, _, err := a.Surfaces.Inbox.List(context.Background(), inbox.FilterAll, "", 50)
	if err != nil {
		t.Fatal(err)
	}
	return items
}

func TestBridgePostsNotificationsOnce(t *testing.T) {
	ctx := context.Background()
	a := bridgeApp(t)
	b := &bridge{a: a, now: time.Now, watched: map[string]bool{}}
	d := fleet.Device{ID: "d1", Name: "Phone"}
	n := deviceapi.Notification{Key: "k1", Package: "com.example.chat", AppLabel: "Chat", Title: "Ann", Text: "Hi", Actions: []deviceapi.NotificationAction{
		{Index: 0, Title: "Mark read"},
		{Index: 1, Title: "Reply", Inputs: []deviceapi.NotificationInput{{Key: "text", FreeForm: true}}},
	}}
	b.post(ctx, d, n, true)
	b.post(ctx, d, n, true)
	items := notifications(t, a)
	if len(items) != 1 || items[0].Title != "Ann" || !items[0].Reply || len(items[0].Actions) != 1 || items[0].Actions[0] != "Mark read" {
		t.Fatalf("%+v", items)
	}
	n.Text = "Are you there?"
	b.post(ctx, d, n, true)
	items = notifications(t, a)
	if len(items) != 1 || items[0].Body != "Are you there?" || len(items[0].Thread) != 2 {
		t.Fatalf("updated notification not merged: %+v", items)
	}
	n.Messages = []deviceapi.NotificationMessage{{Sender: "Ann", Text: "Hi"}, {Text: "Hello"}, {Sender: "Ann", Text: "Are you there?"}}
	b.post(ctx, d, n, true)
	items = notifications(t, a)
	if len(items) != 1 || len(items[0].Thread) != 3 || !items[0].Thread[1].Out || items[0].Thread[2].Sender != "Ann" {
		t.Fatalf("messages not carried into the thread: %+v", items)
	}
	b.post(ctx, fleet.Device{ID: "d2", Name: "Tablet"}, n, true)
	if items = notifications(t, a); len(items) != 2 {
		t.Fatalf("the same key on another device must be its own item: %d", len(items))
	}
}

func TestBridgeDedupSurvivesRestart(t *testing.T) {
	ctx := context.Background()
	a := bridgeApp(t)
	d := fleet.Device{ID: "d1", Name: "Phone"}
	n := deviceapi.Notification{Key: "k1", Package: "com.example.bank", AppLabel: "Bank", Title: "Payment", Text: "12.00 paid"}
	(&bridge{a: a, now: time.Now, watched: map[string]bool{}}).post(ctx, d, n, true)
	items := notifications(t, a)
	if len(items) != 1 {
		t.Fatalf("%+v", items)
	}
	if err := a.Surfaces.Inbox.MarkDone(ctx, items[0].ID); err != nil {
		t.Fatal(err)
	}
	restarted := &bridge{a: a, now: time.Now, watched: map[string]bool{}}
	restarted.post(ctx, d, n, true)
	if items := notifications(t, a); len(items) != 0 {
		t.Fatalf("a restart brought a done notification back: %+v", items)
	}
	n.Text = "13.00 paid"
	restarted.post(ctx, d, n, true)
	if items := notifications(t, a); len(items) != 1 || items[0].Body != "13.00 paid" {
		t.Fatalf("new content must still arrive: %+v", items)
	}
}

func TestBridgeRetriesAFailedPost(t *testing.T) {
	ctx := context.Background()
	a := bridgeApp(t)
	b := &bridge{a: a, now: time.Now, watched: map[string]bool{}}
	d := fleet.Device{ID: "d1", Name: "Phone"}
	n := deviceapi.Notification{Key: "k1", Package: "com.example.bank", AppLabel: "Bank", Title: "Bank", Text: "Your sign-in code is 381 204"}
	if _, err := a.Store.DB.ExecContext(ctx, `CREATE TRIGGER inbox_busy BEFORE INSERT ON inbox_items BEGIN SELECT RAISE(ABORT, 'busy'); END`); err != nil {
		t.Fatal(err)
	}
	b.post(ctx, d, n, true)
	if items := notifications(t, a); len(items) != 0 {
		t.Fatalf("%+v", items)
	}
	if l, _ := a.Surfaces.Codes.List(ctx, codes.Access{Allowed: true}); len(l.Items) != 0 {
		t.Fatalf("a code from a notification the Inbox did not keep: %+v", l)
	}
	if _, err := a.Store.DB.ExecContext(ctx, `DROP TRIGGER inbox_busy`); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		b.post(ctx, d, n, true)
	}
	if items := notifications(t, a); len(items) != 1 {
		t.Fatalf("the failed notification must arrive once on the next try: %+v", items)
	}
	if l, _ := a.Surfaces.Codes.List(ctx, codes.Access{Allowed: true}); len(l.Items) != 1 {
		t.Fatalf("codes %+v", l)
	}
}

func TestBridgeKeepsDoneWithoutSeenRecords(t *testing.T) {
	ctx := context.Background()
	a := bridgeApp(t)
	b := &bridge{a: a, now: time.Now, watched: map[string]bool{}}
	d := fleet.Device{ID: "d1", Name: "Phone"}
	n := deviceapi.Notification{Key: "k1", Package: "com.example.bank", AppLabel: "Bank", Title: "Payment", Text: "12.00 paid"}
	b.post(ctx, d, n, true)
	items := notifications(t, a)
	if len(items) != 1 {
		t.Fatalf("%+v", items)
	}
	if err := a.Surfaces.Inbox.MarkDone(ctx, items[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Store.DB.ExecContext(ctx, `DELETE FROM notification_seen`); err != nil {
		t.Fatal(err)
	}
	b.post(ctx, d, n, true)
	if items := notifications(t, a); len(items) != 0 {
		t.Fatalf("a done notification came back once its dedup record was gone: %+v", items)
	}
}

func TestBridgeFreshness(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	b := &bridge{now: func() time.Time { return now }}
	for _, tc := range []struct {
		name string
		at   int64
		want bool
	}{
		{"no post time", 0, true},
		{"just posted", now.Add(-time.Minute).UnixMilli(), true},
		{"older than the codes window", now.Add(-resyncFresh).UnixMilli(), false},
		{"days old", now.Add(-72 * time.Hour).UnixMilli(), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := b.fresh(deviceapi.Notification{PostTime: tc.at}); got != tc.want {
				t.Fatalf("got %v", got)
			}
		})
	}
}

func TestBridgeResyncSkipsOldCodes(t *testing.T) {
	ctx := t.Context()
	a := bridgeApp(t)
	f := withFakeFleet(t, a, func() deviceapitest.State {
		st := deviceapitest.Default()
		st.Notifications = []deviceapi.Notification{
			{Key: "old", Package: "com.example.bank", AppLabel: "Bank", Title: "Bank", Text: "Your sign-in code is 111 222", PostTime: time.Now().Add(-time.Hour).UnixMilli()},
			{Key: "new", Package: "com.example.shop", AppLabel: "Shop", Title: "Shop", Text: "Your sign-in code is 333 444", PostTime: time.Now().UnixMilli()},
		}
		return st
	})
	if err := f.m.StartReady(ctx, f.d.ID, 10*time.Second); err != nil {
		t.Fatal(err)
	}
	b := &bridge{a: a, now: time.Now, watched: map[string]bool{}}
	b.resync(ctx, f.d)
	if items := notifications(t, a); len(items) != 2 {
		t.Fatalf("both reach the Inbox: %+v", items)
	}
	l, err := a.Surfaces.Codes.List(ctx, codes.Access{Allowed: true})
	if err != nil || len(l.Items) != 1 || l.Items[0].Code != "333 444" {
		t.Fatalf("only the fresh code counts: %+v %v", l, err)
	}
}

func TestBridgeLongAndSpacedKeys(t *testing.T) {
	long := "0|com.example.chat|7|" + strings.Repeat("tag", 100) + "|10071"
	for _, key := range []string{long, "0|com.example.chat|7|a  tag\twith spaces|10071"} {
		t.Run(key[:30], func(t *testing.T) {
			ctx := t.Context()
			a := bridgeApp(t)
			f := withFakeFleet(t, a, func() deviceapitest.State {
				st := deviceapitest.Default()
				st.Notifications = []deviceapi.Notification{{
					Key: key, Package: "com.example.chat", AppLabel: "Chat", Title: "Ann", Text: "Hi",
					Actions: []deviceapi.NotificationAction{{Index: 0, Title: "Like"}, {Index: 1, Title: "Reply", Inputs: []deviceapi.NotificationInput{{Key: "text", FreeForm: true}}}},
				}}
				return st
			})
			if err := f.m.StartReady(ctx, f.d.ID, 10*time.Second); err != nil {
				t.Fatal(err)
			}
			a.Surfaces.Inbox.SetDevices(notifyActions{m: f.m, start: 10 * time.Second, keyWait: time.Second, poll: 20 * time.Millisecond})
			b := &bridge{a: a, now: time.Now, watched: map[string]bool{}}
			for range 3 {
				b.resync(ctx, f.d)
			}
			items := notifications(t, a)
			if len(items) != 1 || items[0].Stale {
				t.Fatalf("a notification still on the device: %+v", items)
			}
			if err := a.Surfaces.Inbox.Reply(ctx, items[0].ID, "hello"); err != nil {
				t.Fatalf("reply: %v", err)
			}
			if err := a.Surfaces.Inbox.Act(ctx, items[0].ID, "Like"); err != nil {
				t.Fatalf("act: %v", err)
			}
			b.event(ctx, f.d, deviceapi.Event{Name: removedReason, Data: []byte(`{"key":` + strconv.Quote(key) + `,"reason":1}`)})
			if items := notifications(t, a); len(items) != 1 || !items[0].Stale {
				t.Fatalf("removed: %+v", items)
			}
			b.resync(ctx, f.d)
			if items := notifications(t, a); len(items) != 1 || items[0].Stale {
				t.Fatalf("shown again: %+v", items)
			}
		})
	}
}

func TestActionGoneKeepsTheItem(t *testing.T) {
	ctx := t.Context()
	a := bridgeApp(t)
	f := withFakeFleet(t, a, nil)
	if err := f.m.StartReady(ctx, f.d.ID, 10*time.Second); err != nil {
		t.Fatal(err)
	}
	n := notifyActions{m: f.m, start: 10 * time.Second, keyWait: time.Minute, poll: 20 * time.Millisecond}
	start := time.Now()
	if err := n.Act(ctx, f.d.ID, "0|com.example.notes|1|null|10071", "Snooze"); !errors.Is(err, inbox.ErrNoAction) {
		t.Fatalf("got %v", err)
	}
	if time.Since(start) > 10*time.Second {
		t.Fatal("waited for a key that is there")
	}
}

type fakeFleet struct {
	m *fleet.Manager
	p *fake.Provider
	d fleet.Device
}

func withFakeFleet(t *testing.T, a *App, st func() deviceapitest.State) fakeFleet {
	t.Helper()
	ctx := context.Background()
	p := fake.New(time.Now)
	if st != nil {
		p.SetInitial(st)
	}
	m := fleet.New(fleet.Options{Provider: p, Queries: a.Store.Q, Now: time.Now})
	t.Cleanup(func() { _ = m.Close(); _ = p.Close() })
	d, err := m.Create(ctx, fleet.CreateInput{Name: "Phone", Kind: devices.Phone})
	if err != nil {
		t.Fatal(err)
	}
	a.Fleet = m
	return fakeFleet{m: m, p: p, d: d}
}

func noNotifications() deviceapitest.State {
	st := deviceapitest.Default()
	st.Notifications = nil
	return st
}

func note(key, title string) deviceapi.Notification {
	return deviceapi.Notification{Key: key, Package: "com.example.chat", AppLabel: "Chat", Title: title, Text: "text of " + title}
}

func TestBridgeResyncAfterLostEvents(t *testing.T) {
	ctx := t.Context()
	a := bridgeApp(t)
	f := withFakeFleet(t, a, noNotifications)
	if err := f.m.StartReady(ctx, f.d.ID, 10*time.Second); err != nil {
		t.Fatal(err)
	}
	events := make(chan deviceapi.Event)
	done := make(chan struct{})
	b := &bridge{a: a, now: time.Now, watched: map[string]bool{}}
	go func() {
		defer close(done)
		b.watch(ctx, f.d, events, nil)
	}()
	f.p.Device(f.d.ID).Update(func(st *deviceapitest.State) {
		st.Notifications = append(st.Notifications, note("k1", "Ann"), note("k2", "Bob"), note("k3", "Cy"))
	})
	events <- deviceapi.Event{Name: fleet.EventReconnected}
	events <- deviceapi.Event{Name: deviceapi.EventDeviceReady}
	events <- deviceapi.Event{Name: deviceapi.EventNotificationReady}
	events <- deviceapi.Event{Name: "ping"}
	items := notifications(t, a)
	if len(items) != 3 {
		t.Fatalf("want the three notifications posted while events were lost once each, got %+v", items)
	}
	f.p.Device(f.d.ID).Update(func(st *deviceapitest.State) { st.Notifications = st.Notifications[:2] })
	events <- deviceapi.Event{Name: fleet.EventReconnected}
	events <- deviceapi.Event{Name: "ping"}
	stale := map[string]bool{}
	for _, it := range notifications(t, a) {
		stale[it.Title] = it.Stale
	}
	if len(stale) != 3 || stale["Ann"] || stale["Bob"] || !stale["Cy"] {
		t.Fatalf("only the notification gone from the device is stale: %v", stale)
	}
	f.p.Device(f.d.ID).Update(func(st *deviceapitest.State) { st.Notifications = st.Notifications[1:] })
	events <- deviceapi.Event{Name: "notification.removed", Data: []byte(`{"key":"k1","reason":1}`)}
	events <- deviceapi.Event{Name: "ping"}
	for _, it := range notifications(t, a) {
		if it.Title == "Ann" && !it.Stale {
			t.Fatal("a removed notification is not marked stale")
		}
	}
	f.p.Device(f.d.ID).Update(func(st *deviceapitest.State) {
		st.Notifications = append(st.Notifications, note("k3", "Cy"))
	})
	events <- deviceapi.Event{Name: deviceapi.EventNotificationReady}
	events <- deviceapi.Event{Name: "ping"}
	stale = map[string]bool{}
	for _, it := range notifications(t, a) {
		stale[it.Title] = it.Stale
	}
	if len(stale) != 3 || !stale["Ann"] || stale["Bob"] || stale["Cy"] {
		t.Fatalf("removed and shown again: %v", stale)
	}
	close(events)
	<-done
}

func TestReplyStartsTheDevice(t *testing.T) {
	const key = "0|com.example.notes|1|null|10071"
	for _, tc := range []struct {
		name    string
		state   func() deviceapitest.State
		repost  bool
		running bool
		want    error
	}{
		{"stopped device with the notification", nil, false, false, nil},
		{"running device", nil, false, true, nil},
		{"app posts it again after the boot", noNotifications, true, false, nil},
		{"notification gone after the boot", noNotifications, false, false, inbox.ErrGone},
		{"gone on a running device", noNotifications, false, true, inbox.ErrGone},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			a := bridgeApp(t)
			f := withFakeFleet(t, a, tc.state)
			if tc.running {
				if err := f.m.StartReady(ctx, f.d.ID, 10*time.Second); err != nil {
					t.Fatal(err)
				}
			}
			n := notifyActions{m: f.m, start: 10 * time.Second, keyWait: 2 * time.Second, poll: 20 * time.Millisecond}
			if n.Asleep(ctx, f.d.ID) == tc.running {
				t.Fatalf("asleep must follow the device state")
			}
			if tc.repost {
				go func() {
					for f.p.Device(f.d.ID) == nil {
						time.Sleep(5 * time.Millisecond)
					}
					f.p.Device(f.d.ID).Update(func(st *deviceapitest.State) {
						st.Notifications = deviceapitest.Default().Notifications
					})
				}()
			}
			err := n.Reply(ctx, f.d.ID, key, "on my way")
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v want %v", err, tc.want)
			}
			if d, _ := f.m.Get(ctx, f.d.ID); d.State != devices.Running {
				t.Fatalf("device %s", d.State)
			}
		})
	}
}

func TestOpenGoneNotificationLaunchesTheApp(t *testing.T) {
	ctx := context.Background()
	a := bridgeApp(t)
	f := withFakeFleet(t, a, noNotifications)
	n := notifyActions{m: f.m, start: 10 * time.Second, keyWait: time.Second, poll: 20 * time.Millisecond}
	if err := n.Open(ctx, f.d.ID, "0|com.example.notes|1|null|10071", "com.example.notes"); err != nil {
		t.Fatal(err)
	}
	launched := false
	for _, c := range f.p.Device(f.d.ID).Calls() {
		launched = launched || c == "display.launch"
	}
	if !launched {
		t.Fatalf("app not launched: %v", f.p.Device(f.d.ID).Calls())
	}
}
