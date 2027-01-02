package slots

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

const freezeLimit = 2 * time.Second

// looks are the waits before each look at a display somebody touched: an app mostly opens at once and may take 3 seconds.
var looks = []time.Duration{300 * time.Millisecond, time.Second, 2 * time.Second}

var (
	// ErrShown is the answer to freezing an app that the main screen shows.
	ErrShown = errors.New("slots: the main screen shows this app")
	// ErrAwake is the answer to freezing an app that never rests.
	ErrAwake = errors.New("slots: this app is never frozen")
	// ErrGone is the answer about an app that is not on the phone.
	ErrGone = errors.New("slots: the phone does not have this app")
)

type copyOf struct {
	pkg  string
	user int
}

// place is where a lease left an app, and whether it was frozen there.
type place struct {
	display int
	frozen  bool
}

func (l Lease) copies() []copyOf {
	var out []copyOf
	for _, target := range l.Apps {
		pkg, user, ok := deviceapi.ParseAppTarget(target)
		if !ok {
			pkg = target
		}
		if u := l.Users[target]; u > 0 {
			user = u
		} else if l.CloneSlots[target] > 0 {
			continue
		}
		out = append(out, copyOf{pkg, user})
	}
	return out
}

// leasedLocked says whether a lease holds the app, or the display it was frozen on.
func (m *Manager) leasedLocked(a copyOf, display int) bool {
	for _, l := range m.core.sortedLeases() {
		if l.Display == display && display > 0 || slices.Contains(l.copies(), a) {
			return true
		}
	}
	return false
}

// rest closes what automations left behind, then freezes the apps of a lease that ended on a display of its own and what
// was left there before, but none that another lease holds by now.
func (m *Manager) rest(l Lease) {
	m.ice.Lock()
	defer m.ice.Unlock()
	closed := m.closeDue(context.Background())
	if l.Display == MainDisplay {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), freezeLimit)
	defer cancel()
	m.mu.Lock()
	profiles := m.profiles
	list := l.copies()
	for a, p := range m.placed {
		if p.display == l.Display && !p.frozen && !slices.Contains(list, a) {
			list = append(list, a)
		}
	}
	list = slices.DeleteFunc(list, func(a copyOf) bool { return closed[a] || m.kept[a] || m.stays[a] })
	m.mu.Unlock()
	if profiles == nil {
		return
	}
	for _, a := range list {
		m.mu.Lock()
		leased := m.leasedLocked(a, l.Display)
		m.placed[a] = place{display: l.Display}
		m.mu.Unlock()
		if leased {
			continue
		}
		err := profiles.FreezeApp(ctx, a.pkg, a.user, true)
		m.mu.Lock()
		if errors.Is(err, ErrShown) || errors.Is(err, ErrAwake) || errors.Is(err, ErrGone) {
			delete(m.placed, a)
		} else {
			// An answer that got lost may still have frozen the app.
			m.placed[a] = place{display: l.Display, frozen: true}
		}
		m.mu.Unlock()
	}
}

// wake thaws what the leases hold.
func (m *Manager) wake(ctx context.Context) {
	m.thaw(ctx, m.leasedLocked, func(a copyOf) { m.placed[a] = place{display: m.placed[a].display} })
}

func (m *Manager) thaw(ctx context.Context, wanted func(a copyOf, display int) bool, thawed func(a copyOf)) {
	m.ice.Lock()
	defer m.ice.Unlock()
	m.mu.Lock()
	profiles := m.profiles
	var list []copyOf
	for a, p := range m.placed {
		if p.frozen && wanted(a, p.display) {
			list = append(list, a)
		}
	}
	m.mu.Unlock()
	if profiles == nil || len(list) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), freezeLimit)
	defer cancel()
	for _, a := range list {
		err := profiles.FreezeApp(ctx, a.pkg, a.user, false)
		m.mu.Lock()
		switch {
		case err == nil:
			thawed(a)
		case errors.Is(err, ErrGone):
			delete(m.placed, a)
		}
		m.mu.Unlock()
	}
}

// Frozen tells the manager about an app that was frozen before the server started.
func (m *Manager) Frozen(pkg string, user int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.placed[copyOf{pkg, user}]; !ok {
		m.placed[copyOf{pkg, user}] = place{frozen: true}
	}
}

// Keep forgets the apps that are not on the phone any more.
func (m *Manager) Keep(there func(pkg string, user int) bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	maps.DeleteFunc(m.placed, func(a copyOf, _ place) bool { return !there(a.pkg, a.user) })
}

// Resting says whether an app is frozen.
func (m *Manager) Resting() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.frozenLocked()
}

func (m *Manager) frozenLocked() bool {
	for _, p := range m.placed {
		if p.frozen {
			return true
		}
	}
	return false
}

// followLocked says whether it matters what somebody opens by hand.
func (m *Manager) followLocked() bool {
	return m.frozenLocked() || m.opened != nil && m.opened.Follows()
}

// Touched follows a display for a moment after somebody worked on it by hand: what the owner opens there must run.
func (m *Manager) Touched(display int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.taken[display]; ok {
		m.taken[display] = m.now()
	}
	if m.profiles == nil || !m.followLocked() {
		return
	}
	_, looking := m.touched[display]
	m.touched[display] = true
	if !looking {
		go m.look(m.profiles, display)
	}
}

func (m *Manager) look(profiles ProfileOps, display int) {
	for i := 0; ; i++ {
		m.mu.Lock()
		switch {
		case !m.followLocked() || i == len(looks) && !m.touched[display]:
			delete(m.touched, display)
			m.mu.Unlock()
			return
		case i > 0 && m.touched[display]:
			i = 1
		}
		m.touched[display] = false
		m.mu.Unlock()
		time.Sleep(looks[i])
		ctx, cancel := context.WithTimeout(context.Background(), freezeLimit)
		if pkg, user, ok := profiles.Shown(ctx, display); ok {
			m.thaw(ctx, func(a copyOf, _ int) bool { return a == copyOf{pkg, user} }, func(a copyOf) { delete(m.placed, a) })
			if opened := m.noted(); opened != nil {
				opened.Touched(ctx, deviceapi.FormatAppTarget(pkg, user), display)
			}
		}
		cancel()
	}
}
