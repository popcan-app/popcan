package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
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
