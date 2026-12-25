package fleet

import (
	"context"
	"errors"
	"strings"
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

	copySpare = 1 << 30
	closeWait = 5 * time.Second
)

type PhoneWork struct {
	Kind    WorkKind  `json:"kind" enum:"copy,restore,update,restart"`
	Started time.Time `json:"started"`
}

type PhoneWorkEnd struct {
	Kind  WorkKind  `json:"kind" enum:"copy,restore,update,restart"`
	Ended time.Time `json:"ended"`
	Error string    `json:"error,omitempty" enum:"failed"`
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

// UpdateCopy says whether a copy is the one an image update keeps for its own way back.
func UpdateCopy(s devices.Snapshot) bool { return s.Name == updateSnapshotName }

// StartCopy saves a copy of the phone in the background: the phone stops for it and comes back.
func (m *Manager) StartCopy(ctx context.Context, name string) error {
	name = strings.TrimSpace(name)
	if name == updateSnapshotName || !devices.ValidName(name) {
		return devices.ErrInvalid
	}
	if err := m.Room(ctx); err != nil {
		return err
	}
	return m.begin(ctx, WorkCopy, func(ctx context.Context) error {
		_, err := m.CreateSnapshot(ctx, name)
		return err
	})
}

// StartRestore puts a copy of the phone back in the background.
func (m *Manager) StartRestore(ctx context.Context, snap string) error {
	list, err := m.Snapshots(ctx)
	if err != nil {
		return err
	}
	for _, s := range list {
		if s.ID == snap {
			return m.begin(ctx, WorkRestore, func(ctx context.Context) error { return m.RestoreSnapshot(ctx, snap) })
		}
	}
	return devices.ErrNotFound
}

func (m *Manager) begin(ctx context.Context, kind WorkKind, f func(context.Context) error) error {
	r, err := m.row(ctx)
	if err != nil {
		return err
	}
	if r.Maintenance != "" {
		return devices.ErrState
	}
	release, err := m.claim(kind)
	if err != nil {
		return err
	}
	m.jobs.Go(func() {
		defer release()
		finished := false
		err := m.pause(m.life, func() error {
			err := f(m.life)
			finished = err == nil
			return err
		})
		end := PhoneWorkEnd{Kind: kind, Ended: m.now().UTC()}
		if !finished {
			end.Error = "failed"
		}
		if err != nil {
			m.log.Warn("work on the phone failed", "device", PhoneID, "kind", kind, "err", err)
		}
		m.mu.Lock()
		m.lastWork = &end
		m.mu.Unlock()
	})
	return nil
}

func (m *Manager) pause(ctx context.Context, f func() error) error {
	if err := m.halt(ctx); err != nil {
		return errors.Join(err, m.powerWanted(context.WithoutCancel(ctx)))
	}
	return errors.Join(f(), m.powerWanted(context.WithoutCancel(ctx)))
}

// endJobs stops the work of the background and waits a little; what is left is finished by the next server.
func (m *Manager) endJobs() {
	m.stopJobs()
	done := make(chan struct{})
	go func() { m.jobs.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(closeWait):
		m.log.Warn("the phone's maintenance goes on after the next start", "device", PhoneID)
	}
}
