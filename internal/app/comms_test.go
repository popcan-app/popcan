package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/codes"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/mail"
	"github.com/popcan-app/popcan/internal/store"
)

func TestBridgeCollectsCodes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a, err := Build(ctx, config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b := &bridge{a: a, now: time.Now}
	b.post(ctx, deviceapi.Notification{Key: "k1", Package: "com.example.bank", AppLabel: "Bank", Title: "Bank", Text: "Your sign-in code is 381 204"}, true)
	b.post(ctx, deviceapi.Notification{Key: "k2", Package: "com.example.chat", AppLabel: "Chat", Title: "Ann", Text: "Lunch at 12?"}, true)
	l, err := a.Surfaces.Codes.List(ctx, codes.Access{Allowed: true})
	if err != nil || len(l.Items) != 1 || l.Items[0].Code != "381 204" || l.Items[0].App != "com.example.bank" {
		t.Fatalf("codes %+v %v", l, err)
	}
}

func TestMailApprovalsReachInbox(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a, err := Build(ctx, config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	id, err := a.approveMail(ctx, mail.Approval{Ref: "mo_1", Sender: "Claude", Title: "Send mail to a@example.com", Body: "b", Details: "d"})
	if err != nil || !strings.HasPrefix(id, "inb_") {
		t.Fatalf("approval %q %v", id, err)
	}
	items, _, _ := a.Surfaces.Inbox.List(ctx, inbox.FilterAll, "", 50)
	if len(items) != 1 || items[0].Status != inbox.StatusPending || items[0].Sender != "Claude" {
		t.Fatalf("inbox %+v", items)
	}
}
