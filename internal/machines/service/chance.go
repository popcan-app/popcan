package service

import (
	"context"
	"errors"
	"slices"

	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/textcap"
)

// ErrSettles is for an answer that cannot be carried out at this moment. It is kept and tried again.
var ErrSettles = errors.New("machines: the answer waits for its turn")

// copyWord is whether the copy of an app of the lost server may be put back now.
type copyWord int

const (
	copyMay copyWord = iota
	// copySide: a server that has not come may have a newer one.
	copySide
	// copyReads: which copy is the newest is not known yet.
	copyReads
	// copyAsks: something newer than the copy is there, and only the owner chooses.
	copyAsks
	copyLeft
)

// chance is all that counts for the word, whoever asks and whatever came first.
type chance struct {
	// answer is the owner's about the copy itself.
	answer           string
	came, open, read bool
	// side is when the newest older side was left behind, 0 without one.
	side, copied int64
}

func (c chance) word() copyWord {
	switch {
	case c.answer == answerLeave:
		return copyLeft
	case c.answer == answerTake:
		return copyMay
	case !c.came:
		return copySide
	case c.open:
		return copyAsks
	case c.side > 0 && !c.read:
		return copyReads
	case c.side > c.copied:
		return copyAsks
	}
	return copyMay
}

// chanceOf looks at everything anew. Without reads the copies known now are taken for all.
func (s *Service) chanceOf(ctx context.Context, t *taking, x thing, reads bool) (chance, error) {
	c := chance{answer: t.Missing[kindApp+":"+x.ID], read: true}
	if c.answer != "" {
		return c, nil
	}
	if back, err := s.isBack(ctx, x); err != nil || back {
		c.answer = answerTake
		return c, err
	}
	c.came = s.allCame(ctx, t)
	for machine, list := range t.Compared {
		if s.gone(ctx, machine) {
			continue
		}
		for _, f := range list {
			if f.Kind != kindApp || f.ID != x.ID {
				continue
			}
			c.open = c.open || f.open()
			if f.Fate == fateOlder && f.Answer == "" {
				c.side = max(c.side, f.At, 1)
			}
		}
	}
	if !c.came || c.side == 0 || s.o.CopyOf == nil {
		return c, nil
	}
	var err error
	if reads && s.o.CopiesRead != nil {
		if c.read, err = s.o.CopiesRead(ctx, x.ID); err != nil || !c.read {
			s.noteRead(x.ID, false)
			return c, err
		}
		s.noteRead(x.ID, true)
	}
	_, c.copied, err = s.o.CopyOf(ctx, x.ID)
	return c, err
}

func (s *Service) noteRead(app string, read bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.read == nil {
		s.read = map[string]bool{}
	}
	s.read[app] = read
}

// waitsFor is only what the page says of an app. The last look at the copies counts here: a new one may take a while.
func (s *Service) waitsFor(ctx context.Context, t *taking, x thing) (string, error) {
	c, err := s.chanceOf(ctx, t, x, false)
	if err != nil {
		return "", err
	}
	if s.o.CopiesRead != nil {
		s.mu.Lock()
		c.read = s.read[x.ID]
		s.mu.Unlock()
	}
	switch c.word() {
	case copyReads:
		return codeReads, nil
	case copyAsks:
		return codeAsks, nil
	case copyMay, copySide, copyLeft:
	}
	return "", nil
}

func (t *taking) app(id string) (thing, bool) {
	i := slices.IndexFunc(t.Apps, func(x thing) bool { return x.ID == id })
	if i < 0 {
		return thing{}, false
	}
	return t.Apps[i], true
}

// tellChoices says once for each app that the owner has to choose, whether he asked for it or not.
func (s *Service) tellChoices(ctx context.Context) {
	t, asks := s.took()
	if t == nil || asks || t.Left || !s.telling.CompareAndSwap(false, true) {
		return
	}
	s.works.Go(func() {
		defer s.telling.Store(false)
		s.tellEach(ctx, t)
	})
}

func (s *Service) tellEach(ctx context.Context, t *taking) {
	for _, x := range s.nowhere(ctx, t) {
		if t.kindOf(x) != kindApp || slices.Contains(t.Asked, x.ID) {
			continue
		}
		c, err := s.chanceOf(ctx, t, x, true)
		if err != nil || c.word() != copyAsks || c.open {
			continue
		}
		if err := s.change(func(t *taking) { t.Asked = append(t.Asked, x.ID) }); err != nil {
			s.o.Log.Warn("the owner is told later that an app waits for a choice", "error", err)
			return
		}
		s.o.Tell(ctx, "An app waits for your choice", "What "+textcap.Quote(t.titleOf(x.ID), 80)+" left on another server is newer than its copy. Choose one of the two on the page of the lost server, under Servers.")
	}
}

// kept is an answer that waits for its turn.
type kept struct {
	Machine string `json:"machine"`
	Kind    string `json:"kind"`
	ID      string `json:"id"`
	Take    bool   `json:"take"`
}

func (k kept) of(kind, id string) bool { return k.Kind == kind && k.ID == id }

// keeps says that the owner chose what lies on a machine, so nothing else may take its place meanwhile.
func (t *taking) keeps(kind, id string) bool {
	return slices.ContainsFunc(t.Kept, func(k kept) bool { return k.of(kind, id) && k.Take && t.Compared[k.Machine] != nil })
}

func (t *taking) lies(machine, kind, id string) bool {
	return slices.ContainsFunc(t.Compared[machine], func(f finding) bool { return f.Kind == kind && f.ID == id })
}

func (s *Service) dropAnswer(kind, id string) error {
	if t, _ := s.took(); t == nil || !slices.ContainsFunc(t.Kept, func(k kept) bool { return k.of(kind, id) }) {
		return nil
	}
	return s.change(func(t *taking) {
		t.Kept = slices.DeleteFunc(t.Kept, func(k kept) bool { return k.of(kind, id) })
	})
}

func (s *Service) keepAnswer(k kept) error {
	return s.change(func(t *taking) {
		t.Kept = append(slices.DeleteFunc(t.Kept, func(x kept) bool { return x.of(k.Kind, k.ID) }), k)
		if k.Kind == kindApp {
			s.unbring(t, k.ID)
			if t.lies(k.Machine, k.Kind, k.ID) {
				// He chose the other one now, so an earlier word for the copy is over.
				delete(t.Missing, k.Kind+":"+k.ID)
			}
		}
	})
}

// carryOut tries the answers again that could not be carried out when they came.
func (s *Service) carryOut(ctx context.Context) {
	t, asks := s.took()
	if t == nil || asks || len(t.Kept) == 0 || !s.keeping.CompareAndSwap(false, true) {
		return
	}
	s.works.Go(func() {
		defer s.keeping.Store(false)
		for _, k := range t.Kept {
			s.carryOne(ctx, k)
		}
	})
}

func (s *Service) carryOne(ctx context.Context, k kept) {
	s.answers.Lock()
	defer s.answers.Unlock()
	if t, _ := s.took(); t == nil || !slices.Contains(t.Kept, k) {
		return
	}
	_, err := s.answer(ctx, k.Machine, k.Kind, k.ID, k.Take)
	if errors.Is(err, ErrSettles) || errors.Is(err, wire.ErrAway) || ctx.Err() != nil {
		return
	}
	if err != nil && !errors.Is(err, machines.ErrNoWay) {
		s.o.Log.Warn("an answer about the lost server cannot be carried out", "id", k.ID, "error", err)
		s.o.Tell(ctx, "Popcan could not do what you chose", "Look at the page of the lost server, under Servers, and choose again.")
	}
	if err := s.dropAnswer(k.Kind, k.ID); err != nil {
		s.o.Log.Warn("an answer is carried out twice", "error", err)
	}
}
