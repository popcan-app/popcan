package vault

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/declare"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/store/db"
)

// ErrClosed refuses an entry whose own setting keeps skills out.
var ErrClosed = errors.New("stash: this entry is closed to skills")

type StashSlotEntry struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Username string `json:"username,omitempty"`
	Kind     Kind   `json:"kind" enum:"login,key,note,persona,card"`
}

// StashSlot is a place skills declared and the owner fills with an entry. It never holds a value.
type StashSlot struct {
	Key       string          `json:"key"`
	Profile   int             `json:"profile" doc:"The Android profile the slot is for, 0 for the main one or for a slot all profiles share"`
	Kind      string          `json:"kind" enum:"account,secret,card"`
	Title     string          `json:"title"`
	Fields    []string        `json:"fields"`
	Apps      []string        `json:"apps"`
	Sites     []string        `json:"sites"`
	Skills    []string        `json:"skills" doc:"The skills that use the slot now; empty when none declares it any more"`
	Entry     *StashSlotEntry `json:"entry,omitempty" doc:"What fills the slot; missing while it is empty"`
	UpdatedAt int64           `json:"updatedAt"`
}

func slotOf(r db.StashSlot) StashSlot {
	s := StashSlot{Key: r.Key, Profile: int(r.Profile), Kind: r.Kind, Title: r.Title, Fields: []string{}, Apps: []string{}, Sites: []string{}, Skills: []string{}, UpdatedAt: r.UpdatedAt}
	for raw, to := range map[string]*[]string{r.Fields: &s.Fields, r.Apps: &s.Apps, r.Sites: &s.Sites, r.Skills: &s.Skills} {
		var l []string
		if json.Unmarshal([]byte(raw), &l) == nil && l != nil {
			*to = l
		}
	}
	return s
}

func slotKind(slot string, k Kind) bool {
	switch slot {
	case declare.KindCard:
		return k == KindCard
	case declare.KindSecret:
		return k == KindLogin || k == KindKey || k == KindNote
	}
	return k == KindLogin
}

func (s *Service) Slots(ctx context.Context) ([]StashSlot, error) {
	rows, err := s.st.Q.StashSlots(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]StashSlot, 0, len(rows))
	for _, r := range rows {
		sl := slotOf(r)
		if r.EntryID.Valid {
			if e, err := s.get(ctx, r.EntryID.String); err == nil {
				sl.Entry = &StashSlotEntry{ID: e.ID, Name: e.Name, Username: e.Username, Kind: Kind(e.Kind)}
			}
		}
		out = append(out, sl)
	}
	return out, nil
}

func merge(a, b []string) []string {
	out := append(slices.Clone(a), b...)
	if out == nil {
		out = []string{}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

type slotClaim struct {
	skill string
	slot  declare.DeclaredSlot
}

// claimsOf puts the skills that use a slot already before newcomers, so a newcomer never changes what the slot is for.
func claimsOf(bySkill map[string]declare.Declared, now map[string]StashSlot) []slotClaim {
	var out []slotClaim
	for _, slug := range slices.Sorted(maps.Keys(bySkill)) {
		for _, d := range bySkill[slug].Slots {
			out = append(out, slotClaim{slug, d})
		}
	}
	rank := func(c slotClaim) int {
		was := now[c.slot.Key]
		switch {
		case !slices.Contains(was.Skills, c.skill):
			return 2
		case was.Kind != c.slot.Kind:
			return 1
		}
		return 0
	}
	slices.SortStableFunc(out, func(a, b slotClaim) int { return cmp.Compare(rank(a), rank(b)) })
	return out
}

// SlotFilled says whether an entry already fills the slot for any profile.
func (s *Service) SlotFilled(ctx context.Context, key string) (bool, error) {
	rows, err := s.st.Q.StashSlots(ctx)
	return slices.ContainsFunc(rows, func(r db.StashSlot) bool { return r.Key == key && r.EntryID.Valid }), err
}

// SyncSlots makes the slots those the approved skills declare, by skill. A slot nobody declares any more stays while an
// entry fills it, and no entry is ever changed or deleted here.
func (s *Service) SyncSlots(ctx context.Context, bySkill map[string]declare.Declared) error {
	rows, err := s.st.Q.StashSlots(ctx)
	if err != nil {
		return err
	}
	now := map[string]StashSlot{}
	for _, r := range rows {
		if r.Profile == 0 {
			now[r.Key] = slotOf(r)
		}
	}
	wants := map[string]*StashSlot{}
	for _, c := range claimsOf(bySkill, now) {
		d := c.slot
		w := wants[d.Key]
		if w == nil {
			wants[d.Key] = &StashSlot{Key: d.Key, Kind: d.Kind, Title: d.Title, Fields: merge(nil, d.Fields), Apps: merge(nil, d.Apps), Sites: merge(nil, d.Sites), Skills: []string{c.skill}}
			continue
		}
		if w.Kind == d.Kind {
			w.Skills = merge(w.Skills, []string{c.skill})
			w.Fields, w.Apps, w.Sites = merge(w.Fields, d.Fields), merge(w.Apps, d.Apps), merge(w.Sites, d.Sites)
		}
	}
	have := map[string]bool{}
	for _, r := range rows {
		w := wants[r.Key]
		if r.Profile == 0 {
			have[r.Key] = true
		}
		if w == nil {
			if !r.EntryID.Valid {
				if err := s.st.Q.StashSlotDrop(ctx, db.StashSlotDropParams{Key: r.Key, Profile: r.Profile}); err != nil {
					return err
				}
				continue
			}
			w = new(slotOf(r))
			w.Skills = []string{}
		}
		if err := s.describeSlot(ctx, r, *w); err != nil {
			return err
		}
	}
	for _, key := range slices.Sorted(maps.Keys(wants)) {
		if !have[key] {
			if err := s.addSlot(ctx, *wants[key]); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Service) describeSlot(ctx context.Context, r db.StashSlot, w StashSlot) error {
	if r.EntryID.Valid && w.Kind != r.Kind {
		e, err := s.get(ctx, r.EntryID.String)
		if err == nil && !slotKind(w.Kind, Kind(e.Kind)) {
			if _, err := s.st.Q.StashSlotLink(ctx, db.StashSlotLinkParams{Key: r.Key, Profile: r.Profile, UpdatedAt: s.now().Unix()}); err != nil {
				return err
			}
		}
	}
	next := db.StashSlotDescribeParams{Kind: w.Kind, Title: w.Title, Fields: jsonOf(w.Fields), Apps: jsonOf(w.Apps), Sites: jsonOf(w.Sites), Skills: jsonOf(w.Skills), UpdatedAt: s.now().Unix(), Key: r.Key, Profile: r.Profile}
	if next.Kind == r.Kind && next.Title == r.Title && next.Fields == r.Fields && next.Apps == r.Apps && next.Sites == r.Sites && next.Skills == r.Skills {
		return nil
	}
	return s.st.Q.StashSlotDescribe(ctx, next)
}

// addSlot makes a slot and fills it when exactly one saved entry is already bound to its places and open to skills. A
// card is never chosen by itself.
func (s *Service) addSlot(ctx context.Context, w StashSlot) error {
	n, err := s.st.Q.StashSlotAdd(ctx, db.StashSlotAddParams{
		Key: w.Key, Profile: int64(w.Profile), Kind: w.Kind, Title: w.Title, Fields: jsonOf(w.Fields), Apps: jsonOf(w.Apps), Sites: jsonOf(w.Sites), Skills: jsonOf(w.Skills), UpdatedAt: s.now().Unix(),
	})
	if err != nil || n == 0 || w.Kind == declare.KindCard {
		return err
	}
	found := map[string]bool{}
	fits := func(app, site string) error {
		bound, err := s.Bound(ctx, app, site)
		if err != nil {
			return err
		}
		for _, b := range bound {
			if b.Access != AccessMe && b.Covers(w.Fields) && b.In(w.Profile) {
				found[b.ID] = true
			}
		}
		return nil
	}
	for _, a := range w.Apps {
		if err := fits(deviceapi.FormatAppTarget(a, w.Profile), ""); err != nil {
			return err
		}
	}
	for _, h := range w.Sites {
		if err := fits("", h); err != nil || w.Profile != 0 {
			break
		}
	}
	if len(found) != 1 {
		return nil
	}
	for id := range found {
		_, err = s.st.Q.StashSlotLink(ctx, db.StashSlotLinkParams{EntryID: sql.NullString{String: id, Valid: true}, UpdatedAt: s.now().Unix(), Key: w.Key, Profile: int64(w.Profile)})
	}
	return err
}

// EnsureSlot is the slot a run asks for, made when it is the first one of its profile.
func (s *Service) EnsureSlot(ctx context.Context, d declare.DeclaredSlot, profile int, skill string) (StashSlot, error) {
	r, err := s.st.Q.StashSlotGet(ctx, db.StashSlotGetParams{Key: d.Key, Profile: int64(profile)})
	if errors.Is(err, sql.ErrNoRows) {
		if err := s.addSlot(ctx, StashSlot{Key: d.Key, Profile: profile, Kind: d.Kind, Title: d.Title, Fields: merge(nil, d.Fields), Apps: merge(nil, d.Apps), Sites: merge(nil, d.Sites), Skills: []string{skill}}); err != nil {
			return StashSlot{}, err
		}
		r, err = s.st.Q.StashSlotGet(ctx, db.StashSlotGetParams{Key: d.Key, Profile: int64(profile)})
	}
	if err != nil {
		return StashSlot{}, err
	}
	if r.Kind != d.Kind {
		return StashSlot{}, ErrInvalid
	}
	return slotOf(r), nil
}

// SlotEntry is what fills a slot, without its values; ok is false while it is empty.
func (s *Service) SlotEntry(ctx context.Context, key string, profile int) (b BoundLogin, ok bool, err error) {
	r, err := s.st.Q.StashSlotGet(ctx, db.StashSlotGetParams{Key: key, Profile: int64(profile)})
	if errors.Is(err, sql.ErrNoRows) || err == nil && !r.EntryID.Valid {
		return BoundLogin{}, false, nil
	}
	if err != nil {
		return BoundLogin{}, false, err
	}
	e, err := s.get(ctx, r.EntryID.String)
	if errors.Is(err, ErrNotFound) {
		return BoundLogin{}, false, nil
	}
	if err != nil {
		return BoundLogin{}, false, err
	}
	b, err = s.boundOf(e)
	return b, err == nil, err
}

// LinkSlot fills a slot with a saved entry, or empties it when entry is empty. The entry itself stays as it is.
func (s *Service) LinkSlot(ctx context.Context, key string, profile int, entry string) error {
	r, err := s.st.Q.StashSlotGet(ctx, db.StashSlotGetParams{Key: key, Profile: int64(profile)})
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if entry != "" {
		e, err := s.get(ctx, entry)
		if err != nil {
			return err
		}
		switch {
		case e.Own == 1:
			return ErrNotFound
		case !slotKind(r.Kind, Kind(e.Kind)):
			return ErrInvalid
		case e.Access == string(AccessMe):
			return ErrClosed
		case profile != 0 && !(BoundLogin{apps: listOf(e.Apps)}).In(profile):
			return ErrInvalid
		}
	}
	_, err = s.st.Q.StashSlotLink(ctx, db.StashSlotLinkParams{EntryID: sql.NullString{String: entry, Valid: entry != ""}, UpdatedAt: s.now().Unix(), Key: key, Profile: int64(profile)})
	if err != nil || entry != "" {
		return err
	}
	if sl := slotOf(r); len(sl.Skills) == 0 {
		return s.st.Q.StashSlotDrop(ctx, db.StashSlotDropParams{Key: key, Profile: int64(profile)})
	}
	return nil
}

// Covers says whether the entry holds every one of the fields.
func (b BoundLogin) Covers(fields []string) bool {
	if b.Kind == KindKey || b.Kind == KindNote {
		return b.HasPassword && len(fields) == 1 && fields[0] != PartLogin && fields[0] != PartPassword && fields[0] != PartCode
	}
	if b.Kind != KindLogin && b.Kind != KindCard {
		return false
	}
	for _, f := range fields {
		switch f {
		case PartLogin:
			if b.Username == "" {
				return false
			}
		case PartPassword:
			if !b.HasPassword || b.Kind == KindCard {
				return false
			}
		default:
			if !slices.Contains(b.Fields, f) {
				return false
			}
		}
	}
	return true
}

// cardPart is one thing of a card as it is typed. An expiry is four digits: the app puts the slash itself.
func cardPart(r db.StashEntry, sec secret, value, field string) string {
	var m StashMeta
	_ = json.Unmarshal([]byte(r.Meta), &m)
	c := StashCard{}
	if m.Card != nil {
		c = *m.Card
	}
	switch field {
	case "card number":
		return value
	case "card cvc":
		return sec.CVC
	case "card holder":
		return c.Holder
	case "card expiry":
		month, year, ok := strings.Cut(strings.ReplaceAll(c.Expires, " ", ""), "/")
		if !ok || len(month) > 2 || len(year) < 2 {
			return ""
		}
		return strings.Repeat("0", 2-len(month)) + month + year[len(year)-2:]
	}
	return ""
}
