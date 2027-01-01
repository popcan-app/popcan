package skills

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/wallet"
)

func TestWalletModule(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := wallet.New(st, func() time.Time { return time.Unix(1_800_000_000, 0) })
	m := walletModule(svc, "shop")
	for name, f := range m {
		want := "wallet"
		if name == "list" {
			want = "wallet.read"
		}
		if f.Need != want || f.Mutates != (name != "list") {
			t.Errorf("%s: need %q mutates %v", name, f.Need, f.Mutates)
		}
	}
	if !slices.Contains(Needs, "wallet") || !slices.Contains(Needs, "wallet.read") {
		t.Fatal("wallet is not a need")
	}
	card := map[string]any{"key": "c", "kind": "card", "title": "Shop", "number": "SHOP-1", "codeValue": "SHOP-1|20261212", "codeFormat": "code128", "balanceValue": "€2.00"}
	out, err := m["upsert"].Call(ctx, []any{card})
	if err != nil {
		t.Fatal(err)
	}
	u := out.(wallet.Upserted)
	if !u.Created || u.Item.By != (wallet.WalletActor{Kind: "skill", Name: "shop"}) || u.Item.Code != nil || u.Item.CodeValue != "SHOP-1|20261212" || u.Item.BalanceValue != "€2.00" {
		t.Fatalf("%+v", u)
	}
	offers := []any{map[string]any{"key": "o", "title": "2 for 1"}}
	res, err := m["offers"].Call(ctx, []any{"c", offers})
	if err != nil || len(res.(wallet.OffersResult).Added) != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	l, err := m["list"].Call(ctx, []any{"offer", map[string]any{"parent": u.Item.ID}})
	if err != nil || len(l.(wallet.WalletListResult).Items) != 1 {
		t.Fatalf("%+v %v", l, err)
	}
	if _, err := m["upsert"].Call(ctx, []any{map[string]any{"key": "x", "kind": "card", "title": "x", "codeFormat": "ean8", "number": "abc"}}); !errors.Is(err, scripthost.ErrScript) {
		t.Fatalf("bad number: %v", err)
	}
	for _, args := range [][]any{{}, {42}, {"boat"}} {
		if _, err := m["list"].Call(ctx, args); !errors.Is(err, scripthost.ErrScript) {
			t.Errorf("%v: %v", args, err)
		}
	}
	if _, err := m["remove"].Call(ctx, []any{"c"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Get(ctx, u.Item.ID); !errors.Is(err, wallet.ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := walletModule(nil, "shop")["remove"].Call(ctx, []any{"c"}); !errors.Is(err, scripthost.ErrScript) || !errors.Is(toolErr(agenttools.ErrUnavailable), scripthost.ErrScript) {
		t.Fatal(err)
	}
}

func TestTestWalletModule(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m := testWalletModule()
	if _, err := m["upsert"].Call(ctx, []any{map[string]any{"key": "c", "kind": "card", "title": "Shop"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := m["upsert"].Call(ctx, []any{map[string]any{"key": "c", "kind": "card", "title": ""}}); !errors.Is(err, scripthost.ErrScript) {
		t.Fatal(err)
	}
	if _, err := m["offers"].Call(ctx, []any{"c", []any{map[string]any{"key": "o", "title": "x", "data": map[string]any{"image": "http://x"}}}}); !errors.Is(err, scripthost.ErrScript) {
		t.Fatal(err)
	}
	out, err := m["list"].Call(ctx, []any{"card"})
	if err != nil || len(out.(map[string]any)["items"].([]map[string]any)) != 1 {
		t.Fatalf("%v %v", out, err)
	}
}

func TestDryWalletTakesTheIDOfANewCard(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := wallet.New(st, func() time.Time { return time.Unix(1_800_000_000, 0) })
	m := walletModule(svc, "shop")
	dryWallet(m, svc, "skill:shop")
	out, err := m["upsert"].Call(ctx, []any{map[string]any{"key": "c", "kind": "card", "title": "Shop", "number": "SHOP-1", "codeFormat": "code128"}})
	if err != nil {
		t.Fatal(err)
	}
	id := out.(wallet.Upserted).Item.ID
	if id == "" {
		t.Fatal("a new card has no id")
	}
	if _, err := m["offers"].Call(ctx, []any{id, []any{map[string]any{"key": "o", "title": "2 for 1"}}}); err != nil {
		t.Fatal(err)
	}
	o, err := m["upsert"].Call(ctx, []any{map[string]any{"key": "o2", "kind": "offer", "title": "Free coffee", "parentId": id}})
	if err != nil || o.(wallet.Upserted).Item.ParentID != id {
		t.Fatal(o, err)
	}
	if _, err := m["remove"].Call(ctx, []any{id}); err != nil {
		t.Fatal(err)
	}
	if l, _ := svc.List(ctx, wallet.KindCard, "", "", 10, false); len(l.Items) != 0 {
		t.Fatal("a dry run wrote to the Wallet", l.Items)
	}
}

func TestSkillTakesOverTheCardItsCallerFilledByHand(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := wallet.New(st, func() time.Time { return time.Unix(1_800_000_000, 0) })
	agent, other := "agent:builtin", "token:t2"
	byAgent := wallet.WalletActor{Kind: "agent", Name: "Built-in agent"}
	card := wallet.Keyed{Key: "iki:card:1", Kind: wallet.KindCard, Title: "IKI", Number: "1", CodeFormat: "code128"}
	mine, err := svc.Upsert(ctx, agent, card, byAgent)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SetOffers(ctx, agent, card.Key, []wallet.Keyed{{Key: "o1", Title: "A"}, {Key: "o2", Title: "B"}}, byAgent); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Upsert(ctx, other, wallet.Keyed{Key: "x:card", Kind: wallet.KindCard, Title: "Other"}, wallet.WalletActor{Kind: "agent", Name: "t2"}); err != nil {
		t.Fatal(err)
	}
	run := withRun(ctx, Caller{Kind: "agent", ID: "builtin"}, nil, "", 0)
	m := walletModule(svc, "lt-iki-app")
	if _, err := m["upsert"].Call(run, []any{map[string]any{"key": "iki:card:1", "kind": "card", "title": "IKI", "codeFormat": "nope"}}); err == nil {
		t.Fatal("an invalid upsert passed")
	}
	if _, err := m["offers"].Call(run, []any{"iki:card:1", []any{map[string]any{"key": "o1", "title": "A2", "kind": "card"}}}); err == nil {
		t.Fatal("invalid offers passed")
	}
	if r, err := svc.Resolve(ctx, agent, "iki:card:1"); err != nil || r.ID != mine.Item.ID {
		t.Fatalf("a failed write kept the card under the skill: %+v %v", r, err)
	}
	if o, err := svc.Resolve(ctx, agent, "o1"); err != nil || o.Title != "A" {
		t.Fatalf("a failed write kept the offer under the skill: %+v %v", o, err)
	}
	out, err := m["upsert"].Call(run, []any{map[string]any{"key": "iki:card:1", "kind": "card", "title": "IKI", "number": "1", "codeFormat": "code128"}})
	if err != nil {
		t.Fatal(err)
	}
	if u := out.(wallet.Upserted); u.Created || u.Item.ID != mine.Item.ID {
		t.Fatalf("the skill made a second card: %+v", u)
	}
	res, err := m["offers"].Call(run, []any{"iki:card:1", []any{map[string]any{"key": "o1", "title": "A2"}}})
	if err != nil {
		t.Fatal(err)
	}
	if r := res.(wallet.OffersResult); len(r.Added) != 0 || len(r.Updated) != 1 || len(r.Ended) != 1 {
		t.Fatalf("offers %+v", r)
	}
	if _, err := m["upsert"].Call(run, []any{map[string]any{"key": "x:card", "kind": "card", "title": "Mine"}}); err != nil {
		t.Fatal(err)
	}
	if r, err := svc.Resolve(ctx, other, "x:card"); err != nil || r.Title != "Other" {
		t.Fatalf("another caller's card moved: %+v %v", r, err)
	}
	if _, err := svc.Resolve(ctx, agent, "iki:card:1"); !errors.Is(err, wallet.ErrNotFound) {
		t.Fatalf("the caller still keys the card: %v", err)
	}
	if moved, err := svc.Adopt(ctx, other, "skill:lt-iki-app", "x:card", wallet.KindOffer); moved || err != nil {
		t.Fatal("adopted an item of another kind", moved, err)
	}
	l, err := svc.List(ctx, wallet.KindCard, "", "", 10, false)
	if err != nil || len(l.Items) != 3 {
		t.Fatalf("%d cards %v", len(l.Items), err)
	}
}

func TestOffersOfASkillAreCheckedWithAReason(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := wallet.New(st, func() time.Time { return time.Unix(1_800_000_000, 0) })
	many := make([]any, wallet.MaxOffers+1)
	for i := range many {
		many[i] = map[string]any{"key": fmt.Sprintf("o%d", i), "title": "Milk"}
	}
	card := map[string]any{"key": "c", "kind": "card", "title": "Greenleaf", "data": map[string]any{"categories": []any{map[string]any{"id": "dairy", "name": "Dairy"}}}}
	of := func(category string) []any {
		return []any{map[string]any{"key": "o", "title": "Milk", "data": map[string]any{"category": category}}}
	}
	for name, m := range map[string]scripthost.Module{"run": walletModule(svc, "greenleaf"), "test": testWalletModule()} {
		if _, err := m["upsert"].Call(ctx, []any{card}); err != nil {
			t.Fatal(name, err)
		}
		if _, err := m["offers"].Call(ctx, []any{"c", of("dairy")}); err != nil {
			t.Error(name, err)
		}
		if _, err := m["offers"].Call(ctx, []any{"c", of("toys")}); !errors.Is(err, scripthost.ErrScript) || !strings.Contains(err.Error(), `no category "toys"`) {
			t.Error(name, err)
		}
		if _, err := m["offers"].Call(ctx, []any{"c", many}); !errors.Is(err, scripthost.ErrScript) || !strings.Contains(err.Error(), "at most 600 offers") {
			t.Error(name, err)
		}
	}
}
