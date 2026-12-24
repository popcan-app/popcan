package fleet

import (
	"context"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
)

const (
	reviveMin    = 10 * time.Second
	reviveMax    = 5 * time.Minute
	reviveWait   = 2 * time.Minute
	reviveSettle = 2 * reviveMax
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
	}
	m.mu.Unlock()
	if d.State == devices.Running || !r.due(now) || !m.down(ctx, id) {
		return
	}
	mu := m.op(id)
	if !mu.TryLock() {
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
		if err != nil {
			m.log.Warn("device that went down did not come up", "device", id)
			return
		}
		m.log.Warn("device that went down started again", "device", id)
		m.refresh(ctx, id)
	})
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
