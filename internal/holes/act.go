package holes

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/store/db"
)

// Given is how long an agent has before the owner hears of a hole it did not close.
const Given = 3 * 24 * time.Hour

type thingKey struct{ kind, id string }

type mark struct {
	told, away     []string
	chat           string
	given, noticed int64
}

func (s *Service) marked(ctx context.Context) (map[thingKey]mark, error) {
	rows, err := s.o.Q.HoleThings(ctx)
	if err != nil {
		return nil, err
	}
	out := map[thingKey]mark{}
	for _, r := range rows {
		m := mark{chat: r.Chat, given: r.GivenAt, noticed: r.NoticedAt}
		_ = json.Unmarshal([]byte(r.Told), &m.told)
		_ = json.Unmarshal([]byte(r.Away), &m.away)
		out[thingKey{r.Kind, r.ID}] = m
	}
	return out, nil
}

func (s *Service) put(ctx context.Context, at thingKey, m mark) error {
	told, terr := json.Marshal(append([]string{}, m.told...))
	away, aerr := json.Marshal(append([]string{}, m.away...))
	if err := errors.Join(terr, aerr); err != nil {
		return err
	}
	return s.o.Q.PutHoleThing(ctx, db.PutHoleThingParams{Kind: at.kind, ID: at.id, Told: string(told), Away: string(away), Chat: m.chat, GivenAt: m.given, NoticedAt: m.noticed})
}

// signs are all the names of a hole. One that is used in attacks since then counts as another.
func signs(h Hole) []string {
	out := []string{h.ID}
	out = append(out, h.Aliases...)
	if h.Attacked {
		for i := range out {
			out[i] += "!"
		}
	}
	return out
}

func signsOf(hs []Hole) []string {
	var out []string
	for _, h := range hs {
		out = append(out, signs(h)...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// fresh are the holes that deserve a notice and are not among those seen before.
func fresh(t HoleThing, seen []string) []Hole {
	return slices.DeleteFunc(urgent(t), func(h Hole) bool {
		return slices.ContainsFunc(signs(h), func(n string) bool { return slices.Contains(seen, n) })
	})
}

// act tells of new holes once, gives at most one thing to an agent at a time, and clears what is closed.
func (s *Service) act(ctx context.Context) error {
	if s.o.Hands == nil {
		return nil
	}
	s.marks.Lock()
	defer s.marks.Unlock()
	r, err := s.Report(ctx)
	if err != nil {
		return err
	}
	marks, err := s.marked(ctx)
	if err != nil {
		return err
	}
	var errs []error
	gave := false
	for _, t := range r.Things {
		at := thingKey{t.Kind, t.ID}
		m, had := marks[at]
		delete(marks, at)
		if len(urgent(t)) == 0 {
			// Without an answer about every package it may only look closed.
			if had && t.Unchecked == 0 {
				errs = append(errs, s.forget(ctx, at))
			}
			continue
		}
		if len(fresh(t, m.away)) == 0 {
			continue
		}
		isNew := len(fresh(t, m.told)) > 0
		overdue := m.chat != "" && m.noticed < m.given && s.o.Now().Sub(time.Unix(m.given, 0)) >= Given
		if !isNew && !overdue {
			continue
		}
		if isNew && givable(t) {
			if gave {
				continue
			}
			chat, err := s.o.Hands.Give(ctx, t, false)
			switch {
			case err == nil:
				gave = true
				errs = append(errs, s.put(ctx, at, mark{told: signsOf(urgent(t)), away: m.away, chat: chat, given: s.o.Now().Unix(), noticed: m.noticed}))
				continue
			case errors.Is(err, ErrLater):
				continue
			case !errors.Is(err, ErrNoAgent):
				errs = append(errs, err)
			}
		}
		if err := s.o.Hands.Tell(ctx, t); err != nil {
			errs = append(errs, err)
			continue
		}
		m.told, m.noticed = signsOf(urgent(t)), s.o.Now().Unix()
		errs = append(errs, s.put(ctx, at, m))
	}
	for at := range marks {
		errs = append(errs, s.forget(ctx, at))
	}
	return errors.Join(errs...)
}

func (s *Service) forget(ctx context.Context, at thingKey) error {
	return errors.Join(s.o.Hands.Clear(ctx, at.kind, at.id), s.o.Q.DropHoleThing(ctx, db.DropHoleThingParams{Kind: at.kind, ID: at.id}))
}

// givable is a thing whose holes a change of its own code can close.
func givable(t HoleThing) bool {
	return t.Kind != KindPopcan && (t.Do == DoVersion || t.Do == DoRemove)
}

func (s *Service) find(ctx context.Context, kind, id string) (HoleThing, error) {
	r, err := s.Report(ctx)
	if err != nil {
		return HoleThing{}, err
	}
	i := slices.IndexFunc(r.Things, func(t HoleThing) bool { return t.Kind == kind && t.ID == id })
	if i < 0 {
		return HoleThing{}, ErrNotFound
	}
	return r.Things[i], nil
}

// PutAway takes the card of a thing away until it has another hole that deserves one. Its holes stay listed.
func (s *Service) PutAway(ctx context.Context, kind, id string) error {
	s.marks.Lock()
	defer s.marks.Unlock()
	t, err := s.find(ctx, kind, id)
	if err != nil {
		return err
	}
	marks, err := s.marked(ctx)
	if err != nil {
		return err
	}
	at := thingKey{kind, id}
	m := marks[at]
	m.away = signsOf(urgent(t))
	if len(m.away) == 0 {
		return nil
	}
	if s.o.Hands != nil {
		if err := s.o.Hands.Clear(ctx, kind, id); err != nil {
			return err
		}
	}
	return s.put(ctx, at, m)
}

// Give hands the holes of a thing to an agent at the owner's word, also those that deserve no notice.
func (s *Service) Give(ctx context.Context, kind, id string) (chat string, err error) {
	if s.o.Hands == nil {
		return "", ErrNoAgent
	}
	s.marks.Lock()
	defer s.marks.Unlock()
	t, err := s.find(ctx, kind, id)
	if err != nil {
		return "", err
	}
	if !givable(t) {
		return "", ErrNothing
	}
	if chat, err = s.o.Hands.Give(ctx, t, true); err != nil {
		return "", err
	}
	marks, err := s.marked(ctx)
	if err != nil {
		return "", err
	}
	at := thingKey{kind, id}
	m := marks[at]
	m.told, m.chat, m.given = signsOf(urgent(t)), chat, s.o.Now().Unix()
	return chat, s.put(ctx, at, m)
}
