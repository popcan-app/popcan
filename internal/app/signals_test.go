package app

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/mail"
	"github.com/popcan-app/popcan/internal/mailbox/mailboxtest"
	"github.com/popcan-app/popcan/internal/signals"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/work"
)

func TestMailCodeReachesTheWaitingWorkWithoutPush(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a, err := Build(ctx, config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	srv, add := mailboxtest.IMAPServer(t, "alex", "secret")
	acc, err := a.Surfaces.Mail.Create(ctx, mail.MailAccountInput{
		Name: "P", Address: "alex@example.com", Agents: new(true),
		IMAP: &mail.MailServerConfig{Host: srv.Host, Port: srv.Port, Security: "none", Username: "alex"}, Password: "secret",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Surfaces.Mail.SyncNow(ctx, acc.ID); err != nil {
		t.Fatal(err)
	}
	_ = a.Store.Q.MailAccountSetError(ctx, db.MailAccountSetErrorParams{SyncedAt: time.Now().Add(-time.Minute).Unix(), ID: acc.ID})
	w, err := a.Works.Begin(work.KindMCP, "token:t1", "t", 0)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Works.End(w)
	if err := a.Works.Acquire(ctx, w, work.Need{Keys: []string{"account:" + acc.ID}}, time.Second); err != nil {
		t.Fatal(err)
	}
	add([]byte("From: Greenleaf <no-reply@greenleaf.example>\r\nTo: alex@example.com\r\nSubject: Your code\r\nMessage-Id: <otp1@greenleaf.example>\r\n\r\nYour Greenleaf code is 739204\r\n"))
	start := time.Now()
	s, err := a.Signals.Wait(ctx, w.ID, a.codeAccess(ctx, true, nil), signals.Query{Channel: signals.ChannelMail}, 15*time.Second)
	if err != nil || s.Code != "739204" || s.Match.Score != 1 {
		t.Fatalf("%+v %v", s, err)
	}
	if d := time.Since(start); d > 15*time.Second {
		t.Fatalf("took %s", d)
	}
}

func TestNotificationCodesBecomeSignals(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a, err := Build(ctx, config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	w, _ := a.Works.Begin(work.KindChat, "agent:x", "chat", 0)
	defer a.Works.End(w)
	b := &bridge{a: a, now: time.Now}
	b.post(ctx, deviceapi.Notification{Key: "k1", Package: "com.example.bank", AppLabel: "Bank", Title: "Bank", Text: "Your sign-in code is 381 204"}, true)
	if _, err := a.Signals.Wait(ctx, w.ID, a.codeAccess(ctx, true, nil), signals.Query{App: "com.example.bank"}, 0); err == nil {
		t.Fatal("a work that holds nothing got the code")
	}
	l, err := a.Signals.List(ctx, w.ID, a.codeAccess(ctx, true, nil))
	if n, _ := a.Store.Q.SignalCount(ctx); err != nil || len(l) != 0 || n != 1 {
		t.Fatalf("%+v %v %d", l, err, n)
	}
}

func TestCodeAccessFollowsTheOwnersSettings(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a, err := Build(ctx, config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	can := func(s string) bool { return s == "inbox.read" }
	newPostBox(t, a, nil)
	if acc := a.codeAccess(ctx, false, can); !acc.Mail || len(acc.Mailboxes) != 1 {
		t.Fatalf("a mailbox agents may see: %+v", acc)
	}
	if _, err := a.Surfaces.Mail.ShowAgents(ctx, mail.SeeNone, nil); err != nil {
		t.Fatal(err)
	}
	if acc := a.codeAccess(ctx, false, can); acc.Mail || !acc.SMS {
		t.Fatalf("no mailbox for agents: %+v", acc)
	}
	if _, err := a.Surfaces.Mail.ShowAgents(ctx, mail.SeeEvery, nil); err != nil {
		t.Fatal(err)
	}
	if acc := a.codeAccess(ctx, false, can); !acc.Mail || !acc.SMS || !acc.Notifications {
		t.Fatalf("codes on by default: %+v", acc)
	}
	if acc := a.codeAccess(ctx, false, nil); acc.Notifications {
		t.Fatal("notifications without inbox.read")
	}
	if s := a.agentSettings(ctx).Scopes; !slices.Contains(s, "codes.read") {
		t.Fatal("built-in agent lacks codes.read")
	}
	if err := a.Settings.Set(ctx, agentpolicy.KeyRead, agentpolicy.ReadNothing); err != nil {
		t.Fatal(err)
	}
	if acc := a.codeAccess(ctx, false, can); acc.Mail || acc.SMS || acc.Notifications {
		t.Fatalf("codes off: %+v", acc)
	}
	if s := a.agentSettings(ctx).Scopes; slices.Contains(s, "codes.read") {
		t.Fatal("built-in agent has codes.read while codes are off")
	}
}
