package wallet

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

// MaxDrawn is how many items one view of a skill keeps in the Wallet, their offers not counted.
const MaxDrawn = 100

// Drawn is one item as a view of a skill drew it. Offers replaces the offers of a card, nil leaves them alone.
type Drawn struct {
	Keyed
	Offers []Keyed
}

func (d *Drawn) UnmarshalJSON(b []byte) error {
	var more struct {
		Offers []Keyed `json:"offers"`
	}
	if err := json.Unmarshal(b, &d.Keyed); err != nil {
		return err
	}
	if err := json.Unmarshal(b, &more); err != nil {
		return err
	}
	d.Offers = more.Offers
	return nil
}

// DrawnIDs are the items of a view by their key.
type DrawnIDs map[string]string

// Publish stores the items a view drew, all or none by its checks, and removes those of was it no longer draws.
func (s *Service) Publish(ctx context.Context, owner string, items []Drawn, was []string, by WalletActor) (_ DrawnIDs, err error) {
	if len(items) > MaxDrawn {
		return nil, invalid(fmt.Sprintf("a view draws at most %d items", MaxDrawn))
	}
	keys := map[string]bool{}
	for _, it := range items {
		if err := s.checkDrawn(ctx, owner, it, keys); err != nil {
			return nil, fmt.Errorf("item %q: %w", it.Key, err)
		}
	}
	ids := DrawnIDs{}
	var made []string
	defer func() {
		if err == nil {
			return
		}
		// Nobody would know these as drawn, so nothing would ever take them away.
		for _, k := range made {
			_ = s.Remove(context.WithoutCancel(ctx), owner, k, by)
		}
	}()
	for _, it := range items {
		u, err := s.Upsert(ctx, owner, it.Keyed, by)
		if err != nil {
			return nil, fmt.Errorf("item %q: %w", it.Key, err)
		}
		if ids[it.Key] = u.Item.ID; u.Created {
			made = append(made, it.Key)
		}
		if it.Offers == nil {
			continue
		}
		if _, err := s.SetOffers(ctx, owner, u.Item.ID, it.Offers, by); err != nil {
			return nil, fmt.Errorf("offers of %q: %w", it.Key, err)
		}
	}
	for _, k := range was {
		if _, still := ids[k]; still {
			continue
		}
		if err := s.Remove(ctx, owner, k, by); err != nil && !errors.Is(err, ErrNotFound) && !errors.Is(err, ErrOwnerOnly) {
			return nil, err
		}
	}
	return ids, nil
}

func (s *Service) checkDrawn(ctx context.Context, owner string, it Drawn, keys map[string]bool) error {
	for _, k := range append([]Keyed{it.Keyed}, it.Offers...) {
		switch {
		case !ValidKey(k.Key):
			return invalid("key is 1 to 100 of A-Z a-z 0-9 _ . : @ / - and does not start with wal_")
		case keys[k.Key]:
			return invalid("every item and offer needs its own key")
		case k.Secret != nil:
			return invalid("a view holds no secret; a function gives it to wallet.upsert")
		case k.ParentID != "" || k.ParentKey != "":
			return invalid("an offer goes into the offers of its card")
		}
		keys[k.Key] = true
	}
	if it.Kind == KindOffer {
		return invalid("an offer goes into the offers of its card")
	}
	u, err := s.CheckUpsert(ctx, owner, it.Keyed)
	if err != nil || it.Offers == nil {
		return err
	}
	if it.Kind != KindCard {
		return invalid("only a card has offers")
	}
	_, err = s.CheckOffers(ctx, owner, it.Key, it.Offers, u.Created)
	return err
}
