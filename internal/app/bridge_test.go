package app

import (
	"context"
	"errors"
	"testing"
	"time"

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
	b := &bridge{a: a, watched: map[string]bool{}}
	d := fleet.Device{ID: "d1", Name: "Phone"}
	n := deviceapi.Notification{Key: "k1", Package: "com.example.chat", AppLabel: "Chat", Title: "Ann", Text: "Hi", Actions: []deviceapi.NotificationAction{
		{Index: 0, Title: "Mark read"},
		{Index: 1, Title: "Reply", Inputs: []deviceapi.NotificationInput{{Key: "text", FreeForm: true}}},
	}}
	b.post(ctx, d, n)
	b.post(ctx, d, n)
	items := notifications(t, a)
	if len(items) != 1 || items[0].Title != "Ann" || !items[0].Reply || len(items[0].Actions) != 1 || items[0].Actions[0] != "Mark read" {
		t.Fatalf("%+v", items)
	}
	n.Text = "Are you there?"
	b.post(ctx, d, n)
	items = notifications(t, a)
	if len(items) != 1 || items[0].Body != "Are you there?" || len(items[0].Thread) != 2 {
		t.Fatalf("updated notification not merged: %+v", items)
	}
	n.Messages = []deviceapi.NotificationMessage{{Sender: "Ann", Text: "Hi"}, {Text: "Hello"}, {Sender: "Ann", Text: "Are you there?"}}
	b.post(ctx, d, n)
	items = notifications(t, a)
	if len(items) != 1 || len(items[0].Thread) != 3 || !items[0].Thread[1].Out || items[0].Thread[2].Sender != "Ann" {
		t.Fatalf("messages not carried into the thread: %+v", items)
	}
	b.post(ctx, fleet.Device{ID: "d2", Name: "Tablet"}, n)
	if items = notifications(t, a); len(items) != 2 {
		t.Fatalf("the same key on another device must be its own item: %d", len(items))
	}
}

func TestBridgeDedupSurvivesRestart(t *testing.T) {
	ctx := context.Background()
	a := bridgeApp(t)
	d := fleet.Device{ID: "d1", Name: "Phone"}
	n := deviceapi.Notification{Key: "k1", Package: "com.example.bank", AppLabel: "Bank", Title: "Payment", Text: "12.00 paid"}
	(&bridge{a: a, watched: map[string]bool{}}).post(ctx, d, n)
	items := notifications(t, a)
	if len(items) != 1 {
		t.Fatalf("%+v", items)
	}
	if err := a.Surfaces.Inbox.MarkDone(ctx, items[0].ID); err != nil {
		t.Fatal(err)
	}
	restarted := &bridge{a: a, watched: map[string]bool{}}
	restarted.post(ctx, d, n)
	if items := notifications(t, a); len(items) != 0 {
		t.Fatalf("a restart brought a done notification back: %+v", items)
	}
	n.Text = "13.00 paid"
	restarted.post(ctx, d, n)
	if items := notifications(t, a); len(items) != 1 || items[0].Body != "13.00 paid" {
		t.Fatalf("new content must still arrive: %+v", items)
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
	b := &bridge{a: a, watched: map[string]bool{}}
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
