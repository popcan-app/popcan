package slots

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

const (
	closeLimit = 5 * time.Second
	// closeAll bounds one pass: whoever gets a lease waits for it. What is left is closed at the next.
	closeAll = 10 * time.Second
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

// lookedAtLocked are the displays whose app in front is somebody's: of the owner on the main screen, or of a lease.
func (m *Manager) lookedAtLocked() []int {
	var out []int
	if m.core.ownerPresent(m.now()) {
		out = append(out, MainDisplay)
	}
	for _, l := range m.core.sortedLeases() {
		if l.ready && !slices.Contains(out, l.Display) {
			out = append(out, l.Display)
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

// closeDue is called with ice held, so nobody gets a lease on an app while it is being closed.
func (m *Manager) closeDue(ctx context.Context) map[copyOf]bool {
	m.mu.Lock()
	opened, profiles, was := m.opened, m.profiles, m.kept
	m.mu.Unlock()
	if opened == nil || profiles == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, closeAll)
	defer cancel()
	kept, closed := map[copyOf]bool{}, map[copyOf]bool{}
	cannot := false
	for _, target := range opened.Due(ctx) {
		a := copyFrom(target)
		m.mu.Lock()
		needed, looked, frozen := m.neededLocked(a), m.lookedAtLocked(), m.placed[a].frozen
		m.mu.Unlock()
		if !opened.Waits(target) {
			continue
		}
		if cannot || ctx.Err() != nil || needed {
			kept[a] = was[a]
			continue
		}
		one, stop := context.WithTimeout(ctx, closeLimit)
		why, err := profiles.CloseApp(one, a.pkg, a.user, looked)
		stop()
		switch {
		case errors.Is(err, ErrCannot):
			cannot = true
		case errors.Is(err, ErrGone), errors.Is(err, ErrAwake):
			opened.Closed(context.WithoutCancel(ctx), target)
			m.forget(a)
		case err != nil:
			// A call that broke off may have woken the app.
			if frozen {
				_ = profiles.FreezeApp(ctx, a.pkg, a.user, true)
			}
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

func (m *Manager) forget(a copyOf) {
	m.mu.Lock()
	delete(m.placed, a)
	delete(m.stays, a)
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
