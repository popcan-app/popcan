package slots

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

const (
	freezeLimit = 2 * time.Second
	lookEvery   = 500 * time.Millisecond
	lookFor     = 3 * time.Second
)

// ErrShown is the answer to freezing an app that the main screen shows.
var ErrShown = errors.New("slots: the main screen shows this app")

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

// rest freezes the apps of a lease that ended on a display of its own and what was left there before, but none that
// another lease holds by now.
func (m *Manager) rest(l Lease) {
	m.ice.Lock()
	defer m.ice.Unlock()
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
		if errors.Is(err, ErrShown) {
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
		if profiles.FreezeApp(ctx, a.pkg, a.user, false) == nil {
			m.mu.Lock()
			thawed(a)
			m.mu.Unlock()
		}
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

func (m *Manager) frozenLocked() bool {
	for _, p := range m.placed {
		if p.frozen {
			return true
		}
	}
	return false
}

// Touched follows a display for a moment after somebody worked on it by hand: what the owner opens there must run.
func (m *Manager) Touched(display int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.profiles == nil || !m.frozenLocked() {
		return
	}
	_, looking := m.touched[display]
	m.touched[display] = time.Now()
	if !looking {
		go m.look(m.profiles, display)
	}
}

func (m *Manager) look(profiles ProfileOps, display int) {
	for {
		ctx, cancel := context.WithTimeout(context.Background(), freezeLimit)
		if pkg, user, ok := profiles.Shown(ctx, display); ok {
			m.thaw(ctx, func(a copyOf, _ int) bool { return a == copyOf{pkg, user} }, func(a copyOf) { delete(m.placed, a) })
		}
		cancel()
		m.mu.Lock()
		if !m.frozenLocked() || time.Since(m.touched[display]) > lookFor {
			delete(m.touched, display)
			m.mu.Unlock()
			return
		}
		m.mu.Unlock()
		time.Sleep(lookEvery)
	}
}
