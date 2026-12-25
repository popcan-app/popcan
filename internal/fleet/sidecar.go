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
	if _, err := m.row(ctx); err != nil {
		return
	}
	now := m.now()
	m.mu.Lock()
	c, seen := m.checked[id]
	m.mu.Unlock()
	if seen && (!c.due(now) || c.tries == 0 && now.Sub(c.last) < sidecarCheck) {
		return
	}
	if _, busy := m.sidecars.LoadOrStore(id, struct{}{}); busy {
		return
	}
	m.reviving.Go(func() {
		defer m.sidecars.Delete(id)
		ctx, cancel := context.WithTimeout(ctx, reviveWait)
		defer cancel()
		err := u.PullSidecar(ctx)
		changed := false
		if err == nil {
			mu := m.op(id)
			if !mu.TryLock() {
				return
			}
			defer mu.Unlock()
			m.setSwapping(true)
			changed, err = u.UpdateSidecar(ctx, id)
			m.setSwapping(false)
		}
		if waits(m.told(err)) {
			m.mu.Lock()
			delete(m.checked, id)
			m.mu.Unlock()
			return
		}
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

func (m *Manager) setSwapping(on bool) {
	m.mu.Lock()
	m.swapping = on
	m.mu.Unlock()
}
