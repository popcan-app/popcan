package contacts

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	MaxDuplicates = 1000
	minPhone      = 6
	phoneTail     = 10
)

type ContactDuplicate struct {
	ID     string `json:"id"`
	Other  string `json:"other"`
	Reason string `json:"reason" enum:"phone,email,name"`
}

type ContactMergeInput struct {
	Keep string `json:"keep" maxLength:"40"`
	Drop string `json:"drop" maxLength:"40"`
}

func phoneKey(v string) string {
	d := digits(v)
	if len(d) < minPhone {
		return ""
	}
	if len(d) > phoneTail {
		d = d[len(d)-phoneTail:]
	}
	return d
}

func emailKey(v string) string { return strings.ToLower(strings.TrimSpace(v)) }

func nameKey(v string) string { return strings.Join(strings.Fields(strings.ToLower(v)), " ") }

func keysOf(it ContactItem) [][2]string {
	var out [][2]string
	for _, p := range it.Phones {
		if k := phoneKey(p.Value); k != "" {
			out = append(out, [2]string{"phone", k})
		}
	}
	for _, e := range it.Emails {
		if k := emailKey(e.Value); k != "" {
			out = append(out, [2]string{"email", k})
		}
	}
	if k := nameKey(it.Name); k != "" {
		out = append(out, [2]string{"name", k})
	}
	return out
}

func FindDuplicates(items []ContactItem, limit int) []ContactDuplicate {
	first := map[[2]string]string{}
	seen := map[[2]string]bool{}
	out := []ContactDuplicate{}
	for _, it := range items {
		for _, k := range keysOf(it) {
			other, ok := first[k]
			if !ok {
				first[k] = it.ID
				continue
			}
			if other == it.ID || seen[[2]string{other, it.ID}] {
				continue
			}
			if len(out) == limit {
				return out
			}
			seen[[2]string{other, it.ID}] = true
			out = append(out, ContactDuplicate{ID: other, Other: it.ID, Reason: k[0]})
		}
	}
	return out
}

func (s *Service) Duplicates(ctx context.Context) ([]ContactDuplicate, error) {
	rows, err := s.st.Q.ContactAll(ctx, MaxContacts)
	if err != nil {
		return nil, err
	}
	items := make([]ContactItem, 0, len(rows))
	for _, r := range rows {
		items = append(items, toItem(r))
	}
	return FindDuplicates(items, MaxDuplicates), nil
}

func mergeValues(a, b []ContactValue, key func(string) string) []ContactValue {
	out := slices.Clone(a)
	have := map[string]bool{}
	for _, v := range a {
		have[key(v.Value)] = true
	}
	for _, v := range b {
		k := key(v.Value)
		if have[k] || len(out) >= maxValues {
			continue
		}
		have[k] = true
		out = append(out, v)
	}
	return out
}

func orElse(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func MergeContacts(keep, drop ContactItem) ContactInput {
	phone := func(v string) string {
		if k := phoneKey(v); k != "" {
			return k
		}
		return v
	}
	note := keep.Note
	if drop.Note != "" && drop.Note != keep.Note {
		note = strings.TrimSpace(keep.Note + "\n\n" + drop.Note)
	}
	return ContactInput{
		Name: keep.Name, Given: orElse(keep.Given, drop.Given), Family: orElse(keep.Family, drop.Family),
		Org: orElse(keep.Org, drop.Org), Title: orElse(keep.Title, drop.Title), Note: note, Birthday: orElse(keep.Birthday, drop.Birthday),
		Phones:    mergeValues(keep.Phones, drop.Phones, phone),
		Emails:    mergeValues(keep.Emails, drop.Emails, emailKey),
		Addresses: mergeValues(keep.Addresses, drop.Addresses, func(v string) string { return v }),
		Labels:    append(slices.Clone(keep.Labels), drop.Labels...),
		Favorite:  keep.Favorite || drop.Favorite,
	}
}

func pick(ctx context.Context, q *db.Queries, id string) (db.Contact, error) {
	if !ids.Valid(id, idPrefix) {
		return db.Contact{}, ErrNotFound
	}
	r, err := q.ContactGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	return r, err
}

func (s *Service) Merge(ctx context.Context, kind, actor string, in ContactMergeInput) (ContactItem, error) {
	if in.Keep == in.Drop {
		return ContactItem{}, ErrInvalid
	}
	err := s.st.Tx(ctx, func(q *db.Queries) error {
		keep, err := pick(ctx, q, in.Keep)
		if err != nil {
			return err
		}
		drop, err := pick(ctx, q, in.Drop)
		if err != nil {
			return err
		}
		merged, err := clean(MergeContacts(toItem(keep), toItem(drop)))
		if err != nil {
			return err
		}
		o, err := s.object(ctx, q, keep)
		if err != nil {
			return err
		}
		other, err := s.object(ctx, q, drop)
		if err != nil {
			return err
		}
		o.Set(cardOf(toItem(keep), ""), toCard(merged, ""), s.now())
		o.Join(other)
		if err := q.ContactDelete(ctx, drop.ID); err != nil {
			return err
		}
		return s.replace(ctx, q, keep.ID, merged, o.Bytes(), nil)
	})
	if err != nil {
		return ContactItem{}, err
	}
	s.Audit(ctx, kind, actor, "merge", in.Keep+" "+in.Drop, 2)
	s.changed()
	return s.Get(ctx, in.Keep)
}

const MaxLabelList = 500

func (s *Service) Labels(ctx context.Context) ([]string, error) {
	rows, err := s.st.Q.ContactAll(ctx, MaxContacts)
	if err != nil {
		return nil, err
	}
	set := map[string]bool{}
	for _, r := range rows {
		for _, l := range labelsOf(r.Labels) {
			set[l] = true
		}
	}
	out := make([]string, 0, len(set))
	for l := range set {
		out = append(out, l)
	}
	slices.Sort(out)
	if len(out) > MaxLabelList {
		out = out[:MaxLabelList]
	}
	return out, nil
}
