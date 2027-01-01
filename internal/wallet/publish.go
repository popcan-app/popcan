package wallet

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/popcan-app/popcan/internal/store/db"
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

// Publish makes items what a view keeps in the Wallet, all or none, and removes those of was it no longer draws. What a
// view draws is whole: a field it leaves out is empty. A new card takes the place of the one an agent put in by hand.
func (s *Service) Publish(ctx context.Context, owner string, items []Drawn, was []string, by WalletActor) (DrawnIDs, error) {
	if len(items) > MaxDrawn {
		return nil, invalid(fmt.Sprintf("a view draws at most %d items", MaxDrawn))
	}
	keys := map[string]bool{}
	for _, it := range items {
		if err := checkDrawn(it, keys); err != nil {
			return nil, fmt.Errorf("item %q: %w", it.Key, err)
		}
		if err := s.checkAssets(ctx, append(dataOf(it.Offers), it.Data)...); err != nil {
			return nil, fmt.Errorf("item %q: %w", it.Key, err)
		}
	}
	drawn, plans, changed := DrawnIDs{}, []offersPlan{}, false
	err := s.st.Tx(ctx, func(q *db.Queries) error {
		now := s.now().Unix()
		for _, it := range items {
			id, wrote, err := publishItem(ctx, q, owner, it.Keyed, items, by, now)
			if err != nil {
				return fmt.Errorf("item %q: %w", it.Key, err)
			}
			drawn[it.Key], changed = id, changed || wrote
			if it.Offers == nil {
				continue
			}
			card, err := rowOf(ctx, q, id)
			if err != nil {
				return err
			}
			p, err := s.planOffers(ctx, q, owner, card, it.Offers, by, true, false)
			if err != nil {
				return fmt.Errorf("offers of %q: %w", it.Key, err)
			}
			_, wrote, err = p.write(ctx, q, owner, by, now)
			if err != nil {
				return fmt.Errorf("offers of %q: %w", it.Key, err)
			}
			plans, changed = append(plans, p), changed || wrote
		}
		for _, k := range was {
			if _, still := drawn[k]; still || !ValidKey(k) {
				continue
			}
			gone, err := publishGone(ctx, q, owner, k, by)
			if err != nil {
				return err
			}
			changed = changed || gone
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if !changed {
		return drawn, nil
	}
	s.touch()
	for _, id := range drawn {
		s.ensureLook(ctx, id)
	}
	for _, p := range plans {
		s.ensureOfferLooks(ctx, p, by)
	}
	return drawn, nil
}

func publishItem(ctx context.Context, q *db.Queries, owner string, in Keyed, all []Drawn, by WalletActor, now int64) (string, bool, error) {
	old, err := keyOf(ctx, q, owner, in.Key)
	if err != nil {
		return "", false, err
	}
	taken := false
	if old == nil {
		mine := shopOf(in.WalletInput)
		others := slices.ContainsFunc(all, func(d Drawn) bool {
			return d.Key != in.Key && d.Kind == KindCard && mine.sameApp(shopOf(d.WalletInput))
		})
		if old, err = cardToTake(ctx, q, owner, in, !others); err != nil {
			return "", false, err
		}
		if old != nil {
			taken = true
			if err := take(ctx, q, *old, owner, in.Key); err != nil {
				return "", false, err
			}
		}
	}
	if old != nil && in.Kind != Kind(old.Kind) {
		return "", false, invalid("the key belongs to an item of another kind")
	}
	ch, err := plan(in, old, true, by)
	if err != nil {
		return "", false, err
	}
	if old == nil {
		if err := room(ctx, q, in.Kind, 1); err != nil {
			return "", false, err
		}
	}
	wrote, err := ch.write(ctx, q, owner, by, now)
	return ch.id, wrote || taken, err
}

func publishGone(ctx context.Context, q *db.Queries, owner, key string, by WalletActor) (bool, error) {
	r, err := keyOf(ctx, q, owner, key)
	if err != nil || r == nil {
		return false, err
	}
	if n, err := q.WalletForeignChildren(ctx, db.WalletForeignChildrenParams{ParentID: r.ID, ExtOwner: owner}); err != nil || n > 0 {
		return false, err
	}
	_, err = remove(ctx, q, r.ID, by)
	if errors.Is(err, ErrOwnerOnly) {
		return false, nil
	}
	return err == nil, err
}

func checkDrawn(it Drawn, keys map[string]bool) error {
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
	if it.Offers != nil && it.Kind != KindCard {
		return invalid("only a card has offers")
	}
	return nil
}
