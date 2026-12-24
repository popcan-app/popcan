package mail

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/mailbox"
	"github.com/popcan-app/popcan/internal/mailbox/mailboxtest"
	"github.com/popcan-app/popcan/internal/store/db"
)

type lister func() ([]mailbox.Folder, error)

func (l lister) Folders(context.Context, mailbox.Server) ([]mailbox.Folder, error) { return l() }

func TestOnlyInboxAndJunkAreRead(t *testing.T) {
	e := newFull(t, nil, nil)
	ctx := context.Background()
	srv, add := mailboxtest.IMAPServerFolders(t, "alex", "secret")
	for i, f := range []string{"INBOX", "Sent", "Spam", "Work"} {
		add(f, mailboxtest.Message(i+1))
	}
	acc := imapAccount(t, env{svc: e.svc, st: e.st}, srv)
	if n, err := e.svc.SyncNow(ctx, acc.ID); err != nil || n != 2 {
		t.Fatalf("synced %d %v", n, err)
	}
	if a, _ := e.svc.Account(ctx, acc.ID); !slices.Equal(a.Folders, []string{"INBOX", "Spam"}) {
		t.Fatalf("%v", a.Folders)
	}
	if _, err := e.svc.Create(ctx, MailAccountInput{Name: "W", Address: "w@example.com", Kind: KindIMAP, Password: "secret", IMAP: &MailServerConfig{Host: srv.Host, Port: srv.Port, Security: "none", Username: "alex", Folder: "Work"}}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("another folder: %v", err)
	}
}

func TestJunkIsLookedForOnceADay(t *testing.T) {
	e := newEnv(t, nil)
	ctx := context.Background()
	was := clock
	t.Cleanup(func() { clock = was })
	acc := imapAccount(t, e, mailbox.Server{Host: "imap.example.com", Port: 993})
	e.svc.fetcher = fetcherFunc(func(string, mailbox.Cursor) ([]mailbox.Fetched, mailbox.Cursor, error) {
		return nil, mailbox.Cursor{UIDValidity: 1}, nil
	})
	asked, list, fail := 0, []mailbox.Folder{{Name: "Inbox", Role: mailbox.RoleInbox}}, error(nil)
	e.svc.lister = lister(func() ([]mailbox.Folder, error) { asked++; return list, fail })
	step := func(d time.Duration, wantAsked int, want ...string) {
		t.Helper()
		clock = clock.Add(d)
		if _, err := e.svc.SyncNow(ctx, acc.ID); err != nil {
			t.Fatal(err)
		}
		a, _ := e.svc.Account(ctx, acc.ID)
		if asked != wantAsked || !slices.Equal(a.Folders, want) {
			t.Fatalf("asked %d, folders %v", asked, a.Folders)
		}
	}
	fail = mailbox.ErrConnect
	step(0, 1, "INBOX")
	fail = nil
	step(time.Minute, 2, "INBOX")
	step(time.Minute, 2, "INBOX")
	list = append(list, mailbox.Folder{Name: "Junk", Role: mailbox.RoleJunk}, mailbox.Folder{Name: "Spam", Role: mailbox.RoleJunk})
	step(junkEvery, 3, "INBOX", "Junk")
	step(2*junkEvery, 3, "INBOX", "Junk")
	exec(t, e, `UPDATE mail_folders SET missing = 1 WHERE folder = 'Junk'`)
	list = list[2:]
	step(junkEvery, 4, "INBOX", "Spam")
}

const (
	linkMail    = "From: Shop <no-reply@shop.example>\r\nTo: alex@example.com\r\nSubject: Welcome\r\nMessage-Id: <l1@shop.example>\r\n\r\nYour code is 739 204.\r\nOr open https://shop.example/verify/Zq81?t=topsecret to go on.\r\n"
	receiptMail = "From: Shop <no-reply@shop.example>\r\nTo: alex@example.com\r\nSubject: Your order 48291\r\nMessage-Id: <r1@shop.example>\r\n\r\nReceipt: 1299 EUR in total. Log in at shop.example/orders/hiddenpath to see it.\r\n"
	otherMail   = "From: Ann <ann@example.org>\r\nTo: alex@example.com\r\nSubject: Lunch\r\nMessage-Id: <o1@example.org>\r\n\r\nLunch at noon?\r\n"
)

func TestAgentsReadMailWithoutCodesAndAddresses(t *testing.T) {
	e := newFull(t, nil, map[string]string{KeyAgentRead: ReadAll})
	ctx := context.Background()
	acc := imapAccount(t, env{svc: e.svc, st: e.st}, mailbox.Server{Host: "imap.example.com", Port: 993})
	r, err := e.st.Q.MailAccountGet(ctx, acc.ID)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	for name, raw := range map[string]string{"link": linkMail, "receipt": receiptMail, "other": otherMail} {
		if ids[name], err = e.svc.ingest(ctx, r, []byte(raw), "imap", FolderInbox, false); err != nil {
			t.Fatal(err)
		}
	}
	m, err := e.svc.MessageAs(ctx, ids["link"])
	if err != nil || m.Code != "" || m.Body != "Your code is <code 6>.\nOr open https://shop.example/… to go on." {
		t.Fatalf("%q %q %v", m.Code, m.Body, err)
	}
	if m, err = e.svc.MessageAs(ctx, ids["receipt"]); err != nil || m.Subject != "Your order 48291" || m.Body != "Receipt: 1299 EUR in total. Log in at shop.example/… to see it." {
		t.Fatalf("%q %q %v", m.Subject, m.Body, err)
	}
	l, err := e.svc.MessagesAs(ctx, MailFilter{})
	if err != nil || len(l.Items) != 3 {
		t.Fatal(l, err)
	}
	for _, i := range l.Items {
		for _, secret := range []string{"739", "topsecret", "Zq81", "hiddenpath"} {
			if i.Code != "" || strings.Contains(i.Subject+i.Preview, secret) {
				t.Errorf("listed %+v", i)
			}
		}
	}
	for q, want := range map[string]int{"739 204": 0, "739": 0, "topsecret": 0, "t=t": 0, "zq81": 0, "hiddenpath": 0, "shop.example/…": 2, "48291": 1, "noon": 1} {
		if l, err := e.svc.MessagesAs(ctx, MailFilter{Q: q}); err != nil || len(l.Items) != want {
			t.Errorf("an agent looking for %q found %d %v", q, len(l.Items), err)
		}
	}
	if l, _ := e.svc.Messages(ctx, MailFilter{Q: "topsecret"}); len(l.Items) != 1 {
		t.Fatal("the owner finds everything")
	}
	if own, _ := e.svc.Message(ctx, ids["link"]); own.Code != "739 204" || !strings.Contains(own.Body, "topsecret") {
		t.Fatalf("the owner reads everything: %+v", own)
	}
	if _, err := e.svc.OriginalFor(ctx, ids["link"], view{agent: true, read: ReadAll}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("an original holds every address: %v", err)
	}
}

func TestWaitForAMail(t *testing.T) {
	e := newFull(t, nil, map[string]string{KeyAgentRead: ReadAll})
	ctx := context.Background()
	acc := imapAccount(t, env{svc: e.svc, st: e.st}, mailbox.Server{Host: "imap.example.com", Port: 993})
	r, _ := e.st.Q.MailAccountGet(ctx, acc.ID)
	put := func(raw string) {
		if _, err := e.svc.ingest(ctx, r, []byte(raw), "imap", FolderInbox, false); err != nil {
			t.Error(err)
		}
	}
	put(otherMail)
	exec(t, env{st: e.st}, `UPDATE mail_messages SET created_at = created_at - 60`)
	if l, err := e.svc.WaitAs(ctx, MailFilter{}, 0); err != nil || len(l.Items) != 0 {
		t.Fatalf("mail from before: %+v %v", l, err)
	}
	if l, err := e.svc.WaitAs(ctx, MailFilter{Since: e.svc.now().Add(-time.Hour)}, 0); err != nil || len(l.Items) != 1 {
		t.Fatalf("%+v %v", l, err)
	}
	got := make(chan MailMessageList, 1)
	go func() {
		l, err := e.svc.WaitAs(ctx, MailFilter{Q: "order"}, time.Minute)
		if err != nil {
			t.Error(err)
		}
		got <- l
	}()
	put(linkMail)
	put(receiptMail)
	if l := <-got; len(l.Items) != 1 || l.Items[0].Subject != "Your order 48291" {
		t.Fatalf("%+v", l)
	}
	e.cfg.set(KeyAgentRead, ReadNothing)
	if _, err := e.svc.WaitAs(ctx, MailFilter{}, time.Minute); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
}

func TestJunkStaysOffOnAnotherServer(t *testing.T) {
	e := newEnv(t, nil)
	ctx := context.Background()
	acc := imapAccount(t, e, mailbox.Server{Host: "imap.example.com", Port: 993})
	for was, want := range map[int64]int64{junkOff: junkOff, 1700000000: 0} {
		if err := e.st.Q.MailAccountSetJunk(ctx, db.MailAccountSetJunkParams{JunkAt: was, ID: acc.ID}); err != nil {
			t.Fatal(err)
		}
		if err := e.st.Q.MailAccountResetSync(ctx, acc.ID); err != nil {
			t.Fatal(err)
		}
		if r, err := e.st.Q.MailAccountGet(ctx, acc.ID); err != nil || r.JunkAt != want {
			t.Fatalf("%d became %d %v", was, r.JunkAt, err)
		}
	}
}
