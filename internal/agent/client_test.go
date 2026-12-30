package agent_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/toolbox"
)

type tokens struct {
	mu   sync.Mutex
	live map[string]auth.Principal
}

func (x *tokens) get(_ context.Context, id string) (auth.Principal, error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	p, ok := x.live[id]
	if !ok {
		return p, auth.ErrUnauthorized
	}
	return p, nil
}

func clientSetup(t *testing.T) (env, *tokens, func(id string) toolbox.Caller) {
	t.Helper()
	x := &tokens{live: map[string]auth.Principal{}}
	for _, id := range []string{"tok_a", "tok_b", "tok_c"} {
		x.live[id] = auth.Principal{Kind: "token", TokenID: id, Name: "Client " + id, Mode: auth.ModeLite, ChatRights: auth.ChatToken, Scopes: []string{"agent.chat", "devices.read"}}
	}
	e := bareWith(t, false, func(d *agent.Deps) { d.Token = x.get })
	if _, err := e.svc.Connect(t.Context(), agent.NewConnection{Name: "Main", Provider: agent.ProviderAnthropic, Model: "claude-sonnet-5-5", APIKey: "test-key-main"}); err != nil {
		t.Fatal(err)
	}
	return e, x, func(id string) toolbox.Caller {
		return toolbox.Caller{Kind: "token", ID: id, Lite: true, Can: x.live[id].Can, Holds: x.live[id].Holds}
	}
}

func TestClientChatsAreCapped(t *testing.T) {
	e, _, c := clientSetup(t)
	ctx := t.Context()
	cl := agent.Clients{S: e.svc}
	e.model.gate = make(chan struct{})
	if _, err := cl.Send(ctx, c("tok_a"), "", "one"); err != nil {
		t.Fatal(err)
	}
	if _, err := cl.Send(ctx, c("tok_a"), "", "two"); !errors.Is(err, toolbox.ErrChatBusy) {
		t.Fatal(err)
	}
	if _, err := cl.Send(ctx, c("tok_b"), "", "one"); err != nil {
		t.Fatal(err)
	}
	if _, err := cl.Send(ctx, c("tok_c"), "", "one"); err == nil || !strings.Contains(toolbox.Message(err), "too many chats") {
		t.Fatal(err)
	}
	own, _ := e.svc.Create(ctx, "", agent.SourceChat, "")
	if _, err := e.svc.Send(ctx, own.ID, "mine"); err != nil {
		t.Fatalf("clients left no room for the owner: %v", err)
	}
	if l, _ := e.svc.List(ctx, 10); len(l) != 3 {
		t.Fatalf("a refused message left a chat behind: %d", len(l))
	}
	close(e.model.gate)
	for _, l := range e.svc.Live() {
		_, _ = e.svc.Wait(ctx, l.Chat.ID, 5*time.Second)
	}
	for i := range agent.MaxClientChats + 2 {
		if err := e.q.InsertAgentChat(ctx, db.InsertAgentChatParams{ID: fmt.Sprintf("chat_old%d", i), Title: "x", Source: agent.SourceClient, TokenID: "tok_c", Client: "C"}); err != nil {
			t.Fatal(err)
		}
	}
	before, _ := e.q.CountAgentChatsOfToken(ctx, "tok_c")
	v, err := cl.Send(ctx, c("tok_c"), "", "new")
	if err != nil {
		t.Fatal(err)
	}
	if after, _ := e.q.CountAgentChatsOfToken(ctx, "tok_c"); after != before {
		t.Fatalf("%d chats became %d", before, after)
	}
	if _, err := e.svc.Get(ctx, own.ID); err != nil {
		t.Fatal("a client's chat pushed out the owner's")
	}
	if l, err := cl.List(ctx, c("tok_c")); err != nil || len(l) != 10 || l[0].Chat != v.Chat {
		t.Fatalf("%v %+v", err, l)
	}
}

func TestClientsSpendTheDailyBudget(t *testing.T) {
	e, _, c := clientSetup(t)
	ctx := t.Context()
	cl := agent.Clients{S: e.svc}
	e.model.turns = []agent.Response{toolUse("tu_1", "device_ui_tree", `{}`)}
	e.change(func(s *agent.Settings) { s.DailyBudget = 100 })
	v, err := cl.Send(ctx, c("tok_a"), "", "Look")
	if err != nil {
		t.Fatal(err)
	}
	if v, err = cl.Status(ctx, c("tok_a"), v.Chat, 5*time.Second); err != nil || v.Status != toolbox.ChatFailed || !strings.Contains(v.Error, "budget") {
		t.Fatalf("%+v %v", v, err)
	}
	if _, err := cl.Send(ctx, c("tok_b"), "", "Look"); err == nil || !strings.Contains(toolbox.Message(err), "budget") {
		t.Fatal(err)
	}
}

func TestOnlyLiteTokensOpenClientChats(t *testing.T) {
	e, x, c := clientSetup(t)
	ctx := t.Context()
	cl := agent.Clients{S: e.svc}
	dev := c("tok_a")
	dev.Lite = false
	for name, bad := range map[string]toolbox.Caller{"a developer's token": dev, "an agent": {Kind: "agent", ID: "tok_a", Lite: true}, "a token that is gone": {Kind: "token", ID: "tok_x", Lite: true}, "nobody": {Lite: true}} {
		if v, err := cl.Send(ctx, bad, "", "hi"); err == nil {
			t.Errorf("%s opened %+v", name, v)
		}
	}
	v, err := cl.Send(ctx, c("tok_a"), "", "hi")
	if err != nil {
		t.Fatal(err)
	}
	if v, err = cl.Status(ctx, c("tok_a"), v.Chat, 5*time.Second); err != nil || v.Answer != "done" {
		t.Fatalf("%+v %v", v, err)
	}
	x.mu.Lock()
	p := x.live["tok_a"]
	p.Scopes = []string{"devices.read"}
	x.live["tok_a"] = p
	x.mu.Unlock()
	if _, err := e.svc.Send(agent.AsPopcan(ctx), v.Chat, "The owner answered"); !errors.Is(err, agent.ErrClientGone) {
		t.Fatalf("a chat went on without agent.chat: %v", err)
	}
	if e.svc.ClientAllows(ctx, "tok_a", "devices.read") || e.svc.ClientAllows(ctx, "", "devices.read") || !e.svc.ClientAllows(ctx, "tok_b", "devices.read") {
		t.Fatal("rights outlived the token")
	}
}
