package wallet

import (
	"context"
	"errors"
)

// CheckUpsert answers what Upsert would, writing nothing: skills' dry runs use it.
func (s *Service) CheckUpsert(ctx context.Context, owner string, in Keyed) (Upserted, error) {
	if owner == "" || !ValidKey(in.Key) {
		return Upserted{}, invalid("key is 1 to 100 of A-Z a-z 0-9 _ . : @ / - and does not start with wal_")
	}
	if in.ParentKey != "" {
		if in.ParentID != "" {
			return Upserted{}, invalid("give parentId or parentKey, not both")
		}
		p, err := s.Resolve(ctx, owner, in.ParentKey)
		if err != nil {
			return Upserted{}, invalid("no card with that parentKey")
		}
		in.ParentID = p.ID
	}
	r, err := s.byKey(ctx, owner, in.Key)
	if errors.Is(err, ErrNotFound) {
		c, err := normalize(in.WalletInput)
		if err != nil {
			return Upserted{}, err
		}
		if in.Kind == KindOffer {
			if p, err := s.st.Q.WalletGet(ctx, in.ParentID); err != nil || p.Kind != string(KindCard) {
				return Upserted{}, invalid("an offer needs parentId of a card")
			}
		} else if in.ParentID != "" {
			return Upserted{}, invalid("only offers have a parent")
		}
		if err := s.checkAssets(ctx, c.data); err != nil {
			return Upserted{}, err
		}
		return Upserted{Item: WalletItem{Kind: in.Kind, ParentID: in.ParentID, Title: c.title, Key: in.Key, Status: c.status, Data: c.data}, Created: true}, nil
	}
	if err != nil {
		return Upserted{}, err
	}
	if in.Kind != Kind(r.Kind) {
		return Upserted{}, invalid("the key belongs to an item of another kind")
	}
	if in.ParentID != r.ParentID {
		return Upserted{}, invalid("the key belongs to an offer of another card")
	}
	if in.Status == "" {
		in.Status = r.Status
	}
	m, err := in.merged(r)
	if err != nil {
		return Upserted{}, err
	}
	m.Kind = Kind(r.Kind)
	c, err := normalize(m)
	if err != nil {
		return Upserted{}, err
	}
	if err := s.checkAssets(ctx, c.data); err != nil {
		return Upserted{}, err
	}
	return Upserted{Item: toItem(r)}, nil
}

// CheckOffers answers what SetOffers would, writing nothing. A card the dry run has only pretended to make is pending.
func (s *Service) CheckOffers(ctx context.Context, owner, card string, offers []Keyed, pending bool) (OffersResult, error) {
	if len(offers) > MaxOffers {
		return OffersResult{}, invalid("at most 100 offers in one call")
	}
	res := OffersResult{Card: card, Added: []string{}, Updated: []string{}, Ended: []string{}, IDs: map[string]string{}}
	if !pending {
		c, err := s.Resolve(ctx, owner, card)
		if err != nil || c.Kind != string(KindCard) {
			return OffersResult{}, invalid("no card with that id or key")
		}
		res.Card = c.ID
	}
	seen := map[string]bool{}
	for _, o := range offers {
		if o.Kind != "" && o.Kind != KindOffer {
			return OffersResult{}, invalid("every entry is an offer")
		}
		if o.ParentID != "" || o.ParentKey != "" {
			return OffersResult{}, invalid("offers take their card from the call, not parentId or parentKey")
		}
		if !ValidKey(o.Key) || seen[o.Key] {
			return OffersResult{}, invalid("every offer needs its own key")
		}
		seen[o.Key] = true
		o.Kind = KindOffer
		in := o.WalletInput
		r, err := s.byKey(ctx, owner, o.Key)
		switch {
		case err == nil && (r.Kind != string(KindOffer) || r.ParentID != res.Card):
			return OffersResult{}, invalid("the key " + o.Key + " belongs to another item")
		case err == nil:
			if in, err = o.merged(r); err != nil {
				return OffersResult{}, err
			}
			in.Kind = KindOffer
			res.Updated = append(res.Updated, r.ID)
			res.IDs[o.Key] = r.ID
		case errors.Is(err, ErrNotFound):
			res.Added = append(res.Added, o.Key)
			res.IDs[o.Key] = ""
		default:
			return OffersResult{}, err
		}
		cl, err := normalize(in)
		if err != nil {
			return OffersResult{}, err
		}
		if err := s.checkAssets(ctx, cl.data); err != nil {
			return OffersResult{}, err
		}
	}
	return res, nil
}
