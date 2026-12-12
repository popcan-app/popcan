package fleet

import (
	"context"
	"errors"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
)

var (
	ErrUnsupported  = errors.New("fleet: the devices provider cannot do this")
	ErrUpdateFailed = errors.New("fleet: the new image did not become healthy and was rolled back")
)

const (
	updateSnapshotName = "Before image update"
	healthPoll         = 250 * time.Millisecond
)

type ImageUpdate struct {
	From       string `json:"from"`
	To         string `json:"to"`
	Changed    bool   `json:"changed"`
	RolledBack bool   `json:"rolledBack"`
	Snapshot   string `json:"snapshot,omitempty"`
}

func (m *Manager) UpdateImage(ctx context.Context, id string, health time.Duration) (ImageUpdate, error) {
	u, ok := m.p.(devices.ImageUpdater)
	if !ok {
		return ImageUpdate{}, ErrUnsupported
	}
	if _, busy := m.updating.LoadOrStore(id, struct{}{}); busy {
		return ImageUpdate{}, devices.ErrState
	}
	defer m.updating.Delete(id)
	defer m.Hold(id)()
	d, err := m.Get(ctx, id)
	if err != nil {
		return ImageUpdate{}, err
	}
	wasRunning := d.State == devices.Running || d.State == devices.Starting || d.Desired == desiredRunning
	if err := m.Stop(ctx, id); err != nil {
		return ImageUpdate{}, err
	}
	resume := func() {
		if wasRunning {
			_ = m.Start(context.WithoutCancel(ctx), id)
		}
	}
	snap, err := m.p.CreateSnapshot(ctx, id, updateSnapshotName)
	if err != nil {
		resume()
		return ImageUpdate{}, err
	}
	ch, err := u.UpdateImage(ctx, id, "")
	if err != nil {
		_ = m.p.DeleteSnapshot(context.WithoutCancel(ctx), id, snap.ID)
		resume()
		return ImageUpdate{}, err
	}
	out := ImageUpdate{From: ch.From, To: ch.To, Changed: ch.Changed, Snapshot: snap.ID}
	if !ch.Changed {
		_ = m.p.DeleteSnapshot(context.WithoutCancel(ctx), id, snap.ID)
		out.Snapshot = ""
		resume()
		return out, nil
	}
	if m.healthy(ctx, id, health) {
		m.log.Info("device image updated", "device", id)
		if !wasRunning {
			return out, m.Stop(ctx, id)
		}
		return out, nil
	}
	bg := context.WithoutCancel(ctx)
	_ = m.Stop(bg, id)
	if err := m.p.RestoreSnapshot(bg, id, snap.ID); err != nil {
		m.log.Error("image rollback could not restore data", "device", id)
		return out, err
	}
	if _, err := u.UpdateImage(bg, id, ch.From); err != nil {
		m.log.Error("image rollback could not restore the image", "device", id)
		return out, err
	}
	resume()
	m.log.Warn("device image update rolled back", "device", id)
	out.RolledBack = true
	return out, ErrUpdateFailed
}

func (m *Manager) healthy(ctx context.Context, id string, wait time.Duration) bool {
	return m.StartReady(ctx, id, wait) == nil
}

// StartReady starts a device and waits until its events connection is up and the device
// reported ready, at most wait (3 minutes when not positive); then it returns ErrNotRunning.
func (m *Manager) StartReady(ctx context.Context, id string, wait time.Duration) error {
	if wait <= 0 {
		wait = 3 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	if err := m.Start(ctx, id); err != nil {
		return err
	}
	t := time.NewTicker(healthPoll)
	defer t.Stop()
	for {
		m.refresh(ctx, id)
		if m.ready(id) {
			return nil
		}
		select {
		case <-ctx.Done():
			return ErrNotRunning
		case <-t.C:
		}
	}
}

func (m *Manager) DataUsage(ctx context.Context, id string) (int64, error) {
	if _, err := m.row(ctx, id); err != nil {
		return 0, err
	}
	r, ok := m.p.(devices.StorageReader)
	if !ok {
		return 0, ErrUnsupported
	}
	return r.DataUsage(ctx, id)
}
