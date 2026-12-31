package contacts

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"

	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/vcard"
)

// room is what is left of the limits. It is read once for all that is written in one transaction.
type room struct{ contacts, bytes int64 }

func (s *Service) room(ctx context.Context, q *db.Queries) (*room, error) {
	n, err := q.ContactCount(ctx)
	if err != nil {
		return nil, err
	}
	b, err := q.ContactObjectBytes(ctx)
	return &room{contacts: n, bytes: b}, err
}

func (r *room) take(contacts, bytes int) error {
	if contacts > 0 && r.contacts+int64(contacts) > MaxContacts || bytes > 0 && r.bytes+int64(bytes) > MaxBytes {
		return ErrFull
	}
	r.contacts, r.bytes = r.contacts+int64(contacts), r.bytes+int64(bytes)
	return nil
}

func etagOf(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:16])
}

func toCard(in ContactInput, uid string) vcard.Card {
	conv := func(in []ContactValue) []vcard.Value {
		out := make([]vcard.Value, 0, len(in))
		for _, v := range in {
			out = append(out, vcard.Value(v))
		}
		return out
	}
	return vcard.Card{UID: uid, Name: in.Name, Given: in.Given, Family: in.Family, Org: in.Org, Title: in.Title, Note: in.Note, Birthday: in.Birthday, Phones: conv(in.Phones), Emails: conv(in.Emails), Addresses: conv(in.Addresses)}
}

func cardOf(it ContactItem, uid string) vcard.Card {
	return toCard(ContactInput{Name: it.Name, Given: it.Given, Family: it.Family, Org: it.Org, Title: it.Title, Note: it.Note, Birthday: it.Birthday, Phones: it.Phones, Emails: it.Emails, Addresses: it.Addresses}, uid)
}

func (s *Service) object(ctx context.Context, q *db.Queries, r db.Contact) (*vcard.Object, error) {
	raw, err := q.ContactObject(ctx, r.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return vcard.New(cardOf(toItem(r), r.ID)), nil
	}
	if err != nil {
		return nil, err
	}
	o, err := vcard.Open(raw)
	if err != nil {
		return nil, fmt.Errorf("contacts: the card of %s: %w", r.ID, err)
	}
	return o, nil
}

func (s *Service) insert(ctx context.Context, q *db.Queries, in ContactInput, source, device string, full *room) (string, error) {
	id := ids.New(idPrefix)
	return id, s.insertAs(ctx, q, id, in, "", source, device, vcard.New(toCard(in, id)).Bytes(), full)
}

func (s *Service) insertAs(ctx context.Context, q *db.Queries, id string, in ContactInput, uid, source, device string, raw []byte, full *room) error {
	if len(raw) > vcard.MaxObject {
		return ErrFull
	}
	if err := full.take(1, len(raw)); err != nil {
		return err
	}
	at := s.now().Unix()
	err := q.ContactInsert(ctx, db.ContactInsertParams{
		ID: id, Name: in.Name, SortKey: sortKey(in.Name), Search: searchText(in), Given: in.Given, Family: in.Family, Org: in.Org, Title: in.Title,
		Note: in.Note, Birthday: in.Birthday, Phones: asJSON(in.Phones), Emails: asJSON(in.Emails), Addresses: asJSON(in.Addresses),
		Labels: labelsJSON(in.Labels), Favorite: b2i(in.Favorite), Uid: uid, Source: source, Device: device, CreatedAt: at, UpdatedAt: at, Etag: etagOf(raw),
	})
	if err != nil {
		return err
	}
	return q.ContactObjectPut(ctx, db.ContactObjectPutParams{ContactID: id, Raw: raw})
}

func (s *Service) update(ctx context.Context, q *db.Queries, cur db.Contact, in ContactInput) error {
	return s.updateIn(ctx, q, cur, in, nil)
}

// updateIn writes into the card what differs from the contact as it is.
func (s *Service) updateIn(ctx context.Context, q *db.Queries, cur db.Contact, in ContactInput, full *room) error {
	o, err := s.object(ctx, q, cur)
	if err != nil {
		return err
	}
	if old, now := cardOf(toItem(cur), ""), toCard(in, ""); !sameCard(old, now) {
		o.Set(old, now, s.now())
	}
	return s.replace(ctx, q, cur.ID, in, o.Bytes(), full)
}

func sameCard(a, b vcard.Card) bool {
	lists := slices.Equal(a.Phones, b.Phones) && slices.Equal(a.Emails, b.Emails) && slices.Equal(a.Addresses, b.Addresses)
	return lists && a.Name == b.Name && a.Given == b.Given && a.Family == b.Family && a.Org == b.Org && a.Title == b.Title && a.Note == b.Note && a.Birthday == b.Birthday
}

func (s *Service) replace(ctx context.Context, q *db.Queries, id string, in ContactInput, raw []byte, full *room) error {
	if len(raw) > vcard.MaxObject {
		return ErrFull
	}
	old, err := q.ContactObject(ctx, id)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if full == nil {
		if full, err = s.room(ctx, q); err != nil {
			return err
		}
	}
	if err := full.take(0, len(raw)-len(old)); err != nil {
		return err
	}
	err = q.ContactUpdate(ctx, db.ContactUpdateParams{
		Name: in.Name, SortKey: sortKey(in.Name), Search: searchText(in), Given: in.Given, Family: in.Family, Org: in.Org, Title: in.Title,
		Note: in.Note, Birthday: in.Birthday, Phones: asJSON(in.Phones), Emails: asJSON(in.Emails), Addresses: asJSON(in.Addresses),
		Labels: labelsJSON(in.Labels), Favorite: b2i(in.Favorite), UpdatedAt: s.now().Unix(), Etag: etagOf(raw), ID: id,
	})
	if err != nil {
		return err
	}
	return q.ContactObjectPut(ctx, db.ContactObjectPutParams{ContactID: id, Raw: raw})
}

// cardUID names a card without a UID by what it holds, the same whenever the file is read again.
func cardUID(c vcard.Card) string {
	if c.UID != "" {
		return c.UID
	}
	h := sha256.New()
	h.Write([]byte(c.Name))
	for _, p := range c.Phones {
		h.Write([]byte("\x00" + p.Value))
	}
	for _, e := range c.Emails {
		h.Write([]byte("\x00" + e.Value))
	}
	return "popcan-" + hex.EncodeToString(h.Sum(nil))[:32]
}

// known finds the contact an imported card replaces: the same one imported before, or a contact of Popcan that comes back from a file.
func known(ctx context.Context, q *db.Queries, uid string) (db.Contact, error) {
	if ids.Valid(uid, idPrefix) {
		if r, err := q.ContactGet(ctx, uid); !errors.Is(err, sql.ErrNoRows) {
			return r, err
		}
	}
	return q.ContactByUID(ctx, db.ContactByUIDParams{Source: "import", Device: "", Uid: uid})
}

func (s *Service) take(ctx context.Context, q *db.Queries, o *vcard.Object, full *room, res *ContactImportResult) error {
	c := o.Card()
	in, err := clean(fromCard(c))
	if err != nil {
		res.Skipped++
		return nil //nolint:nilerr // an invalid entry is skipped, not an error
	}
	uid := cardUID(c)
	o.Call(uid)
	raw := o.Bytes()
	if len(raw) > vcard.MaxObject {
		res.Skipped++
		return nil
	}
	cur, err := known(ctx, q, uid)
	if errors.Is(err, sql.ErrNoRows) {
		res.Added++
		return s.insertAs(ctx, q, ids.New(idPrefix), in, uid, "import", "", raw, full)
	}
	if err != nil {
		return err
	}
	res.Updated++
	if cur.Etag == etagOf(raw) {
		return nil
	}
	in.Favorite, in.Labels = cur.Favorite == 1, labelsOf(cur.Labels)
	return s.replace(ctx, q, cur.ID, in, raw, full)
}

func (s *Service) Import(ctx context.Context, vcf []byte) (ContactImportResult, error) {
	f, err := vcard.Read(vcf)
	if err != nil {
		return ContactImportResult{}, err
	}
	var res ContactImportResult
	err = s.st.Tx(ctx, func(q *db.Queries) error {
		res = ContactImportResult{Skipped: f.Skipped}
		full, err := s.room(ctx, q)
		if err != nil {
			return err
		}
		for _, o := range f.Objects {
			if err := s.take(ctx, q, o, full, &res); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil {
		s.changed()
	}
	return res, err
}

func (s *Service) Export(ctx context.Context) ([]byte, error) {
	b, _, err := s.ExportIn(ctx, Everything)
	return b, err
}

func (s *Service) ExportIn(ctx context.Context, sc Scope) ([]byte, int, error) {
	if sc.Level == LevelNone {
		return nil, 0, ErrForbidden
	}
	rows, err := s.st.Q.ContactAll(ctx, MaxContacts)
	if err != nil {
		return nil, 0, err
	}
	var out []byte
	n := 0
	for _, r := range rows {
		if !sc.Allows(toItem(r)) {
			continue
		}
		o, err := s.object(ctx, s.st.Q, r)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, o.Bytes()...)
		n++
	}
	return out, n, nil
}

// Object is a contact with everything that came with it, as a vCard of its own, and its ETag.
func (s *Service) Object(ctx context.Context, id string) (raw []byte, etag string, err error) {
	err = s.st.Tx(ctx, func(q *db.Queries) error {
		r, err := pick(ctx, q, id)
		if err != nil {
			return err
		}
		o, err := s.object(ctx, q, r)
		if err != nil {
			return err
		}
		raw = o.Bytes()
		etag = etagOf(raw)
		return nil
	})
	return raw, etag, err
}
