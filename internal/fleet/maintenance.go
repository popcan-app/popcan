package fleet

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	choreCopy     = "copy"
	choreRestore  = "restore"
	choreUpdate   = "update"
	choreRollback = "rollback"

	choreTries = 3
)

// chore is work of Popcan's own on the phone's data or image. It stands in the phone's row while it runs, so that a
// server that ended in the middle finishes it.
type chore struct {
	Kind     string   `json:"kind"`
	Snapshot string   `json:"snapshot,omitempty"`
	Image    string   `json:"image,omitempty"`
	Size     int64    `json:"size,omitempty"`
	Known    []string `json:"known,omitempty"`
	Tries    int      `json:"tries,omitempty"`
}

func (m *Manager) idle(r db.Device) bool {
	_, busy := m.updating.Load(PhoneID)
	return !busy && r.Maintenance == ""
}

func (m *Manager) write(ctx context.Context, c chore) error {
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return m.q.SetDeviceMaintenance(ctx, db.SetDeviceMaintenanceParams{Maintenance: string(b), ID: PhoneID})
}

// note records a chore unless the last one still waits to be finished.
func (m *Manager) note(ctx context.Context, c chore) error {
	r, err := m.row(ctx)
	if err != nil {
		return err
	}
	if r.Maintenance != "" {
		return devices.ErrState
	}
	return m.write(ctx, c)
}

func (m *Manager) forget(ctx context.Context) {
	if err := m.q.SetDeviceMaintenance(ctx, db.SetDeviceMaintenanceParams{ID: PhoneID}); err != nil {
		m.log.Warn("the end of the phone's maintenance is not stored", "device", PhoneID)
	}
}

// Paused runs f while the phone is off, and turns it on again if the owner still wants it on then.
func (m *Manager) Paused(ctx context.Context, kind WorkKind, f func() error) error {
	if _, err := m.row(ctx); err != nil {
		return err
	}
	release, err := m.claim(kind)
	if err != nil {
		return err
	}
	defer release()
	return m.pause(ctx, f)
}

func (m *Manager) halt(ctx context.Context) error {
	defer m.lock(PhoneID)()
	m.drop(PhoneID)
	if err := m.p.Stop(ctx, PhoneID); err != nil && !errors.Is(err, devices.ErrNotFound) {
		return err
	}
	m.refresh(ctx, PhoneID)
	return nil
}

func (m *Manager) power(ctx context.Context) error {
	defer m.lock(PhoneID)()
	r, err := m.row(ctx)
	if err != nil {
		return err
	}
	if err := m.ensureContainer(ctx); err != nil {
		return err
	}
	m.fresh()
	if err := m.turnOn(ctx, r); err != nil {
		return err
	}
	m.refresh(ctx, PhoneID)
	return nil
}

func (m *Manager) powerWanted(ctx context.Context) error {
	r, err := m.row(ctx)
	if err != nil {
		return err
	}
	if r.State != desiredRunning || r.Maintenance != "" {
		return nil
	}
	return m.power(ctx)
}

// turnOn starts the container with the token of the phone's row, whatever the container had before.
func (m *Manager) turnOn(ctx context.Context, r db.Device) error {
	if w, ok := m.p.(devices.TokenWriter); ok {
		if err := w.WriteToken(ctx, PhoneID, r.SidecarToken); err != nil {
			m.log.Warn("the token of the phone's sidecar is not written", "device", PhoneID)
		}
	}
	return m.started(m.p.Start(ctx, PhoneID))
}

func (m *Manager) started(err error) error {
	m.mu.Lock()
	m.startErr = err
	if err == nil {
		m.up = m.now()
	}
	m.mu.Unlock()
	return err
}

func (m *Manager) copyData(ctx context.Context, name string) (devices.Snapshot, error) {
	m.job.Lock()
	defer m.job.Unlock()
	list, err := m.p.ListSnapshots(ctx, PhoneID)
	if err != nil {
		return devices.Snapshot{}, err
	}
	c := chore{Kind: choreCopy}
	for _, s := range list {
		c.Known = append(c.Known, s.ID)
	}
	if err := m.note(ctx, c); err != nil {
		return devices.Snapshot{}, err
	}
	defer m.forget(context.WithoutCancel(ctx))
	r, err := m.known(ctx)
	if err != nil {
		return devices.Snapshot{}, err
	}
	return m.p.CreateSnapshot(ctx, PhoneID, name, peerOf(r))
}

func (m *Manager) putBack(ctx context.Context, snap string) error {
	ctx = context.WithoutCancel(ctx)
	m.job.Lock()
	defer m.job.Unlock()
	if err := m.note(ctx, chore{Kind: choreRestore, Snapshot: snap}); err != nil {
		return err
	}
	defer m.forget(ctx)
	return m.restoreData(ctx, snap)
}

// settle keeps the new image if the phone comes up on it and goes back to the old image and data if not.
func (m *Manager) settle(ctx context.Context, u devices.ImageUpdater, c chore, health time.Duration) error {
	bg := context.WithoutCancel(ctx)
	if m.healthy(ctx, health) {
		m.log.Info("device image updated", "device", PhoneID)
		m.tidyAfterUpdate(bg, c.Image, c.Snapshot)
		m.forget(bg)
		r, err := m.row(bg)
		if err != nil || r.State == desiredRunning {
			return err
		}
		return m.halt(bg)
	}
	if err := ctx.Err(); err != nil {
		m.resumed.Store(false)
		return err
	}
	c.Kind = choreRollback
	if err := m.write(bg, c); err != nil {
		m.log.Warn("the rollback of the phone's image is not stored", "device", PhoneID)
	}
	if err := m.rollback(bg, u, c); err != nil {
		m.resumed.Store(false)
		return err
	}
	m.forget(bg)
	if err := m.powerWanted(bg); err != nil {
		m.log.Warn("the phone did not start after the rollback", "device", PhoneID)
	}
	return ErrUpdateFailed
}

func (m *Manager) rollback(ctx context.Context, u devices.ImageUpdater, c chore) error {
	if err := m.halt(ctx); err != nil {
		return err
	}
	if err := m.restoreData(ctx, c.Snapshot); err != nil {
		m.log.Error("image rollback could not restore data", "device", PhoneID)
		return err
	}
	if _, err := u.UpdateImage(ctx, PhoneID, c.Image); err != nil {
		m.log.Error("image rollback could not restore the image", "device", PhoneID)
		return err
	}
	m.log.Warn("device image update rolled back", "device", PhoneID)
	return nil
}

// finishLater takes up the chore a server that ended left behind, with a growing delay between its tries.
func (m *Manager) finishLater(ctx context.Context, r db.Device) {
	now := m.now()
	m.mu.Lock()
	due := m.finished.due(now)
	m.mu.Unlock()
	if r.Maintenance == "" || !due {
		return
	}
	kind := WorkUpdate
	switch c, ok := leftover(r); {
	case ok && (c.Kind == choreCopy || c.Kind == choreRestore):
		kind = WorkKind(c.Kind)
	case ok:
		m.madeFor(devices.Snapshot{ID: c.Snapshot, Size: c.Size})
	}
	release, err := m.claim(kind)
	if err != nil {
		return
	}
	if !m.job.TryLock() {
		release()
		return
	}
	m.mu.Lock()
	m.finished = revival{tries: m.finished.tries + 1, last: now}
	m.mu.Unlock()
	m.reviving.Go(func() {
		err := m.finish(ctx)
		m.job.Unlock()
		release()
		if kind == WorkUpdate {
			m.updated(ctx)
		}
		if err != nil {
			m.log.Warn("the phone's maintenance is not finished", "device", PhoneID)
			return
		}
		m.mu.Lock()
		m.finished = revival{}
		m.mu.Unlock()
		m.resume(ctx)
	})
}

func leftover(r db.Device) (chore, bool) {
	var c chore
	err := json.Unmarshal([]byte(r.Maintenance), &c)
	return c, err == nil
}

func (m *Manager) finish(ctx context.Context) error {
	r, err := m.row(ctx)
	if err != nil || r.Maintenance == "" {
		return err
	}
	c, ok := leftover(r)
	if !ok || c.Tries >= choreTries {
		m.log.Error("the phone's maintenance is given up", "device", PhoneID, "kind", c.Kind)
		m.forget(ctx)
		return nil
	}
	c.Tries++
	if err := m.write(ctx, c); err != nil {
		return err
	}
	m.log.Info("finishing the phone's maintenance", "device", PhoneID, "kind", c.Kind)
	if err := m.ensureContainer(ctx); err != nil {
		return err
	}
	err = m.carryOn(ctx, c)
	if err != nil && !errors.Is(err, devices.ErrNotFound) && !errors.Is(err, ErrUpdateFailed) {
		return err
	}
	m.forget(ctx)
	return nil
}

func (m *Manager) carryOn(ctx context.Context, c chore) error {
	u, _ := m.p.(devices.ImageUpdater)
	switch {
	case c.Kind == choreCopy:
		return m.dropUnknown(ctx, c.Known)
	case c.Kind == choreRestore:
		if err := m.halt(ctx); err != nil {
			return err
		}
		return m.restoreData(ctx, c.Snapshot)
	case c.Kind == choreRollback && u != nil:
		return m.rollback(ctx, u, c)
	case c.Kind == choreUpdate && u != nil:
		d, err := m.p.Get(ctx, PhoneID)
		if err != nil {
			return err
		}
		if d.ImageID == c.Image {
			return m.p.DeleteSnapshot(ctx, PhoneID, c.Snapshot)
		}
		return m.settle(ctx, u, c, 0)
	}
	return nil
}

func (m *Manager) dropUnknown(ctx context.Context, known []string) error {
	list, err := m.p.ListSnapshots(ctx, PhoneID)
	if err != nil {
		return err
	}
	for _, s := range list {
		if !slices.Contains(known, s.ID) {
			if err := m.p.DeleteSnapshot(ctx, PhoneID, s.ID); err != nil {
				return err
			}
		}
	}
	return nil
}
