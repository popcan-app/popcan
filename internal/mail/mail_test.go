package mail

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/linkopen"
	"github.com/popcan-app/popcan/internal/mailbox"
	"github.com/popcan-app/popcan/internal/mailbox/imap"
	"github.com/popcan-app/popcan/internal/mailbox/mailboxtest"
	"github.com/popcan-app/popcan/internal/mailbox/smtp"
	"github.com/popcan-app/popcan/internal/secrets/memory"
	"github.com/popcan-app/popcan/internal/store"
)

var clock = time.Unix(1_800_000_000, 0)

type env struct {
	svc *Service
	sec *memory.Store
	st  *store.Store
}

func newEnv(t *testing.T, st *store.Store) env {
	if st == nil {
		var err error
		st, err = store.Open(context.Background(), ":memory:")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = st.Close() })
	}
	sec := memory.New()
	svc := New(Options{Store: st, Secrets: sec, Fetcher: imap.New(imap.Options{Timeout: 5 * time.Second}), Sender: smtp.New(smtp.Options{Timeout: 5 * time.Second}), Config: &testConfig{m: map[string]string{KeyAgentRead: ReadCodes}}, Now: func() time.Time { return clock }})
	return env{svc: svc, sec: sec, st: st}
}

const codeMail = "From: Greenleaf Market <no-reply@shop.example.com>\r\nTo: alex@example.com\r\nSubject: Your sign-in code\r\nMessage-Id: <c1@shop.example.com>\r\nDate: Fri, 04 Dec 2026 14:22:00 +0000\r\n\r\nUse 482 113 to sign in. It expires in 10 minutes.\r\n"

func TestIMAPSyncAndReply(t *testing.T) {
	e := newEnv(t, nil)
	ctx := context.Background()
	imapSrv, add := mailboxtest.IMAPServer(t, "alex", "secret")
	smtpSrv, outbox := mailboxtest.SMTPServer(t, "alex", "secret")
	add([]byte(codeMail))
	add(mailboxtest.Message(2))
	acc, err := e.svc.Create(ctx, MailAccountInput{
		Name: "Personal", Address: "Alex@Example.com",
		IMAP:     &MailServerConfig{Host: imapSrv.Host, Port: imapSrv.Port, Security: "none", Username: "alex"},
		SMTP:     &MailServerConfig{Host: smtpSrv.Host, Port: smtpSrv.Port, Security: "none", Username: "alex"},
		Password: "secret", DisplayName: "Alex Example",
	})
	if err != nil {
		t.Fatal(err)
	}
	if acc.Address != "alex@example.com" || !acc.CanSend || !acc.HasPassword || e.sec.Len() != 1 {
		t.Fatalf("account %+v, secrets %d", acc, e.sec.Len())
	}
	n, err := e.svc.SyncNow(ctx, acc.ID)
	if err != nil || n != 2 {
		t.Fatalf("sync %d %v", n, err)
	}
	if n, _ := e.svc.SyncNow(ctx, acc.ID); n != 0 {
		t.Fatalf("second sync added %d", n)
	}
	add(mailboxtest.Message(3))
	if n, _ := e.svc.SyncNow(ctx, acc.ID); n != 1 {
		t.Fatalf("incremental sync added %d", n)
	}
	list, err := e.svc.Accounts(ctx)
	if err != nil || list.Items[0].SyncedAt != clock.Unix() {
		t.Fatalf("accounts %+v %v", list, err)
	}
	codes, _ := e.svc.Messages(ctx, MailFilter{Codes: true})
	if len(codes.Items) != 1 || codes.Items[0].Code != "482 113" || codes.Items[0].From.Address != "no-reply@shop.example.com" {
		t.Fatalf("codes %+v", codes)
	}
	found, _ := e.svc.Messages(ctx, MailFilter{Q: "GREENLEAF"})
	if len(found.Items) != 1 {
		t.Fatalf("search %+v", found)
	}
	orig := codes.Items[0]

	id, err := e.svc.Send(ctx, MailSendInput{Account: acc.ID, To: []string{"no-reply@shop.example.com"}, Subject: "Re: Your sign-in code", Body: "Thanks", ReplyTo: orig.ID})
	if err != nil {
		t.Fatal(err)
	}
	if l, _ := e.svc.Messages(ctx, MailFilter{}); id == "" || len(l.Items) != 3 {
		t.Fatalf("a sent message is kept: %q %d", id, len(l.Items))
	}

	got := outbox.Received()
	if len(got) != 1 {
		t.Fatalf("outbox %d", len(got))
	}
	raw := string(got[0])
	for _, want := range []string{"In-Reply-To: <c1@shop.example.com>", "References: <c1@shop.example.com>", "Subject: Re: Your sign-in code", "Alex Example"} {
		if !strings.Contains(raw, want) {
			t.Errorf("outgoing message lacks %q:\n%s", want, raw)
		}
	}
	if r := outbox.Recipients(); len(r[0]) != 1 || r[0][0] != "no-reply@shop.example.com" {
		t.Fatalf("recipients %v", r)
	}
	if _, err := e.svc.Send(ctx, MailSendInput{Account: acc.ID, To: []string{"a@example.com\r\nBcc: x@example.net"}, Body: "x"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("crlf recipient: %v", err)
	}
	if _, err := e.svc.Send(ctx, MailSendInput{Account: acc.ID, To: []string{"reject@example.com"}, Body: "x"}); !errors.Is(err, ErrSend) {
		t.Fatalf("rejected: %v", err)
	}
	if err := e.svc.Delete(ctx, acc.ID); err != nil {
		t.Fatal(err)
	}
	if e.sec.Len() != 0 {
		t.Fatalf("secrets left: %d", e.sec.Len())
	}
	if l, _ := e.svc.Messages(ctx, MailFilter{}); len(l.Items) != 0 {
		t.Fatalf("messages left: %d", len(l.Items))
	}
}

func TestIMAPErrorsAreRecorded(t *testing.T) {
	e := newEnv(t, nil)
	ctx := context.Background()
	imapSrv, _ := mailboxtest.IMAPServer(t, "alex", "secret")
	acc, err := e.svc.Create(ctx, MailAccountInput{Name: "Old", Address: "old@example.net", IMAP: &MailServerConfig{Host: imapSrv.Host, Port: imapSrv.Port, Security: "none", Username: "alex"}, Password: "wrong"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.SyncNow(ctx, acc.ID); err != nil {
		t.Fatal(err)
	}
	if a, _ := e.svc.Account(ctx, acc.ID); a.Error != "auth" {
		t.Fatalf("error %q", a.Error)
	}
	if _, err := e.svc.Update(ctx, acc.ID, MailAccountInput{Name: "Old", Address: "old@example.net", IMAP: &MailServerConfig{Host: imapSrv.Host, Port: imapSrv.Port, Security: "none", Username: "alex"}, Password: "secret"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.SyncNow(ctx, acc.ID); err != nil {
		t.Fatal(err)
	}
	if a, _ := e.svc.Account(ctx, acc.ID); a.Error != "" || a.CanSend {
		t.Fatalf("after fix %+v", a)
	}
	if e.sec.Len() != 1 {
		t.Fatalf("password replaced, not added: %d", e.sec.Len())
	}
	if _, err := e.svc.Send(ctx, MailSendInput{Account: acc.ID, To: []string{"a@example.com"}, Body: "x"}); !errors.Is(err, ErrNoSMTP) {
		t.Fatalf("send without smtp: %v", err)
	}
}

func TestSyncDue(t *testing.T) {
	e := newEnv(t, nil)
	ctx := context.Background()
	imapSrv, add := mailboxtest.IMAPServer(t, "alex", "secret")
	add(mailboxtest.Message(1))
	acc, _ := e.svc.Create(ctx, MailAccountInput{Name: "P", Address: "p@example.com", IMAP: &MailServerConfig{Host: imapSrv.Host, Port: imapSrv.Port, Security: "none", Username: "alex"}, Password: "secret"})
	off := false
	_, _ = e.svc.Create(ctx, MailAccountInput{Name: "Off", Address: "o@example.com", IMAP: &MailServerConfig{Host: "127.0.0.1", Port: 1, Security: "none", Username: "x"}, Password: "x", Enabled: &off})
	e.svc.SyncDue(ctx, 5*time.Minute)
	if l, _ := e.svc.Messages(ctx, MailFilter{Account: acc.ID}); len(l.Items) != 1 {
		t.Fatalf("synced %d", len(l.Items))
	}
	list, _ := e.svc.Accounts(ctx)
	for _, a := range list.Items {
		if a.Name == "Off" && a.SyncedAt != 0 {
			t.Fatal("disabled account was synced")
		}
	}
}

func TestValidation(t *testing.T) {
	e := newEnv(t, nil)
	ctx := context.Background()
	srv := &MailServerConfig{Host: "imap.example.com", Port: 993, Security: "tls", Username: "u"}
	bad := []MailAccountInput{
		{Name: "", Address: "a@example.com", IMAP: srv, Password: "p"},
		{Name: "x", Address: "not-an-address", IMAP: srv, Password: "p"},
		{Name: "x", Address: "a@example.com", IMAP: srv},
		{Name: "x", Address: "a@example.com", Password: "p"},
		{Name: "x", Address: "a@example.com", IMAP: &MailServerConfig{Host: "bad host", Port: 993, Security: "tls", Username: "u"}, Password: "p"},
	}
	for i, in := range bad {
		if _, err := e.svc.Create(ctx, in); !errors.Is(err, ErrInvalid) {
			t.Errorf("case %d: %v", i, err)
		}
	}
	if e.sec.Len() != 0 {
		t.Fatalf("secrets left behind by failed creates: %d", e.sec.Len())
	}
	for i := range MaxAccounts {
		if _, err := e.svc.Create(ctx, MailAccountInput{Name: "w" + strconv.Itoa(i), Address: "a@example.com", IMAP: srv, Password: "p"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.svc.Create(ctx, MailAccountInput{Name: "one more", Address: "a@example.com", IMAP: srv, Password: "p"}); !errors.Is(err, ErrFull) {
		t.Fatalf("cap: %v", err)
	}
}

func TestTheAPIReadsAndNeverChangesMail(t *testing.T) {
	a := apitest.New(t)
	e := newEnv(t, a.Store)
	e.svc.lister = lister(func() ([]mailbox.Folder, error) { return nil, nil })
	Register(a.API, e.svc)
	a.Start()
	a.Owner()
	code, body := a.Do(http.MethodPost, "/api/v1/mail/accounts", `{"name":"Main","address":"me@example.com","imap":{"host":"imap.example.com","port":993,"security":"tls","username":"me"},"password":"hush-hush","agents":true}`)
	var acc MailAccount
	if err := json.Unmarshal([]byte(body), &acc); code != 200 || err != nil || strings.Contains(body, "hush-hush") {
		t.Fatalf("create %d %s", code, body)
	}
	receive(t, e, acc, []byte(codeMail))
	code, body = a.Do(http.MethodGet, "/api/v1/mail/messages", "")
	var list MailMessageList
	if err := json.Unmarshal([]byte(body), &list); code != 200 || err != nil || len(list.Items) != 1 {
		t.Fatalf("list %d %s", code, body)
	}
	id := list.Items[0].ID
	if c, b := a.Do(http.MethodGet, "/api/v1/mail/messages/"+id, ""); c != 200 || !strings.Contains(b, "Use 482 113 to sign in") {
		t.Fatalf("read %d %s", c, b)
	}
	for _, r := range []struct{ method, path string }{
		{http.MethodPatch, "/messages/" + id}, {http.MethodDelete, "/messages/" + id}, {http.MethodGet, "/messages/" + id + "/original"}, {http.MethodPost, "/send"},
	} {
		if c, _ := a.Do(r.method, "/api/v1/mail"+r.path, `{}`); c != 404 && c != 405 {
			t.Errorf("%s %s answered %d", r.method, r.path, c)
		}
	}
	receive(t, e, acc, []byte(linkMail))
	_, body = a.Do(http.MethodGet, "/api/v1/mail/messages?q=welcome", "")
	if err := json.Unmarshal([]byte(body), &list); err != nil || len(list.Items) != 1 {
		t.Fatal(body)
	}
	open := "/api/v1/mail/messages/" + list.Items[0].ID + "/open-link"
	if _, b := a.Do(http.MethodGet, "/api/v1/mail/messages/"+list.Items[0].ID, ""); !strings.Contains(b, `"linkSite":"shop.example"`) {
		t.Fatal(b)
	}
	if c, b := a.Do(http.MethodPost, open, ""); c != 503 || !strings.Contains(b, `"code":"phone"`) {
		t.Fatalf("no phone: %d %s", c, b)
	}
	var went []string
	var fails error
	e.svc.OnLink(func(_ context.Context, link string) error { went = append(went, link); return fails })
	if c, _ := a.Do(http.MethodPost, open, ""); c != 204 || !slices.Equal(went, []string{"https://shop.example/verify/Zq81?t=topsecret"}) {
		t.Fatalf("open %d %v", c, went)
	}
	fails = linkopen.ErrRefused
	if c, b := a.Do(http.MethodPost, open, ""); c != 409 || !strings.Contains(b, `"code":"link-refused"`) {
		t.Fatalf("refused: %d %s", c, b)
	}
	if c, _ := a.Do(http.MethodPost, "/api/v1/mail/messages/"+id+"/open-link", ""); c != 404 {
		t.Fatalf("a mail without a link: %d", c)
	}
	_, tok, _ := a.Auth.CreateAPIToken(context.Background(), "agent", []string{"mail.read", "mail.write"})
	a.Token = tok
	if c, _ := a.Do(http.MethodPost, open, ""); c != 403 || len(went) != 2 {
		t.Fatalf("a token opened a link: %d", c)
	}
	if c, _ := a.Do(http.MethodPost, "/api/v1/mail/accounts", `{"name":"x","address":"a@example.com","imap":{"host":"imap.example.com","port":993,"security":"tls","username":"me"},"password":"p"}`); c != 403 {
		t.Fatalf("token added a mailbox: %d", c)
	}
	if c, _ := a.Do(http.MethodGet, "/api/v1/mail/messages", ""); c != 200 {
		t.Fatalf("token read: %d", c)
	}
	_, tok, _ = a.Auth.CreateAPIToken(context.Background(), "other", []string{"contacts.read"})
	a.Token = tok
	if c, _ := a.Do(http.MethodGet, "/api/v1/mail/messages", ""); c != 403 {
		t.Fatalf("unscoped token read mail: %d", c)
	}
}

func TestTextIsKeptFor90Days(t *testing.T) {
	e := newEnv(t, nil)
	acc := box(t, e, "alex@example.com")
	for name, age := range map[string]time.Duration{"fresh": Keep - time.Hour, "old": Keep + time.Hour} {
		raw := "From: a@example.org\r\nTo: alex@example.com\r\nSubject: " + name + "\r\nMessage-Id: <" + name + "@example.org>\r\nDate: " + clock.Add(-2*Keep).UTC().Format(time.RFC1123Z) + "\r\n\r\nx\r\n"
		receive(t, e, acc, []byte(raw))
		exec(t, e, "UPDATE mail_messages SET created_at = ? WHERE subject = ?", clock.Add(-age).Unix(), name)
	}
	e.svc.Sweep(context.Background())
	if got := subjects(t, e); !slices.Equal(got, []string{"fresh"}) {
		t.Fatalf("kept %v", got)
	}
}
