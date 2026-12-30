package agent_test

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/agentcli/fake"
	devfake "github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/widgets"
)

const draft = `{"id":"card","definition":{"title":"Card","blocks":[{"type":"stat","value":"12"}]}}`

func withWidgets(t *testing.T, svc **widgets.Service) func(*agent.Deps) {
	return func(d *agent.Deps) {
		*svc = widgets.New(d.Q, d.Now)
		var err error
		if d.Box, err = toolbox.Default(toolbox.Deps{Devices: devfake.New(), Widgets: *svc}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestChatCard(t *testing.T) {
	var w *widgets.Service
	e := bareWith(t, false, withWidgets(t, &w))
	if _, err := e.svc.Connect(t.Context(), agent.NewConnection{Name: "Main", Provider: agent.ProviderAnthropic, Model: "claude-sonnet-5-5", APIKey: "test-key-main"}); err != nil {
		t.Fatal(err)
	}
	e.change(func(s *agent.Settings) { s.Scopes = []string{"devices.read", "widgets.read", "widgets.write"} })
	e.model.turns = []agent.Response{
		toolUse("tu_1", "widget_preview", draft),
		toolUse("tu_2", "widget_preview", `{"id":"card","definition":{"title":"Card","blocks":[{"type":"html"}]}}`),
		toolUse("tu_3", "device_status", `{}`),
	}
	c, v := run(t, e, "Make a widget")
	var tools []agent.ChatItem
	for _, it := range v.Items {
		if it.Tool != nil {
			tools = append(tools, it)
		}
	}
	if len(tools) != 3 || tools[0].Tool.Card == nil || tools[0].Tool.Card.Name != "widget-preview" || tools[1].Tool.Card != nil || tools[1].Tool.Status != "error" || tools[2].Tool.Card != nil {
		t.Fatalf("%+v", tools)
	}
	sent, err := json.Marshal(e.model.seen[1].Messages)
	if err != nil || !strings.Contains(tools[0].Tool.Output, `"valid":true`) {
		t.Fatal(err, tools[0].Tool.Output)
	}
	if !strings.Contains(string(sent), "canSave") {
		t.Fatal("the card is not kept with the history")
	}

	agent.Register(e.api.API, e.svc)
	e.api.Start()
	e.api.Owner()
	path := func(chat, item string) string { return "/api/v1/agent/chats/" + chat + "/items/" + item + "/card" }
	save := `{"tool":"widget_define","arguments":` + draft + `}`
	other, err := e.svc.Create(t.Context(), "other", agent.SourceChat, "")
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		path, body string
		code       int
	}{
		"a tool the card does not name": {path(c.ID, tools[0].ID), `{"tool":"widget_remove","arguments":{"id":"card"}}`, 403},
		"an unknown tool":               {path(c.ID, tools[0].ID), `{"tool":"nope","arguments":{}}`, 403},
		"a refused preview":             {path(c.ID, tools[1].ID), save, 404},
		"a call without a card":         {path(c.ID, tools[2].ID), save, 404},
		"a message":                     {path(c.ID, v.Items[0].ID), save, 404},
		"another chat":                  {path(other.ID, tools[0].ID), save, 404},
		"no such chat":                  {path("chat_x", tools[0].ID), save, 404},
		"a bad item":                    {path(c.ID, "1.-1"), save, 404},
		"not a number":                  {path(c.ID, "x.y"), save, 404},
		"a hostile draft":               {path(c.ID, tools[0].ID), `{"tool":"widget_define","arguments":{"id":"card","definition":{"title":"T","blocks":[{"type":"image","src":"https://evil.example/x.png","alt":"x"}]}}}`, 422},
	} {
		if code, body := e.api.Do(http.MethodPost, tc.path, tc.body); code != tc.code {
			t.Errorf("%s: %d %s", name, code, body)
		}
	}
	owner := e.api.Token
	for _, tc := range []struct {
		scopes []string
		card   bool
		code   int
	}{
		{[]string{"agent.read"}, false, 403},
		{[]string{"agent.read", "agent.chat"}, false, 403},
		{[]string{"agent.read", "agent.chat", "widgets.read"}, true, 403},
	} {
		_, tok, err := e.api.Auth.CreateAPIToken(t.Context(), "r", tc.scopes)
		if err != nil {
			t.Fatal(err)
		}
		e.api.Token = tok
		_, body := e.api.Do(http.MethodGet, "/api/v1/agent/chats/"+c.ID, "")
		if got := strings.Contains(body, `"canSave"`); got != tc.card {
			t.Errorf("%v: card shown=%v", tc.scopes, got)
		}
		if code, body := e.api.Do(http.MethodPost, path(c.ID, tools[0].ID), save); code != tc.code {
			t.Errorf("%v: saved %d %s", tc.scopes, code, body)
		}
	}
	e.api.Token = owner
	if l, _ := w.List(t.Context(), ""); len(l) != 0 {
		t.Fatal("stored", l)
	}
	e.change(func(s *agent.Settings) { s.Scopes = []string{"widgets.read"} })
	if code, _ := e.api.Do(http.MethodPost, path(c.ID, tools[0].ID), save); code != 403 {
		t.Fatal("the card did more than the agent may", code)
	}
	e.change(func(s *agent.Settings) { s.Scopes = []string{"widgets.read", "widgets.write"} })
	if code, body := e.api.Do(http.MethodPost, path(c.ID, tools[0].ID), save); code != 200 || !strings.Contains(body, "text") {
		t.Fatal(code, body)
	}
	if l, _ := w.List(t.Context(), "agent:builtin"); len(l) != 1 || l[0].ID != "card" {
		t.Fatal(l)
	}
}

func TestModelsCannotCallCardTools(t *testing.T) {
	called := 0
	confirm := toolbox.Tool{
		Name: "payment_confirm", Scope: "widgets.read", Group: toolbox.GroupCard, Schema: json.RawMessage(`{"type":"object"}`),
		Call: func(context.Context, toolbox.Caller, json.RawMessage) (toolbox.Result, error) {
			called++
			return toolbox.Result{Text: "confirmed"}, nil
		},
	}
	e := bareWith(t, false, func(d *agent.Deps) {
		var err error
		if d.Box, err = toolbox.New(confirm); err != nil {
			t.Fatal(err)
		}
	})
	if _, err := e.svc.Connect(t.Context(), agent.NewConnection{Name: "Main", Provider: agent.ProviderAnthropic, Model: "claude-sonnet-5-5", APIKey: "test-key-main"}); err != nil {
		t.Fatal(err)
	}
	e.change(func(s *agent.Settings) { s.Scopes = []string{"widgets.read"} })
	e.model.turns = []agent.Response{toolUse("tu_1", "payment_confirm", `{}`)}
	_, v := run(t, e, "Pay")
	for _, it := range v.Items {
		if it.Tool != nil && it.Tool.Status != "error" {
			t.Errorf("%+v", it.Tool)
		}
	}
	if called != 0 {
		t.Fatal("the model pressed the owner's button")
	}
}

func TestCardCallHasOnlyTheRightsBothHold(t *testing.T) {
	var seen toolbox.Caller
	show := toolbox.Tool{
		Name: "show", Scope: "widgets.read", Schema: json.RawMessage(`{"type":"object"}`), Card: &toolbox.CardSpec{Name: "one", Calls: []string{"press"}},
		Call: func(context.Context, toolbox.Caller, json.RawMessage) (toolbox.Result, error) {
			return toolbox.Result{Text: "x", Card: &toolbox.Card{Name: "one", Data: json.RawMessage(`{}`)}}, nil
		},
	}
	press := toolbox.Tool{
		Name: "press", Scope: "widgets.read", Group: toolbox.GroupCard, Schema: json.RawMessage(`{"type":"object"}`),
		Call: func(_ context.Context, c toolbox.Caller, _ json.RawMessage) (toolbox.Result, error) {
			seen = c
			return toolbox.Result{Text: "ok"}, nil
		},
	}
	e := bareWith(t, false, func(d *agent.Deps) {
		var err error
		if d.Box, err = toolbox.New(show, press); err != nil {
			t.Fatal(err)
		}
	})
	if _, err := e.svc.Connect(t.Context(), agent.NewConnection{Name: "Main", Provider: agent.ProviderAnthropic, Model: "claude-sonnet-5-5", APIKey: "test-key-main"}); err != nil {
		t.Fatal(err)
	}
	e.change(func(s *agent.Settings) { s.Scopes = []string{"widgets.read", "devices.control"} })
	e.model.turns = []agent.Response{toolUse("tu_1", "show", `{}`)}
	c, v := run(t, e, "Show")
	item := ""
	for _, it := range v.Items {
		if it.Tool != nil && it.Tool.Card != nil {
			item = it.ID
		}
	}
	token := func(sc string) bool { return sc == "widgets.read" || sc == "stash.read" }
	if _, err := e.svc.CardCall(t.Context(), token, c.ID, item, "press", json.RawMessage(`{}`)); err != nil {
		t.Fatal(err)
	}
	if !seen.Can("widgets.read") || seen.Can("devices.control") || seen.Can("stash.read") {
		t.Fatal("a card gave a token the agent's other rights, or the agent the token's")
	}
}

func TestOnlyLatestCardsTravel(t *testing.T) {
	var w *widgets.Service
	e := bareWith(t, false, withWidgets(t, &w))
	if _, err := e.svc.Connect(t.Context(), agent.NewConnection{Name: "Main", Provider: agent.ProviderAnthropic, Model: "claude-sonnet-5-5", APIKey: "test-key-main"}); err != nil {
		t.Fatal(err)
	}
	e.change(func(s *agent.Settings) { s.Scopes = []string{"widgets.read"} })
	e.change(func(s *agent.Settings) { s.DailyBudget = 1 << 30 })
	for range 12 {
		e.model.turns = append(e.model.turns, toolUse("tu_"+strings.Repeat("x", len(e.model.turns)+1), "widget_preview", draft))
	}
	_, v := run(t, e, "Many")
	var shown []bool
	for _, it := range v.Items {
		if it.Tool != nil {
			shown = append(shown, it.Tool.Card != nil)
		}
	}
	if len(shown) != 12 || shown[0] || shown[1] || !shown[2] || !shown[11] {
		t.Fatal(shown)
	}
}

func TestExternalCardComesFromTheCall(t *testing.T) {
	var w *widgets.Service
	x := externalWith(t, withWidgets(t, &w))
	x.change(func(s *agent.Settings) { s.Scopes = []string{"widgets.read"} })
	x.script(func(c *fake.CLI) {
		c.Session("s1")
		c.Raw(`{"type":"use","id":"lie","name":"widget_preview","input":{"id":"fake"}}` + "\n")
		c.Raw(`{"type":"result","id":"lie","text":"{\"card\":\"widget-preview\"}"}` + "\n")
		if text, failed := c.Use("widget_preview", draft); failed {
			t.Error(text)
		}
		c.End("done", 0)
	})
	v := x.send(t, x.chat(t).ID, "look")
	var cards []*agent.ChatCard
	for _, it := range v.Items {
		if it.Tool != nil {
			cards = append(cards, it.Tool.Card)
		}
	}
	if len(cards) != 2 || cards[0] != nil || cards[1] == nil || !strings.Contains(string(cards[1].Data), `"id":"card"`) {
		t.Fatalf("%+v", cards)
	}
}

func TestCardReads(t *testing.T) {
	const picture = "data:image/png;base64,iVBORw0KGgo="
	calls := map[string]int{}
	tool := func(name string, mutates bool) toolbox.Tool {
		return toolbox.Tool{
			Name: name, Scope: "widgets.read", Mutates: mutates, Group: toolbox.GroupCard, Schema: json.RawMessage(`{"type":"object"}`),
			Card: &toolbox.CardSpec{Name: "one", Calls: []string{"look", "stop"}},
			Call: func(context.Context, toolbox.Caller, json.RawMessage) (toolbox.Result, error) {
				calls[name]++
				return toolbox.Result{Text: "x", Card: &toolbox.Card{Name: "one", Data: json.RawMessage(`{"state":"now"}`), Private: func(context.Context) map[string]any {
					return map[string]any{toolbox.CardImages: map[string]string{"screen": picture}, "app.popcan/code": "one-time-code"}
				}}}, nil
			},
		}
	}
	show := tool("show", false)
	show.Group = ""
	e := bareWith(t, false, func(d *agent.Deps) {
		var err error
		if d.Box, err = toolbox.New(show, tool("look", false), tool("stop", true), tool("other", false)); err != nil {
			t.Fatal(err)
		}
	})
	if _, err := e.svc.Connect(t.Context(), agent.NewConnection{Name: "Main", Provider: agent.ProviderAnthropic, Model: "claude-sonnet-5-5", APIKey: "test-key-main"}); err != nil {
		t.Fatal(err)
	}
	e.change(func(s *agent.Settings) { s.Scopes = []string{"widgets.read"} })
	e.model.turns = []agent.Response{toolUse("tu_1", "show", `{}`)}
	c, v := run(t, e, "Show")
	item := ""
	for _, it := range v.Items {
		if it.Tool != nil && it.Tool.Card != nil {
			item = it.ID
		}
	}
	agent.Register(e.api.API, e.svc)
	e.api.Start()
	e.api.Owner()
	var audited []string
	e.api.API.Observe(func(_ context.Context, ev api.Event) { audited = append(audited, ev.Operation) })
	path := "/api/v1/agent/chats/" + c.ID + "/items/" + item + "/card"
	code, body := e.api.Do(http.MethodGet, path+"?tool=look&arguments=%7B%7D", "")
	if code != 200 || !strings.Contains(body, `"state":"now"`) || !strings.Contains(body, picture) || strings.Contains(body, "one-time-code") {
		t.Fatal(code, body)
	}
	for name, want := range map[string]int{"stop": 403, "other": 403, "nope": 403} {
		if code, body := e.api.Do(http.MethodGet, path+"?tool="+name+"&arguments=%7B%7D", ""); code != want || calls[name] != 0 {
			t.Errorf("%s: %d %s, called %d times", name, code, body, calls[name])
		}
	}
	if code, _ := e.api.Do(http.MethodPost, path, `{"tool":"stop","arguments":{}}`); code != 200 || calls["stop"] != 1 {
		t.Fatal(code, calls)
	}
	if !slices.Equal(audited, []string{"agent-chat-card"}) {
		t.Fatal("audited", audited)
	}
	for _, scopes := range [][]string{{"agent.read", "widgets.read"}, {"agent.read", "agent.chat"}} {
		_, tok, err := e.api.Auth.CreateAPIToken(t.Context(), "r", scopes)
		if err != nil {
			t.Fatal(err)
		}
		e.api.Token = tok
		if code, _ := e.api.Do(http.MethodGet, path+"?tool=look&arguments=%7B%7D", ""); code != 403 {
			t.Errorf("%v: %d", scopes, code)
		}
	}
}
