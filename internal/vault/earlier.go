package vault

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/store/db"
)

// keepEarlier is how many earlier values of an entry are kept of each of those who had set them.
const keepEarlier = 50

const (
	partValue   = "value"
	partCVC     = "cvc"
	partPersona = "persona"
)

// StashEarlier says that an entry had another value before a change. It holds no value.
type StashEarlier struct {
	ID     string     `json:"id"`
	At     int64      `json:"at" doc:"When it was replaced"`
	By     StashActor `json:"actor" doc:"Who replaced it"`
	Parts  []string   `json:"parts" enum:"password,value,code,cvc,field,persona" doc:"What of the entry was replaced"`
	Fields []string   `json:"fields,omitempty" doc:"The names of the replaced fields"`
}

// earlier is what one change took out of an entry, and only that.
type earlier struct {
	secret
	Ref string `json:"ref,omitempty"`
}

func replaced(old secret, oldRef string, next secret, ref string) earlier {
	var e earlier
	if old.hasValue(oldRef) && (old.Value != next.Value || oldRef != ref) {
		e.Value, e.Ref = old.Value, oldRef
	}
	if old.hasSeed() && (old.Seed != next.Seed || old.SeedRef != next.SeedRef) {
		e.Seed, e.SeedRef = old.Seed, old.SeedRef
	}
	if old.CVC != next.CVC {
		e.CVC = old.CVC
	}
	for _, f := range old.Fields {
		if f.Value != "" && !slices.ContainsFunc(next.Fields, func(x StashField) bool { return x.Label == f.Label && x.Value == f.Value }) {
			e.Fields = append(e.Fields, f)
		}
	}
	if old.Persona != nil && jsonOf(old.Persona) != jsonOf(next.Persona) {
		e.Persona = old.Persona
	}
	return e
}

func (e earlier) parts(kind string) []string {
	out := []string{}
	add := func(has bool, part string) {
		if has {
			out = append(out, part)
		}
	}
	value := partValue
	if kind == string(KindLogin) {
		value = PartPassword
	}
	add(e.hasValue(e.Ref), value)
	add(e.hasSeed(), PartCode)
	add(e.CVC != "", partCVC)
	for _, f := range e.Fields {
		add(true, PartField+f.Label)
	}
	add(e.Persona != nil, partPersona)
	return out
}

func earlierID(entry, id string) string { return entry + "/earlier/" + id }

func (s *Service) openEarlier(r db.StashEarlier) (earlier, error) {
	b, err := s.OpenFor(earlierID(r.EntryID, r.ID), r.Sealed)
	if err != nil {
		return earlier{}, err
	}
	var e earlier
	if json.Unmarshal(b, &e) != nil {
		return earlier{}, ErrKey
	}
	return e, nil
}

func (sec *secret) setBy(part, who string) {
	if who == "" {
		delete(sec.Set, part)
		return
	}
	if sec.Set == nil {
		sec.Set = map[string]string{}
	}
	sec.Set[part] = who
}

// sign notes who set the parts that differ from old. The others keep the name they had.
func (sec *secret) sign(old secret, oldRef, ref, kind string, by StashActor) {
	sec.Set = nil
	who := ""
	if by.Kind != byOwner {
		who = by.Kind + ":" + by.Name
	}
	for _, part := range replaced(*sec, ref, secret{}, "").parts(kind) {
		sec.setBy(part, old.Set[part])
	}
	for _, part := range replaced(*sec, ref, old, oldRef).parts(kind) {
		sec.setBy(part, who)
	}
}

// keep notes in next who made the change and seals what it takes out of an entry, in the transaction of that change.
// Entries of Popcan itself keep nothing.
func (s *Service) keep(ctx context.Context, q *db.Queries, r db.StashEntry, next *secret, ref string, by StashActor) error {
	if r.Own == 1 {
		return nil
	}
	old, err := s.openSecret(r.ID, r.Sealed)
	if err != nil {
		return err
	}
	next.sign(old, r.Ref, ref, r.Kind, by)
	e := replaced(old, r.Ref, *next, ref)
	parts := e.parts(r.Kind)
	if len(parts) == 0 {
		return nil
	}
	setter := old.setter(parts)
	id := ids.New("was_")
	sealed, err := s.SealFor(earlierID(r.ID, id), []byte(jsonOf(e)))
	if err != nil {
		return err
	}
	if err := q.StashEarlierAdd(ctx, db.StashEarlierAddParams{
		ID: id, EntryID: r.ID, At: s.now().Unix(), ActorKind: by.Kind, Actor: by.Name, Setter: setter, Sealed: sealed,
	}); err != nil {
		return err
	}
	return q.StashEarlierPrune(ctx, db.StashEarlierPruneParams{EntryID: r.ID, Setter: setter, Keep: keepEarlier})
}

// setter is who had set these parts, empty when the owner set one of them. Whoever changes an entry over and over then
// pushes out only values of their own.
func (sec *secret) setter(parts []string) string {
	who := ""
	for _, part := range parts {
		if who = sec.Set[part]; who == "" {
			return ""
		}
	}
	return who
}

// Earlier lists the values an entry had before, the last replaced first.
func (s *Service) Earlier(ctx context.Context, id string) ([]StashEarlier, error) {
	r, err := s.get(ctx, id)
	if err != nil {
		return nil, err
	}
	rows, err := s.st.Q.StashEarlierOf(ctx, id)
	if err != nil {
		return nil, err
	}
	out := make([]StashEarlier, 0, len(rows))
	for _, x := range rows {
		e, err := s.openEarlier(x)
		if err != nil {
			continue
		}
		one := StashEarlier{ID: x.ID, At: x.At, By: StashActor{Kind: x.ActorKind, Name: x.Actor}, Parts: []string{}}
		for _, part := range e.parts(r.Kind) {
			if label, ok := strings.CutPrefix(part, PartField); ok {
				one.Fields, part = append(one.Fields, label), usedField
			}
			if !slices.Contains(one.Parts, part) {
				one.Parts = append(one.Parts, part)
			}
		}
		out = append(out, one)
	}
	return out, nil
}

func (s *Service) earlierOf(ctx context.Context, q *db.Queries, id, which string) (db.StashEntry, earlier, error) {
	r, err := s.getIn(ctx, q, id)
	if err != nil {
		return r, earlier{}, err
	}
	x, err := q.StashEarlierGet(ctx, db.StashEarlierGetParams{EntryID: id, ID: which})
	if errors.Is(err, sql.ErrNoRows) {
		return r, earlier{}, ErrNotFound
	}
	if err != nil {
		return r, earlier{}, err
	}
	e, err := s.openEarlier(x)
	return r, e, err
}

// RevealEarlier opens one earlier value for the owner.
func (s *Service) RevealEarlier(ctx context.Context, id, which string, by StashActor) (StashSecret, error) {
	_, e, err := s.earlierOf(ctx, s.st.Q, id, which)
	if err != nil {
		return StashSecret{}, err
	}
	if err := s.history(ctx, s.st.Q, id, by, "reveal", "Earlier value shown"); err != nil {
		return StashSecret{}, err
	}
	return s.whole(e.secret, e.Ref), nil
}

// BringBack puts an earlier value in the place of the one an entry has now, which is kept in turn.
func (s *Service) BringBack(ctx context.Context, id, which string, by StashActor) (StashEntry, error) {
	err := s.st.Tx(ctx, func(q *db.Queries) error {
		r, e, err := s.earlierOf(ctx, q, id, which)
		if err != nil {
			return err
		}
		sec, err := s.openSecret(r.ID, r.Sealed)
		if err != nil {
			return err
		}
		ref := r.Ref
		if e.hasValue(e.Ref) {
			sec.Value, ref = e.Value, e.Ref
		}
		if e.hasSeed() {
			sec.Seed, sec.SeedRef = e.Seed, e.SeedRef
		}
		if e.CVC != "" {
			sec.CVC = e.CVC
		}
		if e.Persona != nil {
			sec.Persona = e.Persona
		}
		for _, f := range e.Fields {
			if i := slices.IndexFunc(sec.Fields, func(x StashField) bool { return x.Label == f.Label }); i >= 0 {
				sec.Fields[i] = f
			} else if len(sec.Fields) < maxFields {
				sec.Fields = append(sec.Fields, f)
			} else {
				return ErrInvalid
			}
		}
		if err := s.keep(ctx, q, r, &sec, ref, by); err != nil {
			return err
		}
		if _, err := q.StashEarlierDelete(ctx, db.StashEarlierDeleteParams{EntryID: id, ID: which}); err != nil {
			return err
		}
		if r.Kind == string(KindCard) && e.Value != "" {
			var m StashMeta
			_ = json.Unmarshal([]byte(r.Meta), &m)
			if m.Card != nil {
				m.Card.Brand = ""
			}
			r.Meta = jsonOf(cardFromNumber(m, e.Value))
		}
		r.Ref = ref
		return s.store(ctx, q, r, sec, by, "Earlier value brought back")
	})
	if err != nil {
		return StashEntry{}, err
	}
	return s.passkeyChanged(ctx, id)
}

// ForgetEarlier deletes one earlier value for good.
func (s *Service) ForgetEarlier(ctx context.Context, id, which string, by StashActor) error {
	return s.st.Tx(ctx, func(q *db.Queries) error {
		if _, err := s.getIn(ctx, q, id); err != nil {
			return err
		}
		n, err := q.StashEarlierDelete(ctx, db.StashEarlierDeleteParams{EntryID: id, ID: which})
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		return s.history(ctx, q, id, by, "edit", "Earlier value deleted")
	})
}
