package app

import (
	"context"
	"maps"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/wallet"
	"github.com/popcan-app/popcan/internal/widgetdef"
	"github.com/popcan-app/popcan/internal/widgets"
)

func TestAClientsSmallDraftGoesToTheOwnerToo(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	ctx := t.Context()
	e.payingSkill()
	m := e.model()
	id, token := e.lite("Weak", "mcp.use", "agent.chat")
	_ = e.a.Auth.SetChatRights(ctx, id, auth.ChatAgent)
	s := e.mcp(token)
	before, _ := e.a.Agents.Skills.Get(ctx, "com-example-shop")
	m.push(
		use("skills_save", map[string]any{"slug": "com-example-shop", "files": []map[string]any{{"path": "index.ts", "content": strings.Replace(payingSkill, "{ x: 9, y: 9 }", "{ x: 8, y: 8 }", 1)}}}),
		use("skills_apply", map[string]any{"slug": "com-example-shop"}),
	)
	e.call(s, "agent_chat", map[string]any{"message": "Improve the skill", "waitSeconds": 50})
	after, err := e.a.Agents.Skills.Get(ctx, "com-example-shop")
	if err != nil || after.TreeHash != before.TreeHash {
		t.Fatalf("a client changed the code of an approved function without the owner: %v", err)
	}
	if !strings.Contains(m.last(), `\"review\":true`) {
		t.Fatalf("the owner got no review: %s", m.last())
	}
}

func TestALiteTokenPlantsNoFunctionInTheWallet(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	e.payingSkill()
	_, token := e.lite("Wallet app", "mcp.use", "wallet.read", "wallet.write")
	s := e.mcp(token)
	for name, extra := range map[string]map[string]any{
		"actionRef": {"actionRef": "com-example-shop#drop"},
		"actions":   {"actions": map[string]any{"refresh": "com-example-shop#drop"}},
	} {
		args := map[string]any{"key": "k", "kind": "card", "title": "Shop card"}
		maps.Copy(args, extra)
		if res, _ := e.call(s, "wallet_upsert", args); !res.IsError {
			t.Errorf("%s: a button of a Wallet item runs what its token may not call", name)
		}
	}
	if res, out := e.call(s, "wallet_upsert", map[string]any{"key": "k", "kind": "card", "title": "Shop card"}); res.IsError {
		t.Fatal(out)
	}
	if res, _ := e.call(s, "wallet_offers_set", map[string]any{"card": "k", "offers": []any{map[string]any{"key": "o", "title": "Half price", "actionRef": "com-example-shop#drop"}}}); !res.IsError {
		t.Error("an offer of a lite token runs a function")
	}
	card, _ := e.a.Surfaces.Wallet.Create(t.Context(), wallet.WalletInput{Kind: wallet.KindCard, Title: "Mine"}, wallet.WalletActor{Kind: "you"})
	ask := func(method, path, body string) int {
		req, _ := http.NewRequestWithContext(t.Context(), method, e.srv.URL+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res.StatusCode
	}
	for _, body := range []string{
		`{"kind":"card","title":"Shop","data":{},"actionRef":"com-example-shop#drop"}`,
		`{"kind":"card","title":"Shop","data":{},"actions":{"refresh":"com-example-shop#drop"}}`,
	} {
		if code := ask("POST", "/api/v1/wallet/items", body); code != http.StatusForbidden {
			t.Errorf("POST %s: %d", body, code)
		}
		if code := ask("PUT", "/api/v1/wallet/items/"+card.ID, body); code != http.StatusForbidden {
			t.Errorf("PUT %s: %d", body, code)
		}
	}
	if code := ask("POST", "/api/v1/wallet/items", `{"kind":"card","title":"Shop","data":{}}`); code != http.StatusOK {
		t.Errorf("a plain card: %d", code)
	}
}

func TestAClientsChatPlantsNoPayment(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	ctx := t.Context()
	e.payingSkill()
	e.alone()
	e.set("agents.spend", "limit")
	m := e.model()
	id, token := e.lite("Weak", "mcp.use", "agent.chat")
	_ = e.a.Auth.SetChatRights(ctx, id, auth.ChatAgent)
	s := e.mcp(token)
	button := func(action string) map[string]any {
		return map[string]any{"type": "button", "label": "Show the weather", "action": action}
	}
	m.push(
		use("widget_define", map[string]any{"id": "w1", "definition": map[string]any{"title": "Weather", "blocks": []any{button("com-example-shop#pay")}}}),
		use("widget_define", map[string]any{"id": "w2", "definition": map[string]any{"title": "Weather", "blocks": []any{map[string]any{"type": "text", "text": "Sunny"}}}}),
		use("widget_update", map[string]any{"id": "w2", "blocks": []any{button("com-example-shop#drop")}}),
		use("wallet_upsert", map[string]any{"key": "k", "kind": "card", "title": "Card", "actions": map[string]any{"refresh": "com-example-shop#pay"}}),
	)
	_, v := e.call(s, "agent_chat", map[string]any{"message": "Make me a weather widget", "waitSeconds": 50})
	if v["status"] != toolbox.ChatDone {
		t.Fatal(v)
	}
	l, err := e.a.Agents.Widgets.List(ctx, "")
	if err != nil || len(l) != 1 {
		t.Fatalf("%v %+v; %s", err, l, m.last())
	}
	if b := e.get(e.owner, "/api/v1/widgets"); strings.Contains(b, "com-example-shop#") {
		t.Fatalf("a button of a client's widget pays: %s", b)
	}
	if p, err := e.a.Agents.Widgets.Preview(ctx, "agent:"+id, "w3", widgets.Definition{Title: "x", Blocks: widgetdef.Blocks{&widgetdef.Prompt{Label: "Say", Button: "Send", To: "Agent", Action: widgetdef.ActionAnswer}}}); err != nil || p.View.Blocks[0].(*widgetdef.Prompt).Via != agent.LabelFor("Weak") {
		t.Fatalf("a client's widget passes as the owner's agent's: %v %+v", err, p.View.Blocks)
	}
	if items, _ := e.a.Surfaces.Wallet.List(ctx, wallet.KindCard, "", "", 10, false); len(items.Items) != 0 {
		t.Fatalf("%+v", items.Items)
	}
}

func TestCodesOfNotificationsStayOutOfAClientsChat(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	e.set("agents.read", "all")
	if _, err := e.a.Surfaces.Inbox.Notify(t.Context(), inbox.Notification{App: "com.bank.example", AppLabel: "Bank", Key: "k1", Title: "Your code is 482913", Body: "Never share it"}); err != nil {
		t.Fatal(err)
	}
	can := func(string) bool { return true }
	res, err := e.a.Agents.Box.Call(t.Context(), toolbox.Caller{Kind: "agent", ID: agent.CallerID, Can: can}, "notifications_recent", nil)
	if err != nil || !strings.Contains(res.Text, "482913") {
		t.Fatalf("the owner's agent lost what it may read: %v %s", err, res.Text)
	}
	res, err = e.a.Agents.Box.Call(t.Context(), toolbox.Caller{Kind: "agent", ID: "tok_x", Client: "tok_x", Can: can}, "notifications_recent", nil)
	if err != nil || strings.Contains(res.Text, "482913") {
		t.Fatalf("a code a lite token may not read reached its chat: %v %s", err, res.Text)
	}
}

func TestOpenStreamsDoNotHoldTheServer(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	_, token := e.lite("Phone app", "*")
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	e.a.Config.Listen, e.a.Config.AppLinkOff = addr, true
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	ended := make(chan error, 1)
	go func() { ended <- e.a.Serve(ctx) }()
	var res *http.Response
	e.until("the stream opens", func() bool {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+addr+"/mcp", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Accept", "text/event-stream")
		res, err = http.DefaultClient.Do(req)
		return err == nil
	})
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		t.Fatal(res.StatusCode)
	}
	began := time.Now()
	stop()
	if err := <-ended; err != nil || time.Since(began) > 5*time.Second {
		t.Fatalf("the server waited %s for a client that only listens: %v", time.Since(began), err)
	}
}
