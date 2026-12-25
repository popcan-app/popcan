package fleet

import (
	"context"
	"errors"
	"os"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

// orderTries is how many servers begin an update of the owner before it is left alone.
const orderTries = 4

// ordered is how many servers began the owner's update that is not over, and 0 when there is none.
func (m *Manager) ordered() int32 {
	if m.orders == "" {
		return 0
	}
	b, err := os.ReadFile(m.orders)
	if err != nil {
		return 0
	}
	n, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 32)
	if err != nil {
		return orderTries
	}
	return max(int32(n), 1)
}

func (m *Manager) order(n int32) {
	if m.orders == "" {
		return
	}
	f, err := os.OpenFile(m.orders, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err == nil {
		_, err = f.WriteString(strconv.Itoa(int(n)))
		err = errors.Join(err, f.Sync(), f.Close())
	}
	if err != nil {
		m.log.Warn("the update of the phone will not be taken up after a restart", "device", PhoneID)
	}
}

func (m *Manager) forgetOrder() {
	m.owed.Store(0)
	if m.orders == "" {
		return
	}
	if err := os.Remove(m.orders); err != nil && !errors.Is(err, os.ErrNotExist) {
		m.log.Warn("the end of the phone's update is not stored", "device", PhoneID)
	}
}

// goOn takes up the owner's update that the last server did not end, once the phone is as it should be.
func (m *Manager) goOn(ctx context.Context) {
	n := m.owed.Load()
	m.mu.Lock()
	renewing := m.renewing
	m.mu.Unlock()
	if n == 0 || renewing || !m.resumed.Load() || !m.answers() {
		return
	}
	if r, err := m.row(ctx); err != nil || !m.idle(r) || !m.ordering.CompareAndSwap(false, true) {
		return
	}
	if n >= orderTries {
		m.log.Warn("the update of the phone was cut off too often and is left alone", "device", PhoneID)
		m.forgetOrder()
		m.ordering.Store(false)
		return
	}
	if !m.owed.CompareAndSwap(n, 0) {
		m.ordering.Store(false)
		return
	}
	m.order(n + 1)
	m.log.Info("the update of the phone goes on", "device", PhoneID)
	m.goingOn.Store(true)
	m.reviving.Go(func() {
		defer m.ordering.Store(false)
		defer m.goingOn.Store(false)
		_, err := m.updateImage(ctx, 0)
		if ctx.Err() != nil {
			return
		}
		if errors.Is(err, devices.ErrState) || goesOn(err) {
			if errors.Is(err, wire.ErrUnknown) {
				n++
			}
			m.order(n)
			m.owed.Store(n)
			return
		}
		if err != nil {
			m.log.Warn("the update of the phone did not work", "device", PhoneID, "error", err)
		}
		m.forgetOrder()
	})
}
