package fleet

import (
	"context"
	"errors"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
)

// ErrNoSpace says that the disk cannot hold another copy of the phone. The phone was not stopped.
var ErrNoSpace = errors.New("fleet: no space for a copy of the phone")

type WorkKind string

const (
	WorkCopy    WorkKind = "copy"
	WorkRestore WorkKind = "restore"
	WorkUpdate  WorkKind = "update"
	WorkRestart WorkKind = "restart"
	WorkRemove  WorkKind = "remove"
	WorkMove    WorkKind = "move"

	copySpare = 1 << 30
)

type PhoneWork struct {
	Kind    WorkKind  `json:"kind" enum:"copy,restore,update,restart,remove,move"`
	Started time.Time `json:"started"`
}

func (m *Manager) claim(kind WorkKind) (func(), error) {
	if _, busy := m.updating.LoadOrStore(PhoneID, struct{}{}); busy {
		return nil, devices.ErrState
	}
	m.mu.Lock()
	m.work = &PhoneWork{Kind: kind, Started: m.now().UTC()}
	m.mu.Unlock()
	return func() {
		m.mu.Lock()
		m.work = nil
		m.mu.Unlock()
		m.updating.Delete(PhoneID)
	}, nil
}

// CopyNeeds is how much free space a copy of a phone of this size needs.
func CopyNeeds(size int64) int64 { return size + size/10 + copySpare }

// Room answers ErrNoSpace when the disk cannot hold another copy of the phone. What cannot be measured refuses nothing.
func (m *Manager) Room(ctx context.Context) error {
	if m.free == nil {
		return nil
	}
	size, err := m.DataUsage(ctx)
	if err != nil {
		return ctx.Err()
	}
	if free, err := m.free(); err != nil {
		m.log.Warn("the free space for a copy of the phone is not known", "device", PhoneID)
	} else if free < CopyNeeds(size) {
		return ErrNoSpace
	}
	return nil
}

// UpdateCopy says whether a copy is the one an image update made for its way back.
func UpdateCopy(s devices.Snapshot) bool { return s.Name == updateSnapshotName }

func (m *Manager) pause(ctx context.Context, f func() error) error {
	if err := m.halt(ctx); err != nil {
		return errors.Join(err, m.powerWanted(context.WithoutCancel(ctx)))
	}
	return errors.Join(f(), m.powerWanted(context.WithoutCancel(ctx)))
}
