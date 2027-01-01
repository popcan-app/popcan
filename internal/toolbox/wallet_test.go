package toolbox_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/chatref"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/wallet"
)

func walletSetup(t *testing.T) (*toolbox.Box, *wallet.Service) {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := wallet.New(st, func() time.Time { return time.Unix(1_800_000_000, 0) })
	box, err := toolbox.Default(toolbox.Deps{Devices: fake.New(), Wallet: svc})
	if err != nil {
		t.Fatal(err)
	}
	return box, svc
}

func walletCall[T any](t *testing.T, box *toolbox.Box, c toolbox.Caller, name, args string) T {
	t.Helper()
	res, err := box.Call(t.Context(), c, name, json.RawMessage(args))
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	var out T
	if err := json.Unmarshal([]byte(res.Text), &out); err != nil {
		t.Fatalf("%s: %v in %s", name, err, res.Text)
	}
	return out
}

func walletAgent(scopes ...string) toolbox.Caller {
	return toolbox.Caller{Kind: "agent", ID: "agent", Label: "Built-in agent", Can: func(s string) bool { return slices.Contains(scopes, s) }}
}

func TestWalletToolsScopes(t *testing.T) {
	t.Parallel()
	box, _ := walletSetup(t)
	want := map[string]string{"wallet_list": "wallet.read", "wallet_upsert": "wallet.write", "wallet_offers_set": "wallet.write", "wallet_remove": "wallet.write"}
	for name, scope := range want {
		tool, ok := box.Find(name)
		if !ok || tool.Scope != scope {
			t.Fatalf("%s: %+v", name, tool.Scope)
		}
		if strings.Contains(tool.Description, "Overview") {
			t.Errorf("%s names a page", name)
		}
	}
	reader := walletAgent("wallet.read")
	if _, err := box.Call(t.Context(), reader, "wallet_upsert", json.RawMessage(`{"key":"c","kind":"card","title":"x"}`)); !errors.Is(err, toolbox.ErrDenied) {
		t.Fatalf("upsert without wallet.write: %v", err)
	}
}

func TestWalletToolsCardAndOffers(t *testing.T) {
	t.Parallel()
	box, svc := walletSetup(t)
	a := walletAgent("wallet.read", "wallet.write")
	up := walletCall[wallet.Upserted](t, box, a, "wallet_upsert", `{"key":"greenleaf","kind":"card","title":"Greenleaf","number":"4006381333931","codeFormat":"ean13","balance":"120","unit":"pts","actions":{"refresh":"greenleaf#offers"}}`)
	if !up.Created || up.Item.Code != nil || up.Item.By.Kind != "agent" || up.Item.By.Name != "Built-in agent" {
		t.Fatalf("%+v", up)
	}
	res := walletCall[wallet.OffersResult](t, box, a, "wallet_offers_set", `{"card":"greenleaf","offers":[
		{"key":"o1","title":"Double points","data":{"type":"coupon","state":"off","badge":"x2","details":"On dairy"}},
		{"key":"o2","title":"10% off","number":"SAVE10","codeFormat":"code128","data":{"type":"coupon"}}]}`)
	if len(res.Added) != 2 || res.Card != up.Item.ID {
		t.Fatalf("%+v", res)
	}
	again := walletCall[wallet.OffersResult](t, box, a, "wallet_offers_set", `{"card":"`+up.Item.ID+`","offers":[{"key":"o1","title":"Double points"}]}`)
	if len(again.Updated) != 1 || len(again.Ended) != 1 || again.Ended[0] != res.IDs["o2"] {
		t.Fatalf("%+v", again)
	}
	list := walletCall[wallet.WalletListResult](t, box, a, "wallet_list", `{"kind":"offer","ended":true,"parent":"`+up.Item.ID+`"}`)
	if len(list.Items) != 2 || list.Items[0].Code != nil || list.Items[0].Key == "" {
		t.Fatalf("%+v", list)
	}
	full, _ := svc.Get(t.Context(), res.IDs["o2"])
	full = wallet.WithCode(full)
	if full.Code == nil || full.Code.Format != "code128" {
		t.Fatalf("the panel's view draws the code: %+v", full.Code)
	}
	if _, err := box.Call(t.Context(), a, "wallet_remove", json.RawMessage(`{"item":"greenleaf"}`)); err != nil {
		t.Fatal(err)
	}
	if l, _ := svc.List(t.Context(), wallet.KindOffer, "", "", 0, false); len(l.Items) != 0 {
		t.Fatal("offers outlived their card")
	}
}

func TestWalletListHidesOthersKeys(t *testing.T) {
	t.Parallel()
	box, svc := walletSetup(t)
	if _, err := svc.Upsert(t.Context(), "skill:shop", wallet.Keyed{Key: "greenleaf", Kind: wallet.KindCard, Title: "Greenleaf"}, wallet.WalletActor{Kind: "skill", Name: "shop"}); err != nil {
		t.Fatal(err)
	}
	a := walletAgent("wallet.read", "wallet.write")
	walletCall[wallet.Upserted](t, box, a, "wallet_upsert", `{"key":"mine","kind":"card","title":"Mine"}`)
	list := walletCall[wallet.WalletListResult](t, box, a, "wallet_list", `{"kind":"card"}`)
	keys := map[string]string{}
	for _, it := range list.Items {
		keys[it.Title] = it.Key
	}
	if len(keys) != 2 || keys["Greenleaf"] != "" || keys["Mine"] != "mine" {
		t.Fatalf("%v", keys)
	}
}

func TestWalletToolsRefuse(t *testing.T) {
	t.Parallel()
	box, svc := walletSetup(t)
	a := walletAgent("wallet.read", "wallet.write")
	owners, err := svc.Create(t.Context(), wallet.WalletInput{Kind: wallet.KindCard, Title: "Owner's"}, wallet.WalletActor{Kind: "you"})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct{ name, tool, args, msg string }{
		{"schema", "wallet_upsert", `{"key":"k","kind":"card"}`, "invalid arguments"},
		{"bad key", "wallet_upsert", `{"key":"a b","kind":"card","title":"x"}`, "key is"},
		{"unknown field", "wallet_upsert", `{"key":"k","kind":"card","title":"x","owner":"y"}`, "invalid arguments"},
		{"bad check digit", "wallet_upsert", `{"key":"k","kind":"card","title":"x","number":"4006381333932","codeFormat":"ean13"}`, "check digit"},
		{"url image", "wallet_upsert", `{"key":"k","kind":"promo","title":"x","data":{"image":"https://example.com/x.png"}}`, "asset:"},
		{"no card", "wallet_offers_set", `{"card":"nope","offers":[]}`, "no card"},
		{"owner's item", "wallet_remove", `{"item":"` + owners.ID + `"}`, "not found"},
	}
	for _, c := range cases {
		_, err := box.Call(t.Context(), a, c.tool, json.RawMessage(c.args))
		if err == nil || !strings.Contains(toolbox.Message(err), c.msg) {
			t.Errorf("%s: %v (%s)", c.name, err, toolbox.Message(err))
		}
	}
}

func TestWalletActor(t *testing.T) {
	t.Parallel()
	ext := chatref.With(t.Context(), chatref.Ref{Chat: "chat_1", Agent: "Claude Code", Connection: "ext_claude", External: true})
	builtin := chatref.With(t.Context(), chatref.Ref{Chat: "chat_2", Agent: "The built-in agent", Connection: "conn_1"})
	agent := toolbox.Caller{Kind: "agent", ID: "builtin", Label: "Built-in agent"}
	cases := []struct {
		ctx  context.Context
		c    toolbox.Caller
		want wallet.WalletActor
	}{
		{t.Context(), toolbox.Caller{Kind: "owner", ID: "owner"}, wallet.WalletActor{Kind: "you"}},
		{t.Context(), toolbox.Caller{Kind: "token", ID: "tok_1"}, wallet.WalletActor{Kind: "mcp", Name: "tok_1"}},
		{t.Context(), agent, wallet.WalletActor{Kind: "agent", Name: "Built-in agent"}},
		{builtin, agent, wallet.WalletActor{Kind: "agent", Name: "Built-in agent"}},
		{ext, agent, wallet.WalletActor{Kind: "agent", Name: "Claude Code"}},
		{ext, toolbox.Caller{Kind: "skill", ID: "shop"}, wallet.WalletActor{Kind: "skill", Name: "shop"}},
	}
	for _, c := range cases {
		if got := toolbox.WalletActor(c.ctx, c.c); got != c.want {
			t.Errorf("%+v: %+v", c.c, got)
		}
	}
}

func TestWalletUpsertByExternalAgent(t *testing.T) {
	t.Parallel()
	box, _ := walletSetup(t)
	a := walletAgent("wallet.read", "wallet.write")
	ctx := chatref.With(t.Context(), chatref.Ref{Chat: "chat_1", Agent: "Claude Code", Connection: "ext_claude", External: true})
	res, err := box.Call(ctx, a, "wallet_upsert", json.RawMessage(`{"key":"iki","kind":"card","title":"IKI","number":"9440012345678","codeValue":"IKI|9440012345678|20261212","codeFormat":"qr","balance":"335","balanceValue":"€3.35"}`))
	if err != nil {
		t.Fatal(err)
	}
	var up wallet.Upserted
	if err := json.Unmarshal([]byte(res.Text), &up); err != nil {
		t.Fatal(err)
	}
	if up.Item.By.Name != "Claude Code" || up.Item.CodeValue != "IKI|9440012345678|20261212" || up.Item.BalanceValue != "€3.35" {
		t.Fatalf("%+v", up.Item)
	}
}

func TestWalletOfferByHandHintsAtSkillAndOffersSet(t *testing.T) {
	t.Parallel()
	box, _ := walletSetup(t)
	a := walletAgent("wallet.read", "wallet.write")
	card := `{"key":"shop","kind":"card","title":"Shop"}`
	offer := `{"key":"o1","kind":"offer","title":"x2","parentKey":"shop"}`
	for _, c := range []struct {
		caller toolbox.Caller
		args   string
		hint   bool
	}{
		{a, card, false},
		{a, offer, true},
		{toolbox.Caller{Kind: "owner"}, card, false},
		{toolbox.Caller{Kind: "owner"}, offer, false},
	} {
		res, err := box.Call(t.Context(), c.caller, "wallet_upsert", json.RawMessage(c.args))
		if err != nil {
			t.Fatal(err)
		}
		var out struct {
			wallet.Upserted
			Hint string `json:"hint"`
		}
		if err := json.Unmarshal([]byte(res.Text), &out); err != nil || out.Item.ID == "" {
			t.Fatalf("%v %s", err, res.Text)
		}
		if got := strings.Contains(out.Hint, "wallet_offers_set") && strings.Contains(out.Hint, "skill"); got != c.hint {
			t.Errorf("%s: hint %q", c.args, out.Hint)
		}
	}
}

func TestWalletOffersSetNamesANullOffer(t *testing.T) {
	t.Parallel()
	box, _ := walletSetup(t)
	_, err := box.Call(t.Context(), walletAgent("wallet.write"), "wallet_offers_set", json.RawMessage(`{"card":"iki:card","offers":[null]}`))
	if !errors.Is(err, toolbox.ErrArgs) || !strings.HasSuffix(err.Error(), "$.offers[0] must be an object (an offer: {key, title, ...}); got null") {
		t.Fatalf("%v", err)
	}
}
