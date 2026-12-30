package holes

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	// Every is how often everything is compared.
	Every = 24 * time.Hour
	// Again is when a look that failed is tried once more.
	Again = time.Hour
	// Soon is how long new packages and the owner's wish wait after the last try.
	Soon = time.Minute

	// MaxPackages is how many different packages are asked about, and MaxTexts how many holes are read, in one look.
	MaxPackages = 20_000
	MaxTexts    = 1_000

	tickEvery = 10 * time.Minute
	firstWait = 2 * time.Minute
	maxLook   = 15 * time.Minute
)

// Run looks once a day, an hour after a look that failed, and soon after Changed or Look.
func (s *Service) Run(ctx context.Context) {
	t := time.NewTimer(firstWait)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.kicked:
			t.Reset(Soon)
			continue
		}
		if err := s.Tick(ctx); err != nil && ctx.Err() == nil {
			s.o.Log.Warn("the check for known holes did not finish; it is tried again")
		}
		t.Reset(tickEvery)
	}
}

// Changed says that packages may have changed, so that new ones are asked about soon.
func (s *Service) Changed() {
	select {
	case s.kicked <- struct{}{}:
	default:
	}
}

// Look has everything compared again soon, at the owner's wish.
func (s *Service) Look(ctx context.Context) error {
	if !s.on(ctx) {
		return ErrOff
	}
	s.mu.Lock()
	s.wanted = true
	s.mu.Unlock()
	s.Changed()
	return nil
}

// Tick does what is due now: it asks about everything or about what is new, then acts on what is known.
func (s *Service) Tick(ctx context.Context) error {
	if !s.on(ctx) {
		s.mu.Lock()
		s.wanted = false
		s.mu.Unlock()
		return nil
	}
	s.looking.Lock()
	defer s.looking.Unlock()
	ctx, cancel := context.WithTimeout(ctx, maxLook)
	defer cancel()
	things, err := s.things(ctx)
	if err != nil {
		return errors.Join(err, s.tried(ctx, ProblemThings))
	}
	k, err := s.kept(ctx)
	if err != nil {
		return err
	}
	all := packagesOf(things)
	fresh := slices.DeleteFunc(slices.Clone(all), func(p Package) bool { _, ok := k.answers[keyOf(p)]; return ok })
	now := s.o.Now()
	since := func(at int64) time.Duration { return now.Sub(time.Unix(at, 0)) }
	s.mu.Lock()
	wanted := s.wanted
	s.mu.Unlock()
	waited := since(k.state.tried) >= Soon || since(k.state.tried) < 0
	var lookErr error
	switch {
	case since(k.state.checked) >= Every && (k.state.problem == "" || since(k.state.tried) >= Again), since(k.state.checked) < 0, wanted && waited, k.state.problem != "" && since(k.state.tried) >= Again:
		lookErr = s.look(ctx, all, all)
	case len(fresh) > 0 && waited && k.state.problem == "":
		lookErr = s.look(ctx, fresh, all)
	case since(k.state.attacks) >= Every+Again && now.Sub(s.attacksTried) >= Again:
		_ = s.attacks(ctx)
	}
	return errors.Join(lookErr, s.act(ctx))
}

func packagesOf(things []Thing) []Package {
	seen := map[key]bool{}
	var out []Package
	for _, t := range things {
		for _, p := range t.Packages {
			if p.Private || seen[keyOf(p)] {
				continue
			}
			seen[keyOf(p)] = true
			out = append(out, Package{Ecosystem: p.Ecosystem, Name: p.Name, Version: p.Version})
		}
	}
	slices.SortFunc(out, func(a, b Package) int {
		return cmp.Or(strings.Compare(a.Ecosystem, b.Ecosystem), strings.Compare(a.Name, b.Name), strings.Compare(a.Version, b.Version))
	})
	return out[:min(len(out), MaxPackages)]
}

func (s *Service) tried(ctx context.Context, problem string) error {
	return s.o.Q.SetHolesTried(context.WithoutCancel(ctx), db.SetHolesTriedParams{TriedAt: s.o.Now().Unix(), Problem: problem})
}

func problemOf(err error) string {
	if errors.Is(err, errWords) {
		return ProblemAnswer
	}
	return ProblemAway
}

// look asks about some of all packages. What came before a failure is kept, and so is every earlier answer.
func (s *Service) look(ctx context.Context, some, all []Package) error {
	whole := len(some) == len(all)
	s.mu.Lock()
	s.busy = true
	if whole {
		s.wanted = false
	}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.busy = false
		s.mu.Unlock()
	}()
	if err := s.compare(ctx, some); err != nil {
		return errors.Join(err, s.tried(ctx, problemOf(err)))
	}
	k, err := s.kept(ctx)
	if err != nil {
		return err
	}
	if err := s.texts(ctx, all, k); err != nil {
		return errors.Join(err, s.tried(ctx, problemOf(err)))
	}
	if err := s.attacks(ctx); err != nil {
		s.o.Log.Warn("the list of holes used in attacks was not read; the last one stays")
	}
	if !whole {
		return s.tried(ctx, "")
	}
	now := s.o.Now().Unix()
	return errors.Join(s.tidy(ctx, all), s.o.Q.SetHolesChecked(ctx, db.SetHolesCheckedParams{CheckedAt: now, TriedAt: now}))
}

func (s *Service) compare(ctx context.Context, ps []Package) error {
	for part := range slices.Chunk(ps, maxAsked) {
		got, err := s.ask.batch(ctx, part)
		if err != nil {
			return err
		}
		now := s.o.Now().Unix()
		for i, p := range part {
			text, err := json.Marshal(append([]found{}, got[i]...))
			if err != nil {
				return err
			}
			if err := s.o.Q.PutHoleAnswer(ctx, db.PutHoleAnswerParams{Ecosystem: p.Ecosystem, Name: p.Name, Version: p.Version, Found: string(text), AskedAt: now}); err != nil {
				return err
			}
		}
	}
	return nil
}

// texts reads the holes that are new or changed, or that say nothing yet of a package that has them.
func (s *Service) texts(ctx context.Context, all []Package, k kept) error {
	here := map[[2]string]bool{}
	for _, p := range all {
		here[[2]string{p.Ecosystem, p.Name}] = true
	}
	wanted := func(ecosystem, name string) bool { return here[[2]string{ecosystem, name}] }
	want := map[string]string{}
	for _, p := range all {
		for _, f := range k.answers[keyOf(p)].found {
			if x, ok := k.texts[f.ID]; !ok || k.modified[f.ID] != f.Modified || !x.covers(p) && !x.Withdrawn {
				want[f.ID] = f.Modified
			}
		}
	}
	ids := make([]string, 0, len(want))
	for id := range want {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids[:min(len(ids), MaxTexts)] {
		x, err := s.ask.text(ctx, id, wanted)
		if errors.Is(err, errWords) {
			x, err = known{ID: id}, nil
		}
		if err != nil {
			return err
		}
		doc, err := json.Marshal(x)
		if err != nil {
			return err
		}
		if err := s.o.Q.PutHoleKnown(ctx, db.PutHoleKnownParams{ID: id, Modified: want[id], Doc: string(doc)}); err != nil {
			return err
		}
	}
	return nil
}

// attacks compares what was found with CISA's list. Without a hole there is nothing to ask.
func (s *Service) attacks(ctx context.Context) error {
	s.attacksTried = s.o.Now()
	k, err := s.kept(ctx)
	if err != nil {
		return err
	}
	cves := map[string]bool{}
	for _, x := range k.texts {
		for _, n := range names(x) {
			if cveRe.MatchString(n) {
				cves[n] = true
			}
		}
	}
	if len(cves) == 0 {
		return nil
	}
	list, err := s.ask.attacked(ctx, cves)
	if err != nil {
		return err
	}
	text, err := json.Marshal(list)
	if err != nil {
		return err
	}
	return s.o.Q.SetHolesAttacked(ctx, db.SetHolesAttackedParams{Attacked: string(text), AttacksAt: s.o.Now().Unix()})
}

// tidy forgets the answers about packages that are gone, and the holes no answer names.
func (s *Service) tidy(ctx context.Context, all []Package) error {
	k, err := s.kept(ctx)
	if err != nil {
		return err
	}
	here, named := map[key]bool{}, map[string]bool{}
	for _, p := range all {
		here[keyOf(p)] = true
	}
	var errs []error
	for at, a := range k.answers {
		if !here[at] {
			errs = append(errs, s.o.Q.DropHoleAnswer(ctx, db.DropHoleAnswerParams{Ecosystem: at.ecosystem, Name: at.name, Version: at.version}))
			continue
		}
		for _, f := range a.found {
			named[f.ID] = true
		}
	}
	for id := range k.texts {
		if !named[id] {
			errs = append(errs, s.o.Q.DropHoleKnown(ctx, id))
		}
	}
	return errors.Join(errs...)
}

// Closes says whether exactly this version is the one the database names as closing a hole of the installed version of an
// npm package. The database is asked about it at that moment: a version that is malicious or still has the hole closes
// nothing, and without an answer the answer is no.
func (s *Service) Closes(ctx context.Context, name, to string) bool {
	if !s.on(ctx) {
		return false
	}
	k, err := s.kept(ctx)
	if err != nil {
		return false
	}
	var closed []known
	for at, a := range k.answers {
		if at.ecosystem != NPM || at.name != name {
			continue
		}
		for _, f := range a.found {
			x, ok := k.texts[f.ID]
			if ok && !x.Withdrawn && !x.malicious() && x.fixed(Package{Ecosystem: NPM, Name: name, Version: at.version}) == to {
				closed = append(closed, x)
			}
		}
	}
	if len(closed) == 0 {
		return false
	}
	p := Package{Ecosystem: NPM, Name: name, Version: to}
	got, err := s.ask.batch(ctx, []Package{p})
	if err != nil {
		return false
	}
	for _, f := range got[0] {
		x, err := s.ask.text(ctx, f.ID, func(ecosystem, n string) bool { return ecosystem == NPM && n == name })
		if err != nil {
			return false
		}
		if !x.Withdrawn && (x.malicious() || slices.ContainsFunc(closed, func(c known) bool { return sameHole(c, x) })) {
			return false
		}
	}
	return true
}
