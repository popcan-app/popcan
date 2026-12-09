package app

import (
	"context"
	"testing"

	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/store"
)

func TestBridgePostsNotificationsOnce(t *testing.T) {
	ctx := context.Background()
	a, err := Build(ctx, config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b := &bridge{a: a, watched: map[string]bool{}, seen: map[string][32]byte{}}
	d := fleet.Device{ID: "d1", Name: "Phone"}
	n := deviceapi.Notification{Key: "k1", Package: "com.example.chat", AppLabel: "Chat", Title: "Ann", Text: "Hi", Actions: []deviceapi.NotificationAction{
		{Index: 0, Title: "Mark read"},
		{Index: 1, Title: "Reply", Inputs: []deviceapi.NotificationInput{{Key: "text", FreeForm: true}}},
	}}
	b.post(ctx, d, n)
	b.post(ctx, d, n)
	items, _, err := a.Surfaces.Inbox.List(ctx, inbox.FilterAll, "", 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Title != "Ann" || !items[0].Reply || len(items[0].Actions) != 1 || items[0].Actions[0] != "Mark read" {
		t.Fatalf("%+v", items)
	}
	n.Text = "Are you there?"
	b.post(ctx, d, n)
	items, _, _ = a.Surfaces.Inbox.List(ctx, inbox.FilterAll, "", 50)
	if len(items) != 1 || items[0].Body != "Are you there?" || len(items[0].Thread) != 2 {
		t.Fatalf("updated notification not merged: %+v", items)
	}
	n.Messages = []deviceapi.NotificationMessage{{Sender: "Ann", Text: "Hi"}, {Text: "Hello"}, {Sender: "Ann", Text: "Are you there?"}}
	b.post(ctx, d, n)
	items, _, _ = a.Surfaces.Inbox.List(ctx, inbox.FilterAll, "", 50)
	if len(items) != 1 || len(items[0].Thread) != 3 || !items[0].Thread[1].Out || items[0].Thread[2].Sender != "Ann" {
		t.Fatalf("messages not carried into the thread: %+v", items)
	}
	b.post(ctx, fleet.Device{ID: "d2", Name: "Tablet"}, n)
	if items, _, _ = a.Surfaces.Inbox.List(ctx, inbox.FilterAll, "", 50); len(items) != 2 {
		t.Fatalf("the same key on another device must be its own item: %d", len(items))
	}
}
