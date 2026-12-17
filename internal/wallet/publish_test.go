package wallet

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
)

func drawn(k Keyed, offers ...Keyed) Drawn { return Drawn{Keyed: k, Offers: offers} }

func TestPublishKeepsJustWhatAViewDraws(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	if _, err := s.Upsert(ctx, skillOwner, card("by-hand"), skillActor); err != nil {
		t.Fatal(err)
	}
	ids, err := s.Publish(ctx, skillOwner, []Drawn{drawn(card("a"), offer("a.1", "Coffee"), offer("a.2", "Tea")), drawn(card("b"))}, nil, skillActor)
	if err != nil || len(ids) != 2 {
		t.Fatalf("%v %v", ids, err)
	}
	if l, _ := s.List(ctx, KindOffer, "", "", 0, false); len(l.Items) != 2 {
		t.Fatalf("offers %d", len(l.Items))
	}
	again, err := s.Publish(ctx, skillOwner, []Drawn{{Keyed: card("a")}}, []string{"a", "b", "never"}, skillActor)
	if err != nil || again["a"] != ids["a"] {
		t.Fatalf("%v %v", again, err)
	}
	cards, _ := s.List(ctx, KindCard, "", "", 0, false)
	offers, _ := s.List(ctx, KindOffer, "", "", 0, false)
	if len(cards.Items) != 2 || len(offers.Items) != 2 {
		t.Fatalf("a view that says nothing of offers leaves them, and items of functions stay: %d %d", len(cards.Items), len(offers.Items))
	}
}

func TestPublishRefusesAllWhenOneIsWrong(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	secret := card("c")
	value := "4111111111111111"
	secret.Secret = &value
	nested := offer("o", "x")
	nested.ParentKey = "a"
	var many []Drawn
	for i := range MaxDrawn + 1 {
		many = append(many, drawn(card(fmt.Sprintf("k%d", i))))
	}
	for name, items := range map[string][]Drawn{
		"a secret":          {drawn(card("a")), drawn(secret)},
		"no key":            {drawn(card("a")), drawn(card(""))},
		"the same key":      {drawn(card("a")), drawn(card("a"))},
		"key of an offer":   {drawn(card("a"), offer("a", "x"))},
		"offer by itself":   {drawn(card("a")), drawn(offer("o", "x"))},
		"offer with parent": {drawn(card("a"), nested)},
		"offers of a pass":  {drawn(card("a")), drawn(Keyed{Key: "p", Kind: KindPass, Title: "Gym"}, offer("o", "x"))},
		"too many":          many,
	} {
		if _, err := s.Publish(ctx, skillOwner, items, nil, skillActor); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if l, _ := s.List(ctx, "", "", "", 0, false); len(l.Items) != 0 {
		t.Fatalf("%d items were stored", len(l.Items))
	}
}

func TestDrawnReadsItsOffers(t *testing.T) {
	var d Drawn
	if err := json.Unmarshal([]byte(`{"key":"a","kind":"card","title":"T","offers":[{"key":"o","title":"x"}]}`), &d); err != nil || d.Key != "a" || len(d.Offers) != 1 {
		t.Fatalf("%+v %v", d, err)
	}
	if err := json.Unmarshal([]byte(`{"key":"a","offers":{}}`), &d); err == nil {
		t.Fatal("offers that are no list")
	}
}

func TestPublishIntoAFullWalletLeavesNothingBehind(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	if _, err := s.Publish(ctx, skillOwner, []Drawn{drawn(card("old"))}, nil, skillActor); err != nil {
		t.Fatal(err)
	}
	if _, err := s.st.DB.ExecContext(ctx, "WITH RECURSIVE n(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM n WHERE x < ?) INSERT INTO wallet_items (id, kind, title, by_kind, created_at, updated_at) SELECT 'fill_' || x, 'pass', 'x', 'you', 1, 1 FROM n", maxItems-2); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Publish(ctx, skillOwner, []Drawn{drawn(card("a")), drawn(card("b"))}, []string{"old"}, skillActor); !errors.Is(err, ErrFull) {
		t.Fatal(err)
	}
	if l, err := s.List(ctx, KindCard, "", "", 0, false); err != nil || len(l.Items) != 1 || l.Items[0].Key != "old" {
		t.Fatalf("%+v %v", l.Items, err)
	}
}
