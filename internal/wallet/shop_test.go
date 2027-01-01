package wallet

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/secrets/memory"
	"github.com/popcan-app/popcan/internal/store"
)

const greenleaf = "lt.greenleaf.app"

func shopCard(key, number string) Keyed {
	return withPackage(Keyed{Key: key, Kind: KindCard, Title: "Greenleaf", Number: number, Data: WalletData{Categories: []WalletCategory{{ID: "dairy", Name: "Dairy"}}}}, greenleaf)
}

func weekly(n int, week string) []Keyed {
	out := make([]Keyed, n)
	for i := range out {
		out[i] = Keyed{Key: fmt.Sprintf("%s.%d", week, i), Title: fmt.Sprintf("Organic yoghurt with berries %d", i), Subtitle: "500 g", Deadline: 1_800_600_000, Data: WalletData{
			Type: "product", Category: "dairy", Price: "€1.29", OldPrice: "€1.99", Discount: 35, Badge: "2 for 1", Details: strings.Repeat("Fresh from the farm. ", 4),
		}}
	}
	return out
}

func heard(t *testing.T, s *Service) func() int {
	t.Helper()
	c, leave, ok := s.bell.Listen("")
	if !ok {
		t.Fatal("nobody may listen")
	}
	t.Cleanup(leave)
	before := s.changes.Load()
	return func() int {
		n := int(s.changes.Load() - before)
		before += int64(n)
		rang := false
		select {
		case <-c:
			rang = true
		default:
		}
		if rang != (n > 0) {
			t.Fatalf("%d changes, a ring: %v", n, rang)
		}
		return n
	}
}

func draw(t *testing.T, s *Service, items ...Drawn) DrawnIDs {
	t.Helper()
	ids, err := s.Publish(t.Context(), skillOwner, items, nil, skillActor)
	if err != nil {
		t.Fatal(err)
	}
	return ids
}

func TestACardTakesSixHundredOffersAndRingsOnce(t *testing.T) {
	t.Parallel()
	s, now := newSvc(t)
	rings := heard(t, s)
	id := draw(t, s, drawn(shopCard("card", "1"), weekly(MaxOffers, "w1")...))["card"]
	if n := rings(); n != 1 {
		t.Fatal("rings of a publish:", n)
	}
	l, err := s.Offers(t.Context(), id, OffersQuery{})
	if err != nil || l.Total != 600 || len(l.Items) != 48 {
		t.Fatal(l.Total, len(l.Items), err)
	}
	*now = now.Add(time.Hour)
	draw(t, s, drawn(shopCard("card", "1"), weekly(MaxOffers, "w1")...))
	if _, err := s.SetOffers(t.Context(), skillOwner, "card", weekly(MaxOffers, "w1"), skillActor); err != nil {
		t.Fatal(err)
	}
	if n := rings(); n != 0 {
		t.Fatal("the same offers again rang", n)
	}
	if it, _ := s.Get(t.Context(), l.Items[0].ID); it.UpdatedAt != it.CreatedAt {
		t.Fatal("the same offer was written again")
	}
	over := weekly(MaxOffers+1, "w2")
	if _, err := s.Publish(t.Context(), skillOwner, []Drawn{drawn(shopCard("card", "1"), over...)}, nil, skillActor); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "at most 600 offers, these are 601") {
		t.Fatal(err)
	}
	if _, err := s.SetOffers(t.Context(), skillOwner, "card", over, skillActor); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	if _, err := s.Create(t.Context(), WalletInput{Kind: KindOffer, ParentID: id, Title: "One more"}, agent); !errors.Is(err, ErrInvalid) {
		t.Fatal("one by one a card takes more", err)
	}
	if n := rings(); n != 0 {
		t.Fatal("a refused call rang", n)
	}
}

func TestOffersAreWrittenTogetherOrNotAtAll(t *testing.T) {
	t.Parallel()
	s, _ := newSvc(t)
	id := draw(t, s, drawn(shopCard("card", "1"), weekly(3, "w1")...))["card"]
	unknown := weekly(3, "w2")
	unknown[1].Data.Category = "toys"
	untitled := weekly(3, "w2")
	untitled[1].Title = ""
	renamed := shopCard("card", "1")
	renamed.Title = "Other"
	for want, offers := range map[string][]Keyed{`no category "toys"`: unknown, "title is empty": untitled} {
		if _, err := s.Publish(t.Context(), skillOwner, []Drawn{drawn(renamed, offers...)}, nil, skillActor); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "w2.1") {
			t.Error(err)
		}
		if _, err := s.SetOffers(t.Context(), skillOwner, "card", offers, skillActor); !errors.Is(err, ErrInvalid) {
			t.Error(err)
		}
	}
	if _, err := s.st.DB.ExecContext(t.Context(), "CREATE TRIGGER broken BEFORE INSERT ON wallet_items WHEN NEW.ext_key = 'w3.1' BEGIN SELECT RAISE(ABORT, 'disk'); END"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetOffers(t.Context(), skillOwner, "card", weekly(3, "w3"), skillActor); err == nil {
		t.Fatal("a broken write passed")
	}
	if _, err := s.Publish(t.Context(), skillOwner, []Drawn{drawn(renamed, weekly(3, "w3")...)}, nil, skillActor); err == nil {
		t.Fatal("a broken write passed")
	}
	l, err := s.Offers(t.Context(), id, OffersQuery{Sort: "name"})
	if err != nil || l.Total != 3 || l.Items[0].Key != "w1.0" {
		t.Fatalf("%+v %v", l, err)
	}
	if it, _ := s.Get(t.Context(), id); it.Title != "Greenleaf" {
		t.Fatal("the card was written without its offers")
	}
}

func TestWhatAViewDrawsIsWhole(t *testing.T) {
	t.Parallel()
	s, _ := newSvc(t)
	s.SetSecrets(memory.New())
	parse := func(raw string) Drawn {
		var d Drawn
		if err := json.Unmarshal([]byte(raw), &d); err != nil {
			t.Fatal(err)
		}
		return d
	}
	ids := draw(t, s, parse(`{"key":"card","kind":"card","title":"Greenleaf","data":{"note":"Turn on offers"},"offers":[{"key":"o","title":"Milk","actions":{"activate":"shop#on"},"data":{"price":"€1","oldPrice":"€2","discount":50}}]}`))
	l, err := s.Offers(t.Context(), ids["card"], OffersQuery{})
	if err != nil || len(l.Items) != 1 || l.Items[0].Discount != 50 {
		t.Fatalf("%+v %v", l, err)
	}
	offer, code := l.Items[0].ID, "1234"
	if _, err := s.Upsert(t.Context(), skillOwner, Keyed{Key: "o", Kind: KindOffer, ParentID: ids["card"], Secret: &code}, skillActor); !errors.Is(err, ErrInvalid) {
		t.Fatal("an offer without a title", err)
	}
	sealed := keyedJSON(t, `{"key":"o","kind":"offer","title":"Milk","parentKey":"card","secret":"1234"}`)
	if _, err := s.Upsert(t.Context(), skillOwner, sealed, skillActor); err != nil {
		t.Fatal(err)
	}
	if err := s.SetStatus(t.Context(), offer, "later"); err != nil {
		t.Fatal(err)
	}
	draw(t, s, parse(`{"key":"card","kind":"card","title":"Greenleaf","offers":[{"key":"o","title":"Milk","data":{"price":"€2"}}]}`))
	it, err := s.Get(t.Context(), offer)
	if err != nil || it.Data.OldPrice != "" || it.Data.Discount != 0 || it.Data.Price != "€2" || len(it.Actions) != 0 {
		t.Fatalf("%+v %v", it, err)
	}
	if it.Status != "later" || !it.HasSecret {
		t.Fatalf("the owner's word or the sealed code went: %+v", it)
	}
	if c, _ := s.Get(t.Context(), ids["card"]); c.Data.Note != "" {
		t.Fatal("a note the view no longer draws stays")
	}
}

func TestOffersPastTheirEndAreNotLive(t *testing.T) {
	t.Parallel()
	s, now := newSvc(t)
	offers := weekly(3, "w1")
	offers[0].Deadline = now.Unix() + 60
	id := draw(t, s, drawn(shopCard("card", "1"), offers...))["card"]
	count := func() (int, int, int) {
		sum, err := s.Summary(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		l, err := s.List(t.Context(), KindOffer, id, "", 0, true)
		if err != nil {
			t.Fatal(err)
		}
		all, err := s.List(t.Context(), KindOffer, "", "", 0, true)
		if err != nil {
			t.Fatal(err)
		}
		return sum.Counts["offer"], len(l.Items), len(all.Items)
	}
	if a, b, c := count(); a != 3 || b != 3 || c != 3 {
		t.Fatal(a, b, c)
	}
	*now = now.Add(2 * time.Minute)
	if a, b, c := count(); a != 2 || b != 2 || c != 2 {
		t.Fatal(a, b, c)
	}
	draw(t, s, drawn(shopCard("card", "1"), offers[1]))
	if a, b, c := count(); a != 1 || b != 1 || c != 1 {
		t.Fatal(a, b, c)
	}
}

func TestOffersDoNotFillTheWallet(t *testing.T) {
	t.Parallel()
	s, _ := newSvc(t)
	draw(t, s, drawn(shopCard("card", "1"), weekly(1, "w1")...))
	fill := func(kind string, n int) {
		if _, err := s.st.DB.ExecContext(t.Context(), "WITH RECURSIVE n(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM n WHERE x < ?) INSERT INTO wallet_items (id, kind, title, by_kind, created_at, updated_at) SELECT ? || x, ?, 'x', 'you', 1, 1 FROM n", n, kind, kind); err != nil {
			t.Fatal(err)
		}
	}
	fill("offer", maxAllOffers-3)
	if _, err := s.SetOffers(t.Context(), skillOwner, "card", weekly(4, "w1"), skillActor); !errors.Is(err, ErrFull) {
		t.Fatal(err)
	}
	if _, err := s.SetOffers(t.Context(), skillOwner, "card", weekly(3, "w1"), skillActor); err != nil {
		t.Fatal(err)
	}
	fill("pass", maxItems-2)
	if _, err := s.Create(t.Context(), WalletInput{Kind: KindPass, Title: "Gym"}, agent); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(t.Context(), WalletInput{Kind: KindPass, Title: "Pool"}, agent); !errors.Is(err, ErrFull) {
		t.Fatal(err)
	}
}

func TestACategoryIsOneOfItsCard(t *testing.T) {
	t.Parallel()
	s, _ := newSvc(t)
	twice := shopCard("c", "1")
	twice.Data.Categories = append(twice.Data.Categories, WalletCategory{ID: "dairy", Name: "Milk"})
	if err := Validate(twice.WalletInput); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	c, err := s.Upsert(t.Context(), agentOwner, shopCard("card", "1"), agent)
	if err != nil {
		t.Fatal(err)
	}
	in := WalletInput{Kind: KindOffer, ParentID: c.Item.ID, Title: "Milk", Data: WalletData{Category: "toys"}}
	if _, err := s.Create(t.Context(), in, agent); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	in.Data.Category = "dairy"
	it, err := s.Create(t.Context(), in, agent)
	if err != nil {
		t.Fatal(err)
	}
	in.Data.Category = "toys"
	if _, err := s.Update(t.Context(), it.ID, in, agent); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
}

func TestASkillTakesTheCardAnAgentPutIn(t *testing.T) {
	t.Parallel()
	you := WalletActor{Kind: "you"}
	with := func(f func(*Keyed)) Keyed {
		k := shopCard("by-hand", "12 34")
		k.Subtitle, k.Data.Note = "Put in by hand", "Soon"
		if f != nil {
			f(&k)
		}
		return k
	}
	for name, tt := range map[string]struct {
		owner string
		by    WalletActor
		card  Keyed
		draws []Drawn
		taken string
	}{
		"of an agent":            {agentOwner, agent, with(nil), []Drawn{{Keyed: shopCard("a", "1234")}}, "a"},
		"with another number":    {agentOwner, agent, with(nil), []Drawn{{Keyed: shopCard("a", "99")}}, "a"},
		"of an MCP client":       {"token:t1", WalletActor{Kind: "mcp", Name: "t1"}, with(nil), []Drawn{{Keyed: shopCard("a", "1234")}}, "a"},
		"of the owner":           {"owner:owner", you, with(nil), []Drawn{{Keyed: shopCard("a", "1234")}}, ""},
		"of another skill":       {"skill:other", WalletActor{Kind: "skill", Name: "other"}, with(nil), []Drawn{{Keyed: shopCard("a", "1234")}}, ""},
		"in another profile":     {agentOwner, agent, with(func(k *Keyed) { k.Profile = 11 }), []Drawn{{Keyed: shopCard("a", "1234")}}, ""},
		"of another app":         {agentOwner, agent, withPackage(with(nil), "lt.other"), []Drawn{{Keyed: shopCard("a", "1234")}}, ""},
		"archived":               {agentOwner, agent, with(func(k *Keyed) { k.Status = "archived" }), []Drawn{{Keyed: shopCard("a", "1234")}}, ""},
		"the second of two":      {agentOwner, agent, with(nil), []Drawn{{Keyed: shopCard("a", "99")}, {Keyed: shopCard("b", "1234")}}, "b"},
		"none of two by numbers": {agentOwner, agent, with(nil), []Drawn{{Keyed: shopCard("a", "98")}, {Keyed: shopCard("b", "99")}}, ""},
	} {
		s, now := newSvc(t)
		s.SetSecrets(memory.New())
		code := "1234"
		tt.card.Secret = &code
		old, err := s.Upsert(t.Context(), tt.owner, tt.card, tt.by)
		if err != nil {
			t.Fatal(name, err)
		}
		if _, err := s.SetOffers(t.Context(), tt.owner, tt.card.Key, []Keyed{offer("gone", "Gone"), offer("w1.0", "Kept")}, tt.by); err != nil {
			t.Fatal(name, err)
		}
		*now = now.Add(time.Hour)
		for i := range tt.draws {
			tt.draws[i].Offers = []Keyed{}
			if tt.draws[i].Key == tt.taken {
				tt.draws[i].Offers = weekly(2, "w1")
			}
		}
		ids := draw(t, s, tt.draws...)
		got, err := s.Get(t.Context(), old.Item.ID)
		if err != nil {
			t.Fatal(name, err)
		}
		if tt.taken == "" {
			if got.Subtitle == "" || slices.Contains([]string{ids["a"], ids["b"]}, got.ID) {
				t.Errorf("%s: taken", name)
			}
			continue
		}
		if ids[tt.taken] != got.ID || got.Key != tt.taken || got.By != skillActor || got.Subtitle != "" || got.Data.Note != "" || !got.HasSecret || got.CreatedAt != old.Item.CreatedAt {
			t.Errorf("%s: %v %+v", name, ids, got)
		}
		l, err := s.Offers(t.Context(), got.ID, OffersQuery{Sort: "name"})
		if err != nil || l.Total != 2 || l.Items[0].Title == "Kept" {
			t.Errorf("%s: %+v %v", name, l, err)
		}
		if all, _ := s.List(t.Context(), KindCard, "", "", 0, false); len(all.Items) != len(tt.draws) {
			t.Errorf("%s: %d cards", name, len(all.Items))
		}
	}
}

func TestOfTwoCardsTheNumberDecides(t *testing.T) {
	t.Parallel()
	s, _ := newSvc(t)
	first, _ := s.Upsert(t.Context(), agentOwner, shopCard("one", "1"), agent)
	second, err := s.Upsert(t.Context(), "token:t", shopCard("two", "2"), WalletActor{Kind: "mcp", Name: "t"})
	if err != nil {
		t.Fatal(err)
	}
	if u, err := s.CheckUpsert(t.Context(), skillOwner, shopCard("card", "1")); err != nil || u.Created || u.Item.ID != first.Item.ID {
		t.Fatalf("%+v %v", u, err)
	}
	if u, err := s.Upsert(t.Context(), skillOwner, shopCard("card", "1"), skillActor); err != nil || u.Created || u.Item.ID != first.Item.ID || u.Item.Key != "card" {
		t.Fatalf("%+v %v", u, err)
	}
	if u, err := s.Upsert(t.Context(), skillOwner, shopCard("more", "3"), skillActor); err != nil || !u.Created {
		t.Fatalf("a second card of a skill took one with another number: %+v %v", u, err)
	}
	if it, _ := s.Get(t.Context(), second.Item.ID); it.By.Kind != "mcp" {
		t.Fatalf("%+v", it)
	}
}

func TestAPublishThatFailsGivesTheCardBack(t *testing.T) {
	t.Parallel()
	s, _ := newSvc(t)
	old, err := s.Upsert(t.Context(), agentOwner, shopCard("by-hand", "1"), agent)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetOffers(t.Context(), agentOwner, "by-hand", []Keyed{offer("o", "Milk")}, agent); err != nil {
		t.Fatal(err)
	}
	rings := heard(t, s)
	bad := weekly(2, "w1")
	bad[1].Data.Category = "toys"
	if _, err := s.Publish(t.Context(), skillOwner, []Drawn{drawn(shopCard("card", "1"), bad...)}, nil, skillActor); err == nil {
		t.Fatal("passed")
	}
	r, err := s.Resolve(t.Context(), agentOwner, "by-hand")
	if o, e := s.Resolve(t.Context(), agentOwner, "o"); err != nil || e != nil || r.ID != old.Item.ID || o.Status != "active" || rings() != 0 {
		t.Fatal(r, o, err, e)
	}
}

func TestACardOfASkillStaysWithIt(t *testing.T) {
	t.Parallel()
	s, _ := newSvc(t)
	id := draw(t, s, drawn(shopCard("card", "12 34"), weekly(1, "w1")...))["card"]
	rings := heard(t, s)
	numberOnly := Keyed{Key: "by-hand", Kind: KindCard, Title: "Mine", Number: "1234"}
	for _, in := range []Keyed{shopCard("by-hand", "1234"), shopCard("by-hand", "other"), numberOnly} {
		u, err := s.Upsert(t.Context(), agentOwner, in, agent)
		if err != nil || u.KeptBy != "shop" || u.Item.ID != id || u.Created {
			t.Fatalf("%+v %v", u, err)
		}
	}
	if err := s.Remove(t.Context(), agentOwner, id, agent); !errors.Is(err, ErrOwnerOnly) || !strings.Contains(err.Error(), "the skill shop keeps") {
		t.Fatal(err)
	}
	if err := s.Remove(t.Context(), agentOwner, "by-hand", agent); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if it, err := s.Get(t.Context(), id); err != nil || it.Title != "Greenleaf" || rings() != 0 {
		t.Fatalf("%+v %v", it, err)
	}
	if u, err := s.Upsert(t.Context(), "owner:owner", shopCard("mine", "1234"), WalletActor{Kind: "you"}); err != nil || !u.Created {
		t.Fatalf("the owner's own card: %+v %v", u, err)
	}
	other := numberOnly
	other.Number = "77"
	if u, err := s.Upsert(t.Context(), agentOwner, other, agent); err != nil || !u.Created {
		t.Fatalf("a card of another shop: %+v %v", u, err)
	}
}

func TestOffersOfACardAreFoundByTheIndex(t *testing.T) {
	t.Parallel()
	s, _ := newSvc(t)
	raw, err := os.ReadFile("../store/db/wallet.sql.go")
	if err != nil {
		t.Fatal(err)
	}
	queries := regexp.MustCompile("(?s)= `-- name: (\\w+) :\\w+\n(.*?)`").FindAllStringSubmatch(string(raw), -1)
	tried := 0
	for _, q := range queries {
		if !slices.Contains([]string{"WalletListOf", "WalletLiveOffers", "WalletLiveOffersCount", "WalletOwnedOffers", "WalletAgentsChildren", "WalletPruneEnded", "WalletForeignChildren", "WalletDeleteChildren", "WalletSetOfferLooks"}, q[1]) {
			continue
		}
		tried++
		var a, b, c int
		var plan string
		sql := regexp.MustCompile(`\?\d*`).ReplaceAllString(q[2], "1")
		if err := s.st.DB.QueryRowContext(t.Context(), "EXPLAIN QUERY PLAN "+sql).Scan(&a, &b, &c, &plan); err != nil || !strings.Contains(plan, "wallet_items_parent") {
			t.Error(q[1], plan, err)
		}
	}
	if tried != 9 {
		t.Fatal(tried, "queries")
	}
}

func TestThePanelHearsOfChanges(t *testing.T) {
	t.Parallel()
	e := apitest.New(t)
	s := New(e.Store, time.Now)
	Register(e.API, s, Auth{})
	e.Start()
	ask := func(scope string) *http.Response {
		_, tok, err := e.Auth.CreateAPIToken(t.Context(), scope, []string{scope})
		if err != nil {
			t.Fatal(err)
		}
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, e.Server.URL+"/api/v1/wallet/events", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = res.Body.Close() })
		return res
	}
	if res := ask("widgets.read"); res.StatusCode != http.StatusForbidden {
		t.Fatal(res.StatusCode)
	}
	res := ask("wallet.read")
	if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatal(res.StatusCode, res.Header)
	}
	if _, err := s.Publish(t.Context(), skillOwner, []Drawn{drawn(shopCard("card", "1"), weekly(5, "w1")...)}, nil, skillActor); err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(300*time.Millisecond, s.CloseStreams)
	events := 0
	for sc := bufio.NewScanner(res.Body); sc.Scan(); {
		if sc.Text() == "event: changed" {
			events++
		}
	}
	if events != 1 {
		t.Fatal("events:", events)
	}
}

func BenchmarkOffers(b *testing.B) {
	ctx := context.Background()
	st, err := store.Open(ctx, b.TempDir()+"/p.db")
	if err != nil {
		b.Fatal(err)
	}
	defer st.Close()
	s := New(st, func() time.Time { return time.Unix(1_800_000_000, 0) })
	c, err := s.Upsert(ctx, skillOwner, shopCard("card", "1"), skillActor)
	if err != nil {
		b.Fatal(err)
	}
	run := func(name string, f func(i int) error) {
		b.Run(name, func(b *testing.B) {
			for i := range b.N {
				if err := f(i); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
	n := 0
	run("new400", func(int) error {
		n++
		_, err := s.SetOffers(ctx, skillOwner, "card", weekly(400, fmt.Sprint("w", n)), skillActor)
		return err
	})
	run("same400", func(int) error {
		_, err := s.SetOffers(ctx, skillOwner, "card", weekly(400, fmt.Sprint("w", n)), skillActor)
		return err
	})
	run("page", func(int) error {
		_, err := s.Offers(ctx, c.Item.ID, OffersQuery{Limit: 12})
		return err
	})
}
