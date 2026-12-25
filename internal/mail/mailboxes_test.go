package mail

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/codes"
	"github.com/popcan-app/popcan/internal/mailbox"
	"github.com/popcan-app/popcan/internal/mailbox/mailboxtest"
	"github.com/popcan-app/popcan/internal/store/db"
)

func agentSees(t *testing.T, e fullEnv, q string) int {
	t.Helper()
	l, err := e.svc.MessagesAs(t.Context(), MailFilter{Q: q})
	if err != nil {
		t.Fatal(err)
	}
	return len(l.Items)
}

func TestAgentsSeeOnlyMailboxesTheOwnerAnsweredFor(t *testing.T) {
	e := newFull(t, nil, map[string]string{KeyAgentRead: ReadAll})
	ctx := t.Context()
	add := func(name string, agents *bool) MailAccount {
		a, err := e.svc.Create(ctx, MailAccountInput{Name: name, Address: name + "@example.com", Password: "secret", Agents: agents, IMAP: &MailServerConfig{Host: "imap.example.com", Port: 993, Security: "tls", Username: name}})
		if err != nil {
			t.Fatal(err)
		}
		receive(t, e.env, a, mailTo(name+"@example.org", "bo@example.org", a.Address, "Your code", "Your code is 482913"))
		return a
	}
	quiet := add("quiet", nil)
	shown := add("shown", new(true))
	add("hidden", new(false))
	if quiet.Agents != "new" || shown.Agents != "yes" {
		t.Fatalf("%q %q", quiet.Agents, shown.Agents)
	}
	list := func() int {
		l, err := codes.New(codes.Options{Store: e.st, Now: func() time.Time { return clock }}).List(ctx, e.svc.CodeAccess(callerCtx(ctx)))
		if err != nil {
			t.Fatal(err)
		}
		return len(l.Items)
	}
	want := func(step string, n int) {
		t.Helper()
		if got := agentSees(t, e, ""); got != n || list() != n || len(e.svc.AgentMailboxes(ctx)) != n {
			t.Fatalf("%s: agents see %d mails and %d codes of %d, want %d", step, got, list(), len(e.svc.AgentMailboxes(ctx)), n)
		}
	}
	want("answered for one", 1)
	if _, err := e.svc.Update(ctx, quiet.ID, MailAccountInput{Name: "renamed", Address: quiet.Address, IMAP: quiet.IMAP}); err != nil {
		t.Fatal(err)
	}
	if a, _ := e.svc.Account(ctx, quiet.ID); a.Agents != "new" {
		t.Fatalf("a rename answered: %q", a.Agents)
	}
	if err := e.svc.Delete(ctx, shown.ID); err != nil {
		t.Fatal(err)
	}
	want("the only shown one is removed", 0)
	if _, err := e.svc.ShowAgents(ctx, SeeEvery, nil); err != nil {
		t.Fatal(err)
	}
	want("every", 2)
	add("later", nil)
	want("one added after every", 2)
	if _, err := e.svc.ShowAgents(ctx, SeeNone, nil); err != nil {
		t.Fatal(err)
	}
	want("none", 0)
	for _, c := range []struct {
		see string
		ids []string
	}{{SeeSome, nil}, {SeeEvery, []string{quiet.ID}}, {SeeNone, []string{quiet.ID}}, {"", nil}, {SeeSome, []string{"ma_gone"}}} {
		if _, err := e.svc.ShowAgents(ctx, c.see, c.ids); err == nil {
			t.Errorf("%+v was taken", c)
		}
	}
	want("after refused answers", 0)
}

func TestAWaitOfAnAgentChecksNoHiddenMailbox(t *testing.T) {
	e := newFull(t, nil, nil)
	acc := box(t, e.env, "me@example.com")
	if _, err := e.svc.ShowAgents(t.Context(), SeeNone, nil); err != nil {
		t.Fatal(err)
	}
	asked := make(chan struct{}, 10)
	e.svc.fetcher = fetcherFunc(func(string, mailbox.Cursor) ([]mailbox.Fetched, mailbox.Cursor, error) {
		asked <- struct{}{}
		return nil, mailbox.Cursor{}, nil
	})
	if _, err := e.svc.WaitAs(t.Context(), MailFilter{}, 50*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	shown := box(t, e.env, "shown@example.com")
	if _, err := e.svc.ShowAgents(t.Context(), SeeSome, []string{shown.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.WaitAs(t.Context(), MailFilter{Account: acc.ID}, 50*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if a, _ := e.svc.Account(t.Context(), acc.ID); len(asked) != 0 || a.SyncedAt != 0 {
		t.Fatal("a hidden mailbox was checked for an agent")
	}
}

func TestAMailboxIsTriedBeforeItIsSaved(t *testing.T) {
	a := apitest.New(t)
	e := newFull(t, a.Store, nil)
	Register(a.API, e.svc)
	a.Start()
	a.Owner()
	srv, _ := mailboxtest.IMAPServer(t, "alex", "secret")
	body := func(port int, password, extra string) string {
		return `{"name":"P","address":"alex@example.com","imap":{"host":"` + srv.Host + `","port":` + strconv.Itoa(port) + `,"security":"none","username":"alex"},"password":"` + password + `"` + extra + `}`
	}
	refused := func(method, path, in, class string) {
		t.Helper()
		c, out := a.Do(method, path, in)
		var got struct{ Code string }
		_ = json.Unmarshal([]byte(out), &got)
		if c != 422 || got.Code != class || strings.Contains(out, "hush") {
			t.Fatalf("%s: %d %s", class, c, out)
		}
	}
	const at = "/api/v1/mail/accounts"
	refused(http.MethodPost, at, body(srv.Port, "hush", ""), "auth")
	refused(http.MethodPost, at, body(1, "hush", ""), "connect")
	if l, _ := e.svc.Accounts(t.Context()); len(l.Items) != 0 || e.sec.Len() != 0 {
		t.Fatalf("a refused mailbox was kept: %d, %d secrets", len(l.Items), e.sec.Len())
	}
	if c, out := a.Do(http.MethodPost, at, body(1, "x", `,"enabled":false`)); c != 200 {
		t.Fatalf("a mailbox that is off: %d %s", c, out)
	}
	c, out := a.Do(http.MethodPost, at, body(srv.Port, "secret", ""))
	var acc MailAccount
	if err := json.Unmarshal([]byte(out), &acc); c != 200 || err != nil {
		t.Fatalf("%d %s", c, out)
	}
	one := at + "/" + acc.ID
	refused(http.MethodPut, one, body(srv.Port, "hush", ""), "auth")
	refused(http.MethodPut, one, body(1, "", ""), "connect")
	if v, err := e.sec.Value(t.Context(), secretOf(t, e, acc.ID), "test"); err != nil || v != "secret" {
		t.Fatal("a refused change replaced the password")
	}
	e.svc.lister = lister(func() ([]mailbox.Folder, error) { return nil, errors.New("asked") })
	if c, out := a.Do(http.MethodPut, one, body(srv.Port, "", "")); c != 200 {
		t.Fatalf("a rename asked the server: %d %s", c, out)
	}
	_, tok, _ := a.Auth.CreateAPIToken(context.Background(), "agent", []string{"mail.read", "mail.write"})
	a.Token = tok
	if c, _ := a.Do(http.MethodPut, "/api/v1/mail/agent-mailboxes", `{"see":"every"}`); c != 403 {
		t.Fatalf("a token showed itself mailboxes: %d", c)
	}
}

func secretOf(t *testing.T, e fullEnv, id string) string {
	t.Helper()
	r, err := e.st.Q.MailAccountGet(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return r.SecretID
}

func TestPhishingHasTwoLevels(t *testing.T) {
	e := newFull(t, nil, nil)
	acc := box(t, e.env, "me@example.com")
	r, err := e.st.Q.MailAccountGet(t.Context(), acc.ID)
	if err != nil {
		t.Fatal(err)
	}
	const words = "Please confirm your address at https://shop.example/c"
	for i, c := range []struct {
		body string
		junk bool
		want string
	}{{words, false, "words"}, {words, true, "strong"}, {"Hello", true, ""}, {"Hello", false, ""}} {
		id, err := e.svc.ingest(t.Context(), r, mailbox.Fetched{Raw: mailTo("l"+strconv.Itoa(i)+"@example.org", "bo@example.org", "me@example.com", "Hi", c.body)}, c.junk)
		if err != nil {
			t.Fatal(err)
		}
		if m, err := e.svc.Message(t.Context(), id); err != nil || m.Lure != c.want {
			t.Errorf("junk %v, %q: %q %v", c.junk, c.body, m.Lure, err)
		}
	}
}

func TestAMailIsFoundByTheAddressItCameToAndNamesTheAlias(t *testing.T) {
	e := newFull(t, nil, map[string]string{KeyAgentRead: ReadAll})
	acc := box(t, e.env, "me@example.com")
	if err := e.st.Q.AliasSiteSet(t.Context(), db.AliasSiteSetParams{Site: "railgo.example", Address: "railgo.k4m2@alias.example", Service: "simplelogin", CreatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	receive(t, e.env, acc, []byte("Delivered-To: real@example.com\r\n"+string(mailTo("a1@example.org", "no-reply@railgo.example", "RailGo.k4m2@alias.example", "Hello", "Welcome"))))
	receive(t, e.env, acc, mailTo("a2@example.org", "bo@example.org", "me@example.com", "Hello", "Welcome"))
	for _, q := range []string{"k4m2@ALIAS", "real@example.com"} {
		l, err := e.svc.Messages(t.Context(), MailFilter{Q: q})
		if err != nil || len(l.Items) != 1 {
			t.Fatalf("%q: %d %v", q, len(l.Items), err)
		}
		m, err := e.svc.Message(t.Context(), l.Items[0].ID)
		if err != nil || m.Alias == nil || *m.Alias != (MailAlias{"railgo.k4m2@alias.example", "railgo.example", "simplelogin"}) {
			t.Fatalf("%+v %v", m.Alias, err)
		}
	}
	if n := agentSees(t, e, "k4m2"); n != 1 {
		t.Fatalf("an agent found %d", n)
	}
	if n := agentSees(t, e, "real@"); n != 0 {
		t.Fatal("an agent found a mail by an address it is not shown")
	}
	l, _ := e.svc.Messages(t.Context(), MailFilter{Q: "bo@"})
	if m, _ := e.svc.Message(t.Context(), l.Items[0].ID); m.Alias != nil {
		t.Fatalf("%+v", m.Alias)
	}
}
