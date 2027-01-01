package wallet

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
)

func TestTheOffersOfACardAreFilteredSortedAndCounted(t *testing.T) {
	t.Parallel()
	const now = 1_800_000_000
	e := apitest.New(t)
	s := New(e.Store, func() time.Time { return time.Unix(now, 0) })
	Register(e.API, s, Auth{})
	e.Start()
	e.Owner()
	ctx := t.Context()
	card, err := s.Upsert(ctx, "skill:greenleaf", Keyed{Key: "card", Kind: KindCard, Title: "Greenleaf", Data: WalletData{Categories: []WalletCategory{{ID: "dairy", Name: "Dairy"}, {ID: "bakery", Name: "Bakery"}}}}, agent)
	if err != nil {
		t.Fatal(err)
	}
	offer := func(key, title string, deadline int64, d WalletData) Keyed {
		return Keyed{Key: key, Title: title, Deadline: deadline, Data: d}
	}
	on := offer("turn", "Half off eggs", 0, WalletData{Type: "coupon", State: "off"})
	on.Actions = map[string]string{"activate": "greenleaf#activate"}
	if _, err := s.SetOffers(ctx, "skill:greenleaf", card.Item.ID, []Keyed{
		offer("milk", "Milk", now+500, WalletData{Category: "dairy", Discount: 20, Price: "€0.99", OldPrice: "€1.29"}),
		offer("bread", "Žemaitis bread", now+400, WalletData{Category: "bakery", Discount: 40}),
		offer("yours", "Yoghurt", 0, WalletData{Category: "dairy", Discount: 10, Personal: true}),
		offer("soon", "Cheese", 0, WalletData{Category: "dairy", Discount: 50, Personal: true, From: now + 1000}),
		offer("ended", "Quark", now-1, WalletData{Category: "dairy"}),
		on,
	}, agent); err != nil {
		t.Fatal(err)
	}
	ask := func(query string) (WalletOffers, []string) {
		t.Helper()
		code, body := e.Do(http.MethodGet, "/api/v1/wallet/items/"+card.Item.ID+"/offers"+query, "")
		var out WalletOffers
		if err := json.Unmarshal([]byte(body), &out); code != http.StatusOK || err != nil {
			t.Fatal(query, code, body, err)
		}
		keys := []string{}
		for _, o := range out.Items {
			keys = append(keys, o.Key)
		}
		return out, keys
	}
	for query, want := range map[string][]string{
		"":                       {"yours", "bread", "milk", "turn", "soon"},
		"?sort=discount":         {"bread", "milk", "yours", "turn", "soon"},
		"?sort=ends":             {"bread", "milk", "yours", "turn", "soon"},
		"?sort=name":             {"turn", "milk", "yours", "bread", "soon"},
		"?ready=true":            {"turn", "yours"},
		"?type=coupon":           {"turn"},
		"?category=dairy":        {"yours", "milk", "soon"},
		"?q=%C5%BDEMAITIS":       {"bread"},
		"?limit=2&offset=1":      {"bread", "milk"},
		"?offset=90":             {},
		"?q=nothing&ready=false": {},
	} {
		if _, got := ask(query); !slices.Equal(got, want) {
			t.Errorf("%q: %v, want %v", query, got, want)
		}
	}
	got, _ := ask("?type=product&category=dairy&limit=1")
	if got.Total != 3 || got.All != 5 || got.Ready != 2 || got.CanTurnOn != 1 ||
		!slices.Equal(got.Types, []WalletOfferCount{{"product", 4}, {"coupon", 1}}) || !slices.Equal(got.Categories, []WalletOfferCount{{"dairy", 3}, {"bakery", 1}}) {
		t.Errorf("%+v", got)
	}
	if code, _ := e.Do(http.MethodGet, "/api/v1/wallet/items/wal_none/offers", ""); code != http.StatusNotFound {
		t.Error(code)
	}
}
