package fleet

import (
	"context"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
)

const (
	reviveMin    = 10 * time.Second
	reviveMax    = 5 * time.Minute
	reviveWait   = 2 * time.Minute
	reviveSettle = 2 * reviveMax
	reviveSpan   = time.Hour
	reviveTries  = 5
)

type revival struct {
	tries int
	last  time.Time
}

func (r revival) due(now time.Time) bool {
	return r.tries == 0 || !now.Before(r.last.Add(min(reviveMax, reviveMin<<min(r.tries-1, 5))))
}

func (m *Manager) revive(ctx context.Context, id string, d devices.Device) {
	now := m.now()
	m.mu.Lock()
	r, tried := m.revived[id]
	if tried && d.State == devices.Running && now.Sub(r.last) >= reviveSettle {
		delete(m.revived, id)
		m.gaveUp = false
	}
	gaveUp := m.gaveUp
	m.mu.Unlock()
	if d.State == devices.Running || gaveUp || !r.due(now) || !m.down(ctx, id) {
		return
	}
	mu := m.op(id)
	if !mu.TryLock() {
		return
	}
	if !m.count(now) {
		mu.Unlock()
		return
	}
	m.mu.Lock()
	m.revived[id] = revival{tries: r.tries + 1, last: now}
	m.mu.Unlock()
	m.reviving.Go(func() {
		defer mu.Unlock()
		ctx, cancel := context.WithTimeout(ctx, reviveWait)
		defer cancel()
		if !m.down(ctx, id) {
			return
		}
		row, err := m.row(ctx)
		if err == nil {
			err = m.turnOn(ctx, row)
		}
		if uncertain(err) && ctx.Err() == nil {
			// The machine answered right before, so it may be the phone that ends it.
			m.resumed.Store(false)
			return
		}
		if err != nil && (m.goingDown() || waits(err) && ctx.Err() == nil) {
			m.uncount(id, r)
			return
		}
		if err != nil {
			m.log.Warn("device that went down did not come up", "device", id)
			return
		}
		m.log.Warn("device that went down started again", "device", id)
		m.refresh(ctx, id)
	})
}

// count notes a time the phone went down. It is false, and the phone is given up, when there were too many within an hour.
func (m *Manager) count(now time.Time) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.downs = slices.DeleteFunc(m.downs, func(t time.Time) bool { return now.Sub(t) >= reviveSpan })
	if len(m.downs) < reviveTries {
		m.downs = append(m.downs, now)
		return true
	}
	m.gaveUp = true
	m.log.Error("the phone keeps stopping by itself and is left off", "device", PhoneID)
	if m.onGaveUp != nil {
		m.reviving.Go(m.onGaveUp)
	}
	return false
}

// cutStart counts a start that was cut off although the machine answered right before it: the phone may bring its machine
// down at every start. It is false once that happened too often.
func (m *Manager) cutStart() bool { return m.count(m.now()) }

func (m *Manager) hasGivenUp() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.gaveUp
}

// fresh forgets how often the phone stopped by itself, for a start or a stop that somebody asked for.
func (m *Manager) fresh() {
	m.mu.Lock()
	m.downs, m.gaveUp, m.leaving = nil, false, time.Time{}
	delete(m.revived, PhoneID)
	m.mu.Unlock()
}

// uncount takes back a start that was refused because the phone still goes down, and leaves the phone to takeUp.
func (m *Manager) uncount(id string, was revival) {
	m.mu.Lock()
	m.downs = m.downs[:max(len(m.downs)-1, 0)]
	m.revived[id] = was
	m.mu.Unlock()
	m.resumed.Store(false)
}

// down says that a phone the owner wants on is off or half up, and that nobody is at work on it.
func (m *Manager) down(ctx context.Context, id string) bool {
	row, err := m.row(ctx)
	if err != nil || row.State != desiredRunning || !m.idle(row) {
		return false
	}
	d, err := m.p.Get(ctx, id)
	if err != nil {
		return false
	}
	return d.State == devices.Starting || m.resumed.Load() && (d.State == devices.Stopped || d.State == devices.Failed)
}
