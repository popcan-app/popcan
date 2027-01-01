package toolbox_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/wallet"
)

type offersAnswer struct {
	Card, Title, Next            string
	Total, All, Ready, CanTurnOn int
	Types                        map[string]int
	Categories                   []struct {
		ID, Name string
		Count    int
	}
	Items []map[string]any
}

type shopCard struct {
	Items []struct {
		Title, Picture string
		Strip          []struct{ Title, Picture string }
		Counts         *struct{ Offers, Ready, CanTurnOn, Purchases int }
	}
	Shop        *struct{ ID, Title, Category string }
	Total       int
	Saved, Link string
}

func shopCardOf(t *testing.T, res toolbox.Result) shopCard {
	t.Helper()
	var out shopCard
	if res.Card == nil || json.Unmarshal(res.Card.Data, &out) != nil {
		t.Fatalf("%+v", res.Card)
	}
	return out
}

func TestTheOffersOfAShopAreListedShort(t *testing.T) {
	t.Parallel()
	box, _ := walletSetup(t)
	a := walletAgent("wallet.read", "wallet.write")
	dairy := "asset:" + strings.Repeat("d", 64)
	up := walletCall[wallet.Upserted](t, box, a, "wallet_upsert", `{"key":"greenleaf","kind":"card","title":"Greenleaf","data":{"categories":[{"id":"dairy","name":"Dairy and eggs","image":"`+dairy+`"},{"id":"bread","name":"Bread"}]}}`)
	card := up.Item.ID
	long := strings.Repeat("Long words of the shop. ", 20)
	var offers []string
	for i := range 90 {
		kind, category, more := "product", "dairy", ""
		if i%3 == 0 {
			category = "bread"
		}
		switch i {
		case 0:
			kind, more = "coupon", `,"state":"off"`
		case 1:
			more = `,"personal":true`
		}
		actions := ""
		if i == 0 {
			actions = `,"actions":{"activate":"shop#on"}`
		}
		offers = append(offers, fmt.Sprintf(`{"key":"o%d","title":"Offer number %d","subtitle":"500 g, all kinds","deadline":1800500000%s,"data":{"type":%q,"category":%q,"price":"€5.49","oldPrice":"€8.99","discount":%d,"details":%q,"terms":[%q]%s}}`, i, i, actions, kind, category, 1+i%60, long, long, more))
	}
	walletCall[wallet.OffersResult](t, box, owner, "wallet_offers_set", `{"card":"`+card+`","offers":[`+strings.Join(offers, ",")+`]}`)

	res, err := box.Call(t.Context(), owner, "wallet_list", json.RawMessage(`{"kind":"offer","limit":40,"parent":"`+card+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Text) > 40*260 || strings.Contains(res.Text, "Long words") {
		t.Fatalf("%d bytes for 40 offers", len(res.Text))
	}
	got := walletCall[offersAnswer](t, box, owner, "wallet_list", `{"kind":"offer","limit":40,"parent":"`+card+`"}`)
	if got.Card != card || got.Total != 90 || got.All != 90 || got.Ready != 2 || got.CanTurnOn != 1 || got.Next != "40" || len(got.Items) != 40 || got.Types["product"] != 89 ||
		len(got.Categories) != 2 || got.Categories[0].Name != "Dairy and eggs" || got.Categories[0].Count != 60 || got.Items[0]["key"] != "o1" || got.Items[0]["price"] != "€5.49" {
		t.Fatalf("%+v", got)
	}
	shown := shopCardOf(t, res)
	if shown.Shop == nil || shown.Shop.Title != "Greenleaf" || shown.Total != 90 || shown.Items[0].Picture != dairy || !strings.HasSuffix(shown.Link, "?item="+card) {
		t.Fatalf("%+v", shown)
	}
	if rest := walletCall[offersAnswer](t, box, owner, "wallet_list", `{"kind":"offer","cursor":"80","parent":"`+card+`"}`); len(rest.Items) != 10 || rest.Next != "" || rest.Types != nil {
		t.Fatalf("%+v", rest)
	}
	for args, want := range map[string]int{`"type":"coupon"`: 1, `"category":"bread"`: 30, `"ready":true`: 2, `"q":"NUMBER 1"`: 11, `"q":"nothing like it"`: 0} {
		if got := walletCall[offersAnswer](t, box, owner, "wallet_list", `{"kind":"offer","limit":20,"parent":"`+card+`",`+args+`}`); got.Total != want || got.All != 90 {
			t.Errorf("%s: %d of %d", args, got.Total, got.All)
		}
	}
	res, err = box.Call(t.Context(), owner, "wallet_list", json.RawMessage(`{"kind":"offer","category":"bread","q":"number 33","parent":"`+card+`"}`))
	if err != nil || !strings.Contains(res.Text, "Long words") || shopCardOf(t, res).Shop.Category != "Bread" {
		t.Fatalf("one offer comes whole: %s %v", res.Text, err)
	}
	if other := walletCall[offersAnswer](t, box, a, "wallet_list", `{"kind":"offer","limit":20,"parent":"`+card+`"}`); other.Items[0]["key"] != nil {
		t.Fatalf("an agent sees the key of another: %v", other.Items[0])
	}
	for _, args := range []string{`{"kind":"offer","type":"coupon"}`, `{"kind":"offer","ready":true,"ended":true,"parent":"` + card + `"}`, `{"kind":"offer","cursor":"x","parent":"` + card + `"}`} {
		if _, err := box.Call(t.Context(), owner, "wallet_list", json.RawMessage(args)); !errors.Is(err, toolbox.ErrArgs) {
			t.Errorf("%s: %v", args, err)
		}
	}

	walletCall[wallet.OffersResult](t, box, owner, "wallet_offers_set", `{"card":"`+card+`","offers":[`+offers[1]+`]}`)
	if got := walletCall[offersAnswer](t, box, owner, "wallet_list", `{"kind":"offer"}`); len(got.Items) != 1 || got.Items[0]["card"] != card {
		t.Fatalf("ended offers are listed: %d", len(got.Items))
	}
	if got := walletCall[offersAnswer](t, box, owner, "wallet_list", `{"kind":"offer","ended":true,"limit":20,"parent":"`+card+`"}`); len(got.Items) != 20 || got.Next == "" {
		t.Fatalf("%d with the ended ones", len(got.Items))
	}
}

func TestALoyaltyCardComesWithItsShop(t *testing.T) {
	t.Parallel()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := wallet.New(st, func() time.Time { return time.Unix(1_800_000_000, 0) })
	svc.SetTables(func(context.Context) func(string, string) *wallet.WalletTable {
		return func(_, key string) *wallet.WalletTable {
			return &wallet.WalletTable{View: "card", Item: key, Inline: key == "shop"}
		}
	})
	box, err := toolbox.Default(toolbox.Deps{Devices: fake.New(), Wallet: svc, Purchases: func(_ context.Context, tb wallet.WalletTable) int {
		return map[string]int{"shop": 53, "gym": 7}[tb.Item]
	}})
	if err != nil {
		t.Fatal(err)
	}
	dairy := "asset:" + strings.Repeat("d", 64)
	walletCall[wallet.Upserted](t, box, owner, "wallet_upsert", `{"key":"gym","kind":"card","title":"Gym"}`)
	walletCall[wallet.Upserted](t, box, owner, "wallet_upsert", `{"key":"shop","kind":"card","title":"Greenleaf","data":{"categories":[{"id":"dairy","name":"Dairy","image":"`+dairy+`"}]}}`)
	var offers []string
	for i := range 7 {
		offers = append(offers, fmt.Sprintf(`{"key":"o%d","title":"Offer %d","data":{"category":"dairy","discount":%d}}`, i, i, 10+i))
	}
	walletCall[wallet.OffersResult](t, box, owner, "wallet_offers_set", `{"card":"shop","offers":[`+strings.Join(offers, ",")+`]}`)
	res, err := box.Call(t.Context(), owner, "wallet_list", json.RawMessage(`{"kind":"card"}`))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for i, it := range shopCardOf(t, res).Items {
		got[it.Title] = i
	}
	items := shopCardOf(t, res).Items
	shop, gym := items[got["Greenleaf"]], items[got["Gym"]]
	if len(shop.Strip) != 5 || shop.Strip[0].Title != "Offer 6" || shop.Strip[0].Picture != dairy || shop.Counts == nil || shop.Counts.Offers != 7 || shop.Counts.Purchases != 53 {
		t.Fatalf("%+v", shop)
	}
	if gym.Strip != nil || gym.Counts != nil {
		t.Fatalf("%+v", gym)
	}
	if !strings.Contains(res.Text, `"counts":{"offers":7`) || strings.Contains(res.Text, "Offer 6") || strings.Contains(res.Text, dairy) {
		t.Fatal(res.Text)
	}
}

func TestAnAgentHearsWhichSkillKeepsACard(t *testing.T) {
	t.Parallel()
	box, svc := walletSetup(t)
	app := "com.greenleaf.example"
	if _, err := svc.Upsert(t.Context(), "skill:shop", wallet.Keyed{Key: "card", Kind: wallet.KindCard, Title: "Greenleaf", Number: "4400 1234", Package: &app}, wallet.WalletActor{Kind: "skill", Name: "shop"}); err != nil {
		t.Fatal(err)
	}
	mine := json.RawMessage(`{"key":"mine","kind":"card","title":"Mine","package":"` + app + `"}`)
	res, err := box.Call(t.Context(), walletAgent("wallet.read", "wallet.write"), "wallet_upsert", mine)
	if err != nil || !strings.Contains(res.Text, "the skill shop keeps the card") || !strings.Contains(res.Text, `"title":"Greenleaf"`) || shopCardOf(t, res).Saved != "" {
		t.Fatalf("%s %v", res.Text, err)
	}
	res, err = box.Call(t.Context(), walletAgent("wallet.write"), "wallet_upsert", mine)
	if err != nil || !strings.Contains(res.Text, "the skill shop keeps the card") || strings.Contains(res.Text, "Greenleaf") || strings.Contains(res.Text, "4400") || res.Card != nil {
		t.Fatalf("a caller that may not read the Wallet sees the skill's card: %s %v", res.Text, err)
	}
}
