package wallet

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	// MaxOffers is how many offers one card takes.
	MaxOffers = 600
	endedKeep = 24 * time.Hour
)

var keyRe = regexp.MustCompile(`^[A-Za-z0-9_.:@/-]{1,100}$`)

func ValidKey(k string) bool { return keyRe.MatchString(k) && !strings.HasPrefix(k, "wal_") }

type Keyed struct {
	Key       string `json:"key"`
	ParentKey string `json:"parentKey,omitempty"`
	WalletInput
	sent json.RawMessage
}

func (k *Keyed) UnmarshalJSON(b []byte) error {
	type plain Keyed
	var p plain
	if err := json.Unmarshal(b, &p); err != nil {
		return err
	}
	*k = Keyed(p)
	k.sent = append(json.RawMessage(nil), b...)
	return nil
}

var keyedOnly = []string{"key", "parentKey", "parentId", "kind", "status", "actionRef", "actions", "package", "sourceRef", "secret"}

// merged keeps the stored value of every field, and every data key, the call left out.
func (k Keyed) merged(r db.WalletItem) (WalletInput, error) {
	if len(k.sent) == 0 {
		return k.WalletInput, nil
	}
	old := toItem(r)
	stored, err := json.Marshal(WalletInput{
		Title: old.Title, Subtitle: old.Subtitle, App: old.App, Color: old.Color, Number: old.Number, CodeFormat: old.CodeFormat,
		CodeValue: old.CodeValue, BalanceValue: old.BalanceValue, Balance: old.Balance, Unit: old.Unit, Deadline: old.Deadline, Action: old.Action, StashSlug: old.StashSlug, Data: old.Data, Profile: old.Profile,
	})
	if err != nil {
		return WalletInput{}, err
	}
	var base, sent map[string]json.RawMessage
	if json.Unmarshal(stored, &base) != nil || json.Unmarshal(k.sent, &sent) != nil {
		return WalletInput{}, invalid("the item is not a JSON object")
	}
	for name, v := range sent {
		switch {
		case slices.Contains(keyedOnly, name):
		case name == "data":
			var bd, sd map[string]json.RawMessage
			if json.Unmarshal(base["data"], &bd) != nil || bd == nil {
				bd = map[string]json.RawMessage{}
			}
			if json.Unmarshal(v, &sd) != nil {
				return WalletInput{}, invalid("data is an object")
			}
			maps.Copy(bd, sd)
			if base["data"], err = json.Marshal(bd); err != nil {
				return WalletInput{}, err
			}
		default:
			base[name] = v
		}
	}
	b, err := json.Marshal(base)
	if err != nil {
		return WalletInput{}, err
	}
	var out WalletInput
	if err := json.Unmarshal(b, &out); err != nil {
		return WalletInput{}, invalid("the item does not fit the Wallet's fields")
	}
	in := k.WalletInput
	out.Kind, out.ParentID, out.Status = in.Kind, in.ParentID, in.Status
	out.ActionRef, out.Actions, out.Package, out.SourceRef, out.Secret = in.ActionRef, in.Actions, in.Package, in.SourceRef, in.Secret
	return out, nil
}

type Upserted struct {
	Item       WalletItem `json:"item"`
	Created    bool       `json:"created"`
	SecretKept bool       `json:"secretKept,omitempty"`
	KeptBy     string     `json:"keptBy,omitempty" doc:"The slug of the skill that keeps the card of this app; nothing was written"`
}

type OffersResult struct {
	Card    string            `json:"card"`
	Added   []string          `json:"added"`
	Updated []string          `json:"updated"`
	Ended   []string          `json:"ended"`
	IDs     map[string]string `json:"ids"`
}

func (s *Service) byKey(ctx context.Context, owner, key string) (db.WalletItem, error) {
	r, err := s.st.Q.WalletByKey(ctx, db.WalletByKeyParams{ExtOwner: owner, ExtKey: key})
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	return r, err
}

func (s *Service) Resolve(ctx context.Context, owner, ref string) (db.WalletItem, error) {
	if strings.HasPrefix(ref, "wal_") {
		return s.row(ctx, ref)
	}
	if owner == "" || !ValidKey(ref) {
		return db.WalletItem{}, ErrNotFound
	}
	return s.byKey(ctx, owner, ref)
}

// Adopt moves the item from keeps under key, with its keyed children from keeps, to owner when owner has no item under that key and the kinds match.
func (s *Service) Adopt(ctx context.Context, from, owner, key string, kind Kind) (bool, error) {
	if from == "" || owner == "" || from == owner || !ValidKey(key) {
		return false, nil
	}
	if _, err := s.byKey(ctx, owner, key); !errors.Is(err, ErrNotFound) {
		return false, err
	}
	r, err := s.byKey(ctx, from, key)
	if errors.Is(err, ErrNotFound) || err == nil && Kind(r.Kind) != kind {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	err = s.st.Tx(ctx, func(q *db.Queries) error {
		kids, err := q.WalletKeyedChildren(ctx, db.WalletKeyedChildrenParams{ParentID: r.ID, ExtOwner: from})
		if err != nil {
			return err
		}
		for _, k := range kids {
			if _, err := q.WalletByKey(ctx, db.WalletByKeyParams{ExtOwner: owner, ExtKey: k.ExtKey}); err == nil {
				continue
			} else if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			if _, err := q.WalletSetOwner(ctx, db.WalletSetOwnerParams{ToOwner: owner, ID: k.ID, FromOwner: from}); err != nil {
				return err
			}
		}
		_, err = q.WalletSetOwner(ctx, db.WalletSetOwnerParams{ToOwner: owner, ID: r.ID, FromOwner: from})
		return err
	})
	if err != nil {
		return false, err
	}
	s.touch()
	return true, nil
}

func (s *Service) Upsert(ctx context.Context, owner string, in Keyed, by WalletActor) (Upserted, error) {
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
		if r, err := keeper(ctx, s.st.Q, owner, in, by); err != nil {
			return Upserted{}, err
		} else if r != nil {
			it, err := s.Get(ctx, r.ID)
			return Upserted{Item: it, KeptBy: keptBy(*r)}, err
		}
		if r, err := cardToTake(ctx, s.st.Q, owner, in, true); err != nil {
			return Upserted{}, err
		} else if r != nil {
			return s.takeCard(ctx, owner, *r, in, by)
		}
		it, err := s.create(ctx, in.WalletInput, by, owner, in.Key)
		return Upserted{Item: it, Created: err == nil}, err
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
	in.Status = in.statusOver(r)
	kept := false
	if in.Secret != nil && by.Kind != "you" && (r.SecretID != "" || *in.Secret == "") {
		in.Secret, kept = nil, r.SecretID != ""
	}
	m, err := in.merged(r)
	if err != nil {
		return Upserted{}, err
	}
	it, err := s.Update(ctx, r.ID, m, by)
	if err != nil {
		return Upserted{}, err
	}
	if name := textcap.Line(by.Name, 120); by.Kind != it.By.Kind || name != it.By.Name {
		if _, err := s.st.Q.WalletSetBy(ctx, db.WalletSetByParams{ByKind: by.Kind, ByName: name, ID: r.ID}); err != nil {
			return Upserted{}, err
		}
		s.touch()
		it.By = WalletActor{Kind: by.Kind, Name: name}
	}
	return Upserted{Item: it, SecretKept: kept}, nil
}

// takeCard puts what a skill writes in the place of a card an agent put in by hand.
func (s *Service) takeCard(ctx context.Context, owner string, r db.WalletItem, in Keyed, by WalletActor) (Upserted, error) {
	ch, err := plan(in, &r, true, by)
	if err != nil {
		return Upserted{}, err
	}
	if err := s.checkAssets(ctx, ch.c.data); err != nil {
		return Upserted{}, err
	}
	changes := []change{ch}
	sealed, err := s.sealAll(ctx, changes, by)
	if err != nil {
		return Upserted{}, err
	}
	err = s.st.Tx(ctx, func(q *db.Queries) error {
		if err := take(ctx, q, r, owner, in.Key); err != nil {
			return err
		}
		_, err := changes[0].write(ctx, q, owner, by, s.now().Unix())
		return err
	})
	sealed(err != nil)
	if err != nil {
		return Upserted{}, err
	}
	s.touch()
	s.ensureLook(ctx, r.ID)
	it, err := s.Get(ctx, r.ID)
	return Upserted{Item: it, SecretKept: ch.kept}, err
}

func dataOf(items []Keyed) []WalletData {
	out := make([]WalletData, 0, len(items))
	for _, k := range items {
		out = append(out, k.Data)
	}
	return out
}

// SetOffers makes offers the offers owner keeps on a card, all or none of them.
func (s *Service) SetOffers(ctx context.Context, owner, card string, offers []Keyed, by WalletActor) (OffersResult, error) {
	c, err := s.Resolve(ctx, owner, card)
	if err != nil || c.Kind != string(KindCard) {
		return OffersResult{}, invalid("no card with that id or key")
	}
	p, err := s.planOffers(ctx, s.st.Q, owner, c, offers, by, false, false)
	if err != nil {
		return OffersResult{}, err
	}
	if err := s.checkAssets(ctx, dataOf(offers)...); err != nil {
		return OffersResult{}, err
	}
	sealed, err := s.sealAll(ctx, p.changes, by)
	if err != nil {
		return OffersResult{}, err
	}
	var res OffersResult
	changed := false
	err = s.st.Tx(ctx, func(q *db.Queries) (err error) {
		if _, err := rowOf(ctx, q, c.ID); err != nil {
			return err
		}
		res, changed, err = p.write(ctx, q, owner, by, s.now().Unix())
		return err
	})
	sealed(err != nil)
	if err != nil {
		return OffersResult{}, err
	}
	if changed {
		s.touch()
		s.ensureOfferLooks(ctx, p, by)
	}
	return res, nil
}

func (s *Service) Remove(ctx context.Context, owner, ref string, by WalletActor) error {
	r, err := s.Resolve(ctx, owner, ref)
	if err != nil {
		return err
	}
	if r.ExtOwner != owner && strings.HasPrefix(r.ExtOwner, skillPrefix) && by.Kind != "skill" {
		return fmt.Errorf("%w: the skill %s keeps this item, so it stays", ErrOwnerOnly, keptBy(r))
	}
	if r.ExtOwner != owner || r.ExtKey == "" {
		return ErrNotFound
	}
	if by.Kind != "you" {
		n, err := s.st.Q.WalletForeignChildren(ctx, db.WalletForeignChildrenParams{ParentID: r.ID, ExtOwner: owner})
		if err != nil {
			return err
		}
		if n > 0 {
			return ErrOwnerOnly
		}
	}
	return s.Delete(ctx, r.ID, by)
}
