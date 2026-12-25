package mail

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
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
		Name: "Personal", Address: "Alex@Example.com", Kind: KindIMAP,
		IMAP:     &MailServerConfig{Host: imapSrv.Host, Port: imapSrv.Port, Security: "none", Username: "alex"},
		SMTP:     &MailServerConfig{Host: smtpSrv.Host, Port: smtpSrv.Port, Security: "none", Username: "alex"},
		Password: "secret", DisplayName: "Alex Example", Signature: "Alex",
	})
	if err != nil {
		t.Fatal(err)
	}
	if acc.Address != "alex@example.com" || !acc.CanSend || !acc.HasPassword || acc.Hook != nil || e.sec.Len() != 1 {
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
	if err != nil || list.Unread != 3 || list.Codes != 1 || list.Items[0].Unread != 3 || list.Items[0].SyncedAt != clock.Unix() {
		t.Fatalf("accounts %+v %v", list, err)
	}
	codes, _ := e.svc.Messages(ctx, MailFilter{Folder: FolderInbox, Codes: true})
	if len(codes.Items) != 1 || codes.Items[0].Code != "482 113" || codes.Items[0].From.Address != "no-reply@shop.example.com" {
		t.Fatalf("codes %+v", codes)
	}
	found, _ := e.svc.Messages(ctx, MailFilter{Q: "GREENLEAF"})
	if len(found.Items) != 1 {
		t.Fatalf("search %+v", found)
	}
	orig := codes.Items[0]
	if _, err := e.svc.Patch(ctx, orig.ID, MailMessagePatch{Unread: new(false)}); err != nil {
		t.Fatal(err)
	}
	sent, err := e.svc.Send(ctx, MailSendInput{Account: acc.ID, To: []string{"no-reply@shop.example.com"}, Subject: "Re: Your sign-in code", Body: "Thanks", ReplyTo: orig.ID})
	if err != nil {
		t.Fatal(err)
	}
	if sent.Folder != FolderSent || sent.InReplyTo != "c1@shop.example.com" || len(sent.References) != 1 || sent.Unread {
		t.Fatalf("sent %+v", sent)
	}
	got := outbox.Received()
	if len(got) != 1 {
		t.Fatalf("outbox %d", len(got))
	}
	raw := string(got[0])
	for _, want := range []string{"In-Reply-To: <c1@shop.example.com>", "References: <c1@shop.example.com>", "Subject: Re: Your sign-in code", "Alex Example", "--=20\r\nAlex"} {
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
	acc, err := e.svc.Create(ctx, MailAccountInput{Name: "Old", Address: "old@example.net", Kind: KindIMAP, IMAP: &MailServerConfig{Host: imapSrv.Host, Port: imapSrv.Port, Security: "none", Username: "alex"}, Password: "wrong"})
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
	acc, _ := e.svc.Create(ctx, MailAccountInput{Name: "P", Address: "p@example.com", Kind: KindIMAP, IMAP: &MailServerConfig{Host: imapSrv.Host, Port: imapSrv.Port, Security: "none", Username: "alex"}, Password: "secret"})
	off := false
	_, _ = e.svc.Create(ctx, MailAccountInput{Name: "Off", Address: "o@example.com", Kind: KindIMAP, IMAP: &MailServerConfig{Host: "127.0.0.1", Port: 1, Security: "none", Username: "x"}, Password: "x", Enabled: &off})
	e.svc.SyncDue(ctx, 5*time.Minute)
	if a, _ := e.svc.Account(ctx, acc.ID); a.Unread != 1 {
		t.Fatalf("unread %d", a.Unread)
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
		{Name: "", Address: "a@example.com", Kind: KindIMAP, IMAP: srv, Password: "p"},
		{Name: "x", Address: "not-an-address", Kind: KindIMAP, IMAP: srv, Password: "p"},
		{Name: "x", Address: "a@example.com", Kind: KindIMAP, IMAP: srv},
		{Name: "x", Address: "a@example.com", Kind: KindIMAP, Password: "p"},
		{Name: "x", Address: "a@example.com", Kind: KindIMAP, IMAP: &MailServerConfig{Host: "bad host", Port: 993, Security: "tls", Username: "u"}, Password: "p"},
		{Name: "x", Address: "a@example.com", Kind: KindWebhook, HookProvider: "carrier-pigeon"},
		{Name: "x", Address: "a@example.com", Kind: KindWebhook, HookProvider: "mailgun"},
		{Name: "x", Address: "a@example.com", Kind: "pop3"},
		{Name: "x", Address: "a@example.com", Kind: KindWebhook, HookProvider: "raw", SMTP: &MailServerConfig{Host: "smtp.example.com", Port: 587, Security: "starttls", Username: "u"}},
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
		if _, err := e.svc.Create(ctx, MailAccountInput{Name: "w" + strconv.Itoa(i), Address: "a@example.com", Kind: KindWebhook, HookProvider: "raw"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.svc.Create(ctx, MailAccountInput{Name: "one more", Address: "a@example.com", Kind: KindWebhook, HookProvider: "raw"}); !errors.Is(err, ErrFull) {
		t.Fatalf("cap: %v", err)
	}
}

func mailgunForm(key string, ts int64, fields url.Values) string {
	tsS := strconv.FormatInt(ts, 10)
	m := hmac.New(sha256.New, []byte(key))
	m.Write([]byte(tsS + "tok"))
	fields.Set("timestamp", tsS)
	fields.Set("token", "tok")
	fields.Set("signature", hex.EncodeToString(m.Sum(nil)))
	return fields.Encode()
}

func post(t *testing.T, e *apitest.Env, path, ct, body string) int {
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, e.Server.URL+path, strings.NewReader(body))
	req.Header.Set("Content-Type", ct)
	res, err := e.Server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	return res.StatusCode
}

func TestWebhooksAndAPI(t *testing.T) {
	a := apitest.New(t)
	e := newEnv(t, a.Store)
	Register(a.API, e.svc)
	a.Start()
	a.Owner()
	code, body := a.Do(http.MethodPost, "/api/v1/mail/accounts", `{"name":"Aliases","address":"alias@example.com","kind":"webhook","hookProvider":"mailgun","signingKey":"mg-key"}`)
	if code != 200 {
		t.Fatalf("create %d %s", code, body)
	}
	if strings.Contains(body, "mg-key") {
		t.Fatal("signing key echoed")
	}
	var mg MailAccount
	_ = json.Unmarshal([]byte(body), &mg)
	_, body = a.Do(http.MethodPost, "/api/v1/mail/accounts", `{"name":"Worker","address":"me@example.com","kind":"webhook","hookProvider":"raw"}`)
	var raw MailAccount
	_ = json.Unmarshal([]byte(body), &raw)
	if mg.Hook == nil || raw.Hook == nil || len(mg.Hook.Path) < len(HookPath)+40 || !mg.Hook.HasKey {
		t.Fatalf("hooks %+v %+v", mg.Hook, raw.Hook)
	}
	form := url.Values{"from": {"Shop <no-reply@shop.example.com>"}, "subject": {"Your code"}, "body-plain": {"Your code is 739204"}, "message-headers": {`[["Message-Id","<mg1@shop.example.com>"]]`}}
	good := mailgunForm("mg-key", clock.Unix(), form)
	if c := post(t, a, mg.Hook.Path, "application/x-www-form-urlencoded", good); c != 200 {
		t.Fatalf("mailgun %d", c)
	}
	if c := post(t, a, mg.Hook.Path, "application/x-www-form-urlencoded", good); c != 200 {
		t.Fatalf("mailgun replay %d", c)
	}
	attacks := map[string]struct {
		path, ct, body string
		want           int
	}{
		"forged signature": {mg.Hook.Path, "application/x-www-form-urlencoded", mailgunForm("other", clock.Unix(), url.Values{"from": {"x@example.net"}}), 401},
		"expired":          {mg.Hook.Path, "application/x-www-form-urlencoded", mailgunForm("mg-key", clock.Unix()-3600, url.Values{"from": {"x@example.net"}}), 401},
		"unknown hook":     {HookPath + "nope", "message/rfc822", codeMail, 404},
		"empty raw":        {raw.Hook.Path, "message/rfc822", " ", 406},
		"oversize":         {raw.Hook.Path, "message/rfc822", strings.Repeat("a", maxHookBody+1), 413},
	}
	for name, at := range attacks {
		if c := post(t, a, at.path, at.ct, at.body); c != at.want {
			t.Errorf("%s: %d, want %d", name, c, at.want)
		}
	}
	if c := post(t, a, raw.Hook.Path, "message/rfc822", codeMail); c != 200 {
		t.Fatalf("raw %d", c)
	}
	code, body = a.Do(http.MethodGet, "/api/v1/mail/messages", "")
	var list MailMessageList
	_ = json.Unmarshal([]byte(body), &list)
	if code != 200 || len(list.Items) != 2 {
		t.Fatalf("list %d %s", code, body)
	}
	id := list.Items[0].ID
	if c, b := a.Do(http.MethodGet, "/api/v1/mail/messages/"+id+"/original", ""); c != 200 || !strings.Contains(b, "Message-Id:") {
		t.Fatalf("original %d", c)
	}
	if c, b := a.Do(http.MethodPatch, "/api/v1/mail/messages/"+id, `{"folder":"archive","unread":false}`); c != 200 || !strings.Contains(b, `"folder":"archive"`) {
		t.Fatalf("patch %d %s", c, b)
	}
	if c, _ := a.Do(http.MethodPatch, "/api/v1/mail/messages/"+id, `{"folder":"sent"}`); c != 422 {
		t.Fatalf("move to sent %d", c)
	}
	if c, b := a.Do(http.MethodDelete, "/api/v1/mail/messages/"+id, ""); c != 200 || !strings.Contains(b, `"deleted":false`) {
		t.Fatalf("trash %d %s", c, b)
	}
	if c, b := a.Do(http.MethodDelete, "/api/v1/mail/messages/"+id, ""); c != 200 || !strings.Contains(b, `"deleted":true`) {
		t.Fatalf("delete %d %s", c, b)
	}
	if c, _ := a.Do(http.MethodGet, "/api/v1/mail/messages?folder=all", ""); c != 200 {
		t.Fatalf("all folders %d", c)
	}
	if c, _ := a.Do(http.MethodPost, "/api/v1/mail/send", `{"account":"`+raw.ID+`","to":["a@example.com"],"subject":"x","body":"y"}`); c != 409 {
		t.Fatalf("send without smtp %d", c)
	}
	_, tok, _ := a.Auth.CreateAPIToken(context.Background(), "agent", []string{"mail.read", "mail.write"})
	a.Token = tok
	if c, _ := a.Do(http.MethodPost, "/api/v1/mail/send", `{"account":"`+raw.ID+`","to":["a@example.com"],"subject":"x","body":"y"}`); c != 403 {
		t.Fatalf("token sent mail: %d", c)
	}
	if c, _ := a.Do(http.MethodPost, "/api/v1/mail/accounts", `{"name":"x","address":"a@example.com","kind":"webhook","hookProvider":"raw"}`); c != 403 {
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
