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

func (m *Manager) UpdateImage(ctx context.Context, health time.Duration) (ImageUpdate, error) {
	u, ok := m.p.(devices.ImageUpdater)
	if !ok {
		return ImageUpdate{}, ErrUnsupported
	}
	if _, busy := m.updating.LoadOrStore(PhoneID, struct{}{}); busy {
		return ImageUpdate{}, devices.ErrState
	}
	defer m.updating.Delete(PhoneID)
	defer m.Hold()()
	d, err := m.Get(ctx)
	if err != nil {
		return ImageUpdate{}, err
	}
	wasRunning := d.State == devices.Running || d.State == devices.Starting || d.Desired == desiredRunning
	if err := m.Stop(ctx); err != nil {
		return ImageUpdate{}, err
	}
	resume := func() {
		if wasRunning {
			_ = m.Start(context.WithoutCancel(ctx))
		}
	}
	r, err := m.row(ctx)
	if err != nil {
		return ImageUpdate{}, err
	}
	if err := m.ensureContainer(ctx, r); err != nil {
		resume()
		return ImageUpdate{}, err
	}
	snap, err := m.p.CreateSnapshot(ctx, PhoneID, updateSnapshotName)
	if err != nil {
		resume()
		return ImageUpdate{}, err
	}
	ch, err := u.UpdateImage(ctx, PhoneID, "")
	if err != nil {
		_ = m.p.DeleteSnapshot(context.WithoutCancel(ctx), PhoneID, snap.ID)
		resume()
		return ImageUpdate{}, err
	}
	out := ImageUpdate{From: ch.From, To: ch.To, Changed: ch.Changed, Snapshot: snap.ID}
	if !ch.Changed {
		_ = m.p.DeleteSnapshot(context.WithoutCancel(ctx), PhoneID, snap.ID)
		out.Snapshot = ""
		resume()
		return out, nil
	}
	if m.healthy(ctx, health) {
		m.log.Info("device image updated", "device", PhoneID)
		m.tidyAfterUpdate(context.WithoutCancel(ctx), ch.From, snap.ID)
		if !wasRunning {
			return out, m.Stop(ctx)
		}
		return out, nil
	}
	bg := context.WithoutCancel(ctx)
	_ = m.Stop(bg)
	if err := m.p.RestoreSnapshot(bg, PhoneID, snap.ID); err != nil {
		m.log.Error("image rollback could not restore data", "device", PhoneID)
		return out, err
	}
	if _, err := u.UpdateImage(bg, PhoneID, ch.From); err != nil {
		m.log.Error("image rollback could not restore the image", "device", PhoneID)
		return out, err
	}
	resume()
	m.log.Warn("device image update rolled back", "device", PhoneID)
	out.RolledBack = true
	return out, ErrUpdateFailed
}

func (m *Manager) tidyAfterUpdate(ctx context.Context, oldImage, keep string) {
	if r, ok := m.p.(devices.ImageRemover); ok && oldImage != "" {
		if err := r.RemoveImage(ctx, oldImage); err != nil {
			m.log.Info("old device image kept", "device", PhoneID, "reason", errorKind(err))
		}
	}
	snaps, err := m.p.ListSnapshots(ctx, PhoneID)
	if err != nil {
		return
	}
	for _, s := range snaps {
		if s.Name == updateSnapshotName && s.ID != keep {
			_ = m.p.DeleteSnapshot(ctx, PhoneID, s.ID)
		}
	}
}

func errorKind(err error) string {
	if errors.Is(err, devices.ErrState) {
		return "in use"
	}
	return "unavailable"
}

// ImagePending fetches the configured image and says whether UpdateImage would change the phone. It stops nothing.
func (m *Manager) ImagePending(ctx context.Context) (bool, error) {
	u, ok := m.p.(devices.ImageUpdater)
	if !ok {
		return false, ErrUnsupported
	}
	if _, err := m.row(ctx); err != nil {
		return false, err
	}
	ch, err := u.PullImage(ctx, PhoneID)
	if errors.Is(err, devices.ErrNotFound) {
		return false, nil
	}
	return ch.Changed, err
}

func (m *Manager) healthy(ctx context.Context, wait time.Duration) bool {
	return m.StartReady(ctx, wait) == nil
}

func (m *Manager) StartReady(ctx context.Context, wait time.Duration) error {
	if wait <= 0 {
		wait = 3 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	if err := m.Start(ctx); err != nil {
		return err
	}
	t := time.NewTicker(healthPoll)
	defer t.Stop()
	for {
		m.refresh(ctx, PhoneID)
		if m.ready(PhoneID) {
			return nil
		}
		select {
		case <-ctx.Done():
			return ErrNotRunning
		case <-t.C:
		}
	}
}

func (m *Manager) DataUsage(ctx context.Context) (int64, error) {
	if _, err := m.row(ctx); err != nil {
		return 0, err
	}
	r, ok := m.p.(devices.StorageReader)
	if !ok {
		return 0, ErrUnsupported
	}
	return r.DataUsage(ctx, PhoneID)
}

func (m *Manager) DiskUsage(ctx context.Context) (devices.DiskUsage, error) {
	r, ok := m.p.(devices.DiskReader)
	if !ok {
		return devices.DiskUsage{}, ErrUnsupported
	}
	return r.DiskUsage(ctx, PhoneID)
}
