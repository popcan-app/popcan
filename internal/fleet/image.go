package fleet

import (
	"context"
	"errors"
	"strings"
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

// UpdateImage is the owner's update. It stands in Options.Orders until it ended, so that the next server takes it up when
// this one ends first.
func (m *Manager) UpdateImage(ctx context.Context, health time.Duration) (ImageUpdate, error) {
	if !m.ordering.CompareAndSwap(false, true) {
		return ImageUpdate{}, devices.ErrState
	}
	defer m.ordering.Store(false)
	m.owed.Store(0)
	m.order(1)
	out, err := m.updateImage(ctx, health)
	if err == nil || errors.Is(err, ErrUpdateFailed) || !m.ending.Load() {
		m.forgetOrder()
	}
	return out, err
}

// updateImage downloads the configured image beside the phone. Only when that is another one than the phone's, the phone
// stops, is copied and starts on it. Who stops or starts the phone during the download is not held up.
func (m *Manager) updateImage(ctx context.Context, health time.Duration) (ImageUpdate, error) {
	u, ok := m.p.(devices.ImageUpdater)
	if !ok {
		return ImageUpdate{}, ErrUnsupported
	}
	if err := m.Room(ctx); err != nil {
		return ImageUpdate{}, err
	}
	r, err := m.row(ctx)
	if err != nil {
		return ImageUpdate{}, err
	}
	if !m.idle(r) || m.downloading() {
		return ImageUpdate{}, devices.ErrState
	}
	if err := m.makePhone(ctx); err != nil {
		return ImageUpdate{}, err
	}
	ch, err := m.renew(ctx, u)
	if err != nil || !ch.Changed {
		return ImageUpdate{From: ch.From, To: ch.To}, err
	}
	return m.InstallImage(ctx, ch.To, health)
}

// InstallImage puts the phone on the image that ImagePending or UpdateImage downloaded, and asks no network. A phone
// that runs on it already is left alone.
func (m *Manager) InstallImage(ctx context.Context, image string, health time.Duration) (ImageUpdate, error) {
	u, ok := m.p.(devices.ImageUpdater)
	if !ok {
		return ImageUpdate{}, ErrUnsupported
	}
	if err := m.Room(ctx); err != nil {
		return ImageUpdate{}, err
	}
	var snap devices.Snapshot
	defer func() {
		if snap.ID != "" {
			m.updated(context.WithoutCancel(ctx))
		}
	}()
	release, err := m.claim(WorkUpdate)
	if err != nil {
		return ImageUpdate{}, err
	}
	defer release()
	d, err := m.p.Get(ctx, PhoneID)
	if err != nil || sameImage(d.ImageID, image) {
		return ImageUpdate{From: d.ImageID, To: image}, err
	}
	if err := m.halt(ctx); err != nil {
		return ImageUpdate{}, err
	}
	bg := context.WithoutCancel(ctx)
	snap, err = m.copyData(ctx, updateSnapshotName, d.ImageID)
	if err != nil {
		_ = m.powerWanted(bg)
		return ImageUpdate{}, err
	}
	m.job.Lock()
	defer m.job.Unlock()
	giveUp := func(err error) error {
		_ = m.p.DeleteSnapshot(bg, PhoneID, snap.ID)
		m.forget(bg)
		_ = m.powerWanted(bg)
		return err
	}
	c := chore{Kind: choreUpdate, Snapshot: snap.ID, Size: snap.Size, Image: d.ImageID}
	ch, err := u.UpdateImage(ctx, PhoneID, "")
	if err != nil {
		return ImageUpdate{}, giveUp(err)
	}
	out := ImageUpdate{From: ch.From, To: ch.To, Changed: ch.Changed, Snapshot: snap.ID}
	if !ch.Changed {
		out.Snapshot = ""
		return out, giveUp(nil)
	}
	err = m.settle(ctx, u, c, health)
	out.RolledBack = errors.Is(err, ErrUpdateFailed)
	return out, err
}

func sameImage(a, b string) bool {
	return strings.TrimPrefix(a, "sha256:") == strings.TrimPrefix(b, "sha256:")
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
		if s.Name == updateSnapshotName && s.ID != keep && !m.keeps(ctx, s.ID) {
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

func (m *Manager) makePhone(ctx context.Context) error {
	defer m.lock(PhoneID)()
	return m.ensureContainer(ctx)
}

// ImagePending downloads the configured image and says whether it is another one than the phone's, for InstallImage. It stops nothing.
func (m *Manager) ImagePending(ctx context.Context) (devices.ImageChange, error) {
	u, ok := m.p.(devices.ImageUpdater)
	if !ok {
		return devices.ImageChange{}, ErrUnsupported
	}
	if _, err := m.row(ctx); err != nil {
		return devices.ImageChange{}, err
	}
	ch, err := m.renew(ctx, u)
	if errors.Is(err, devices.ErrNotFound) {
		return devices.ImageChange{}, nil
	}
	return ch, err
}

func (m *Manager) healthy(ctx context.Context, wait time.Duration) bool {
	ctx, cancel := context.WithTimeout(ctx, readyWait(wait))
	defer cancel()
	return m.power(ctx) == nil && m.awaitReady(ctx) == nil
}

func readyWait(wait time.Duration) time.Duration {
	if wait <= 0 {
		return 3 * time.Minute
	}
	return wait
}

// WaitReady waits until the phone answers. It starts nothing: a phone that is wanted on comes back by itself, and one
// the owner turned off is ErrOff.
func (m *Manager) WaitReady(ctx context.Context, wait time.Duration) error {
	if m.Off(ctx) {
		return ErrOff
	}
	ctx, cancel := context.WithTimeout(ctx, readyWait(wait))
	defer cancel()
	return m.awaitReady(ctx)
}

func (m *Manager) awaitReady(ctx context.Context) error {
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
