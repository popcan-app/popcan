package wallet

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/assets"
	"github.com/popcan-app/popcan/internal/secrets/memory"
)

const (
	agentOwner = "agent:agent"
	skillOwner = "skill:shop"
)

var skillActor = WalletActor{Kind: "skill", Name: "shop"}

func card(key string) Keyed {
	return Keyed{Key: key, Kind: KindCard, Title: "Greenleaf", Number: "4006381333931", CodeFormat: "ean13", Balance: "10"}
}

func offer(key, title string) Keyed {
	return Keyed{Key: key, Kind: KindOffer, Title: title}
}

func TestUpsertCreatesThenUpdates(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	first, err := s.Upsert(ctx, agentOwner, card("greenleaf"), agent)
	if err != nil || !first.Created || first.Item.Key != "greenleaf" {
		t.Fatalf("%+v %v", first, err)
	}
	if err := s.SetStatus(ctx, first.Item.ID, "later"); err != nil {
		t.Fatal(err)
	}
	in := card("greenleaf")
	in.Balance = "25"
	again, err := s.Upsert(ctx, agentOwner, in, agent)
	if err != nil || again.Created || again.Item.ID != first.Item.ID || again.Item.Balance != "25" {
		t.Fatalf("%+v %v", again, err)
	}
	if again.Item.Status != "later" {
		t.Fatalf("a refresh changed the owner's status: %s", again.Item.Status)
	}
	other, err := s.Upsert(ctx, skillOwner, card("greenleaf"), skillActor)
	if err != nil || !other.Created || other.Item.ID == first.Item.ID || other.Item.By != skillActor {
		t.Fatalf("keys are per caller: %+v %v", other, err)
	}
	if l, _ := s.List(ctx, KindCard, "", "", 0, false); len(l.Items) != 2 {
		t.Fatalf("items %d", len(l.Items))
	}
}

func TestUpsertRefuses(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	if _, err := s.Upsert(ctx, agentOwner, card("c"), agent); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Upsert(ctx, agentOwner, card("c2"), agent); err != nil {
		t.Fatal(err)
	}
	o := offer("o", "Bread")
	o.ParentKey = "c"
	if _, err := s.Upsert(ctx, agentOwner, o, agent); err != nil {
		t.Fatal(err)
	}
	wrongKind := card("o")
	moved := offer("o", "Bread")
	moved.ParentKey = "c2"
	both := offer("o2", "x")
	both.ParentKey, both.ParentID = "c", "wal_x"
	noParent := offer("o3", "x")
	noParent.ParentKey = "missing"
	cases := []struct {
		name  string
		owner string
		in    Keyed
	}{
		{"empty key", agentOwner, card("")},
		{"bad key", agentOwner, card("a b")},
		{"long key", agentOwner, card(strings.Repeat("k", 101))},
		{"id-like key", agentOwner, card("wal_123")},
		{"no owner", "", card("c")},
		{"kind changes", agentOwner, wrongKind},
		{"offer moves card", agentOwner, moved},
		{"parent twice", agentOwner, both},
		{"unknown parent key", agentOwner, noParent},
	}
	for _, c := range cases {
		if _, err := s.Upsert(ctx, c.owner, c.in, agent); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

func TestUpsertKeepsSealedCode(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	s.SetSecrets(memory.New())
	code := "1234"
	in := Keyed{Key: "gift", Kind: KindGiftcard, Title: "Gift", Secret: &code}
	first, err := s.Upsert(ctx, agentOwner, in, agent)
	if err != nil || !first.Item.HasSecret {
		t.Fatalf("%+v %v", first, err)
	}
	other := "9999"
	in.Secret = &other
	again, err := s.Upsert(ctx, agentOwner, in, agent)
	if err != nil || !again.SecretKept {
		t.Fatalf("%+v %v", again, err)
	}
	if v, _ := s.Reveal(ctx, first.Item.ID); v != code {
		t.Fatal("an agent replaced a sealed code")
	}
	plain := Keyed{Key: "pass", Kind: KindPass, Title: "Gym"}
	if _, err := s.Upsert(ctx, agentOwner, plain, agent); err != nil {
		t.Fatal(err)
	}
	plain.Secret = &code
	sealed, err := s.Upsert(ctx, agentOwner, plain, agent)
	if err != nil || !sealed.Item.HasSecret || sealed.SecretKept {
		t.Fatalf("a first code on an existing item is sealed: %+v %v", sealed, err)
	}
}

func TestSetOffers(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	c, err := s.Upsert(ctx, agentOwner, card("c"), agent)
	if err != nil {
		t.Fatal(err)
	}
	mine, err := s.Create(ctx, WalletInput{Kind: KindOffer, ParentID: c.Item.ID, Title: "Owner's own"}, WalletActor{Kind: "you"})
	if err != nil {
		t.Fatal(err)
	}
	res, err := s.SetOffers(ctx, agentOwner, "c", []Keyed{offer("a", "A"), offer("b", "B"), offer("x", "X")}, agent)
	if err != nil || len(res.Added) != 3 || len(res.Updated) != 0 || len(res.Ended) != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	if err := s.SetStatus(ctx, res.IDs["b"], "done"); err != nil {
		t.Fatal(err)
	}
	res2, err := s.SetOffers(ctx, agentOwner, c.Item.ID, []Keyed{offer("a", "A2"), offer("d", "D")}, agent)
	if err != nil || len(res2.Added) != 1 || len(res2.Updated) != 1 || len(res2.Ended) != 1 || res2.Ended[0] != res.IDs["x"] {
		t.Fatalf("%+v %v", res2, err)
	}
	status := func(id string) string {
		it, err := s.Get(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return it.Status
	}
	if status(res.IDs["x"]) != "expired" || status(res.IDs["b"]) != "done" || status(mine.ID) != "active" {
		t.Fatal("only the caller's active offers that are gone end")
	}
	if it, _ := s.Get(ctx, res.IDs["a"]); it.Title != "A2" {
		t.Fatalf("not updated: %s", it.Title)
	}
	res3, err := s.SetOffers(ctx, agentOwner, "c", []Keyed{offer("x", "X is back")}, agent)
	if err != nil || len(res3.Updated) != 1 || status(res.IDs["x"]) != "active" {
		t.Fatalf("an ended offer that is back is active again: %+v %v", res3, err)
	}
}

func TestSetOffersRefuses(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	if _, err := s.Upsert(ctx, agentOwner, card("c"), agent); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Upsert(ctx, agentOwner, Keyed{Key: "t", Kind: KindTicket, Title: "T"}, agent); err != nil {
		t.Fatal(err)
	}
	many := make([]Keyed, MaxOffers+1)
	for i := range many {
		many[i] = offer("k"+strings.Repeat("x", i%50)+string(rune('a'+i%26)), "x")
	}
	withParent := offer("p", "x")
	withParent.ParentKey = "c"
	cases := []struct {
		name   string
		card   string
		offers []Keyed
	}{
		{"no card", "missing", nil},
		{"not a card", "t", nil},
		{"other caller's key", "c", nil},
		{"too many", "c", many},
		{"duplicate keys", "c", []Keyed{offer("a", "x"), offer("a", "y")}},
		{"another kind", "c", []Keyed{card("z")}},
		{"own parent", "c", []Keyed{withParent}},
		{"invalid offer", "c", []Keyed{offer("e", "")}},
		{"key of another item", "c", []Keyed{offer("f", "F"), offer("t", "T")}},
	}
	for _, c := range cases {
		owner := agentOwner
		if c.name == "other caller's key" {
			owner = skillOwner
		}
		if _, err := s.SetOffers(ctx, owner, c.card, c.offers, agent); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	if l, _ := s.List(ctx, KindOffer, "", "", 0, false); len(l.Items) != 0 {
		t.Fatal("a refused call wrote offers")
	}
}

func TestRemoveOnlyOwnKeys(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	c, err := s.Upsert(ctx, agentOwner, card("c"), agent)
	if err != nil {
		t.Fatal(err)
	}
	owners, err := s.Create(ctx, WalletInput{Kind: KindCard, Title: "Mine"}, WalletActor{Kind: "you"})
	if err != nil {
		t.Fatal(err)
	}
	for _, ref := range []string{owners.ID, "c-missing"} {
		if err := s.Remove(ctx, agentOwner, ref, agent); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: %v", ref, err)
		}
	}
	if err := s.Remove(ctx, skillOwner, c.Item.ID, skillActor); !errors.Is(err, ErrNotFound) {
		t.Fatalf("another caller removed it: %v", err)
	}
	if err := s.Remove(ctx, agentOwner, c.Item.ID, agent); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, c.Item.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

type fakeAssets map[string]bool

func (f fakeAssets) Get(_ context.Context, id string) (assets.Asset, error) {
	if f[id] {
		return assets.Asset{ID: id}, nil
	}
	return assets.Asset{}, assets.ErrNotFound
}

func TestImagesMustBeStored(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	stored := strings.Repeat("a", 64)
	s.SetAssets(fakeAssets{stored: true})
	in := Keyed{Key: "p", Kind: KindPromo, Title: "10%", Data: WalletData{Image: "asset:" + stored, Details: "Up to 5 items"}}
	u, err := s.Upsert(ctx, agentOwner, in, agent)
	if err != nil || u.Item.Data.Image != "asset:"+stored || u.Item.Data.Details != "Up to 5 items" {
		t.Fatalf("%+v %v", u, err)
	}
	in.Data.Logo = "asset:" + strings.Repeat("b", 64)
	if _, err := s.Upsert(ctx, agentOwner, in, agent); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "assets_save") {
		t.Fatalf("unknown asset: %v", err)
	}
}

func TestCodes(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	cases := []struct {
		name, format, number, want string
		linear                     bool
	}{
		{"ean13", "ean13", "400638133393", "ean13", true},
		{"legacy barcode", "barcode", "ABC-123", "code128", true},
		{"qr", "qr", "https://example.com/c/1", "qr", false},
		{"none draws a qr", "none", "PROMO10", "qr", false},
		{"datamatrix", "datamatrix", "DM-1", "datamatrix", false},
	}
	for _, c := range cases {
		it, err := s.Create(ctx, WalletInput{Kind: KindCard, Title: c.name, Number: c.number, CodeFormat: c.format}, agent)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if it.Code != nil {
			t.Fatalf("%s: the service encoded a code", c.name)
		}
		it = WithCode(it)
		if it.Code == nil || it.Code.Format != c.want || (len(it.Code.Bars) > 0) != c.linear || (len(it.Code.Modules) > 0) == c.linear {
			t.Errorf("%s: %+v", c.name, it.Code)
		}
	}
	it, _ := s.Create(ctx, WalletInput{Kind: KindCard, Title: "no number", CodeFormat: "qr"}, agent)
	if WithCode(it).Code != nil {
		t.Fatal("a code without a number")
	}
	for _, k := range []Kind{KindTicket, KindOrder, KindCard} {
		it, err := s.Create(ctx, WalletInput{Kind: k, Title: "linear", Number: "4006381333931", CodeFormat: "ean13"}, agent)
		if err != nil {
			t.Fatal(err)
		}
		if c := WithCode(it).Code; c == nil || len(c.Bars) == 0 || (len(c.QR) > 0) == (k == KindCard) {
			t.Errorf("%s: %+v", k, c)
		}
	}
}

func TestLegacyBarcodeRows(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	it, err := s.Create(ctx, WalletInput{Kind: KindCard, Title: "Old", Number: "OLD-1", CodeFormat: "code128"}, agent)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.st.DB.ExecContext(ctx, `UPDATE wallet_items SET code_format = 'barcode' WHERE id = ?`, it.ID); err != nil {
		t.Fatal(err)
	}
	got, err := s.Get(ctx, it.ID)
	got = WithCode(got)
	if err != nil || got.CodeFormat != "code128" || got.Code == nil || got.Code.Format != "code128" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestSetOffersPrunesEndedOffers(t *testing.T) {
	ctx := context.Background()
	s, now := newSvc(t)
	if _, err := s.Upsert(ctx, agentOwner, card("c"), agent); err != nil {
		t.Fatal(err)
	}
	for day := range 60 {
		*now = now.Add(24 * time.Hour)
		batch := []Keyed{offer(fmt.Sprintf("d%d-a", day), "A"), offer(fmt.Sprintf("d%d-b", day), "B")}
		if _, err := s.SetOffers(ctx, agentOwner, "c", batch, agent); err != nil {
			t.Fatal(err)
		}
	}
	n, err := s.st.Q.WalletCount(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if want := int64(1 + 2*(int(endedKeep/(24*time.Hour))+2)); n > want {
		t.Fatalf("%d items kept, want at most %d", n, want)
	}
	if l, _ := s.List(ctx, KindOffer, "", "", 200, true); len(l.Items) != 2 {
		t.Fatalf("live offers %d", len(l.Items))
	}
}

func TestSetOffersKeepsOwnersExpired(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	if _, err := s.Upsert(ctx, agentOwner, card("c"), agent); err != nil {
		t.Fatal(err)
	}
	res, err := s.SetOffers(ctx, agentOwner, "c", []Keyed{offer("a", "A")}, agent)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetStatus(ctx, res.IDs["a"], "expired"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetOffers(ctx, agentOwner, "c", []Keyed{offer("a", "A2")}, agent); err != nil {
		t.Fatal(err)
	}
	if it, _ := s.Get(ctx, res.IDs["a"]); it.Status != "expired" || it.Title != "A2" {
		t.Fatalf("a refresh undid the owner's expired: %+v", it)
	}
}

func TestSetOffersChecksBeforeWriting(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	s.SetAssets(fakeAssets{})
	if _, err := s.Upsert(ctx, agentOwner, card("c"), agent); err != nil {
		t.Fatal(err)
	}
	bad := offer("b", "B")
	bad.Data.Image = "asset:" + strings.Repeat("c", 64)
	if _, err := s.SetOffers(ctx, agentOwner, "c", []Keyed{offer("a", "A"), bad}, agent); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	if l, _ := s.List(ctx, KindOffer, "", "", 0, false); len(l.Items) != 0 {
		t.Fatal("a refused call wrote offers")
	}
	empty := ""
	withEmpty := offer("a", "A")
	withEmpty.Secret = &empty
	if _, err := s.SetOffers(ctx, agentOwner, "c", []Keyed{offer("a", "A")}, agent); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetOffers(ctx, agentOwner, "c", []Keyed{withEmpty}, agent); err != nil {
		t.Fatalf("an empty secret on an offer without one: %v", err)
	}
}

func TestRemoveKeepsOthersOffers(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	c, err := s.Upsert(ctx, agentOwner, card("shop"), agent)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetOffers(ctx, agentOwner, "shop", []Keyed{offer("a", "A")}, agent); err != nil {
		t.Fatal(err)
	}
	mine, err := s.Create(ctx, WalletInput{Kind: KindOffer, ParentID: c.Item.ID, Title: "Owner's"}, WalletActor{Kind: "you"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Remove(ctx, agentOwner, "shop", agent); !errors.Is(err, ErrOwnerOnly) {
		t.Fatalf("removed a card with the owner's offer: %v", err)
	}
	if _, err := s.Get(ctx, mine.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, mine.ID, WalletActor{Kind: "you"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Remove(ctx, agentOwner, "shop", agent); err != nil {
		t.Fatal(err)
	}
}

func keyedJSON(t *testing.T, s string) Keyed {
	t.Helper()
	var k Keyed
	if err := json.Unmarshal([]byte(s), &k); err != nil {
		t.Fatal(err)
	}
	return k
}

func TestUpsertKeepsWhatTheCallLeavesOut(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	if _, err := s.Upsert(ctx, agentOwner, keyedJSON(t, `{"key":"iki","kind":"card","title":"IKI","number":"4006381333931","codeFormat":"ean13","balance":"10","app":"IKI","data":{"tier":"Gold","progress":40}}`), agent); err != nil {
		t.Fatal(err)
	}
	u, err := s.Upsert(ctx, agentOwner, keyedJSON(t, `{"key":"iki","kind":"card","title":"IKI","balance":"12.40","data":{"progress":55}}`), agent)
	it := u.Item
	if err != nil || it.Balance != "12.40" || it.Number != "4006381333931" || it.CodeFormat != "ean13" || it.App != "IKI" || it.Data.Tier != "Gold" || it.Data.Progress != 55 {
		t.Fatalf("a balance refresh lost fields: %+v %v", it, err)
	}
	if WithCode(it).Code == nil {
		t.Fatal("the card lost its code")
	}
	u, err = s.Upsert(ctx, agentOwner, keyedJSON(t, `{"key":"iki","kind":"card","title":"IKI","app":"","data":{"tier":""}}`), agent)
	if it := u.Item; err != nil || it.App != "" || it.Data.Tier != "" || it.Data.Progress != 55 || it.Number == "" {
		t.Fatalf("an empty value clears only that field: %+v %v", it, err)
	}
	var offers []Keyed
	if err := json.Unmarshal([]byte(`[{"key":"o1","title":"Coffee","data":{"badge":"-20%","details":"Any coffee"}}]`), &offers); err != nil {
		t.Fatal(err)
	}
	res, err := s.SetOffers(ctx, agentOwner, "iki", offers, agent)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`[{"key":"o1","title":"Coffee","data":{"badge":"-25%"}}]`), &offers); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetOffers(ctx, agentOwner, "iki", offers, agent); err != nil {
		t.Fatal(err)
	}
	if o, _ := s.Get(ctx, res.IDs["o1"]); o.Data.Badge != "-25%" || o.Data.Details != "Any coffee" {
		t.Fatalf("a re-sent offer lost its details: %+v", o.Data)
	}
}

type upgradedAssets map[string]string

func (f upgradedAssets) Get(_ context.Context, id string) (assets.Asset, error) {
	if up, ok := f[id]; ok {
		return assets.Asset{ID: id, Upgrade: up}, nil
	}
	return assets.Asset{}, assets.ErrNotFound
}

func TestSharpenedImages(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	img, logo := strings.Repeat("a", 64), strings.Repeat("b", 64)
	up := upgradedAssets{img: assets.UpgradePending, logo: ""}
	s.SetAssets(up)
	u, err := s.Upsert(ctx, agentOwner, Keyed{Key: "p", Kind: KindPromo, Title: "10%", Data: WalletData{Image: "asset:" + img, Logo: "asset:" + logo}}, agent)
	if err != nil || u.Item.Sharpened != nil {
		t.Fatalf("%+v %v", u, err)
	}
	before := s.Changes().Stamp
	up[img] = assets.UpgradeDone
	s.AssetUpgraded(img)
	if s.Changes().Stamp == before {
		t.Fatal("an upgraded picture did not change the stamp")
	}
	got, err := s.Get(ctx, u.Item.ID)
	if err != nil || !slices.Equal(got.Sharpened, []string{"image"}) {
		t.Fatalf("%+v %v", got.Sharpened, err)
	}
	list, err := s.List(ctx, KindPromo, "", "", 0, false)
	if err != nil || len(list.Items) != 1 || !slices.Equal(list.Items[0].Sharpened, []string{"image"}) {
		t.Fatalf("%+v %v", list, err)
	}
}
