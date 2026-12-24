package mail

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/askform"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/mailbox"
	"github.com/popcan-app/popcan/internal/mailbox/imap"
	"github.com/popcan-app/popcan/internal/mailbox/mailboxtest"
	"github.com/popcan-app/popcan/internal/mailbox/smtp"
	"github.com/popcan-app/popcan/internal/mailparse"
	"github.com/popcan-app/popcan/internal/secrets/memory"
	"github.com/popcan-app/popcan/internal/sendlimits"
	"github.com/popcan-app/popcan/internal/store"
)

type testConfig struct {
	mu sync.Mutex
	m  map[string]string
}

func (c *testConfig) Get(_ context.Context, k string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.m[k]
}

func (c *testConfig) set(k, v string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.m[k] = v
}

type fakeImages struct {
	body []byte
	err  error
	urls []string
}

func (f *fakeImages) Image(_ context.Context, u string) ([]byte, error) {
	f.urls = append(f.urls, u)
	return f.body, f.err
}

type approvals struct {
	mu   sync.Mutex
	asks []Approval
}

func (a *approvals) approve(_ context.Context, r Approval) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.asks = append(a.asks, r)
	return "inb_" + r.Ref, nil
}

type fullEnv struct {
	env
	cfg  *testConfig
	imgs *fakeImages
	apr  *approvals
}

func newFull(t *testing.T, st *store.Store, cfg map[string]string) fullEnv {
	t.Helper()
	if st == nil {
		var err error
		st, err = store.Open(context.Background(), ":memory:")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = st.Close() })
	}
	if cfg == nil {
		cfg = map[string]string{}
	}
	c := &testConfig{m: cfg}
	imgs := &fakeImages{}
	apr := &approvals{}
	sec := memory.New()
	f := imap.New(imap.Options{Timeout: 5 * time.Second, IdleEvery: 2 * time.Second})
	svc := New(Options{
		Store: st, Secrets: sec, Fetcher: f, Lister: f, Watcher: f, Sender: smtp.New(smtp.Options{Timeout: 5 * time.Second}),
		Images: imgs, Config: c, Approve: apr.approve, Now: func() time.Time { return clock },
	})
	return fullEnv{svc: svc, sec: sec, st: st, cfg: c, imgs: imgs, apr: apr}
}

func mailTo(id, from, to, subject, body string) []byte {
	return []byte("From: " + from + "\r\nTo: " + to + "\r\nSubject: " + subject + "\r\nMessage-Id: <" + id + ">\r\nDate: Fri, 04 Dec 2026 14:22:00 +0000\r\n\r\n" + body + "\r\n")
}

func hookAccount(t *testing.T, e fullEnv, address string) MailAccount {
	t.Helper()
	a, err := e.svc.Create(context.Background(), MailAccountInput{Name: address, Address: address, Kind: KindWebhook, HookProvider: "raw"})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func receive(t *testing.T, e fullEnv, a MailAccount, raw []byte) bool {
	t.Helper()
	ok, err := e.svc.Receive(context.Background(), strings.TrimPrefix(a.Hook.Path, HookPath), hookOf(raw))
	if err != nil {
		t.Fatal(err)
	}
	return ok
}

var aliasRe = regexp.MustCompile(`^greenleaf\.[a-z0-9]{4}@alias\.example$`)

func TestAliasesRouteLeaksAndBlocks(t *testing.T) {
	e := newFull(t, nil, map[string]string{KeyAliasDomains: "Alias.Example, bad domain"})
	ctx := context.Background()
	inbox := hookAccount(t, e, "inbox@example.com")
	other := hookAccount(t, e, "other@example.com")
	e.cfg.set(KeyAliasMailbox, other.ID)
	al, err := e.svc.CreateAlias(ctx, MailAliasInput{Site: "Greenleaf Market", Note: "groceries"})
	if err != nil {
		t.Fatal(err)
	}
	if !aliasRe.MatchString(al.Address) || al.CreatorKind != "owner" || !al.Enabled || al.SiteDomain != "" {
		t.Fatalf("alias %+v", al)
	}
	if _, err := e.svc.CreateAlias(ctx, MailAliasInput{Domain: "elsewhere.example"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("foreign domain: %v", err)
	}
	if !receive(t, e, inbox, mailTo("a1@shop.example.com", "Shop <no-reply@shop.example.com>", al.Address, "Welcome", "hello")) {
		t.Fatal("first alias mail not stored")
	}
	tagged, _ := e.svc.Messages(ctx, MailFilter{Alias: al.ID})
	if len(tagged.Items) != 1 || tagged.Items[0].Account != other.ID || tagged.Items[0].Leak {
		t.Fatalf("tagged %+v", tagged.Items)
	}
	got, _ := e.svc.Alias(ctx, al.ID)
	if got.Mails != 1 || got.SiteDomain != "example.com" || got.Last != clock.Unix() {
		t.Fatalf("alias after first mail %+v", got)
	}
	receive(t, e, inbox, mailTo("a2@track.example.com", "t@track.example.com", al.Address, "Order shipped", "same site"))
	receive(t, e, inbox, mailTo("a3@deals.example.org", "promo@deals.example.org", "x@example.net, "+strings.ToUpper(al.Address), "You won a prize", "click"))
	leaky, _ := e.svc.Messages(ctx, MailFilter{Alias: al.ID})
	leakID := ""
	for _, m := range leaky.Items {
		if m.Leak != (m.Subject == "You won a prize") {
			t.Fatalf("leak flag on %q", m.Subject)
		}
		if m.Leak {
			leakID = m.ID
		}
	}
	if len(leaky.Items) != 3 || leakID == "" {
		t.Fatalf("leak flags %+v", leaky.Items)
	}
	m, _ := e.svc.Message(ctx, leakID)
	if m.AliasInfo == nil || m.AliasInfo.Leaks != 1 || m.AliasInfo.Site != "Greenleaf Market" {
		t.Fatalf("alias info %+v", m.AliasInfo)
	}
	list, _ := e.svc.Aliases(ctx)
	if list.Total != 1 || list.Forwarded != 3 || list.Leaked != 1 || strings.Join(list.Domains, ",") != "alias.example" || list.Naming != "site" || !list.PerSignup || list.Leaks != "ask" || list.Mailbox != other.ID {
		t.Fatalf("list %+v", list)
	}
	if _, err := e.svc.Block(ctx, "@Deals.Example.org"); err != nil {
		t.Fatal(err)
	}
	receive(t, e, inbox, mailTo("a4@deals.example.org", "spam@deals.example.org", al.Address, "Again", "x"))
	trash, _ := e.svc.Messages(ctx, MailFilter{Folder: FolderTrash})
	if len(trash.Items) != 1 || trash.Items[0].Subject != "Again" {
		t.Fatalf("blocked sender not trashed: %+v", trash.Items)
	}
	receive(t, e, inbox, mailTo("b1@deals.example.org", "spam@deals.example.org", "inbox@example.com", "Direct", "x"))
	if trash, _ = e.svc.Messages(ctx, MailFilter{Folder: FolderTrash}); len(trash.Items) != 2 {
		t.Fatalf("blocked sender to a mailbox not trashed: %d", len(trash.Items))
	}
	if _, err := e.svc.PatchAlias(ctx, al.ID, MailAliasPatch{Enabled: new(false), Note: new("old shop")}); err != nil {
		t.Fatal(err)
	}
	if receive(t, e, inbox, mailTo("a5@shop.example.com", "no-reply@shop.example.com", al.Address, "Dropped", "x")) {
		t.Fatal("mail to a disabled alias stored")
	}
	if all, _ := e.svc.Messages(ctx, MailFilter{Q: "dropped"}); len(all.Items) != 0 {
		t.Fatal("dropped mail listed")
	}
	list, _ = e.svc.Aliases(ctx)
	if list.BlockedWeek != 3 || list.Items[0].Blocked != 2 || list.Items[0].Note != "old shop" {
		t.Fatalf("blocked counts %+v", list)
	}
	senders, _ := e.svc.AliasSenders(ctx, al.ID)
	if len(senders) != 4 {
		t.Fatalf("senders %+v", senders)
	}
	bl, _ := e.svc.Blocked(ctx)
	if len(bl) != 1 || bl[0].Sender != "@deals.example.org" || bl[0].Hits != 2 {
		t.Fatalf("blocked %+v", bl)
	}
	for _, bad := range []string{"", "not an address", "@", "a@b@c", "@-bad-.example", "<a@example.com>"} {
		if _, err := e.svc.Block(ctx, bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("block %q: %v", bad, err)
		}
	}
	if err := e.svc.Unblock(ctx, "deals.example.org"); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.DeleteAlias(ctx, al.ID); err != nil || errors.Is(e.svc.DeleteAlias(ctx, al.ID), nil) {
		t.Fatalf("delete %v", err)
	}
}

func TestDuplicateDeliveryCountsOnce(t *testing.T) {
	e := newFull(t, nil, map[string]string{KeyAliasDomains: "alias.example"})
	ctx := context.Background()
	inbox := hookAccount(t, e, "inbox@example.com")
	al, err := e.svc.CreateAlias(ctx, MailAliasInput{Site: "Greenleaf Market"})
	if err != nil {
		t.Fatal(err)
	}
	twice := func(raw []byte) {
		t.Helper()
		receive(t, e, inbox, raw)
		if receive(t, e, inbox, raw) {
			t.Fatal("duplicate stored")
		}
	}
	twice(mailTo("d1@shop.example.com", "no-reply@shop.example.com", al.Address, "Welcome", "x"))
	twice(mailTo("d2@deals.example.org", "promo@deals.example.org", al.Address, "Prize", "x"))
	if _, err := e.svc.Block(ctx, "spam@example.net"); err != nil {
		t.Fatal(err)
	}
	twice(mailTo("d3@example.net", "spam@example.net", "inbox@example.com", "Spam", "x"))
	if _, err := e.svc.PatchAlias(ctx, al.ID, MailAliasPatch{Enabled: new(false)}); err != nil {
		t.Fatal(err)
	}
	twice(mailTo("d4@shop.example.com", "no-reply@shop.example.com", al.Address, "Dropped", "x"))
	got, _ := e.svc.Alias(ctx, al.ID)
	if got.Mails != 2 || got.Blocked != 1 || got.Leaks != 1 {
		t.Fatalf("alias counters after duplicates %+v", got)
	}
	var mails int64
	if err := e.svc.st.DB.QueryRowContext(ctx, `SELECT mails FROM mail_alias_senders WHERE alias_id = ?`, al.ID).Scan(&mails); err != nil || mails != 1 {
		t.Fatalf("leak sender hits %d %v", mails, err)
	}
	bl, _ := e.svc.Blocked(ctx)
	if len(bl) != 1 || bl[0].Hits != 1 {
		t.Fatalf("blocked hits %+v", bl)
	}
	if list, _ := e.svc.Aliases(ctx); list.BlockedWeek != 2 {
		t.Fatalf("blocked this week %d", list.BlockedWeek)
	}
}

func TestAliasAutoTurnOffAndNaming(t *testing.T) {
	e := newFull(t, nil, map[string]string{KeyAliasDomains: "alias.example", KeyAliasLeaks: LeaksAuto, KeyAliasNaming: "letters"})
	ctx := context.Background()
	inbox := hookAccount(t, e, "inbox@example.com")
	al, err := e.svc.CreateAlias(ctx, MailAliasInput{Site: "https://www.parcelo.co.uk/signup"})
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^[a-z]{12}@alias\.example$`).MatchString(al.Address) || al.SiteDomain != "parcelo.co.uk" {
		t.Fatalf("alias %+v", al)
	}
	receive(t, e, inbox, mailTo("p1@evil.co.uk", "x@evil.co.uk", al.Address, "Leak", "x"))
	got, _ := e.svc.Alias(ctx, al.ID)
	if got.Enabled || got.Leaks != 1 {
		t.Fatalf("auto turn off %+v", got)
	}
	e.cfg.set(KeyAliasNaming, "words")
	w, _ := e.svc.CreateAlias(ctx, MailAliasInput{})
	if !regexp.MustCompile(`^[a-z]+\.[a-z]+[0-9]{2}@alias\.example$`).MatchString(w.Address) {
		t.Fatalf("words alias %q", w.Address)
	}
	e.cfg.set(KeyAliasDomains, "")
	if _, err := e.svc.CreateAlias(ctx, MailAliasInput{}); !errors.Is(err, ErrNoDomain) {
		t.Fatalf("no domain: %v", err)
	}
}

func TestSMTPInbound(t *testing.T) {
	e := newFull(t, nil, map[string]string{KeyAliasDomains: "alias.example"})
	ctx := context.Background()
	if e.svc.Accept(ctx, "x@alias.example") {
		t.Fatal("accepted with no mailbox to put it in")
	}
	inbox := hookAccount(t, e, "inbox@example.com")
	imapOnly, _ := e.svc.Create(ctx, MailAccountInput{Name: "I", Address: "imap@example.com", Kind: KindIMAP, IMAP: &MailServerConfig{Host: "imap.example.com", Port: 993, Security: "tls", Username: "u"}, Password: "p"})
	cases := map[string]bool{"inbox@example.com": true, "INBOX@example.com": true, "anything@alias.example": true, "imap@example.com": false, "victim@example.net": false, "x@sub.alias.example": false}
	for rcpt, want := range cases {
		if e.svc.Accept(ctx, rcpt) != want {
			t.Errorf("Accept(%q) = %v", rcpt, !want)
		}
	}
	al, _ := e.svc.CreateAlias(ctx, MailAliasInput{Site: "shop.example.com"})
	if err := e.svc.Deliver(ctx, "a@shop.example.com", []string{al.Address}, mailTo("s1@shop.example.com", "a@shop.example.com", "undisclosed-recipients:;", "Via SMTP", "hi")); err != nil {
		t.Fatal(err)
	}
	l, _ := e.svc.Messages(ctx, MailFilter{Alias: al.ID})
	if len(l.Items) != 1 || l.Items[0].Account != inbox.ID {
		t.Fatalf("smtp mail %+v", l.Items)
	}
	if m, _ := e.svc.Message(ctx, l.Items[0].ID); m.Source != "smtp" {
		t.Fatalf("source %q", m.Source)
	}
	if err := e.svc.Deliver(ctx, "", []string{"victim@example.net"}, mailTo("s2@x", "a@x.example", "b@x.example", "relay", "x")); !errors.Is(err, ErrHookUnknown) {
		t.Fatalf("relay delivered: %v", err)
	}
	_ = imapOnly
}

func TestAgentReadPolicy(t *testing.T) {
	a := apitest.New(t)
	e := newFull(t, a.Store, map[string]string{})
	Register(a.API, e.svc)
	a.Start()
	owner := a.Owner()
	personal := hookAccount(t, e, "me@example.com")
	work := hookAccount(t, e, "work@example.com")
	receive(t, e, personal, []byte(codeMail))
	receive(t, e, personal, mailTo("r1@shop.example.com", "billing@shop.example.com", "me@example.com", "Your receipt for December", "9.99 charged"))
	receive(t, e, personal, mailTo("p1@example.org", "friend@example.org", "me@example.com", "Dinner", "private"))
	receive(t, e, work, mailTo("w1@corp.example", "boss@corp.example", "work@example.com", "Plans", "secret"))
	_, ownerList := a.Do(http.MethodGet, "/api/v1/mail/messages", "")
	var all MailMessageList
	_ = json.Unmarshal([]byte(ownerList), &all)
	if len(all.Items) != 4 {
		t.Fatalf("owner sees %d", len(all.Items))
	}
	ids := map[string]string{}
	for _, m := range all.Items {
		ids[m.Subject] = m.ID
	}
	_, tok, _ := a.Auth.CreateAPIToken(context.Background(), "agent", []string{"mail.read", "mail.write"})
	a.Token = tok
	count := func(path string) (int, int) {
		c, b := a.Do(http.MethodGet, path, "")
		var l MailMessageList
		_ = json.Unmarshal([]byte(b), &l)
		return c, len(l.Items)
	}
	if c, n := count("/api/v1/mail/messages?folder=all"); c != 200 || n != 2 {
		t.Fatalf("codes and receipts only: %d %d", c, n)
	}
	for subject, want := range map[string]int{"Your sign-in code": 200, "Your receipt for December": 200, "Dinner": 404, "Plans": 404} {
		if c, _ := a.Do(http.MethodGet, "/api/v1/mail/messages/"+ids[subject], ""); c != want {
			t.Errorf("get %q: %d, want %d", subject, c, want)
		}
	}
	bypass := map[string]struct {
		method, path, body string
		want               int
	}{
		"original":       {http.MethodGet, "/api/v1/mail/messages/" + ids["Your sign-in code"] + "/original", "", 403},
		"patch hidden":   {http.MethodPatch, "/api/v1/mail/messages/" + ids["Dinner"], `{"unread":false}`, 404},
		"delete hidden":  {http.MethodDelete, "/api/v1/mail/messages/" + ids["Dinner"], "", 404},
		"image":          {http.MethodGet, "/api/v1/mail/messages/" + ids["Dinner"] + "/images/0", "", 403},
		"send":           {http.MethodPost, "/api/v1/mail/send", `{"account":"` + personal.ID + `","to":["a@example.com"],"subject":"x","body":"x"}`, 403},
		"identity":       {http.MethodPut, "/api/v1/mail/accounts/" + personal.ID + "/identity", `{"displayName":"x","signature":"","sendAs":[]}`, 403},
		"folders":        {http.MethodGet, "/api/v1/mail/accounts/" + personal.ID + "/folders", "", 403},
		"block":          {http.MethodPost, "/api/v1/mail/blocked", `{"sender":"a@example.com"}`, 403},
		"policy setting": {http.MethodGet, "/api/v1/mail/messages?folder=all&codes=false&q=dinner", "", 200},
	}
	for name, b := range bypass {
		if c, _ := a.Do(b.method, b.path, b.body); c != b.want {
			t.Errorf("%s: %d, want %d", name, c, b.want)
		}
	}
	if _, n := count("/api/v1/mail/messages?folder=all&q=dinner"); n != 0 {
		t.Fatal("search reached hidden mail")
	}
	_, body := a.Do(http.MethodGet, "/api/v1/mail/accounts", "")
	if strings.Contains(body, HookPath) {
		t.Fatal("hook path shown to an agent")
	}
	e.cfg.set(KeyAgentRead, ReadAll)
	e.cfg.set(KeyAgentMailboxes, personal.ID)
	if _, n := count("/api/v1/mail/messages?folder=all"); n != 3 {
		t.Fatalf("everything in one mailbox: %d", n)
	}
	if _, n := count("/api/v1/mail/messages?folder=all&account=" + work.ID); n != 0 {
		t.Fatal("hidden mailbox listed by account filter")
	}
	if c, _ := a.Do(http.MethodGet, "/api/v1/mail/messages/"+ids["Plans"], ""); c != 404 {
		t.Fatalf("hidden mailbox message: %d", c)
	}
	if c, _ := a.Do(http.MethodPost, "/api/v1/mail/accounts/"+work.ID+"/sync", ""); c != 404 {
		t.Fatalf("sync of a hidden mailbox: %d", c)
	}
	_, body = a.Do(http.MethodGet, "/api/v1/mail/accounts", "")
	if strings.Contains(body, work.ID) {
		t.Fatal("hidden mailbox in accounts list")
	}
	e.cfg.set(KeyAgentRead, ReadNothing)
	for _, p := range []string{"/api/v1/mail/messages", "/api/v1/mail/accounts", "/api/v1/mail/aliases", "/api/v1/mail/messages/" + ids["Your sign-in code"]} {
		if c, _ := a.Do(http.MethodGet, p, ""); c != 403 && c != 404 {
			t.Errorf("read nothing %s: %d", p, c)
		}
	}
	a.Token = owner
	if _, n := count("/api/v1/mail/messages?folder=all"); n != 4 {
		t.Fatalf("owner affected by agent policy: %d", n)
	}
}

func TestAgentSend(t *testing.T) {
	a := apitest.New(t)
	e := newFull(t, a.Store, map[string]string{})
	Register(a.API, e.svc)
	a.Start()
	a.Owner()
	ctx := context.Background()
	smtpSrv, outbox := mailboxtest.SMTPServer(t, "alex", "secret")
	acc, err := e.svc.Create(ctx, MailAccountInput{
		Name: "P", Address: "me@example.com", Kind: KindWebhook, HookProvider: "raw",
		SMTP: &MailServerConfig{Host: smtpSrv.Host, Port: smtpSrv.Port, Security: "none", Username: "alex"}, SMTPPassword: "secret",
	})
	if err != nil {
		t.Fatal(err)
	}
	other := hookAccount(t, e, "other@example.com")
	receive(t, e, acc, []byte(codeMail))
	receive(t, e, other, mailTo("o1@example.org", "x@example.org", "other@example.com", "Hidden", "x"))
	list, _ := e.svc.Messages(ctx, MailFilter{Folder: FolderInbox})
	var codeID, hiddenID string
	for _, m := range list.Items {
		if m.Code != "" {
			codeID = m.ID
		} else {
			hiddenID = m.ID
		}
	}
	_, tok, _ := a.Auth.CreateAPIToken(ctx, "Claude", []string{"mail.write"})
	_, tok2, _ := a.Auth.CreateAPIToken(ctx, "other", []string{"mail.write"})
	a.Token = tok
	req := func(body string) (int, MailAgentSend) {
		c, b := a.Do(http.MethodPost, "/api/v1/mail/agent-send", body)
		var r MailAgentSend
		_ = json.Unmarshal([]byte(b), &r)
		return c, r
	}
	fresh := `{"account":"` + acc.ID + `","to":["friend@example.org"],"subject":"Hi","body":"Hello"}`
	reply := `{"account":"` + acc.ID + `","to":["no-reply@shop.example.com"],"subject":"Re","body":"Thanks","replyTo":"` + codeID + `"}`
	e.cfg.set(KeyAgentSend, SendNever)
	if c, _ := req(fresh); c != 403 {
		t.Fatalf("never: %d", c)
	}
	e.cfg.set(KeyAgentSend, SendReplies)
	if c, _ := req(fresh); c != 403 {
		t.Fatalf("replies only, new message: %d", c)
	}
	if c, _ := req(`{"account":"` + other.ID + `","to":["x@example.org"],"subject":"x","body":"x","replyTo":"` + hiddenID + `"}`); c != 404 {
		t.Fatalf("reply to a message the agent cannot read: %d", c)
	}
	if c, _ := req(`{"account":"` + acc.ID + `","to":["x@example.org"],"subject":"x","body":"x","replyTo":"` + hiddenID + `"}`); c != 404 {
		t.Fatalf("reply across mailboxes: %d", c)
	}
	for name, body := range map[string]string{
		"foreign to": `{"account":"` + acc.ID + `","to":["anyone@example.net"],"subject":"Re","body":"x","replyTo":"` + codeID + `"}`,
		"foreign cc": `{"account":"` + acc.ID + `","to":["no-reply@shop.example.com"],"cc":["anyone@example.net"],"subject":"Re","body":"x","replyTo":"` + codeID + `"}`,
	} {
		if c, _ := req(body); c != 403 {
			t.Fatalf("replies only, %s: %d", name, c)
		}
	}
	if len(e.apr.asks) != 0 {
		t.Fatalf("approval asked for a reply to strangers: %+v", e.apr.asks)
	}
	c, r := req(reply)
	if c != 200 || r.Status != OutboxPending || r.Approval == "" || len(outbox.Received()) != 0 {
		t.Fatalf("reply request %d %+v", c, r)
	}
	if len(e.apr.asks) != 1 || e.apr.asks[0].Sender != "Claude" || !strings.Contains(e.apr.asks[0].Details, "Thanks") {
		t.Fatalf("approval %+v", e.apr.asks)
	}
	e.cfg.set(KeyAgentSend, SendAsk)
	c, r2 := req(fresh)
	if c != 200 || r2.Status != OutboxPending {
		t.Fatalf("ask first %d %+v", c, r2)
	}
	if c, _ := req(`{"account":"` + acc.ID + `","to":["anyone@example.net"],"subject":"Re","body":"x","replyTo":"` + codeID + `"}`); c != 200 {
		t.Fatalf("ask first, reply to someone else: %d", c)
	}
	if last := e.apr.asks[len(e.apr.asks)-1]; !strings.Contains(last.Title, "anyone@example.net") || strings.Contains(last.Title, "no-reply@shop.example.com") {
		t.Fatalf("approval title hides the recipients: %q", last.Title)
	}
	for name, body := range map[string]string{
		"header injection": `{"account":"` + acc.ID + `","to":["a@example.com\r\nBcc: x@example.net"],"subject":"x","body":"x"}`,
		"foreign from":     `{"account":"` + acc.ID + `","to":["a@example.com"],"subject":"x","body":"x","from":"ceo@example.net"}`,
		"no recipients":    `{"account":"` + acc.ID + `","to":[],"subject":"x","body":"x"}`,
	} {
		if c, _ := req(body); c != 422 {
			t.Errorf("%s: %d", name, c)
		}
	}
	a.Token = tok2
	if c, _ := a.Do(http.MethodGet, "/api/v1/mail/agent-send/"+r.ID, ""); c != 404 {
		t.Fatalf("another token read the request: %d", c)
	}
	a.Token = tok
	if err := e.svc.Resolved(ctx, r.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Resolved(ctx, r.ID, true); err != nil {
		t.Fatal(err)
	}
	if got := outbox.Received(); len(got) != 1 || !strings.Contains(string(got[0]), "In-Reply-To: <c1@shop.example.com>") {
		t.Fatalf("sent %d", len(got))
	}
	_, b := a.Do(http.MethodGet, "/api/v1/mail/agent-send/"+r.ID, "")
	var done MailAgentSend
	_ = json.Unmarshal([]byte(b), &done)
	if done.Status != OutboxSent || done.Message == "" {
		t.Fatalf("after approval %+v", done)
	}
	if err := e.svc.Resolved(ctx, r2.ID, false); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.svc.AgentSend(ctx, r2.ID); got.Status != OutboxDenied || len(outbox.Received()) != 1 {
		t.Fatalf("denied %+v", got)
	}
	if err := e.svc.Resolved(ctx, r2.ID, true); err != nil || len(outbox.Received()) != 1 {
		t.Fatal("a denied request was sent after a late allow")
	}
}

func TestAutoSendsOnlyForAnAgreedRun(t *testing.T) {
	e := newFull(t, nil, map[string]string{KeyAgentSend: SendAuto})
	smtpSrv, outbox := mailboxtest.SMTPServer(t, "alex", "secret")
	acc, err := e.svc.Create(t.Context(), MailAccountInput{
		Name: "P", Address: "me@example.com", Kind: KindWebhook, HookProvider: "raw",
		SMTP: &MailServerConfig{Host: smtpSrv.Host, Port: smtpSrv.Port, Security: "none", Username: "alex"}, SMTPPassword: "secret",
	})
	if err != nil {
		t.Fatal(err)
	}
	in := MailSendInput{Account: acc.ID, To: []string{"bo@example.net"}, Subject: "Hi", Body: "Hello"}
	agreed := false
	e.svc.auto = func(context.Context) bool { return agreed }
	if r, err := e.svc.RequestSend(t.Context(), in); err != nil || r.Status != OutboxPending || len(outbox.Received()) != 0 {
		t.Fatalf("%+v %v", r, err)
	}
	agreed = true
	if r, err := e.svc.RequestSend(t.Context(), in); err != nil || r.Status != OutboxSent || len(outbox.Received()) != 1 || len(e.apr.asks) != 1 {
		t.Fatalf("%+v %v", r, err)
	}
	e.cfg.set(KeyAgentSend, SendAsk)
	if r, err := e.svc.RequestSend(t.Context(), in); err != nil || r.Status != OutboxPending || len(outbox.Received()) != 1 {
		t.Fatalf("the owner's own choice to be asked: %+v %v", r, err)
	}
}

type gateFake struct {
	pass sendlimits.Pass
	err  error
	seen []sendlimits.Message
	done []bool
}

func (g *gateFake) Pass(_ context.Context, m sendlimits.Message) (sendlimits.Pass, error) {
	g.seen = append(g.seen, m)
	return g.pass, g.err
}

func (g *gateFake) Done(_ context.Context, _ sendlimits.Message, _ sendlimits.Pass, left bool) {
	g.done = append(g.done, left)
}

type senderFunc func() error

func (f senderFunc) Send(context.Context, mailbox.Server, string, []string, []byte) error { return f() }

func (f senderFunc) Test(context.Context, mailbox.Server) error { return nil }

func TestAutomaticMailGoesThroughTheGate(t *testing.T) {
	e := newFull(t, nil, map[string]string{KeyAgentSend: SendAuto})
	ctx := t.Context()
	acc, err := e.svc.Create(ctx, MailAccountInput{
		Name: "P", Address: "me@example.com", Kind: KindWebhook, HookProvider: "raw",
		SMTP: &MailServerConfig{Host: "smtp.example.com", Port: 587, Security: "starttls", Username: "alex"}, SMTPPassword: "secret",
	})
	if err != nil {
		t.Fatal(err)
	}
	g := &gateFake{}
	e.svc.gate = g
	e.svc.auto = func(context.Context) bool { return true }
	in := MailSendInput{Account: acc.ID, To: []string{"bo@example.net", "cy@example.net"}, Cc: []string{"di@example.net"}, Subject: "Hi", Body: "Hello"}
	for _, tc := range []struct {
		err  error
		left bool
	}{{nil, true}, {mailbox.ErrConnect, false}, {mailbox.ErrRejected, false}, {mailbox.ErrAuth, false}, {mailbox.ErrUnsure, true}, {mailbox.ErrProtocol, true}} {
		g.done = nil
		e.svc.sender = senderFunc(func() error { return tc.err })
		if _, err := e.svc.RequestSend(ctx, in); (err == nil) != (tc.err == nil) {
			t.Error(tc.err, err)
		}
		if len(g.done) != 1 || g.done[0] != tc.left {
			t.Errorf("%v: %v", tc.err, g.done)
		}
	}
	if m := g.seen[0]; m.Channel != sendlimits.Mail || m.Count != 3 {
		t.Fatalf("%+v", m)
	}

	sent := 0
	e.svc.sender = senderFunc(func() error { sent++; return nil })
	g.done, g.seen = nil, nil
	g.pass = sendlimits.Pass{Task: "task_1", Stop: &askform.AskLimit{Channel: sendlimits.Mail, Period: askform.PeriodDay, Used: 20, Limit: 20, Count: 3}}
	r, err := e.svc.RequestSend(ctx, in)
	if err != nil || r.Status != OutboxPending || r.Note != g.pass.Stop.Note() || sent != 0 || len(g.done) != 0 {
		t.Fatalf("%+v %v", r, err)
	}
	if a := e.apr.asks[len(e.apr.asks)-1]; a.Limit != g.pass.Stop || a.Task != "task_1" {
		t.Fatalf("%+v", a)
	}
	if err := e.svc.Resolved(ctx, r.ID, true); err != nil || sent != 1 || len(g.seen) != 1 || len(g.done) != 0 {
		t.Fatal("what the owner allowed went through the gate", err, sent, len(g.seen))
	}
	g.err = errors.New("stop")
	if _, err := e.svc.RequestSend(ctx, in); !errors.Is(err, g.err) || sent != 1 {
		t.Fatal(err)
	}
	if _, err := e.svc.Send(ctx, in); err != nil || len(g.seen) != 2 {
		t.Fatal("the owner's own mail went through the gate", err)
	}
	g.err = nil
	e.cfg.set(KeyAgentSend, SendAsk)
	if r, err := e.svc.RequestSend(ctx, in); err != nil || r.Status != OutboxPending || r.Note != "" || len(g.seen) != 2 {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestALongMailSaysItIsCut(t *testing.T) {
	if got := shown("short"); got != "short" {
		t.Fatal(got)
	}
	long := strings.Repeat("a", inbox.MaxDetails) + "b"
	if got := shown(long); len(got) > inbox.MaxDetails || !strings.Contains(got, "Cut here") {
		t.Fatal(len(got))
	}
}

func TestFoldersIdentityAndSendAs(t *testing.T) {
	e := newFull(t, nil, nil)
	ctx := context.Background()
	imapSrv, add := mailboxtest.IMAPServerFolders(t, "alex", "secret")
	smtpSrv, outbox := mailboxtest.SMTPServer(t, "alex", "secret")
	add("INBOX", mailboxtest.Message(1))
	add("Sent", mailboxtest.Message(2))
	add("Work", mailboxtest.Message(3))
	acc, err := e.svc.Create(ctx, MailAccountInput{
		Name: "P", Address: "alex@example.com", Kind: KindIMAP,
		IMAP:     &MailServerConfig{Host: imapSrv.Host, Port: imapSrv.Port, Security: "none", Username: "alex"},
		SMTP:     &MailServerConfig{Host: smtpSrv.Host, Port: smtpSrv.Port, Security: "none", Username: "alex"},
		Password: "secret",
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(acc.Folders, ",") != "INBOX" {
		t.Fatalf("folders %v", acc.Folders)
	}
	l, err := e.svc.ServerFolders(ctx, acc.ID)
	if err != nil || len(l.Items) != 2 || !l.Items[0].Selected || l.Items[0].Name != "INBOX" || l.Items[1].Name != "Spam" {
		t.Fatalf("server folders %+v %v", l, err)
	}
	for _, bad := range [][]string{nil, {"Nope"}, {"INBOX", "Work"}, {"INBOX", "Sent"}, {"Spam"}, make([]string, 3)} {
		if _, err := e.svc.SetFolders(ctx, acc.ID, bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("folders %v: %v", bad, err)
		}
	}
	acc, err = e.svc.SetFolders(ctx, acc.ID, []string{"INBOX", "Spam"})
	if err != nil || len(acc.Folders) != 2 {
		t.Fatalf("set folders %+v %v", acc, err)
	}
	add("Spam", mailboxtest.Message(4))
	if n, _ := e.svc.SyncNow(ctx, acc.ID); n != 2 {
		t.Fatalf("synced %d", n)
	}
	junk, _ := e.svc.Messages(ctx, MailFilter{Folder: FolderTrash})
	if len(junk.Items) != 1 {
		t.Fatalf("junk %+v", junk.Items)
	}
	add("Spam", mailboxtest.Message(5))
	if n, _ := e.svc.SyncNow(ctx, acc.ID); n != 1 {
		t.Fatalf("incremental per folder %d", n)
	}
	acc, _ = e.svc.SetFolders(ctx, acc.ID, []string{"INBOX"})
	add("Spam", mailboxtest.Message(6))
	if n, _ := e.svc.SyncNow(ctx, acc.ID); n != 0 || strings.Join(acc.Folders, ",") != "INBOX" {
		t.Fatalf("after removing %v %d", acc.Folders, n)
	}
	if _, err := e.svc.SetIdentity(ctx, acc.ID, MailIdentityInput{DisplayName: "Alex", Signature: "A", SendAs: []string{"Hello@Example.com", "alex@example.com", "hello@example.com"}}); err != nil {
		t.Fatal(err)
	}
	got, _ := e.svc.Account(ctx, acc.ID)
	if strings.Join(got.SendAs, ",") != "hello@example.com" || got.DisplayName != "Alex" {
		t.Fatalf("identity %+v", got)
	}
	if _, err := e.svc.SetIdentity(ctx, acc.ID, MailIdentityInput{SendAs: []string{"bad\r\nBcc: x@example.net"}}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad send-as: %v", err)
	}
	if _, err := e.svc.Send(ctx, MailSendInput{Account: acc.ID, To: []string{"a@example.org"}, Body: "x", From: "hello@example.com"}); err != nil {
		t.Fatal(err)
	}
	if raw := string(outbox.Received()[0]); !strings.Contains(raw, "From: \"Alex\" <hello@example.com>") && !strings.Contains(raw, "From: Alex <hello@example.com>") {
		t.Fatalf("from header: %s", raw)
	}
	if _, err := e.svc.Send(ctx, MailSendInput{Account: acc.ID, To: []string{"a@example.org"}, Body: "x", From: "ceo@example.net"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("foreign from: %v", err)
	}
}

func TestRetentionAndImages(t *testing.T) {
	e := newFull(t, nil, map[string]string{KeyKeep: "30"})
	ctx := context.Background()
	inbox := hookAccount(t, e, "me@example.com")
	old := "From: a@example.org\r\nTo: me@example.com\r\nSubject: Old\r\nMessage-Id: <old@example.org>\r\nDate: Mon, 01 Jun 2026 10:00:00 +0000\r\n\r\nold\r\n"
	receive(t, e, inbox, []byte(old))
	html := "From: Friend <friend@example.org>\r\nTo: me@example.com\r\nSubject: Pics\r\nMessage-Id: <pics@example.org>\r\nContent-Type: text/html\r\n\r\n<p>Look</p><img src=\"https://img.example.com/a.png\"><img src=\"http://169.254.169.254/latest\">"
	receive(t, e, inbox, []byte(html))
	e.svc.Sweep(ctx)
	l, _ := e.svc.Messages(ctx, MailFilter{})
	if len(l.Items) != 1 || l.Items[0].Subject != "Pics" {
		t.Fatalf("retention kept %+v", l.Items)
	}
	m, _ := e.svc.Message(ctx, l.Items[0].ID)
	if m.Images != 2 || m.ImagesAllowed {
		t.Fatalf("images %d allowed %v", m.Images, m.ImagesAllowed)
	}
	e.cfg.set(KeyRemoteImages, ImagesKnown)
	if m, _ := e.svc.Message(ctx, m.ID); m.ImagesAllowed {
		t.Fatal("unknown sender allowed")
	}
	if _, err := e.st.DB.ExecContext(ctx, `INSERT INTO contacts (id, name, sort_key, emails, created_at, updated_at) VALUES ('c1', 'Friend', 'friend', '[{"label":"home","value":"Friend@Example.org"}]', 1, 1)`); err != nil {
		t.Fatal(err)
	}
	if m, _ := e.svc.Message(ctx, m.ID); !m.ImagesAllowed {
		t.Fatal("contact not allowed")
	}
	e.cfg.set(KeyRemoteImages, ImagesAll)
	png := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 32)...)
	cases := []struct {
		name string
		body []byte
		err  error
		ok   bool
	}{
		{"png", png, nil, true},
		{"svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"></svg>`), nil, false},
		{"html", []byte("<html><script>alert(1)</script>"), nil, false},
		{"huge", append(png, make([]byte, MaxImageBytes)...), nil, false},
		{"fetch refused", nil, errors.New("private address"), false},
		{"empty", nil, nil, false},
	}
	for _, c := range cases {
		e.imgs.body, e.imgs.err = c.body, c.err
		b, ct, err := e.svc.Image(ctx, m.ID, 0)
		if c.ok != (err == nil) || (c.ok && (ct != "image/png" || len(b) != len(png))) {
			t.Errorf("%s: %q %v", c.name, ct, err)
		}
	}
	if _, _, err := e.svc.Image(ctx, m.ID, 5); !errors.Is(err, ErrNotFound) {
		t.Fatalf("index out of range: %v", err)
	}
	if e.imgs.urls[0] != "https://img.example.com/a.png" {
		t.Fatalf("fetched %v", e.imgs.urls)
	}
}

func TestNewProvidersThroughHooks(t *testing.T) {
	e := newFull(t, nil, nil)
	ctx := context.Background()
	mj, _ := e.svc.Create(ctx, MailAccountInput{Name: "MJ", Address: "mj@example.com", Kind: KindWebhook, HookProvider: "mailjet"})
	br, _ := e.svc.Create(ctx, MailAccountInput{Name: "BR", Address: "br@example.com", Kind: KindWebhook, HookProvider: "brevo"})
	id := func(a MailAccount) string { return strings.TrimPrefix(a.Hook.Path, HookPath) }
	ok, err := e.svc.Receive(ctx, id(mj), hookJSON(`{"From":"a@example.org","Recipient":"mj@example.com","Subject":"MJ","Headers":{"Message-ID":"<mj@example.org>"},"Text-part":"hi"}`))
	if err != nil || !ok {
		t.Fatalf("mailjet %v", err)
	}
	ok, err = e.svc.Receive(ctx, id(br), hookJSON(`{"items":[{"MessageId":"<b1@example.org>","From":{"Address":"a@example.org"},"Subject":"B1","RawTextBody":"1"},{"MessageId":"<b2@example.org>","From":{"Address":"a@example.org"},"Subject":"B2","RawTextBody":"2"}]}`))
	if err != nil || !ok {
		t.Fatalf("brevo %v", err)
	}
	if l, _ := e.svc.Messages(ctx, MailFilter{}); len(l.Items) != 3 {
		t.Fatalf("stored %d", len(l.Items))
	}
	if _, err := e.svc.Receive(ctx, id(br), hookJSON(`{"items":[]}`)); err == nil {
		t.Fatal("empty brevo batch accepted")
	}
}

func TestPushSyncsOnNewMail(t *testing.T) {
	e := newFull(t, nil, map[string]string{KeyCheckEvery: CheckPush})
	imapSrv, add := mailboxtest.IMAPServer(t, "alex", "secret")
	acc, err := e.svc.Create(context.Background(), MailAccountInput{
		Name: "P", Address: "alex@example.com", Kind: KindIMAP,
		IMAP: &MailServerConfig{Host: imapSrv.Host, Port: imapSrv.Port, Security: "none", Username: "alex"}, Password: "secret",
	})
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan NewMail, 16)
	e.svc.OnNew(func(_ context.Context, m NewMail) {
		select {
		case got <- m:
		default:
		}
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		e.svc.RunPush(ctx, 50*time.Millisecond)
		close(done)
	}()
	defer func() {
		cancel()
		<-done
		if e.svc.Pushing() != 0 {
			t.Error("watchers left after stop")
		}
	}()
	deadline := time.After(15 * time.Second)
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	n := 0
	for {
		select {
		case m := <-got:
			if a, _ := e.svc.Account(context.Background(), acc.ID); a.Unread == 0 || m.Account != acc.ID || m.ID == "" {
				t.Fatal("notified without mail")
			}
			e.cfg.set(KeyCheckEvery, "5")
			for range 100 {
				if e.svc.Pushing() == 0 {
					return
				}
				<-tick.C
			}
			t.Fatal("push kept running after switching to polling")
		case <-tick.C:
			n++
			if n%5 == 1 {
				add(mailboxtest.Message(200 + n))
			}
		case <-deadline:
			t.Fatal("push never synced")
		}
	}
}

func hookOf(raw []byte) mailparse.Hook {
	return mailparse.Hook{ContentType: "message/rfc822", Body: raw}
}

func hookJSON(body string) mailparse.Hook {
	return mailparse.Hook{ContentType: "application/json", Body: []byte(body)}
}

func TestOnNewCarriesTheMessage(t *testing.T) {
	e := newFull(t, nil, map[string]string{KeyAgentMailboxes: "a1, a2"})
	inbox := hookAccount(t, e, "inbox@example.com")
	var got []NewMail
	e.svc.OnNew(func(_ context.Context, m NewMail) { got = append(got, m) })
	html := "From: Greenleaf <no-reply@greenleaf.example>\r\nTo: Inbox <INBOX@example.com>\r\nSubject: Your code\r\nMessage-Id: <c1@greenleaf.example>\r\nContent-Type: text/html\r\n\r\n<p>Your code is 482913</p><a href=\"https://greenleaf.example/verify?t=1\">Confirm</a>\r\n"
	if !receive(t, e, inbox, []byte(html)) {
		t.Fatal("not stored")
	}
	receive(t, e, inbox, []byte(html))
	if len(got) != 1 {
		t.Fatalf("events %d", len(got))
	}
	m := got[0]
	if m.ID == "" || m.Account != inbox.ID || m.From != "no-reply@greenleaf.example" || m.Code != "482913" || !slices.Equal(m.To, []string{"inbox@example.com"}) ||
		len(m.Links) != 1 || m.Links[0].Text != "Confirm" {
		t.Fatalf("event %+v", m)
	}
	if b := e.svc.AgentMailboxes(context.Background()); !slices.Equal(b, []string{"a1", "a2"}) {
		t.Fatal(b)
	}
}
