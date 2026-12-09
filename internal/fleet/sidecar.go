package fleet

import (
	"context"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
)

const sidecarCheck = 10 * time.Minute

func (m *Manager) updateSidecar(ctx context.Context, id string, d devices.Device) {
	u, ok := m.p.(devices.SidecarUpdater)
	if !ok || d.State != devices.Running {
		return
	}
	if _, err := m.row(ctx, id); err != nil {
		return
	}
	now := m.now()
	m.mu.Lock()
	c, seen := m.checked[id]
	m.mu.Unlock()
	if seen && (!c.due(now) || c.tries == 0 && now.Sub(c.last) < sidecarCheck) {
		return
	}
	mu := m.op(id)
	if !mu.TryLock() {
		return
	}
	m.reviving.Go(func() {
		defer mu.Unlock()
		ctx, cancel := context.WithTimeout(ctx, reviveWait)
		defer cancel()
		changed, err := u.UpdateSidecar(ctx, id)
		next := revival{last: now}
		if err != nil {
			next.tries = c.tries + 1
			m.log.Warn("device sidecar not updated", "device", id)
		}
		m.mu.Lock()
		m.checked[id] = next
		m.mu.Unlock()
		if changed {
			m.refresh(ctx, id)
		}
	})
}
