package skills

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/wallet"
)

func TestWalletModule(t *testing.T) {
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
