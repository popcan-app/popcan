package wallet

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

func TestChecksWriteNothing(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	count := func() int {
		n := 0
		for _, k := range []Kind{KindCard, KindOffer} {
			l, _ := s.List(ctx, k, "", "", 0, false)
			n += len(l.Items)
		}
		return n
	}
	u, err := s.CheckUpsert(ctx, agentOwner, card("greenleaf"))
	if err != nil || !u.Created || count() != 0 {
		t.Fatalf("%+v %v %d", u, err, count())
	}
	if _, err := s.CheckOffers(ctx, agentOwner, "greenleaf", []Keyed{offer("o1", "Milk")}, false); !errors.Is(err, ErrInvalid) {
		t.Fatal("offers of a card that does not exist", err)
	}
	if res, err := s.CheckOffers(ctx, agentOwner, "greenleaf", []Keyed{offer("o1", "Milk")}, true); err != nil || len(res.Added) != 1 {
		t.Fatal("offers of a card the dry run made", res, err)
	}
	made, err := s.Upsert(ctx, agentOwner, card("greenleaf"), agent)
	if err != nil {
		t.Fatal(err)
	}
	var partial Keyed
	if err := json.Unmarshal([]byte(`{"key":"greenleaf","kind":"card","balance":"30"}`), &partial); err != nil {
		t.Fatal(err)
	}
	u, err = s.CheckUpsert(ctx, agentOwner, partial)
	if err != nil || u.Created || u.Item.ID != made.Item.ID || u.Item.Balance != "10" {
		t.Fatalf("a partial refresh of a stored card: %+v %v", u, err)
	}
	bad := card("greenleaf")
	bad.Number = "not a barcode"
	if _, err := s.CheckUpsert(ctx, agentOwner, bad); !errors.Is(err, ErrInvalid) {
		t.Fatal("a bad code passed the check", err)
	}
	if _, err := s.CheckUpsert(ctx, agentOwner, offer("o1", "Milk")); !errors.Is(err, ErrInvalid) {
		t.Fatal("an offer without a card passed the check", err)
	}
	res, err := s.CheckOffers(ctx, agentOwner, "greenleaf", []Keyed{offer("o1", "Milk"), offer("o1", "Twice")}, false)
	if !errors.Is(err, ErrInvalid) {
		t.Fatal("duplicate offer keys", res, err)
	}
	if res, err = s.CheckOffers(ctx, agentOwner, "greenleaf", []Keyed{offer("o1", "Milk")}, false); err != nil || res.Card != made.Item.ID || len(res.Added) != 1 {
		t.Fatal(res, err)
	}
	if count() != 1 {
		t.Fatalf("checks wrote %d items", count())
	}
}
