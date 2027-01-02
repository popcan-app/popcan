package slots

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

const (
	closeLimit = 5 * time.Second
	// closeAll bounds one pass: whoever gets a lease waits for it. What is left is closed at the next.
	closeAll = 10 * time.Second

	// serviceLimit is how long a foreground service alone keeps an app running: the phone cannot tell a download from
	// the service of a messenger, which never ends. Afterwards the phone is asked every serviceAsk.
	serviceLimit = 30 * time.Minute
	serviceAsk   = 10 * time.Minute
)

var (
	// ErrCannot is the answer of a phone that cannot close apps.
	ErrCannot = errors.New("slots: this phone cannot close apps")
	// ErrStillOpen is the answer about an app that had a task left.
	ErrStillOpen = errors.New("slots: the app is still open")
)

func (m *Manager) noted() Opened {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.opened
}

func copyFrom(target string) copyOf {
	pkg, user, ok := deviceapi.ParseAppTarget(target)
	if !ok {
		return copyOf{pkg: target}
	}
	return copyOf{pkg, user}
}

func (a copyOf) target() string { return deviceapi.FormatAppTarget(a.pkg, a.user) }

// neededLocked says whether a lease holds the app or a request in the queue asks for it. A package without a user may
// still get any of its copies.
func (m *Manager) neededLocked(a copyOf) bool {
	asks := func(target string) bool {
		b := copyFrom(target)
		return b == a || b.user == 0 && b.pkg == a.pkg && m.core.MaxClones > 0
	}
	for _, l := range m.core.sortedLeases() {
		if slices.Contains(l.copies(), a) {
			return true
		}
		for _, target := range l.Apps {
			if l.CloneSlots[target] > 0 && l.Users[target] == 0 && asks(target) {
				return true
			}
		}
	}
	return slices.ContainsFunc(m.core.queue, func(w *Waiter) bool { return slices.ContainsFunc(w.Request.Apps, asks) })
}

// lookedAtLocked are the displays whose app in front is somebody's: of the owner, or of a lease.
func (m *Manager) lookedAtLocked() []int {
	var out []int
	if m.core.ownerPresent(m.now()) {
		out = append(out, MainDisplay)
	}
	for _, l := range m.core.sortedLeases() {
		if l.ready {
			out = append(out, l.Display)
		}
	}
	out = slices.Concat(out, m.lookingLocked(), slices.Collect(maps.Keys(m.taken)))
	slices.Sort(out)
	return slices.Compact(out)
}

// lookingLocked are the displays somebody looks at now. One the owner took over stays theirs for a while without a look
// or a touch, as the main screen does.
func (m *Manager) lookingLocked() []int {
	if m.profiles == nil {
		return nil
	}
	now, out := m.now(), m.profiles.Watched()
	for d, at := range m.taken {
		switch {
		case slices.Contains(out, d):
			m.taken[d] = now
		case now.Sub(at) >= ownerPresence:
			delete(m.taken, d)
		}
	}
	return out
}

// Tidy closes what automations left open, without waiting for a lease to end.
func (m *Manager) Tidy(ctx context.Context) {
	if opened := m.noted(); opened == nil || !opened.Any() {
		return
	}
	m.ice.Lock()
	defer m.ice.Unlock()
	m.closeDue(ctx)
}

// serving is an app with nothing but a foreground service to keep it.
type serving struct {
	since, asked time.Time
	// lasting says that the service is no download that ends: the app rests and its display may go, as if nothing kept it.
	lasting bool
}

// closeDue is called with ice held, so nobody gets a lease on an app while it is being closed.
func (m *Manager) closeDue(ctx context.Context) map[copyOf]bool {
	m.mu.Lock()
	opened, profiles := m.opened, m.profiles
	kept := maps.Clone(m.kept)
	m.mu.Unlock()
	if opened == nil || profiles == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, closeAll)
	defer cancel()
	due := opened.Due(ctx)
	// What runs on is asked about however soon it is needed again: nobody else would see it end.
	maps.DeleteFunc(kept, func(a copyOf, on bool) bool { return !on || !opened.Waits(a.target()) })
	for a := range kept {
		if target := a.target(); !slices.Contains(due, target) {
			due = append(due, target)
		}
	}
	slices.Sort(due)
	closed := map[copyOf]bool{}
	cannot := false
	for _, target := range due {
		a := copyFrom(target)
		if cannot || ctx.Err() != nil {
			continue
		}
		looked, frozen, ok := m.closes(a, opened)
		if !ok {
			continue
		}
		one, stop := context.WithTimeout(ctx, closeLimit)
		why, err := profiles.CloseApp(one, a.pkg, a.user, looked)
		stop()
		m.settled()
		if err == nil && why != deviceapi.KeptService {
			m.mu.Lock()
			delete(m.serves, a)
			m.mu.Unlock()
		}
		switch {
		case errors.Is(err, ErrCannot):
			cannot = true
			delete(kept, a)
		case errors.Is(err, ErrGone), errors.Is(err, ErrAwake):
			delete(kept, a)
			opened.Closed(context.WithoutCancel(ctx), target)
			m.forget(a)
		case err != nil:
			// A call that broke off may have woken the app.
			if frozen {
				_ = profiles.FreezeApp(ctx, a.pkg, a.user, true)
			}
		case why == deviceapi.KeptService && m.serving(a).lasting:
			delete(kept, a)
			m.restAlone(ctx, profiles, a)
		case why != "":
			// What a frozen app plays or loads never ends, so it has to run on.
			if frozen {
				if err := profiles.FreezeApp(ctx, a.pkg, a.user, false); err != nil && !errors.Is(err, ErrGone) {
					continue
				}
			}
			kept[a] = true
			m.mu.Lock()
			delete(m.placed, a)
			m.mu.Unlock()
		default:
			delete(kept, a)
			closed[a] = true
			opened.Closed(context.WithoutCancel(ctx), target)
			m.forget(a)
		}
	}
	m.mu.Lock()
	m.kept = kept
	m.mu.Unlock()
	return closed
}

// closes begins to close an app, unless somebody needs it or has opened it since. settled has to follow.
func (m *Manager) closes(a copyOf, opened Opened) (looked []int, frozen, ok bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, now := m.serves[a], m.now()
	if !opened.Waits(a.target()) || m.neededLocked(a) || s.lasting && now.Sub(s.asked) < serviceAsk {
		return nil, false, false
	}
	m.closing, m.closed = a, make(chan struct{})
	return m.lookedAtLocked(), m.placed[a].frozen, true
}

func (m *Manager) settled() {
	m.mu.Lock()
	defer m.mu.Unlock()
	close(m.closed)
	m.closing, m.closed = copyOf{}, nil
}

// Settled waits until an app that is just being closed is closed, so that whoever opens it now opens it after that.
func (m *Manager) Settled(ctx context.Context, target string) {
	m.mu.Lock()
	closed := m.closed
	if m.closing != copyFrom(target) {
		closed = nil
	}
	m.mu.Unlock()
	if closed == nil {
		return
	}
	select {
	case <-closed:
	case <-ctx.Done():
	}
}

// serving notes that only a service keeps the app, and since when.
func (m *Manager) serving(a copyOf) serving {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	s, ok := m.serves[a]
	if !ok {
		s.since = now
	}
	s.asked, s.lasting = now, now.Sub(s.since) >= serviceLimit
	m.serves[a] = s
	return s
}

// restAlone freezes an app that has nothing open on the main screen or on a display of a lease.
func (m *Manager) restAlone(ctx context.Context, profiles ProfileOps, a copyOf) {
	open, err := profiles.Open(ctx)
	on := open[a.target()]
	if err != nil || len(on) == 0 || slices.Contains(on, MainDisplay) {
		return
	}
	m.mu.Lock()
	leased := slices.ContainsFunc(on, func(d int) bool { return m.leasedLocked(a, d) })
	m.mu.Unlock()
	if leased {
		return
	}
	if err := profiles.FreezeApp(ctx, a.pkg, a.user, true); err == nil {
		m.mu.Lock()
		m.placed[a] = place{display: on[0], frozen: true}
		m.mu.Unlock()
	}
}

func (m *Manager) forget(a copyOf) {
	m.mu.Lock()
	delete(m.placed, a)
	delete(m.stays, a)
	delete(m.serves, a)
	m.mu.Unlock()
}

// Leave keeps the apps of an automation open and running: those the leases of holder have, and apps.
func (m *Manager) Leave(ctx context.Context, holder string, apps []string) {
	m.ice.Lock()
	m.mu.Lock()
	list := map[copyOf]bool{}
	for _, target := range apps {
		list[copyFrom(target)] = true
	}
	for _, l := range m.core.leases {
		if l.Holder.ID == holder {
			for _, a := range l.copies() {
				list[a] = true
			}
		}
	}
	for a := range list {
		m.stays[a] = true
	}
	m.mu.Unlock()
	m.ice.Unlock()
	m.thaw(ctx, func(a copyOf, _ int) bool { return list[a] }, func(a copyOf) { delete(m.placed, a) })
}

// inUse are the displays with an app that is left open; known is false when the phone did not say.
func (m *Manager) inUse(ctx context.Context) (displays map[int]bool, known bool) {
	m.mu.Lock()
	profiles := m.profiles
	any := len(m.stays) > 0
	for _, on := range m.kept {
		any = any || on
	}
	m.mu.Unlock()
	if profiles == nil || !any {
		return nil, true
	}
	ctx, cancel := context.WithTimeout(ctx, freezeLimit)
	defer cancel()
	open, err := profiles.Open(ctx)
	if err != nil {
		return nil, false
	}
	displays = map[int]bool{}
	m.mu.Lock()
	defer m.mu.Unlock()
	for a := range m.stays {
		if len(open[a.target()]) == 0 {
			delete(m.stays, a)
		}
	}
	for target, on := range open {
		if a := copyFrom(target); m.kept[a] || m.stays[a] {
			for _, d := range on {
				displays[d] = true
			}
		}
	}
	return displays, true
}
