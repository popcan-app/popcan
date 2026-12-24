package fleet

import (
	"context"
	"fmt"
	"time"

	"github.com/popcan-app/popcan/internal/store/db"
)

// ErrOff is an ErrNotRunning: the owner turned the phone off, and nobody else turns it on.
var ErrOff = fmt.Errorf("%w: the owner turned it off", ErrNotRunning)

const (
	remindFirst = 24 * time.Hour
	remindAgain = 7 * 24 * time.Hour
)

// Off says that the phone stays off until the owner turns it on.
func (m *Manager) Off(ctx context.Context) bool {
	r, err := m.row(ctx)
	return err == nil && r.State != desiredRunning
}

// RemindOff calls tell when the owner turned the phone off a day ago, and then once a week.
func (m *Manager) RemindOff(ctx context.Context, tell func(since time.Time) error) error {
	r, err := m.row(ctx)
	if err != nil || r.State == desiredRunning || r.OffAt == 0 {
		return err
	}
	due := time.Unix(r.OffAt, 0).Add(remindFirst)
	if r.OffRemindedAt > 0 {
		due = time.Unix(r.OffRemindedAt, 0).Add(remindAgain)
	}
	now := m.now()
	if now.Before(due) {
		return nil
	}
	if err := tell(time.Unix(r.OffAt, 0)); err != nil {
		return err
	}
	return m.q.SetDeviceOff(ctx, db.SetDeviceOffParams{OffAt: r.OffAt, OffRemindedAt: now.Unix(), ID: PhoneID})
}

// Ready says that the phone answers its device API.
func (m *Manager) Ready() bool { return m.ready(PhoneID) }

func (m *Manager) ready(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.conns[id]
	return ok && c.isReady()
}
