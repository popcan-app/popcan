package views

import (
	"context"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	// inUse is how long after someone looked at a view the clock and the weather still draw it.
	inUse = time.Hour
	// perTick caps the views drawn in a minute for the clock and the weather; the others wait for the next one.
	perTick = 32
	backOff = 10 * time.Minute
)

// known is a view on main as it was found last.
type known struct {
	name string
	id   string
	spec scripthost.ViewSpec
	// signals and at are what it was drawn with and when.
	signals string
	at      int64
}

type usedView struct{ skill, name string }

// use remembers who looked at what, and what failed; a restart may forget it.
type use struct {
	*sync.Mutex
	views map[string][]known
	seen  map[usedView]time.Time
	fails map[usedView]time.Time
	// slowAt is when a view last ran out of time, until it is drawn.
	slowAt map[usedView]time.Time
	// turn holds the views the last tick chose.
	turn map[usedView]bool
}

func newUse() use {
	return use{Mutex: &sync.Mutex{}, views: map[string][]known{}, seen: map[usedView]time.Time{}, fails: map[usedView]time.Time{}, slowAt: map[usedView]time.Time{}, turn: map[usedView]bool{}}
}

func (u use) learn(slug string, list []view) {
	out := make([]known, 0, len(list))
	for _, v := range list {
		r, _ := v.row()
		out = append(out, known{name: v.Name, id: v.id, spec: *v.View, signals: r.Signals, at: r.RenderedAt})
	}
	u.Lock()
	defer u.Unlock()
	u.views[slug] = out
}

func (u use) forget(slug string) {
	u.Lock()
	defer u.Unlock()
	delete(u.views, slug)
	for _, m := range []map[usedView]time.Time{u.seen, u.fails, u.slowAt} {
		for k := range m {
			if k.skill == slug {
				delete(m, k)
			}
		}
	}
}

func (u use) failed(v view, at time.Time, late bool) {
	u.Lock()
	defer u.Unlock()
	k := usedView{v.slug, v.Name}
	if at.IsZero() {
		delete(u.fails, k)
	} else {
		u.fails[k] = at
	}
	delete(u.turn, k)
	if late {
		u.slowAt[k] = at
	} else {
		delete(u.slowAt, k)
	}
}

// late is when a view last ran out of time, zero for one that does not.
func (u use) late(v view) time.Time {
	u.Lock()
	defer u.Unlock()
	return u.slowAt[usedView{v.slug, v.Name}]
}

func (u use) slow(v view) bool { return !u.late(v).IsZero() }

// look marks the views of a skill, or of every skill, that someone has before them.
func (u use) look(slug string, at time.Time, which func(known) bool) {
	u.Lock()
	defer u.Unlock()
	mark := func(slug string, list []known) {
		for _, k := range list {
			if which(k) {
				u.seen[usedView{slug, k.name}] = at
			}
		}
	}
	if slug != "" {
		mark(slug, u.views[slug])
		return
	}
	for slug, list := range u.views {
		mark(slug, list)
	}
}

func (u use) wanted(slug, name string, spec scripthost.ViewSpec, now time.Time) bool {
	at, ok := u.seen[usedView{slug, name}]
	window := inUse + time.Duration(spec.Clock+spec.TTL)*time.Minute
	if spec.Weather {
		window += inUse
	}
	return ok && now.Sub(at) < window
}

func (u use) choose(f func(turn map[usedView]bool)) {
	u.Lock()
	defer u.Unlock()
	clear(u.turn)
	f(u.turn)
}

func (u use) resting(slug, name string, now time.Time) bool {
	at, ok := u.fails[usedView{slug, name}]
	return ok && now.Sub(at) < backOff
}

// SeenPage, SeenWidget and SeenWallet say that someone has a view before them. They only remember it: what the clock or
// the weather made old is drawn by the next tick, never by looking.
func (s *Service) SeenPage(slug, name string) {
	s.use.look(slug, s.Now(), func(k known) bool { return k.spec.Kind == scripthost.ViewPage && k.name == name })
}

func (s *Service) SeenWidget(slug, id string) {
	s.use.look(slug, s.Now(), func(k known) bool { return k.spec.Kind == scripthost.ViewWidget && k.id == id })
}

func (s *Service) SeenWallet() {
	s.use.look("", s.Now(), func(k known) bool { return k.spec.Kind == scripthost.ViewWallet })
}

// WantsWeather says whether a view that shows the weather is in use.
func (s *Service) WantsWeather() bool {
	now := s.Now()
	s.use.Lock()
	defer s.use.Unlock()
	for slug, list := range s.use.views {
		for _, k := range list {
			if k.spec.Weather && s.use.wanted(slug, k.name, k.spec, now) {
				return true
			}
		}
	}
	return false
}

func (s *Service) signals(ctx context.Context, spec *scripthost.ViewSpec) string {
	out := ""
	if spec.Clock > 0 {
		now, loc := s.Now(), time.Local
		if s.Zone != nil {
			loc = s.Zone(ctx)
		}
		_, off := now.In(loc).Zone()
		out = "c" + strconv.FormatInt((now.Unix()+int64(off))/int64(spec.Clock*60), 10)
	}
	if spec.Weather {
		out += "w"
		if s.Weather != nil {
			out += s.Weather(ctx)
		}
	}
	return out
}

func ttlOver(spec *scripthost.ViewSpec, at int64, now time.Time) bool {
	return spec.TTL > 0 && at > 0 && now.Unix()-at >= int64(spec.TTL)*60
}

// due says whether the last tick chose a view that the clock or the weather made old, and it still is.
func (s *Service) due(v view, old db.RenderedView) bool {
	now := s.Now()
	s.use.Lock()
	defer s.use.Unlock()
	return s.use.turn[usedView{v.slug, v.Name}] && (old.Signals != v.signals || ttlOver(v.View, old.RenderedAt, now)) && s.use.wanted(v.slug, v.Name, *v.View, now) && !s.use.resting(v.slug, v.Name, now)
}

// Tick marks what the clock or the weather made old, the oldest first.
func (s *Service) Tick(ctx context.Context) {
	type old struct {
		usedView
		at int64
	}
	now := s.Now()
	var list []old
	s.use.Lock()
	byName := map[string][]known{}
	for slug, l := range s.use.views {
		for _, k := range l {
			if (k.spec.Clock > 0 || k.spec.Weather || k.spec.TTL > 0) && s.use.wanted(slug, k.name, k.spec, now) && !s.use.resting(slug, k.name, now) {
				byName[slug] = append(byName[slug], k)
			}
		}
	}
	s.use.Unlock()
	for slug, l := range byName {
		for _, k := range l {
			if k.signals != s.signals(ctx, &k.spec) || ttlOver(&k.spec, k.at, now) {
				list = append(list, old{usedView{slug, k.name}, k.at})
			}
		}
	}
	slices.SortFunc(list, func(a, b old) int { return int(a.at - b.at) })
	list = list[:min(len(list), s.tickCap)]
	s.use.choose(func(turn map[usedView]bool) {
		for _, o := range list {
			turn[o.usedView] = true
		}
	})
	for _, o := range list {
		s.put(o.skill, false, false)
	}
	if len(list) > 0 {
		s.ring()
	}
}

func (u use) shows(slug, name string) (clock int, weather bool) {
	u.Lock()
	defer u.Unlock()
	for _, k := range u.views[slug] {
		if k.name == name {
			return k.spec.Clock, k.spec.Weather
		}
	}
	return 0, false
}
