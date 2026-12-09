package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/mail"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/tasks"
)

const parcelSkill = `import { fn, artifacts, mail, step } from "popcan"
export const meta = { name: "Parcel", needs: ["mail", "artifacts"] }
export const track = fn({ why: "Read the inbox", needs: ["mail"] }, () => mail.search({ limit: 5 }))
export const keep = fn({ why: "Keep the inbox", needs: ["mail", "artifacts"] }, () => {
  const l = mail.search({ limit: 5 })
  step("saw " + l[0].snippet)
  artifacts.save("inbox", l)
  return l
})
export const note = fn({ why: "Keep a note", needs: ["artifacts"] }, () => { artifacts.text("note", "mine"); return "mine" })
export const plain = fn({ why: "Needs nothing" }, () => 1)
`

const secretCode = "739204"

type accessEnv struct {
	t     *testing.T
	a     *App
	srv   *httptest.Server
	owner string
	seen  map[string]bool
}

func newAccessEnv(t *testing.T) *accessEnv {
	t.Helper()
	ctx := context.Background()
	a, err := Build(ctx, config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	if _, err := a.Surfaces.Mail.Create(ctx, mail.MailAccountInput{Name: "Me", Address: "me@example.com", Kind: "webhook", HookProvider: "raw"}); err != nil {
		t.Fatal(err)
	}
	if err := a.Surfaces.Mail.Deliver(ctx, "x@example.org", []string{"me@example.com"}, []byte(codeLetter)); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Agents.Skills.Save(ctx, "parcel", scripthost.Files{"index.ts": parcelSkill}, "x", "Agent"); err != nil {
		t.Fatal(err)
	}
	setup, err := a.Auth.NewSetupToken(ctx, auth.PurposeSetup, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	owner, err := a.Auth.Setup(ctx, setup, "Owner", "correct horse battery", "")
	if err != nil {
		t.Fatal(err)
	}
	e := &accessEnv{t: t, a: a, srv: httptest.NewServer(a.Handler()), owner: owner, seen: map[string]bool{}}
	t.Cleanup(e.srv.Close)
	return e
}

func (e *accessEnv) approve() {
	e.t.Helper()
	rv, err := e.a.Agents.Skills.Review(e.t.Context(), "parcel")
	if err != nil {
		e.t.Fatal(err)
	}
	names := []string{}
	for _, f := range rv.Functions {
		names = append(names, f.Name)
	}
	if _, err := e.a.Agents.Skills.Approve(e.t.Context(), "parcel", names, rv.Shown); err != nil {
		e.t.Fatal(err)
	}
}

func (e *accessEnv) token(scopes ...string) (id, token string) {
	e.t.Helper()
	id, token, err := e.a.Auth.CreateAPIToken(e.t.Context(), "agent", scopes)
	if err != nil {
		e.t.Fatal(err)
	}
	return id, token
}

func (e *accessEnv) do(token, method, path, body string, out any) int {
	e.t.Helper()
	req, err := http.NewRequestWithContext(e.t.Context(), method, e.srv.URL+path, strings.NewReader(body))
	if err != nil {
		e.t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := e.srv.Client().Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	switch v := out.(type) {
	case nil:
	case *string:
		*v = string(b)
	default:
		if res.StatusCode == http.StatusOK {
			if err := json.Unmarshal(b, v); err != nil {
				e.t.Fatal(err)
			}
		}
	}
	return res.StatusCode
}

func (e *accessEnv) newRun() runs.SkillRun {
	e.t.Helper()
	l, err := e.a.Agents.Runs.List(e.t.Context(), "parcel", "", 500)
	if err != nil {
		e.t.Fatal(err)
	}
	var fresh []runs.SkillRun
	for _, r := range l {
		if e.seen[r.ID] {
			continue
		}
		e.seen[r.ID] = true
		if r, err = e.a.Agents.Runs.Wait(e.t.Context(), r.ID, 10*time.Second); err != nil {
			e.t.Fatal(err)
		}
		fresh = append(fresh, r)
	}
	if len(fresh) != 1 {
		e.t.Fatalf("%d new runs", len(fresh))
	}
	return fresh[0]
}

func (e *accessEnv) runCount() int {
	e.t.Helper()
	l, err := e.a.Agents.Runs.List(e.t.Context(), "parcel", "", 500)
	if err != nil {
		e.t.Fatal(err)
	}
	return len(l)
}

func TestWalletActionRunsOnlyApprovedCodeAsAnAgent(t *testing.T) {
	e := newAccessEnv(t)
	_ = e.a.Settings.Set(t.Context(), mail.KeyAgentRead, mail.ReadNothing)
	_, writer := e.token("skills.write", "wallet.write")
	var item struct{ ID string }
	if c := e.do(writer, http.MethodPost, "/api/v1/wallet/items", `{"kind":"order","title":"Earbuds","data":{},"actions":{"track":"parcel#track"}}`, &item); c != http.StatusOK {
		t.Fatal(c)
	}
	act := "/api/v1/wallet/items/" + item.ID + "/act"
	if c := e.do(e.owner, http.MethodPost, act, `{"action":"track"}`, nil); c != http.StatusForbidden || e.runCount() != 0 {
		t.Fatalf("unapproved code ran from a wallet item: %d, %d runs", c, e.runCount())
	}
	e.approve()
	if c := e.do(e.owner, http.MethodPost, act, `{"action":"track"}`, nil); c >= 300 {
		t.Fatalf("approved action refused: %d", c)
	}
	if r := e.newRun(); r.Status != runs.StatusFailed || strings.Contains(string(r.Result), secretCode) {
		t.Fatalf("a wallet action read mail the policy hides: %s", r.Status)
	}
}

func TestWidgetActionRunsOnlyApprovedCodeAsAnAgent(t *testing.T) {
	e := newAccessEnv(t)
	_ = e.a.Settings.Set(t.Context(), mail.KeyAgentRead, mail.ReadNothing)
	const path, body = "/api/v1/skills/parcel/functions/track/run", `{"source":"widget","waitMs":10000}`
	if c := e.do(e.owner, http.MethodPost, path, body, nil); c != http.StatusConflict || e.runCount() != 0 {
		t.Fatalf("unapproved code ran from a widget: %d", c)
	}
	e.approve()
	var asWidget, asOwner runs.SkillRun
	if c := e.do(e.owner, http.MethodPost, path, body, &asWidget); c != http.StatusOK || asWidget.Status != runs.StatusFailed {
		t.Fatalf("a widget action read mail the policy hides: %d %s", c, asWidget.Status)
	}
	if c := e.do(e.owner, http.MethodPost, path, `{"waitMs":10000}`, &asOwner); c != http.StatusOK || asOwner.Status != runs.StatusDone {
		t.Fatalf("the owner's own run failed: %d %s", c, asOwner.Status)
	}
	_, weak := e.token("skills.run")
	if c := e.do(weak, http.MethodPost, path, body, nil); c != http.StatusForbidden {
		t.Fatalf("a token used a widget run to reach mail: %d", c)
	}
}

func taskBody(ref, event string) string {
	return `{"name":"Parcel","kind":"script","enabled":true,"ref":"` + ref + `","event":"` + event + `"}`
}

func TestTasksNeverWidenAToken(t *testing.T) {
	e := newAccessEnv(t)
	e.approve()
	ctx := t.Context()
	_, weak := e.token("tasks.*", "skills.read", "skills.run")
	if c := e.do(weak, http.MethodPost, "/api/v1/skills/parcel/functions/track/run", `{}`, nil); c != http.StatusForbidden {
		t.Fatal(c)
	}
	if c := e.do(weak, http.MethodPost, "/api/v1/tasks", taskBody("parcel#track", "device-started"), nil); c != http.StatusForbidden {
		t.Errorf("created a task with a need the token lacks: %d", c)
	}
	var own, mine tasks.Task
	if c := e.do(weak, http.MethodPost, "/api/v1/tasks", taskBody("parcel#plain", "device-started"), &own); c != http.StatusOK {
		t.Fatal(c)
	}
	if c := e.do(weak, http.MethodPut, "/api/v1/tasks/"+own.ID, taskBody("parcel#track", "device-started"), nil); c != http.StatusForbidden {
		t.Errorf("edited a need the token lacks into a task: %d", c)
	}

	if c := e.do(e.owner, http.MethodPost, "/api/v1/tasks", taskBody("parcel#track", "apk-installed"), &mine); c != http.StatusOK {
		t.Fatal(c)
	}
	path := "/api/v1/tasks/" + mine.ID
	for name, call := range map[string][3]string{
		"run":    {http.MethodPost, path + "/run", ""},
		"enable": {http.MethodPost, path + "/enabled", `{"enabled":true}`},
		"edit":   {http.MethodPut, path, taskBody("parcel#track", "apk-installed")},
	} {
		if c := e.do(weak, call[0], call[1], call[2], nil); c != http.StatusForbidden {
			t.Errorf("%s of the owner's task without mail.read: %d", name, c)
		}
	}
	if n := e.a.Agents.Tasks.Fire(ctx, "apk-installed"); n != 1 || e.newRun().Status != runs.StatusDone {
		t.Fatalf("the owner's task stopped working: %d", n)
	}
	if c := e.do(weak, http.MethodPost, path+"/enabled", `{"enabled":false}`, nil); c != http.StatusOK {
		t.Errorf("a token could not turn a task off: %d", c)
	}
	if c := e.do(weak, http.MethodPost, "/api/v1/tasks", `{"name":"Ask","kind":"agent","enabled":true,"prompt":"Summarise","event":"apk-installed"}`, nil); c != http.StatusForbidden {
		t.Errorf("drove the built-in agent without agent.chat: %d", c)
	}
}

func TestTokenTasksFollowTheTokensCurrentScopes(t *testing.T) {
	e := newAccessEnv(t)
	e.approve()
	ctx := t.Context()
	id, strong := e.token("tasks.*", "skills.read", "mail.read")
	fire := func() int { return e.a.Agents.Tasks.Fire(ctx, "apk-installed") }
	var task tasks.Task
	if c := e.do(strong, http.MethodPost, "/api/v1/tasks", taskBody("parcel#track", "apk-installed"), &task); c != http.StatusOK {
		t.Fatal(c)
	}
	if fire() != 1 || e.newRun().Status != runs.StatusDone {
		t.Fatal("a token's own task did not run")
	}
	var seen string
	if c := e.do(strong, http.MethodGet, "/api/v1/runs?task="+task.ID, "", &seen); c != http.StatusOK || !strings.Contains(seen, secretCode) {
		t.Fatalf("a token cannot see the run of its task: %d", c)
	}
	setScopes := func(s string) {
		if _, err := e.a.Store.DB.ExecContext(ctx, "UPDATE api_tokens SET scopes = ? WHERE id = ?", s, id); err != nil {
			t.Fatal(err)
		}
	}
	setScopes(`["tasks.*","skills.read"]`)
	if n := fire(); n != 0 || e.runCount() != 1 {
		t.Errorf("the task kept a scope its token lost: %d, %d runs", n, e.runCount())
	}
	if c := e.do(strong, http.MethodPut, "/api/v1/tasks/"+task.ID, taskBody("parcel#plain", "apk-installed"), nil); c != http.StatusOK {
		t.Fatal(c)
	}
	if fire() != 1 || e.newRun().Function != "plain" {
		t.Fatal("a task without needs did not run")
	}
	if err := e.a.Auth.RevokeAPIToken(ctx, id); err != nil {
		t.Fatal(err)
	}
	before := e.runCount()
	if n := fire(); n != 0 || e.runCount() != before {
		t.Errorf("the task of a revoked token ran: %d", n)
	}
	if c := e.do(e.owner, http.MethodPut, "/api/v1/tasks/"+task.ID, taskBody("parcel#track", "apk-installed"), nil); c != http.StatusOK {
		t.Fatal(c)
	}
	if fire() != 1 || e.newRun().Status != runs.StatusDone {
		t.Error("a task the owner saved did not run as the owner's")
	}
}

func TestRunsOfOthersStayPrivate(t *testing.T) {
	e := newAccessEnv(t)
	e.approve()
	_ = e.a.Settings.Set(t.Context(), mail.KeyAgentRead, mail.ReadNothing)
	var owned, own runs.SkillRun
	if c := e.do(e.owner, http.MethodPost, "/api/v1/skills/parcel/functions/keep/run", `{"waitMs":10000}`, &owned); c != http.StatusOK || !strings.Contains(string(owned.Result), secretCode) {
		t.Fatal(c, owned.Status)
	}
	var task tasks.Task
	if c := e.do(e.owner, http.MethodPost, "/api/v1/tasks", taskBody("parcel#plain", "apk-installed"), &task); c != http.StatusOK {
		t.Fatal(c)
	}
	e.seen[owned.ID] = true
	e.a.Agents.Tasks.Fire(t.Context(), "apk-installed")
	_ = e.newRun()

	_, a := e.token("skills.*", "tasks.*", "shell.read", "data.write")
	_, b := e.token("skills.*", "tasks.*", "shell.read")
	if c := e.do(a, http.MethodPost, "/api/v1/skills/parcel/functions/note/run", `{"waitMs":10000}`, &own); c != http.StatusOK || own.Status != runs.StatusDone {
		t.Fatal(c, own.Status)
	}
	var body string
	for _, p := range []string{
		"/api/v1/runs", "/api/v1/runs?skill=parcel", "/api/v1/runs?task=" + task.ID, "/api/v1/runs/" + owned.ID, "/api/v1/shell",
		"/api/v1/tasks", "/api/v1/tasks/" + task.ID, "/api/v1/skills/parcel/artifacts", "/api/v1/skills/parcel/artifacts/inbox",
	} {
		if e.do(a, http.MethodGet, p, "", &body); strings.Contains(body, secretCode) {
			t.Errorf("%s leaks an owner run", p)
		}
	}
	if e.do(a, http.MethodPost, "/api/v1/runs/"+owned.ID+"/cancel", "", &body); strings.Contains(body, secretCode) {
		t.Error("cancel leaks an owner run")
	}
	list := func(token, path string) int {
		t.Helper()
		var l []json.RawMessage
		if c := e.do(token, http.MethodGet, path, "", &l); c != http.StatusOK {
			t.Fatal(path, c)
		}
		return len(l)
	}
	for _, c := range []struct {
		who, token, path string
		want             int
	}{
		{"a token", a, "/api/v1/runs", 1},
		{"another token", b, "/api/v1/runs", 0},
		{"the owner", e.owner, "/api/v1/runs", 3},
		{"a token", a, "/api/v1/skills/parcel/artifacts", 1},
		{"another token", b, "/api/v1/skills/parcel/artifacts", 0},
		{"the owner", e.owner, "/api/v1/skills/parcel/artifacts", 2},
	} {
		if n := list(c.token, c.path); n != c.want {
			t.Errorf("%s sees %d of %s, want %d", c.who, n, c.path, c.want)
		}
	}
	for tok, want := range map[string]int{a: http.StatusOK, b: http.StatusNotFound, e.owner: http.StatusOK} {
		for _, p := range []string{"/api/v1/runs/" + own.ID, "/api/v1/skills/parcel/artifacts/note"} {
			if c := e.do(tok, http.MethodGet, p, "", nil); c != want {
				t.Errorf("%s: %d, want %d", p, c, want)
			}
		}
	}
}

func TestSkillMailSendsOnlyFromMailboxesAgentsMayUse(t *testing.T) {
	ctx := context.Background()
	a, err := Build(ctx, config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	for _, name := range []string{"first", "second"} {
		if _, err := a.Surfaces.Mail.Create(ctx, mail.MailAccountInput{
			Name: name, Address: name + "@example.com", Kind: "webhook", HookProvider: "raw",
			SMTP: &mail.MailServerConfig{Host: "smtp.example.com", Port: 465, Security: "tls", Username: name}, SMTPPassword: "test-only",
		}); err != nil {
			t.Fatal(err)
		}
	}
	l, err := a.Surfaces.Mail.Accounts(ctx)
	if err != nil || len(l.Items) != 2 {
		t.Fatal(err, len(l.Items))
	}
	hidden, allowed := l.Items[0], l.Items[1]
	_ = a.Settings.Set(ctx, mail.KeyAgentRead, mail.ReadNothing)
	_ = a.Settings.Set(ctx, mail.KeyAgentSend, mail.SendAsk)
	if err := a.Settings.Set(ctx, mail.KeyAgentMailboxes, allowed.ID); err != nil {
		t.Fatal(err)
	}
	m, agent := a.skillMail(), skills.CommCaller{ID: "tok_1"}
	send := func(from string) error {
		r, err := m.Send(ctx, agent, skills.MailDraft{To: []string{"bo@example.net"}, Subject: "Hi", Text: "Hello", From: from})
		if err == nil && r.Status != skills.SendPending {
			t.Errorf("sent without an approval: %+v", r)
		}
		return err
	}
	for _, from := range []string{"", allowed.Address} {
		if err := send(from); err != nil {
			t.Errorf("the allowed mailbox was not used: %v", err)
		}
	}
	for _, from := range []string{hidden.Address, "nobody@example.com"} {
		if err := send(from); !errors.Is(err, skills.ErrCommInvalid) {
			t.Errorf("a hidden mailbox and an unknown address differ: %v", err)
		}
	}
	_ = a.Settings.Set(ctx, mail.KeyAgentSend, mail.SendNever)
	for _, from := range []string{"", allowed.Address, "nobody@example.com"} {
		if err := send(from); !errors.Is(err, skills.ErrCommDenied) {
			t.Errorf("with sending off: %v", err)
		}
	}
}

func TestRefusedTokenTaskTellsTheOwner(t *testing.T) {
	e := newAccessEnv(t)
	e.approve()
	ctx := t.Context()
	id, token := e.token("tasks.*", "skills.read")
	var task tasks.Task
	if c := e.do(token, http.MethodPost, "/api/v1/tasks", taskBody("parcel#plain", "apk-installed"), &task); c != http.StatusOK {
		t.Fatal(c)
	}
	if e.a.Agents.Tasks.Fire(ctx, "apk-installed") != 1 || e.newRun().Status != runs.StatusDone {
		t.Fatal("the task did not run")
	}
	refused := func(want string) {
		t.Helper()
		if n := e.a.Agents.Tasks.Fire(ctx, "apk-installed"); n != 0 || e.runCount() != 1 {
			t.Fatalf("%d started", n)
		}
		got, err := e.a.Agents.Tasks.Get(ctx, task.ID)
		if err != nil || got.LastStatus != runs.StatusFailed || got.LastRunID != "" {
			t.Errorf("%+v %v", got, err)
		}
		var inbox string
		if c := e.do(e.owner, http.MethodGet, "/api/v1/inbox", "", &inbox); c != http.StatusOK || !strings.Contains(inbox, want) {
			t.Errorf("the owner was not told %q: %d", want, c)
		}
	}
	if _, err := e.a.Agents.Skills.Save(ctx, "parcel", scripthost.Files{"index.ts": parcelSkill + "\nexport const x = 1\n"}, "x", "Agent"); err != nil {
		t.Fatal(err)
	}
	refused("waits for your approval")
	if err := e.a.Auth.RevokeAPIToken(ctx, id); err != nil {
		t.Fatal(err)
	}
	refused("revoked or has expired")
}
