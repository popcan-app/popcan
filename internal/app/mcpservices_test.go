package app

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/popcan-app/popcan/internal/calendar"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/mail"
	"github.com/popcan-app/popcan/internal/numbers"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/sendlimits"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
)

func (e *signInEnv) service(name, body string) string {
	e.t.Helper()
	if status, b := e.send(e.owner, http.MethodPost, "/api/v1/mcp-services", body); status != http.StatusOK {
		e.t.Fatalf("%d %s", status, b)
	}
	return e.serviceKey(name)
}

func (e *signInEnv) serviceKey(name string) string {
	e.t.Helper()
	status, b := e.send(e.owner, http.MethodPost, "/api/v1/mcp-services/"+name+"/keys", `{"name":"Claude"}`)
	var k struct{ Key string }
	if json.Unmarshal([]byte(b), &k) != nil || k.Key == "" {
		e.t.Fatalf("%d", status)
	}
	return k.Key
}

func (e *signInEnv) dial(path, token string) (*sdk.ClientSession, error) {
	c := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "1"}, nil)
	s, err := c.Connect(context.Background(), &sdk.StreamableClientTransport{Endpoint: e.srv.URL + path, MaxRetries: -1, DisableStandaloneSSE: true, HTTPClient: &http.Client{Transport: wiretap{token, e.wire}}}, nil)
	if err == nil {
		e.t.Cleanup(func() { _ = s.Close() })
	}
	return s, err
}

func (e *signInEnv) program(name, key string) *sdk.ClientSession {
	e.t.Helper()
	s, err := e.dial("/mcp/"+name, key)
	if err != nil {
		e.t.Fatal(err)
	}
	return s
}

func said(res *sdk.CallToolResult) string {
	var b strings.Builder
	for _, c := range res.Content {
		if x, ok := c.(*sdk.TextContent); ok {
			b.WriteString(x.Text)
		}
	}
	return b.String()
}

const shopService = `{"name":"shop","title":"Shop","tools":[
{"name":"pay","function":"com-example-shop#pay","fixed":{"size":"M"},"rights":{"needs":["devices.control","apps:com.example.shop"],"hosts":[],"risk":["pays"],"mutates":true}},
{"name":"work_events","ready":"calendar_list","fixed":{"calendar":"Work"}}]}`

func TestAServiceKeyOpensItsAddressAndNothingElse(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	e.payingSkill()
	key := e.service("shop", shopService)
	other := e.service("empty", `{"name":"empty","title":"Empty","tools":[]}`)
	_, token, err := e.a.Auth.CreateAPIToken(t.Context(), "Dev", []string{"*"})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Work", "Private"} {
		at := time.Now().Unix() + 3600
		if _, err := e.a.Surfaces.Calendar.Create(t.Context(), calendar.CalendarInput{Calendar: name, Title: name + " event", Start: at, End: at + 60}); err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range [][2]string{{"/mcp", key}, {"/mcp/empty", key}, {"/mcp/shop", other}, {"/mcp/shop", token}, {"/mcp/shop", e.owner}, {"/mcp/shop", ""}, {"/mcp/none", key}} {
		if _, err := e.dial(d[0], d[1]); err == nil {
			t.Errorf("%s let a wrong key in", d[0])
		}
	}
	for _, p := range []string{"/api/v1/mcp-services", "/api/v1/calendar", "/api/v1/skills", "/api/v1/stash"} {
		if status, _ := e.send(key, http.MethodGet, p, ""); status != http.StatusUnauthorized {
			t.Errorf("%s: %d", p, status)
		}
	}
	for _, r := range [][3]string{{http.MethodGet, "", ""}, {http.MethodGet, "/ready-tools", ""}, {http.MethodPost, "", `{"name":"mine","title":"Mine","tools":[]}`}, {http.MethodPut, "/shop", `{"title":"Mine","tools":[]}`}, {http.MethodPost, "/shop/keys", `{"name":"Mine"}`}, {http.MethodDelete, "/shop", ""}} {
		if status, _ := e.send(token, r[0], "/api/v1/mcp-services"+r[1], r[2]); status != http.StatusForbidden {
			t.Errorf("a token got %d for %s %s", status, r[0], r[1])
		}
	}
	s := e.program("shop", key)
	l, err := s.ListTools(t.Context(), nil)
	if err != nil || len(l.Tools) != 3 || l.Tools[0].Name != "pay" || l.Tools[1].Name != "runs_wait" || l.Tools[2].Name != "work_events" {
		t.Fatalf("%+v %v", l, err)
	}
	if b, _ := json.Marshal(l.Tools[0].InputSchema); strings.Contains(string(b), "size") || !strings.Contains(string(b), "amount") {
		t.Fatalf("%s", b)
	}
	res, err := s.CallTool(t.Context(), &sdk.CallToolParams{Name: "work_events"})
	if err != nil || res.IsError || !strings.Contains(said(res), "Work event") || strings.Contains(said(res), "Private") {
		t.Fatal(said(res), err)
	}
	if res, _ := e.call(s, "work_events", map[string]any{"calendar": "Private"}); !res.IsError || strings.Contains(said(res), "Private event") {
		t.Fatal(said(res))
	}
	for _, name := range []string{"calendar_list", "com-example-shop#drop", "skill_run"} {
		if res, err := s.CallTool(t.Context(), &sdk.CallToolParams{Name: name, Arguments: json.RawMessage(`{}`)}); err == nil && !res.IsError {
			t.Errorf("%s ran", name)
		}
	}
	e.set("mcp.enabled", "false")
	if _, err := e.dial("/mcp/shop", key); err == nil {
		t.Fatal("MCP is off and the service answers")
	}
}

func TestAServiceWaitsForTheOwnerToPay(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	e.payingSkill()
	e.set("approvals.pays", "true")
	key := e.service("shop", shopService)
	second := e.serviceKey("shop")
	s := e.program("shop", key)
	pay := func() string {
		res, out := e.call(s, "pay", map[string]any{"amount": 12})
		id, _ := out["run"].(string)
		if res.IsError || out["status"] != runs.StatusWaiting || id == "" {
			t.Fatal(said(res))
		}
		return id
	}
	id := pay()
	if e.taps() != 0 {
		t.Fatal("it paid before the owner's answer")
	}
	if res, _ := e.call(e.program("shop", second), "runs_wait", map[string]any{"run": id, "timeoutMs": 0}); !res.IsError {
		t.Fatal("another program sees the run:", said(res))
	}
	e.allow(id)
	if r := e.ended(id); r.Status != runs.StatusDone || r.CallerKind != skills.CallerService || e.taps() != 1 {
		t.Fatalf("%+v, %d taps", r, e.taps())
	}
	if res, _ := e.call(s, "runs_wait", map[string]any{"run": id, "timeoutMs": 0}); res.IsError || said(res) != `"paid M"` {
		t.Fatal(said(res))
	}
	id = pay()
	var v struct{ Keys []struct{ ID string } }
	if _, b := e.send(e.owner, http.MethodPut, "/api/v1/mcp-services/shop", `{"title":"Shop","tools":[]}`); json.Unmarshal([]byte(b), &v) != nil || len(v.Keys) != 2 {
		t.Fatal(b)
	}
	e.allow(id)
	if r := e.ended(id); r.Status == runs.StatusDone || e.taps() != 1 {
		t.Fatalf("a tool taken off the list went on: %+v, %d taps", r, e.taps())
	}
}

func TestAServiceSendsUpToItsOwnLimit(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	const tool = `"title":"Texts","limits":{"perMinute":60,"perDay":100,"sendsPerDay":1},"tools":[{"name":"text","function":"texts#text","rights":{"needs":["sms.send"],"hosts":[],"risk":["sends"],"mutates":true}}]`
	key := e.service("texts", `{"name":"texts",`+tool+`}`)
	s := e.program("texts", key)
	send := func(text string) (string, string) {
		res, out := e.call(s, "text", map[string]any{"texts": []string{text}})
		id, _ := out["run"].(string)
		return id, said(res)
	}
	id, text := send("one")
	if id != "" {
		t.Logf("the first text asks: %s", text)
		e.answer(inbox.AllowOnce)
		e.ended(id)
	}
	services, err := e.a.Agents.Services.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	rows, err := e.a.Store.Q.ListMCPServices(t.Context())
	if err != nil || len(services) != 1 || e.used(sendlimits.SMS, rows[0].ID) != 1 {
		t.Fatalf("%+v %v", services, err)
	}
	id, text = send("two")
	if id == "" || e.used(sendlimits.SMS, rows[0].ID) != 1 {
		t.Fatal("past its limit without the owner:", text)
	}
}

const readsTexts = `import { fn, sms } from "popcan"
export const meta = { name: "Reads", needs: ["sms"] }
export const read = fn({ why: "Read", needs: ["sms"] }, () => sms.list({ limit: 9 }))
`

func TestAServiceDoesNotReadCodes(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	if _, err := e.a.Agents.Skills.Save(t.Context(), "reads", scripthost.Files{"index.ts": readsTexts}, "x", "Agent"); err != nil {
		t.Fatal(err)
	}
	e.approve("reads")
	e.set(numbers.KeyReadSMS, numbers.ReadEverything)
	q, now := e.a.Store.Q, time.Now().Unix()
	thread, err := q.TelThreadUpsert(t.Context(), db.TelThreadUpsertParams{ID: "tt_1", LineID: e.line, Peer: "+15550142", LastText: "x", LastDir: "in", LastAt: now})
	if err != nil {
		t.Fatal(err)
	}
	for text, code := range map[string]string{"Your code is 482913": "482913", "The table is booked for eight": ""} {
		if _, err := q.TelMessageInsert(t.Context(), db.TelMessageInsertParams{ID: "ts_" + code, ThreadID: thread, Direction: "in", Text: text, Code: code, RemoteID: "r" + code, Source: "poll", At: now, CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	key := e.service("reads", `{"name":"reads","title":"Reads","tools":[{"name":"read","function":"reads#read","rights":{"needs":["sms"],"hosts":[],"risk":[],"mutates":false}}]}`)
	res, _ := e.call(e.program("reads", key), "read", map[string]any{})
	if out := said(res); res.IsError || strings.Contains(out, "482913") || !strings.Contains(out, "booked for eight") {
		t.Fatal(out)
	}
}

func TestACallerFromOutsideDoesNotReadCodesInLetters(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	ctx := t.Context()
	if _, err := e.a.Surfaces.Mail.Create(ctx, mail.MailAccountInput{Name: "Me", Address: "me@example.com", Kind: "webhook", HookProvider: "raw"}); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{codeLetter, plainLetter} {
		if err := e.a.Surfaces.Mail.Deliver(ctx, "x@example.org", []string{"me@example.com"}, []byte(raw)); err != nil {
			t.Fatal(err)
		}
	}
	e.set(mail.KeyAgentRead, mail.ReadAll)
	m := e.a.skillMail()
	all, err := m.Search(ctx, skills.CommCaller{ID: "svk_1", Outside: true}, skills.MailQuery{Limit: 50})
	if err != nil || len(all) != 2 {
		t.Fatal(all, err)
	}
	for _, x := range all {
		b, err := m.Read(ctx, skills.CommCaller{ID: "svk_1", Outside: true}, x.ID)
		if out := string(mustJSON([]any{b, all})); err != nil || strings.Contains(out, "739204") {
			t.Error(out, err)
		}
	}
}
