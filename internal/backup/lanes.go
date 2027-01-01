package backup

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/places"
	"github.com/popcan-app/popcan/internal/store/db"
)

// Who works in a place elsewhere. Work of a higher rank ends that of a lower one, which begins again later.
const (
	rankPiece = iota
	rankAsked
	rankFirm

	// newPlace is the turn of a place that has no id yet.
	newPlace = "new"
	// firmWork is longer than the test of a place takes.
	firmWork = 3 * time.Minute
	// wantFor is how long no new reader gets an area that waits to be alone.
	wantFor = 10 * time.Minute
)

// errLater is work that has to wait for other work on the same area. It is no failure.
var errLater = errors.New("backup: other work on these backups goes on")

// lane is the turn of a place elsewhere. This server has the turn of Service, so that no other place holds it up.
type lane struct {
	rank int
	cut  context.CancelFunc
	work *BackupWork
}

type reader struct{ cut context.CancelFunc }

// lanes is guarded by Service.mu.
type lanes struct {
	at map[string]*lane
	// still says that none begins, for work on every place at once.
	still  bool
	reads  map[string]map[*reader]bool
	alone  map[string]bool
	wanted map[string]time.Time
}

func newLanes() lanes {
	return lanes{at: map[string]*lane{}, reads: map[string]map[*reader]bool{}, alone: map[string]bool{}, wanted: map[string]time.Time{}}
}

type heldKey struct{}

// held is what the work of a context has: the lane it is shown in, empty for this server, and what it need not ask for again.
type held struct {
	lane  string
	cut   context.CancelFunc
	names map[string]bool
}

func heldBy(ctx context.Context) held {
	h, _ := ctx.Value(heldKey{}).(held)
	return h
}

func (h held) with(ctx context.Context, name string) context.Context {
	h.names = maps.Clone(h.names)
	if h.names == nil {
		h.names = map[string]bool{}
	}
	h.names[name] = true
	return context.WithValue(ctx, heldKey{}, h)
}

// await waits until ok, with s.mu held. It answers false when that takes too long.
func (s *Service) await(ctx context.Context, most time.Duration, ok func() bool) bool {
	late := time.NewTimer(most)
	defer late.Stop()
	for !ok() {
		changed := s.changed
		s.mu.Unlock()
		out := false
		select {
		case <-changed:
		case <-late.C:
			out = true
		case <-ctx.Done():
			out = true
		}
		s.mu.Lock()
		if out {
			return ok()
		}
	}
	return true
}

func (s *Service) take(ctx context.Context, place string, l *lane, patient bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.still && l.cut != nil {
		return ErrBusy
	}
	free := func() bool {
		was := s.at[place]
		if was != nil && was.rank < l.rank && was.cut != nil {
			was.cut()
		}
		return was == nil
	}
	if !free() {
		was, most := s.at[place], cutWork
		if was.rank >= l.rank {
			if !patient {
				return ErrBusy
			}
			most = firmWork
		}
		if !s.await(ctx, most, free) {
			return ErrBusy
		}
	}
	s.at[place] = l
	return nil
}

func (s *Service) leave(place string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.at, place)
	s.tell()
}

// lane takes the turn of a place elsewhere for work of its own.
func (p *Popcan) lane(ctx context.Context, place string, rank int) (context.Context, func(), error) {
	ctx, cut := context.WithCancel(ctx)
	if err := p.s.take(ctx, place, &lane{rank: rank, cut: cut}, false); err != nil {
		cut()
		return nil, nil, err
	}
	ctx = held{lane: place, cut: cut}.with(ctx, place)
	return ctx, func() { cut(); p.s.leave(place) }, nil
}

// claim adds the turn of a place elsewhere to work that has the turn of this server.
func (p *Popcan) claim(ctx context.Context, place string) (context.Context, func(), error) {
	h := heldBy(ctx)
	if place == places.Here || place == "" || h.names[place] {
		return ctx, func() {}, nil
	}
	if err := p.s.take(ctx, place, &lane{rank: rankFirm}, true); err != nil {
		return nil, nil, err
	}
	return h.with(ctx, place), func() { p.s.leave(place) }, nil
}

// alone takes the turn of this server and lets no place work, for what changes the areas everywhere.
func (p *Popcan) alone(ctx context.Context) error {
	if err := p.s.turn(ctx); err != nil {
		return err
	}
	if err := p.s.stand(ctx); err != nil {
		p.end()
		return err
	}
	return nil
}

func (s *Service) stand(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if slices.ContainsFunc(slices.Collect(maps.Values(s.at)), func(l *lane) bool { return l.rank == rankFirm }) {
		return ErrBusy
	}
	s.still = true
	for _, l := range s.at {
		l.cut()
	}
	if !s.await(ctx, cutWork, func() bool { return len(s.at) == 0 }) {
		s.still = false
		return ErrBusy
	}
	return nil
}

// reading lets work read an area of another place while nothing there is removed. The caller must have been able to open it.
func (p *Popcan) reading(ctx context.Context, area string) (func(), error) {
	s := p.s
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.alone[area] || s.now().Before(s.wanted[area]) {
		return nil, errLater
	}
	r := &reader{heldBy(ctx).cut}
	if s.reads[area] == nil {
		s.reads[area] = map[*reader]bool{}
	}
	s.reads[area][r] = true
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if delete(s.reads[area], r); len(s.reads[area]) == 0 {
			delete(s.reads, area)
		}
		s.tell()
	}, nil
}

// sole keeps other places from reading an area while something is removed from it. Without cut it answers errLater
// while one does, and none begins to before this had its turn.
func (p *Popcan) sole(ctx context.Context, area string, cut bool) (context.Context, func(), error) {
	h, s := heldBy(ctx), p.s
	if h.names[area] {
		return ctx, func() {}, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.reads[area]) > 0 {
		// Not longer each time: a place that hangs would keep the others from their copies with it.
		if _, ok := s.wanted[area]; !ok {
			s.wanted[area] = s.now().Add(wantFor)
		}
		if !cut {
			return nil, nil, errLater
		}
		for r := range s.reads[area] {
			if r.cut != nil {
				r.cut()
			}
		}
		if !s.await(ctx, cutWork, func() bool { return len(s.reads[area]) == 0 }) {
			return nil, nil, errLater
		}
	}
	s.alone[area] = true
	return h.with(ctx, area), func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.alone, area)
		delete(s.wanted, area)
		s.tell()
	}, nil
}

// peek is the way to an area whose place has another turn: it changes nothing there and notes nothing.
func (p *Popcan) peek(ctx context.Context, row *db.BackupArea) (engine.Area, error) {
	keys, err := p.keys.read()
	if err != nil {
		return engine.Area{}, err
	}
	text, known := keys.text(opensWith(row))
	if !known {
		p.mark(p.looked, row.ID, false)
		return engine.Area{}, errLater
	}
	return p.door(ctx, row, text, row.Hint)
}

// laneWork is what goes on in a place elsewhere.
func (p *Popcan) laneWork(place string) *BackupWork {
	p.s.mu.Lock()
	defer p.s.mu.Unlock()
	if l := p.s.at[place]; l != nil && l.work != nil {
		w := *l.work
		return &w
	}
	return nil
}

func (p *Popcan) laneDoing(place string, w BackupWork) func(engine.Progress) {
	p.s.mu.Lock()
	defer p.s.mu.Unlock()
	l := p.s.at[place]
	if l == nil {
		return func(engine.Progress) {}
	}
	l.work = &w
	return func(x engine.Progress) {
		pct := percent(x)
		p.s.mu.Lock()
		defer p.s.mu.Unlock()
		if l.work != nil {
			l.work.Progress = &pct
		}
	}
}

// round does what waits here, then lets each place elsewhere go on by itself.
func (p *Popcan) round(ctx context.Context) {
	p.pump(ctx, "")
	for _, pl := range p.book.List() {
		if pl.ID == places.Here {
			continue
		}
		p.s.spawn(func() {
			if p.pump(ctx, pl.ID) {
				p.kick()
			} else if err := p.release(ctx, pl); err != nil && ctx.Err() == nil {
				p.o.Log.WarnContext(ctx, "a disk that comes and goes cannot be unplugged yet", "place", pl.ID, "err", err)
			}
		})
	}
}

// pump does the pieces of a place one by one, those of this server for an empty one, and gives the turn away between
// them. It says whether any was done.
func (p *Popcan) pump(ctx context.Context, place string) bool {
	did, done := false, map[string]bool{}
	if place != "" && p.idle(ctx, place) {
		return false
	}
	for ctx.Err() == nil {
		mine, end := ctx, p.end
		if place == "" {
			if !p.s.shortTurn() {
				return did
			}
			if p.prepare(ctx) != nil {
				p.end()
				return did
			}
		} else {
			var err error
			if !p.isReady() {
				return did
			}
			if mine, end, err = p.lane(ctx, place, rankPiece); err != nil {
				return did
			}
		}
		more, ok := p.next(mine, place, done, false)
		end()
		if did = did || ok; !more {
			return did
		}
	}
	return did
}
