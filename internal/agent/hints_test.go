package agent_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/agentcli"
	"github.com/popcan-app/popcan/internal/agentcli/fake"
	"github.com/popcan-app/popcan/internal/agentcli/gateway"
	"github.com/popcan-app/popcan/internal/agentcli/host"
	"github.com/popcan-app/popcan/internal/ai"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/usage"
)

const goodHints = `{"title":"Milk order","replies":["Order two","Show the price"]}`

type hinter struct {
	mu     sync.Mutex
	calls  []ai.ExtractCall
	by     []ai.Caller
	answer func(n int) (string, error)
	gate   chan struct{}
	over   int
}

func (h *hinter) extract(ctx context.Context, c ai.Caller, r ai.ExtractCall) (json.RawMessage, int64, error) {
	if !c.Consent(ctx, false) {
		return nil, 0, ai.ErrConsent
	}
	h.mu.Lock()
	h.calls, h.by = append(h.calls, r), append(h.by, c)
	n, gate := len(h.calls), h.gate
	h.mu.Unlock()
	defer func() { h.mu.Lock(); h.over++; h.mu.Unlock() }()
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return nil, 0, ctx.Err()
		}
	}
	if h.answer == nil {
		return json.RawMessage(goodHints), 1, nil
	}
	s, err := h.answer(n)
	return json.RawMessage(s), 1, err
}

func (h *hinter) count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.over
}

type hintEnv struct {
	env
	h *hinter
}

func hinted(t *testing.T) hintEnv {
	t.Helper()
	x := hintEnv{h: &hinter{}}
	x.env = bareWith(t, false, func(d *agent.Deps) { d.Extract = x.h.extract })
	x.change(func(s *agent.Settings) { s.Hints, s.DailyBudget = true, 1_000_000 })
	c, err := x.svc.Connect(t.Context(), agent.NewConnection{Name: "Main", Provider: agent.ProviderAnthropic, Model: "m", APIKey: "k"})
	if err != nil {
		t.Fatal(err)
	}
	x.conn = c
	return x
}

// watch opens the chat like a panel does, until the test ends.
func (e env) watch(t *testing.T, id string) {
	t.Helper()
	ctx, stop := context.WithCancel(t.Context())
	mux := http.NewServeMux()
	mux.Handle("GET /api/v1/agent/chats/{id}/events", agent.StreamOf(e.svc))
	srv := httptest.NewServer(mux)
	t.Cleanup(func() { stop(); srv.Close() })
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/v1/agent/chats/"+id+"/events", nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatal(res, err)
	}
	t.Cleanup(func() { _ = res.Body.Close() })
}

func (e env) say(t *testing.T, id, text string) {
	t.Helper()
	ctx := agent.OwnerWrote(t.Context())
	if _, err := e.svc.Send(ctx, id, text); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Wait(ctx, id, 10*time.Second); err != nil {
		t.Fatal(err)
	}
}

func (e env) view(t *testing.T, id string) agent.ChatView {
	t.Helper()
	v, err := e.svc.View(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func (e env) fresh(t *testing.T, source string) string {
	t.Helper()
	c, err := e.svc.Create(t.Context(), "", source, "")
	if err != nil {
		t.Fatal(err)
	}
	return c.ID
}

func TestAnAnswerNamesTheChatAndSuggestsReplies(t *testing.T) {
	x := hinted(t)
	id := x.fresh(t, agent.SourceChat)
	x.watch(t, id)
	x.say(t, id, "Order milk")
	until(t, "the replies come", func() bool { return len(x.view(t, id).Replies) == 2 })
	v := x.view(t, id)
	if v.Chat.Title != "Milk order" || v.Chat.TitleBy != agent.TitleModel || len(v.Items) != 2 {
		t.Fatalf("%+v", v)
	}
	x.h.mu.Lock()
	c, by := x.h.calls[0], x.h.by[0]
	x.h.mu.Unlock()
	if by.Popcan != agent.SourceHints || by.Connection != x.conn.ID || c.Role != ai.Fast || c.MaxTokens != 600 || !strings.Contains(c.Prompt, "Order milk") || !strings.Contains(c.Prompt, "done") {
		t.Fatalf("%+v %+v", by, c)
	}
	x.asks.mu.Lock()
	x.asks.open = []inbox.InboxItem{{ID: "inb_1", Kind: inbox.KindApproval, Chat: id}}
	x.asks.mu.Unlock()
	if r := x.view(t, id).Replies; len(r) != 0 {
		t.Fatal("replies beside an open card:", r)
	}
	x.asks.answered("inb_1")
	x.model.gate = make(chan struct{})
	if _, err := x.svc.Send(t.Context(), id, "More"); err != nil {
		t.Fatal(err)
	}
	if r := x.view(t, id).Replies; len(r) != 0 {
		t.Fatal("replies of an older answer:", r)
	}
	close(x.model.gate)
	until(t, "the second request is over", func() bool { return x.h.count() == 2 })
	x.h.mu.Lock()
	defer x.h.mu.Unlock()
	if strings.Contains(string(x.h.calls[1].Schema), "title") {
		t.Fatal("a named chat is named again")
	}
}

func TestNobodyWatchesSoOnlyTheTitleIsAskedFor(t *testing.T) {
	x := hinted(t)
	id := x.fresh(t, agent.SourceChat)
	x.say(t, id, "Order milk")
	until(t, "the title comes", func() bool { return x.view(t, id).Chat.TitleBy == agent.TitleModel })
	x.h.mu.Lock()
	if strings.Contains(string(x.h.calls[0].Schema), "replies") {
		t.Error("replies nobody sees")
	}
	x.h.mu.Unlock()
	agent.Register(x.api.API, x.svc)
	x.api.Start()
	token := x.api.Owner()
	res, _ := listen(t, x.env, id, token)
	defer func() { _ = res.Body.Close() }()
	until(t, "the replies come when the owner opens the chat", func() bool { return len(x.view(t, id).Replies) == 2 })
	again, _ := listen(t, x.env, id, token)
	defer func() { _ = again.Body.Close() }()
	time.Sleep(50 * time.Millisecond)
	if n := x.h.count(); n != 2 {
		t.Fatal("the same answer is asked about again:", n)
	}
}

func TestChatsWithoutHints(t *testing.T) {
	for name, tc := range map[string]struct {
		source string
		edit   func(x hintEnv, id string)
	}{
		"a task":       {source: agent.SourceTask},
		"a repair":     {source: agent.SourceRepair},
		"assist":       {source: agent.SourceAssist},
		"switched off": {source: agent.SourceChat, edit: func(x hintEnv, _ string) { x.change(func(s *agent.Settings) { s.Hints = false }) }},
		"an open card": {source: agent.SourceChat, edit: func(x hintEnv, id string) {
			x.asks.open = []inbox.InboxItem{{ID: "inb_1", Kind: inbox.KindQuestion, Chat: id}}
		}},
		"an error": {source: agent.SourceChat, edit: func(x hintEnv, _ string) {
			x.model.turns = []agent.Response{{StopReason: agent.StopRefusal, Content: []agent.Block{{Type: agent.BlockText, Text: "no"}}}}
		}},
		"no budget left": {source: agent.SourceChat, edit: func(x hintEnv, _ string) { x.change(func(s *agent.Settings) { s.DailyBudget = 1 }) }},
	} {
		t.Run(name, func(t *testing.T) {
			x := hinted(t)
			id := x.fresh(t, tc.source)
			if tc.edit != nil {
				tc.edit(x, id)
			}
			x.watch(t, id)
			x.say(t, id, "Order milk")
			time.Sleep(50 * time.Millisecond)
			x.h.mu.Lock()
			defer x.h.mu.Unlock()
			if len(x.h.calls) != 0 {
				t.Fatalf("%+v", x.h.calls)
			}
		})
	}
}

func TestWhoIsAskedForHints(t *testing.T) {
	x := hinted(t)
	local, err := x.svc.Connect(t.Context(), agent.NewConnection{Name: "Here", Provider: agent.ProviderCompatible, Model: "small", BaseURL: "http://127.0.0.1:9/v1"})
	if err != nil {
		t.Fatal(err)
	}
	id := x.fresh(t, agent.SourceChat)
	if _, err := x.svc.Pick(t.Context(), id, local.ID, ""); err != nil {
		t.Fatal(err)
	}
	x.watch(t, id)
	x.say(t, id, "Order milk")
	until(t, "the title comes", func() bool { return x.view(t, id).Chat.TitleBy == agent.TitleModel })
	x.say(t, id, "Order bread")
	time.Sleep(50 * time.Millisecond)
	x.h.mu.Lock()
	if len(x.h.calls) != 1 || strings.Contains(string(x.h.calls[0].Schema), "replies") || x.h.by[0].Connection != local.ID {
		t.Errorf("%+v", x.h.calls)
	}
	x.h.mu.Unlock()
	if err := x.q.PutModelRole(t.Context(), db.PutModelRoleParams{Role: "fast", Connection: x.conn.ID}); err != nil {
		t.Fatal(err)
	}
	x.say(t, id, "Order tea")
	until(t, "the role for quick work gives replies", func() bool { return len(x.view(t, id).Replies) == 2 })
	x.h.mu.Lock()
	defer x.h.mu.Unlock()
	if x.h.by[1].Connection != "" {
		t.Errorf("%+v", x.h.by[1])
	}
}

func TestAGreetingIsAskedAboutThreeTimes(t *testing.T) {
	x := hinted(t)
	x.h.answer = func(int) (string, error) { return `{"title":""}`, nil }
	id := x.fresh(t, agent.SourceChat)
	for n := 1; n <= 5; n++ {
		x.say(t, id, "Hello")
		want := min(n, 3)
		until(t, "the request is over", func() bool {
			r, err := x.q.GetAgentChat(t.Context(), id)
			return err == nil && x.h.count() == want && r.TitleTries == int64(want)
		})
	}
	time.Sleep(50 * time.Millisecond)
	if c := x.view(t, id).Chat; x.h.count() != 3 || c.Title != "Hello" || c.TitleBy != agent.TitleFirst {
		t.Fatal(x.h.count(), c)
	}
}

func TestThreeFailuresEndTheRequests(t *testing.T) {
	x := hinted(t)
	x.h.answer = func(int) (string, error) { return "", ai.ErrCut }
	for n := 1; n <= 5; n++ {
		id := x.fresh(t, agent.SourceChat)
		x.say(t, id, "Order milk")
		want := int64(1)
		if n > 3 {
			time.Sleep(30 * time.Millisecond)
			want = 0
		}
		until(t, "the failure is kept", func() bool {
			r, err := x.q.GetAgentChat(t.Context(), id)
			return err == nil && r.TitleTries == want
		})
	}
	if n := x.h.count(); n != 3 {
		t.Fatal(n)
	}
	if _, err := x.svc.SetModel(t.Context(), x.conn.ID, "other"); err != nil {
		t.Fatal(err)
	}
	x.say(t, x.fresh(t, agent.SourceChat), "Order milk")
	until(t, "another model is asked", func() bool { return x.h.count() == 4 })
}

func TestANewMessageEndsTheRequest(t *testing.T) {
	x := hinted(t)
	x.h.gate = make(chan struct{})
	id := x.fresh(t, agent.SourceChat)
	x.watch(t, id)
	x.say(t, id, "Order milk")
	until(t, "the request begins", func() bool { x.h.mu.Lock(); defer x.h.mu.Unlock(); return len(x.h.calls) == 1 })
	x.model.gate = make(chan struct{})
	if _, err := x.svc.Send(t.Context(), id, "And bread"); err != nil {
		t.Fatal(err)
	}
	until(t, "it is cancelled", func() bool { return x.h.count() == 1 })
	if r, _ := x.q.GetAgentChat(t.Context(), id); r.TitleTries != 0 || r.Replies != "[]" {
		t.Fatalf("%+v", r)
	}
	close(x.model.gate)
}

func TestTheOwnersNameWinsOverALateTitle(t *testing.T) {
	x := hinted(t)
	x.h.answer = func(int) (string, error) { return `{"title":"Of a model"}`, nil }
	owner := agent.AsOwner(t.Context())
	for range 100 {
		id := x.fresh(t, agent.SourceChat)
		x.say(t, id, "Order milk")
		title := "Of the owner"
		if _, err := x.svc.Update(owner, id, agent.ChatChange{Title: &title}); err != nil {
			t.Fatal(err)
		}
		if err := x.svc.Settle(t.Context()); err != nil {
			t.Fatal(err)
		}
		if c := x.view(t, id).Chat; c.Title != title || c.TitleBy != agent.TitleOwner {
			t.Fatalf("%+v", c)
		}
	}
}

func TestASuggestedReplyDecidesNothing(t *testing.T) {
	x := hinted(t)
	id := x.fresh(t, agent.SourceChat)
	x.say(t, id, "Order milk")
	x.asks.mu.Lock()
	x.asks.open = []inbox.InboxItem{{ID: "inb_pay", Kind: inbox.KindApproval, Chat: id}}
	x.asks.mu.Unlock()
	x.say(t, id, "Yes, pay")
	if p := x.view(t, id).Pending; len(p) != 1 || p[0].ID != "inb_pay" {
		t.Fatalf("%+v", p)
	}
}

func smallRuns(t *testing.T, a fake.Adapter) extEnv {
	t.Helper()
	x := extEnv{rt: &fake.Runtime{SignedIn: true}, gw: gateway.New(gateway.Options{Port: -1})}
	x.h = host.New(host.Options{Registry: agentcli.Registry{a}, Runtime: x.rt, Gateway: x.gw})
	t.Cleanup(func() { _ = x.h.Close() })
	x.env = bareWith(t, false, func(d *agent.Deps) {
		d.External, d.Hidden = x.h, "[secret]"
		d.Hide = func(s string, _ bool) string { return strings.ReplaceAll(s, "hunter2", "[secret]") }
	})
	x.change(func(s *agent.Settings) { s.Hints, s.DailyBudget = true, 1_000_000 })
	c, err := x.svc.ConnectExternal(t.Context(), fake.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	x.ext = c
	x.ready(t)
	return x
}

func TestAnAgentAppIsAskedInASmallRun(t *testing.T) {
	a := fake.New()
	a.Quick, a.Replies = "mini", true
	x := smallRuns(t, a)
	var mu sync.Mutex
	var small []agentcli.Turn
	var tools []string
	x.script(func(c *fake.CLI) {
		if !c.Turn.Quick {
			c.Session("s1")
			c.Say("Two or three litres?")
			c.Usage(30, 5)
			c.End("done", 0)
			return
		}
		mu.Lock()
		small = append(small, c.Turn)
		tools = append(tools, c.Tools()...)
		mu.Unlock()
		c.Session("s2")
		c.Say("```json\n" + goodHints + "\n```")
		c.Usage(7, 3)
		c.End("done", 0)
	})
	id := x.fresh(t, agent.SourceChat)
	x.watch(t, id)
	x.say(t, id, "Order milk with hunter2")
	until(t, "the replies come", func() bool { return len(x.view(t, id).Replies) == 2 })
	v := x.view(t, id)
	r, err := x.q.GetAgentChat(t.Context(), id)
	if err != nil || v.Chat.Title != "Milk order" || len(v.Items) != 2 || r.Session != "s1" || v.Chat.InputTokens != 30 {
		t.Fatalf("%+v %+v %v", v, r, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(small) != 1 || len(tools) != 0 || small[0].Model != "mini" || small[0].Session != "" || small[0].Workspace || strings.Contains(small[0].System, "ask_owner") || !strings.Contains(small[0].Prompt, "Two or three litres?") || strings.Contains(small[0].Prompt, "hunter2") {
		t.Fatalf("%+v %v", small, tools)
	}
	rep, err := x.use.Report(t.Context(), 1, 0)
	if err != nil || rep.TokensToday != 45 {
		t.Fatal(rep.TokensToday, err)
	}
	for _, row := range rep.Rows {
		if row.Kind == usage.KindChat && row.Input != 30 {
			t.Fatalf("%+v", row)
		}
	}
}

func TestAnUnmeasuredAgentAppGivesATitleOnce(t *testing.T) {
	x := smallRuns(t, fake.New())
	var mu sync.Mutex
	var small []agentcli.Turn
	x.script(func(c *fake.CLI) {
		if c.Turn.Quick {
			mu.Lock()
			small = append(small, c.Turn)
			mu.Unlock()
			c.Say(`{"title":""}`)
		} else {
			c.Say("Hello.")
		}
		c.End("done", 0)
	})
	id := x.fresh(t, agent.SourceChat)
	x.watch(t, id)
	for range 3 {
		x.say(t, id, "Hello")
		until(t, "the try is kept", func() bool { r, err := x.q.GetAgentChat(t.Context(), id); return err == nil && r.TitleTries == 1 })
	}
	time.Sleep(50 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if len(small) != 1 || strings.Contains(small[0].System, "replies") {
		t.Fatalf("%+v", small)
	}
}

func TestASmallRunLeavesTheShownLimitAlone(t *testing.T) {
	a := fake.New()
	a.Replies = true
	x := smallRuns(t, a)
	over := make(chan struct{}, 1)
	x.script(func(c *fake.CLI) {
		if c.Turn.Quick {
			c.End("limited", time.Now().Add(time.Hour).Unix())
			over <- struct{}{}
			return
		}
		c.Say("Hello.")
		c.End("done", 0)
	})
	id := x.fresh(t, agent.SourceChat)
	x.say(t, id, "Hello")
	<-over
	if err := x.svc.Settle(t.Context()); err != nil {
		t.Fatal(err)
	}
	if st := x.h.Status(t.Context(), fake.ID); st.LimitUntil != 0 {
		t.Fatal(st)
	}
	if r, _ := x.q.GetAgentChat(t.Context(), id); r.TitleTries != 0 {
		t.Fatal("a reached limit counts as a try")
	}
}

func TestASmallRunYieldsToAChat(t *testing.T) {
	a := fake.New()
	a.Replies = true
	x := smallRuns(t, a)
	began, ended := make(chan struct{}, 4), make(chan struct{}, 4)
	x.script(func(c *fake.CLI) {
		if c.Turn.Quick {
			began <- struct{}{}
			<-c.Context().Done()
			ended <- struct{}{}
			return
		}
		c.Say("Hello.")
		c.End("done", 0)
	})
	first := x.fresh(t, agent.SourceChat)
	x.say(t, first, "Hello")
	<-began
	x.say(t, x.fresh(t, agent.SourceChat), "Room for both")
	select {
	case <-ended:
		t.Fatal("it was ended although there was room")
	case <-time.After(20 * time.Millisecond):
	}
	if err := x.svc.Disconnect(agent.AsOwner(t.Context()), x.ext.ID, false); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ended:
	default:
		t.Fatal("the agent was removed under a small run")
	}
	if !slices.Contains([]int{0, 1}, x.rt.Running()) {
		t.Fatal(x.rt.Running())
	}
}

func TestASmallRunGivesItsRoomToAChat(t *testing.T) {
	a := fake.New()
	a.Replies = true
	limit := 2
	x := extEnv{rt: &fake.Runtime{SignedIn: true}, gw: gateway.New(gateway.Options{Port: -1})}
	x.h = host.New(host.Options{Registry: agentcli.Registry{a}, Runtime: x.rt, Gateway: x.gw})
	t.Cleanup(func() { _ = x.h.Close() })
	x.env = bareWith(t, false, func(d *agent.Deps) { d.External, d.Limit = x.h, func() int { return limit } })
	x.change(func(s *agent.Settings) { s.Hints, s.DailyBudget = true, 1_000_000 })
	if _, err := x.svc.ConnectExternal(t.Context(), fake.ID, ""); err != nil {
		t.Fatal(err)
	}
	x.ready(t)
	began, ended := make(chan struct{}, 4), make(chan struct{}, 4)
	x.script(func(c *fake.CLI) {
		if c.Turn.Quick {
			began <- struct{}{}
			<-c.Context().Done()
			ended <- struct{}{}
			return
		}
		c.Say("Hello.")
		c.End("done", 0)
	})
	x.say(t, x.fresh(t, agent.SourceChat), "Hello")
	<-began
	x.say(t, x.fresh(t, agent.SourceChat), "I need the room")
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("the small run kept the room")
	}
}

func TestARequestThatHangsEndsAndIsNotRepeatedForever(t *testing.T) {
	x := hinted(t)
	x.svc.SetHintTimeout(20 * time.Millisecond)
	x.h.gate = make(chan struct{})
	for range 5 {
		id := x.fresh(t, agent.SourceChat)
		x.watch(t, id)
		x.say(t, id, "Order milk")
		if err := x.svc.Settle(t.Context()); err != nil {
			t.Fatal(err)
		}
		if v := x.view(t, id); v.Chat.Title != "Order milk" || v.Chat.Status != agent.StatusIdle || len(v.Replies) != 0 {
			t.Fatalf("%+v", v)
		}
	}
	if n := x.h.count(); n != 3 {
		t.Fatal(n)
	}
}

func TestPopcanAsksNothingByItselfOnAPlanForTheOwnerOnly(t *testing.T) {
	a := fake.New()
	a.Quick, a.Replies, a.OwnerOnly = "mini", true, true
	x := smallRuns(t, a)
	var small atomic.Int32
	x.script(func(c *fake.CLI) {
		if c.Turn.Quick {
			small.Add(1)
		}
		c.Say("Two or three litres?")
		c.End("done", 0)
	})
	id := x.fresh(t, agent.SourceChat)
	x.watch(t, id)
	x.say(t, id, "Order milk")
	until(t, "the answer comes", func() bool { v := x.view(t, id); return len(v.Items) == 2 })
	time.Sleep(300 * time.Millisecond)
	if v := x.view(t, id); small.Load() != 0 || v.Chat.Title != "Order milk" || len(v.Replies) != 0 {
		t.Fatalf("%d %+v", small.Load(), v)
	}
}
