package wallet

import (
	"context"
	"errors"
	"strings"

	"github.com/popcan-app/popcan/internal/store/db"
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
		if old, err := cardToTake(ctx, s.st.Q, owner, in, true); err != nil {
			return Upserted{}, err
		} else if old != nil {
			ch, err := plan(in, old, true, WalletActor{Kind: "skill"})
			if err != nil {
				return Upserted{}, err
			}
			return Upserted{Item: toItem(*old)}, s.checkAssets(ctx, ch.c.data)
		}
		c, err := normalize(in.WalletInput)
		if err != nil {
			return Upserted{}, err
		}
		if in.Kind == KindOffer {
			p, err := s.st.Q.WalletGet(ctx, in.ParentID)
			if err != nil || p.Kind != string(KindCard) {
				return Upserted{}, invalid("an offer needs parentId of a card")
			}
			if err := inCategories(p, c.data.Category); err != nil {
				return Upserted{}, err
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
	by, c := WalletActor{Kind: "skill", Name: strings.TrimPrefix(owner, skillPrefix)}, db.WalletItem{ID: card}
	if !pending {
		var err error
		if c, err = s.Resolve(ctx, owner, card); err != nil || c.Kind != string(KindCard) {
			return OffersResult{}, invalid("no card with that id or key")
		}
	}
	p, err := s.planOffers(ctx, s.st.Q, owner, c, offers, by, false, pending)
	if err != nil {
		return OffersResult{}, err
	}
	res := OffersResult{Card: c.ID, Added: []string{}, Updated: []string{}, Ended: []string{}, IDs: map[string]string{}}
	for _, ch := range p.changes {
		res.IDs[ch.key] = ch.id
		if ch.old == nil {
			res.Added = append(res.Added, ch.key)
		} else {
			res.Updated = append(res.Updated, ch.id)
		}
	}
	return res, s.checkAssets(ctx, dataOf(offers)...)
}
