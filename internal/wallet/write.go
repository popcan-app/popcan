package wallet

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

// change is an item that passed every check and waits for its transaction.
type change struct {
	id, key string
	kind    Kind
	parent  string
	old     *db.WalletItem
	c       clean
	end     int64
	secret  *string
	sealed  string
	kept    bool
}

func (k Keyed) statusOver(r db.WalletItem) string {
	if k.Status != "" {
		return k.Status
	}
	if r.Status == "expired" && r.EndedAt > 0 {
		return "active"
	}
	return r.Status
}

// over is what the item becomes: whole, as a view draws it, or with everything the call left out as it was.
func (k Keyed) over(r db.WalletItem, whole bool) (WalletInput, error) {
	in := k.WalletInput
	if !whole {
		m, err := k.merged(r)
		if err != nil {
			return WalletInput{}, err
		}
		in = m
		keepRefs(&in, r)
	}
	if toItem(r).Data.TrialKept {
		in.Data.TrialKept = true
	}
	in.Kind, in.Status = Kind(r.Kind), k.statusOver(r)
	return in, nil
}

func keepRefs(in *WalletInput, r db.WalletItem) {
	if in.ActionRef == nil {
		in.ActionRef = &r.ActionRef
	}
	if in.Package == nil {
		in.Package = &r.Package
	}
	if in.SourceRef == nil {
		in.SourceRef = &r.SourceRef
	}
	if in.Actions == nil {
		in.Actions = actionMap(r.Actions)
	}
}

func plan(k Keyed, old *db.WalletItem, whole bool, by WalletActor) (change, error) {
	in, ch := k.WalletInput, change{key: k.Key, kind: k.Kind, parent: k.ParentID, old: old, secret: k.Secret}
	sealed := false
	if old != nil {
		ch.id, sealed = old.ID, old.SecretID != ""
		var err error
		if in, err = k.over(*old, whole); err != nil {
			return change{}, err
		}
	}
	if ch.secret != nil && by.Kind != "you" && (sealed || *ch.secret == "") {
		ch.secret, ch.kept = nil, sealed
	}
	in.Secret = ch.secret
	c, err := normalize(in)
	if err != nil {
		return change{}, err
	}
	ch.c, ch.end = c, in.Deadline
	return ch, nil
}

func (c clean) update(id string, deadline, now int64) db.WalletUpdateParams {
	return db.WalletUpdateParams{
		Title: c.title, Subtitle: c.subtitle, App: c.app, Color: c.color, Number: c.number, CodeFormat: c.format, Balance: c.balance,
		Unit: c.unit, Status: c.status, Deadline: deadline, Action: c.action, ActionRef: c.ref, StashSlug: c.slug,
		Data: jsonOf(c.data), Profile: int64(c.profile), UpdatedAt: now, Actions: c.actions, Package: c.pkg, SourceRef: c.source, ID: id,
		CodeValue: c.codeValue, BalanceValue: c.balanceValue,
	}
}

func (c clean) insert(id string, kind Kind, parent string, deadline, now int64, by WalletActor, owner, key string) db.WalletInsertParams {
	return db.WalletInsertParams{
		ID: id, Kind: string(kind), ParentID: parent, Title: c.title, Subtitle: c.subtitle, App: c.app, Color: c.color,
		Number: c.number, CodeFormat: c.format, Balance: c.balance, Unit: c.unit, Status: c.status, Deadline: deadline,
		Action: c.action, ActionRef: c.ref, StashSlug: c.slug, Data: jsonOf(c.data), ByKind: by.Kind, ByName: textcap.Line(by.Name, 120),
		Profile: int64(c.profile), CreatedAt: now, UpdatedAt: now, Actions: c.actions, Package: c.pkg, SourceRef: c.source,
		ExtOwner: owner, ExtKey: key, CodeValue: c.codeValue, BalanceValue: c.balanceValue,
	}
}

func asUpdate(r db.WalletItem) db.WalletUpdateParams {
	return db.WalletUpdateParams{
		Title: r.Title, Subtitle: r.Subtitle, App: r.App, Color: r.Color, Number: r.Number, CodeFormat: r.CodeFormat, Balance: r.Balance,
		Unit: r.Unit, Status: r.Status, Deadline: r.Deadline, Action: r.Action, ActionRef: r.ActionRef, StashSlug: r.StashSlug,
		Data: r.Data, Device: r.Device, Profile: r.Profile, Actions: r.Actions, Package: r.Package, SourceRef: r.SourceRef, ID: r.ID,
		CodeValue: r.CodeValue, BalanceValue: r.BalanceValue,
	}
}

func (ch change) same(by WalletActor) bool {
	return ch.old != nil && ch.secret == nil && ch.old.ByKind == by.Kind && ch.old.ByName == textcap.Line(by.Name, 120) && ch.c.update(ch.id, ch.end, 0) == asUpdate(*ch.old)
}

// write stores the change and says whether it changed anything.
func (ch *change) write(ctx context.Context, q *db.Queries, owner string, by WalletActor, now int64) (bool, error) {
	if ch.same(by) {
		return false, nil
	}
	if ch.old == nil {
		ch.id = ids.New("wal_")
		if err := q.WalletInsert(ctx, ch.c.insert(ch.id, ch.kind, ch.parent, ch.end, now, by, owner, ch.key)); err != nil {
			return false, err
		}
	} else {
		if err := q.WalletUpdate(ctx, ch.c.update(ch.id, ch.end, now)); err != nil {
			return false, err
		}
		if name := textcap.Line(by.Name, 120); ch.old.ByKind != by.Kind || ch.old.ByName != name {
			if _, err := q.WalletSetBy(ctx, db.WalletSetByParams{ByKind: by.Kind, ByName: name, ID: ch.id}); err != nil {
				return false, err
			}
		}
	}
	if ch.secret != nil {
		if _, err := q.WalletSetSecret(ctx, db.WalletSetSecretParams{SecretID: ch.sealed, UpdatedAt: now, ID: ch.id}); err != nil {
			return false, err
		}
	}
	return true, nil
}

// sealAll puts the secrets of the changes into the Stash. done takes back the new ones after a failure, or the replaced ones.
func (s *Service) sealAll(ctx context.Context, changes []change, by WalletActor) (done func(failed bool), err error) {
	done = func(failed bool) {
		for _, ch := range changes {
			switch {
			case ch.secret == nil:
			case failed:
				s.unseal(ctx, ch.sealed)
			case ch.old != nil:
				s.unseal(ctx, ch.old.SecretID)
			}
		}
	}
	for i := range changes {
		ch := &changes[i]
		if ch.secret == nil || *ch.secret == "" {
			continue
		}
		if ch.sealed, err = s.seal(ctx, ch.c.title, *ch.secret, by); err != nil {
			done(true)
			return nil, err
		}
	}
	return done, nil
}

func room(ctx context.Context, q *db.Queries, kind Kind, more int) error {
	count, most := q.WalletCount, maxItems
	if kind == KindOffer {
		count, most = q.WalletOffersCount, maxAllOffers
	}
	n, err := count(ctx)
	if err != nil {
		return err
	}
	if int(n)+more > most {
		return ErrFull
	}
	return nil
}

func inCategories(card db.WalletItem, category string) error {
	if category == "" || slices.ContainsFunc(toItem(card).Data.Categories, func(c WalletCategory) bool { return c.ID == category }) {
		return nil
	}
	return invalid(fmt.Sprintf("the card has no category %q; put it into data.categories of the card, or leave category out", category))
}

type offersPlan struct {
	card    db.WalletItem
	owned   []db.WalletItem
	changes []change
}

// planOffers checks all offers of a card together. A card a dry run has only pretended to make has no row, so unmade.
func (s *Service) planOffers(ctx context.Context, q *db.Queries, owner string, card db.WalletItem, offers []Keyed, by WalletActor, whole, unmade bool) (offersPlan, error) {
	p := offersPlan{card: card, changes: make([]change, 0, len(offers))}
	if len(offers) > MaxOffers {
		return p, invalid(fmt.Sprintf("a card takes at most %d offers, these are %d", MaxOffers, len(offers)))
	}
	stored := map[string]*db.WalletItem{}
	if !unmade {
		var err error
		if p.owned, err = q.WalletOwnedOffers(ctx, db.WalletOwnedOffersParams{ParentID: card.ID, ExtOwner: owner}); err != nil {
			return p, err
		}
	}
	for i := range p.owned {
		stored[p.owned[i].ExtKey] = &p.owned[i]
	}
	categories := map[string]bool{"": true}
	for _, c := range toItem(card).Data.Categories {
		categories[c.ID] = true
	}
	seen := map[string]bool{}
	var fresh []string
	for _, o := range offers {
		switch {
		case o.Kind != "" && o.Kind != KindOffer:
			return p, invalid("every entry is an offer")
		case o.ParentID != "" || o.ParentKey != "":
			return p, invalid("offers take their card from the call, not parentId or parentKey")
		case !ValidKey(o.Key) || seen[o.Key]:
			return p, invalid("every offer needs its own key")
		}
		seen[o.Key] = true
		o.Kind, o.ParentID = KindOffer, card.ID
		old := stored[o.Key]
		if old == nil {
			fresh = append(fresh, o.Key)
		}
		ch, err := plan(o, old, whole, by)
		if err != nil {
			return p, fmt.Errorf("offer %q: %w", o.Key, err)
		}
		if c := ch.c.data.Category; !unmade && !categories[c] {
			return p, fmt.Errorf("offer %q: %w", o.Key, inCategories(card, c))
		}
		p.changes = append(p.changes, ch)
	}
	if len(fresh) == 0 {
		return p, nil
	}
	taken, err := q.WalletKeysTaken(ctx, db.WalletKeysTakenParams{ExtOwner: owner, Keys: fresh})
	if err == nil && len(taken) > 0 {
		err = invalid("the key " + taken[0] + " belongs to another item")
	}
	return p, err
}

func (p offersPlan) write(ctx context.Context, q *db.Queries, owner string, by WalletActor, now int64) (OffersResult, bool, error) {
	res := OffersResult{Card: p.card.ID, Added: []string{}, Updated: []string{}, Ended: []string{}, IDs: map[string]string{}}
	added, changed := 0, false
	for _, ch := range p.changes {
		if ch.old == nil {
			added++
		}
	}
	if added > 0 {
		if err := room(ctx, q, KindOffer, added); err != nil {
			return res, false, err
		}
	}
	for i := range p.changes {
		ch := &p.changes[i]
		wrote, err := ch.write(ctx, q, owner, by, now)
		if err != nil {
			return res, false, err
		}
		res.IDs[ch.key] = ch.id
		changed = changed || wrote
		if ch.old == nil {
			res.Added = append(res.Added, ch.id)
		} else {
			res.Updated = append(res.Updated, ch.id)
		}
	}
	for _, r := range p.owned {
		if _, still := res.IDs[r.ExtKey]; still || r.Status != "active" && r.Status != "later" {
			continue
		}
		if _, err := q.WalletEndOffer(ctx, db.WalletEndOfferParams{At: now, ID: r.ID}); err != nil {
			return res, false, err
		}
		res.Ended = append(res.Ended, r.ID)
	}
	pruned, err := q.WalletPruneEnded(ctx, db.WalletPruneEndedParams{ParentID: p.card.ID, ExtOwner: owner, Before: now - int64(endedKeep.Seconds())})
	if err != nil {
		return res, false, err
	}
	changed = changed || len(res.Ended) > 0 || pruned > 0
	if changed {
		_, err = q.WalletSetOfferLooks(ctx, offerLooks(p.card, p.card.Look, p.card.LookAt))
	}
	return res, changed, err
}

// ensureOfferLooks asks for the looks of offers of other apps than their card's, once for each app.
func (s *Service) ensureOfferLooks(ctx context.Context, p offersPlan, by WalletActor) {
	if s.lookerOf() == nil {
		return
	}
	known := map[string]string{}
	for _, ch := range p.changes {
		app := fmt.Sprintf("%s@%d", ch.c.pkg, ch.c.profile)
		if ch.c.pkg == "" || ch.same(by) {
			continue
		}
		r, err := s.st.Q.WalletGet(ctx, ch.id)
		if err != nil || parseLook(r.Look).Package == r.Package {
			continue
		}
		if look, ok := known[app]; ok {
			s.setLook(ctx, r, look, cmp.Or(r.LookAt, s.now().Unix()))
			continue
		}
		s.ensureLook(ctx, ch.id)
		if r, err = s.st.Q.WalletGet(ctx, ch.id); err == nil {
			known[app] = r.Look
		}
	}
}

func rowOf(ctx context.Context, q *db.Queries, id string) (db.WalletItem, error) {
	r, err := q.WalletGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	return r, err
}

func keyOf(ctx context.Context, q *db.Queries, owner, key string) (*db.WalletItem, error) {
	r, err := q.WalletByKey(ctx, db.WalletByKeyParams{ExtOwner: owner, ExtKey: key})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &r, err
}
