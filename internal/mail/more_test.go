package mail

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/askform"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/mailbox"
	"github.com/popcan-app/popcan/internal/mailbox/imap"
	"github.com/popcan-app/popcan/internal/mailbox/mailboxtest"
	"github.com/popcan-app/popcan/internal/mailbox/smtp"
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
	cfg *testConfig
	apr *approvals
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
	for k, v := range map[string]string{KeyAgentRead: ReadCodes, KeyAgentSend: agentpolicy.Ask} {
		if cfg[k] == "" {
			cfg[k] = v
		}
	}
	c := &testConfig{m: cfg}
	apr := &approvals{}
	sec := memory.New()
	f := imap.New(imap.Options{Timeout: 5 * time.Second})
	svc := New(Options{
		Store: st, Secrets: sec, Fetcher: f, Lister: f, Sender: smtp.New(smtp.Options{Timeout: 5 * time.Second}),
		Config: c, Approve: apr.approve, Now: func() time.Time { return clock },
	})
	return fullEnv{svc: svc, sec: sec, st: st, cfg: c, apr: apr}
}

func mailTo(id, from, to, subject, body string) []byte {
	return []byte("From: " + from + "\r\nTo: " + to + "\r\nSubject: " + subject + "\r\nMessage-Id: <" + id + ">\r\nDate: Fri, 04 Dec 2026 14:22:00 +0000\r\n\r\n" + body + "\r\n")
}

func box(t *testing.T, e env, address string) MailAccount {
	t.Helper()
	a, err := e.svc.Create(context.Background(), MailAccountInput{Name: address, Address: address, Password: "secret", Agents: new(true), IMAP: &MailServerConfig{Host: "imap.example.com", Port: 993, Security: "tls", Username: "alex"}})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func receive(t *testing.T, e env, a MailAccount, raw []byte) bool {
	t.Helper()
	r, err := e.st.Q.MailAccountGet(context.Background(), a.ID)
	if err != nil {
		t.Fatal(err)
	}
	id, err := e.svc.ingest(context.Background(), r, mailbox.Fetched{Raw: raw}, false)
	if err != nil {
		t.Fatal(err)
	}
	return id != ""
}

func TestAgentReadPolicy(t *testing.T) {
	a := apitest.New(t)
	e := newFull(t, a.Store, map[string]string{})
	Register(a.API, e.svc)
	a.Start()
	owner := a.Owner()
	personal := box(t, e.env, "me@example.com")
	work := box(t, e.env, "work@example.com")
	receive(t, e.env, personal, []byte(codeMail))
	receive(t, e.env, personal, mailTo("r1@shop.example.com", "billing@shop.example.com", "me@example.com", "Your receipt for December", "9.99 charged"))
	receive(t, e.env, personal, mailTo("p1@example.org", "friend@example.org", "me@example.com", "Dinner", "private"))
	receive(t, e.env, work, mailTo("w1@corp.example", "boss@corp.example", "work@example.com", "Plans", "secret"))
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
	if c, n := count("/api/v1/mail/messages"); c != 200 || n != 1 {
		t.Fatalf("codes only: %d %d", c, n)
	}
	for subject, want := range map[string]int{"Your sign-in code": 200, "Your receipt for December": 404, "Dinner": 404, "Plans": 404} {
		if c, _ := a.Do(http.MethodGet, "/api/v1/mail/messages/"+ids[subject], ""); c != want {
			t.Errorf("get %q: %d, want %d", subject, c, want)
		}
	}
	bypass := map[string]struct {
		method, path, body string
		want               int
	}{
		"policy setting": {http.MethodGet, "/api/v1/mail/messages?codes=false&q=dinner", "", 200},
	}
	for name, b := range bypass {
		if c, _ := a.Do(b.method, b.path, b.body); c != b.want {
			t.Errorf("%s: %d, want %d", name, c, b.want)
		}
	}
	if _, n := count("/api/v1/mail/messages?q=dinner"); n != 0 {
		t.Fatal("search reached hidden mail")
	}
	e.cfg.set(KeyAgentRead, ReadAll)
	if _, err := e.svc.ShowAgents(context.Background(), SeeSome, []string{personal.ID}); err != nil {
		t.Fatal(err)
	}
	if _, n := count("/api/v1/mail/messages"); n != 3 {
		t.Fatalf("everything in one mailbox: %d", n)
	}
	if _, n := count("/api/v1/mail/messages?account=" + work.ID); n != 0 {
		t.Fatal("hidden mailbox listed by account filter")
	}
	if c, _ := a.Do(http.MethodGet, "/api/v1/mail/messages/"+ids["Plans"], ""); c != 404 {
		t.Fatalf("hidden mailbox message: %d", c)
	}
	if c, _ := a.Do(http.MethodPost, "/api/v1/mail/accounts/"+work.ID+"/sync", ""); c != 404 {
		t.Fatalf("sync of a hidden mailbox: %d", c)
	}
	_, body := a.Do(http.MethodGet, "/api/v1/mail/accounts", "")
	if strings.Contains(body, work.ID) {
		t.Fatal("hidden mailbox in accounts list")
	}
	e.cfg.set(KeyAgentRead, ReadNothing)
	for _, p := range []string{"/api/v1/mail/messages", "/api/v1/mail/accounts", "/api/v1/mail/messages/" + ids["Your sign-in code"]} {
		if c, _ := a.Do(http.MethodGet, p, ""); c != 403 && c != 404 {
			t.Errorf("read nothing %s: %d", p, c)
		}
	}
	a.Token = owner
	if _, n := count("/api/v1/mail/messages"); n != 4 {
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
		Name: "P", Address: "me@example.com", IMAP: &MailServerConfig{Host: "imap.example.com", Port: 993, Security: "tls", Username: "alex"}, Password: "secret", Agents: new(true),
		SMTP: &MailServerConfig{Host: smtpSrv.Host, Port: smtpSrv.Port, Security: "none", Username: "alex"}, SMTPPassword: "secret",
	})
	if err != nil {
		t.Fatal(err)
	}
	other := box(t, e.env, "other@example.com")
	receive(t, e.env, acc, []byte(codeMail))
	receive(t, e.env, other, mailTo("o1@example.org", "x@example.org", "other@example.com", "Hidden", "x"))
	list, _ := e.svc.Messages(ctx, MailFilter{})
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
	e.cfg.set(KeyAgentSend, "unknown")
	if c, _ := req(fresh); c != 403 {
		t.Fatalf("an unknown answer: %d", c)
	}
	e.cfg.set(KeyAgentSend, agentpolicy.Ask)
	if c, _ := req(`{"account":"` + other.ID + `","to":["x@example.org"],"subject":"x","body":"x","replyTo":"` + hiddenID + `"}`); c != 404 {
		t.Fatalf("reply to a message the agent cannot read: %d", c)
	}
	if c, _ := req(`{"account":"` + acc.ID + `","to":["x@example.org"],"subject":"x","body":"x","replyTo":"` + hiddenID + `"}`); c != 404 {
		t.Fatalf("reply across mailboxes: %d", c)
	}
	if len(e.apr.asks) != 0 {
		t.Fatalf("asked for what cannot be sent: %+v", e.apr.asks)
	}
	c, r := req(reply)
	if c != 200 || r.Status != OutboxPending || r.Approval == "" || len(outbox.Received()) != 0 {
		t.Fatalf("reply request %d %+v", c, r)
	}
	if len(e.apr.asks) != 1 || e.apr.asks[0].Sender != "Claude" || !strings.Contains(e.apr.asks[0].Details, "Thanks") {
		t.Fatalf("approval %+v", e.apr.asks)
	}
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
	if done.Status != OutboxSent {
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

type gateFake struct {
	pass sendlimits.Pass
	err  error
	seen []sendlimits.Message
	done []bool
	// ended: Done was called with a context that had ended.
	ended bool
}

func (g *gateFake) Pass(_ context.Context, m sendlimits.Message) (sendlimits.Pass, error) {
	g.seen = append(g.seen, m)
	return g.pass, g.err
}

func (g *gateFake) Done(ctx context.Context, _ sendlimits.Message, _ sendlimits.Pass, left bool) {
	g.ended = g.ended || ctx.Err() != nil
	g.done = append(g.done, left)
}

type senderFunc func() error

func (f senderFunc) Send(context.Context, mailbox.Server, string, []string, []byte) error { return f() }

func (f senderFunc) Test(context.Context, mailbox.Server) error { return nil }

func TestAutomaticMailGoesThroughTheGate(t *testing.T) {
	e := newFull(t, nil, map[string]string{KeyAgentSend: agentpolicy.Limit})
	ctx := t.Context()
	acc, err := e.svc.Create(ctx, MailAccountInput{
		Name: "P", Address: "me@example.com", IMAP: &MailServerConfig{Host: "imap.example.com", Port: 993, Security: "tls", Username: "alex"}, Password: "secret", Agents: new(true),
		SMTP: &MailServerConfig{Host: "smtp.example.com", Port: 587, Security: "starttls", Username: "alex"}, SMTPPassword: "secret",
	})
	if err != nil {
		t.Fatal(err)
	}
	g := &gateFake{}
	e.svc.gate = g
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
	g.pass = sendlimits.Pass{Ask: true, Grant: "send:x"}
	if r, err := e.svc.RequestSend(ctx, in); err != nil || r.Status != OutboxPending || r.Note != "" || e.apr.asks[len(e.apr.asks)-1].Grant != "send:x" {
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

func TestOnNewCarriesTheMessage(t *testing.T) {
	e := newFull(t, nil, nil)
	inbox := box(t, e.env, "inbox@example.com")
	var got []NewMail
	e.svc.OnNew(func(_ context.Context, m NewMail) { got = append(got, m) })
	html := "From: Greenleaf <no-reply@greenleaf.example>\r\nTo: Inbox <INBOX@example.com>\r\nSubject: Your code\r\nMessage-Id: <c1@greenleaf.example>\r\nContent-Type: text/html\r\n\r\n<p>Your code is 482913</p><a href=\"https://greenleaf.example/verify?t=1\">Confirm</a>\r\n"
	if !receive(t, e.env, inbox, []byte(html)) {
		t.Fatal("not stored")
	}
	receive(t, e.env, inbox, []byte(html))
	if len(got) != 1 {
		t.Fatalf("events %d", len(got))
	}
	m := got[0]
	if m.ID == "" || m.Account != inbox.ID || m.From != "no-reply@greenleaf.example" || m.Code != "482913" || !slices.Equal(m.To, []string{"inbox@example.com"}) ||
		len(m.Links) != 1 || m.Links[0].Text != "Confirm" {
		t.Fatalf("event %+v", m)
	}
	if b := e.svc.AgentMailboxes(context.Background()); !slices.Equal(b, []string{inbox.ID}) {
		t.Fatal(b)
	}
}

func TestAMailOfUnknownOutcomeIsNotCalledFailed(t *testing.T) {
	for want, cause := range map[string]error{OutboxFailed: mailbox.ErrRejected, OutboxUnsure: mailbox.ErrUnsure} {
		e := newFull(t, nil, map[string]string{KeyAgentSend: agentpolicy.Limit})
		acc := box(t, e.env, "me@example.com")
		exec(t, e.env, `UPDATE mail_accounts SET smtp = '{"host":"smtp.example.com","port":465,"security":"tls"}'`)
		e.svc.gate = &gateFake{}
		e.svc.sender = senderFunc(func() error { return cause })
		if _, err := e.svc.RequestSend(t.Context(), MailSendInput{Account: acc.ID, To: []string{"bo@example.net"}, Subject: "Hi", Body: "Hello"}); err == nil {
			t.Fatal("no error for", want)
		}
		var status string
		if err := e.st.DB.QueryRowContext(t.Context(), `SELECT status FROM mail_outbox`).Scan(&status); err != nil || status != want {
			t.Fatal(status, want, err)
		}
	}
}

func TestAMailThatFailedAfterItsRequestEndedIsOnRecord(t *testing.T) {
	e := newFull(t, nil, map[string]string{KeyAgentSend: agentpolicy.Limit})
	acc := box(t, e.env, "me@example.com")
	exec(t, e.env, `UPDATE mail_accounts SET smtp = '{"host":"smtp.example.com","port":465,"security":"tls"}'`)
	g := &gateFake{}
	e.svc.gate = g
	ctx, cancel := context.WithCancel(t.Context())
	e.svc.sender = senderFunc(func() error { cancel(); return mailbox.ErrRejected })
	_, err := e.svc.RequestSend(ctx, MailSendInput{Account: acc.ID, To: []string{"bo@example.net"}, Subject: "Hi", Body: "Hello"})
	if !errors.Is(err, ErrSend) || len(g.done) != 1 || g.done[0] || g.ended {
		t.Fatal(err, g.done, g.ended)
	}
	var status string
	if err := e.st.DB.QueryRowContext(t.Context(), `SELECT status FROM mail_outbox`).Scan(&status); err != nil || status != OutboxFailed {
		t.Fatal(status, err)
	}
}

func TestAMailIsUnsureUntilTheServerTookIt(t *testing.T) {
	e := newFull(t, nil, map[string]string{KeyAgentSend: agentpolicy.Limit})
	acc := box(t, e.env, "me@example.com")
	exec(t, e.env, `UPDATE mail_accounts SET smtp = '{"host":"smtp.example.com","port":465,"security":"tls"}'`)
	e.svc.gate = &gateFake{}
	status := func() (s string) {
		if err := e.st.DB.QueryRowContext(t.Context(), `SELECT status FROM mail_outbox`).Scan(&s); err != nil {
			t.Error(err)
		}
		return s
	}
	during := ""
	e.svc.sender = senderFunc(func() error { during = status(); return nil })
	r, err := e.svc.RequestSend(t.Context(), MailSendInput{Account: acc.ID, To: []string{"bo@example.net"}, Subject: "Hi", Body: "Hello"})
	if err != nil || during != OutboxUnsure || r.Status != OutboxSent || status() != OutboxSent {
		t.Fatal(err, during, r, status())
	}
}
