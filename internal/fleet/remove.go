package fleet

import (
	"context"
	"errors"

	"github.com/popcan-app/popcan/internal/devices"
)

// Remove deletes the phone with its data and the copies beside it. It stays off, and the next start makes a new one. A
// deletion that was cut off is finished by the next one; no other work of before keeps it back.
func (m *Manager) Remove(ctx context.Context) error {
	if m.away() != nil {
		return ErrAway
	}
	if _, err := m.row(ctx); err != nil {
		return err
	}
	release, err := m.claim(WorkRemove)
	if err != nil {
		return err
	}
	defer release()
	m.fetchedAhead.Store(true)
	defer m.endFetch()()
	m.job.Lock()
	defer m.job.Unlock()
	defer m.lock(PhoneID)()
	if err := m.setDesired(ctx, desiredStopped); err != nil {
		return err
	}
	m.forgetOrder()
	m.drop(PhoneID)
	err = m.told(m.p.Stop(ctx, PhoneID))
	if err == nil || errors.Is(err, devices.ErrNotFound) {
		err = m.told(m.p.Delete(ctx, PhoneID))
	}
	if err != nil && !errors.Is(err, devices.ErrNotFound) {
		if later(err) {
			return errors.Join(ErrAway, err)
		}
		return err
	}
	bg := context.WithoutCancel(ctx)
	if err := errors.Join(m.q.SetDeviceGone(bg, PhoneID), ForgetLists(bg, m.q)); err != nil {
		return err
	}
	m.forgetDownload()
	m.fresh()
	m.owesStop.Store(false)
	m.refresh(bg, PhoneID)
	m.log.Info("the phone was deleted", "device", PhoneID)
	return nil
}
