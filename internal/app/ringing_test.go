package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/hooks"
	"github.com/popcan-app/popcan/internal/tasks"
)

func TestAnIncomingCallReachesTheInboxThoughItIsOngoing(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	a := bridgeApp(t)
	b := &bridge{a: a, now: time.Now}
	posted := func(n deviceapi.Notification) {
		data, err := json.Marshal(n)
		if err != nil {
			t.Fatal(err)
		}
		b.event(ctx, deviceapi.Event{Name: "notification.posted", Data: data})
	}
	for key, n := range map[string]deviceapi.Notification{
		"music":    {Category: "transport", Importance: 2},
		"download": {Category: "progress", Importance: 4},
		"service":  {Category: "service"},
		"in call":  {Category: "call", Importance: 3},
	} {
		n.Key, n.Package, n.Ongoing, n.Title = key, "com.example.chat", true, key
		posted(n)
	}
	if l := notifications(t, a); len(l) != 0 {
		t.Fatalf("a notification that only stays there reached the Inbox: %+v", l)
	}
	call := deviceapi.Notification{Key: "call", Package: "com.example.chat", AppLabel: "Chat", Title: "Ann", Text: "Incoming call", Category: "call", Ongoing: true, FullScreen: true, Actions: []deviceapi.NotificationAction{{Index: 0, Title: "Decline"}, {Index: 1, Title: "Answer"}}}
	posted(call)
	loud := call
	loud.Key, loud.Title, loud.FullScreen, loud.Importance = "loud", "Ben", false, 4
	posted(loud)
	l := notifications(t, a)
	if len(l) != 2 || strings.Join(l[0].Actions, " ") != "Decline Answer" || l[0].Stale || l[1].Stale {
		t.Fatalf("%+v", l)
	}
	call.Text, call.FullScreen, call.Importance = "Ongoing call", false, 2
	posted(call)
	loud.Text, loud.Importance = "Ongoing call", 2
	posted(loud)
	for _, it := range notifications(t, a) {
		if it.Body != "Incoming call" || !it.Stale {
			t.Fatalf("an answered call still waits: %+v", it)
		}
	}
}

func TestTheSameCallerAgainIsAnotherCall(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	e.set("agents.read", "all")
	ctx := t.Context()
	f := &hooks.Filter{On: hooks.Notification, App: shopApp}
	task, err := e.a.Agents.Tasks.Create(ctx, auth.Principal{Kind: "owner"}, tasks.Input{Name: "Calls", Kind: tasks.KindAgent, Enabled: true, Prompt: "Note it", Hook: f})
	if err != nil {
		t.Fatal(err)
	}
	b := &bridge{a: e.a, now: time.Now}
	at := time.Now().Add(-time.Minute).UnixMilli()
	send := func(name string, v any) {
		data, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		b.event(ctx, deviceapi.Event{Name: name, Data: data})
	}
	ring := func(after int64) {
		n := shopNotice("call", "Ann", "Incoming call")
		n.Category, n.Ongoing, n.FullScreen, n.PostTime = "call", true, true, at+after
		send("notification.posted", n)
	}
	ring(0)
	ring(1000)
	if got := e.taken(task.ID); len(got) != 1 {
		t.Fatalf("%d events for one call", len(got))
	}
	talking := shopNotice("call", "Ann", "Ongoing call")
	talking.Category, talking.Ongoing = "call", true
	send("notification.posted", talking)
	ring(2000)
	if got := e.taken(task.ID); len(got) != 2 {
		t.Fatalf("%d events after a call that was answered", len(got))
	}
	send(removedReason, map[string]string{"key": "call"})
	ring(3000)
	if got := e.taken(task.ID); len(got) != 3 {
		t.Fatalf("%d events after a call that was missed", len(got))
	}
}
