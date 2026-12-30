package fleet

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	choreCopy     = "copy"
	choreRestore  = "restore"
	choreUpdate   = "update"
	choreRollback = "rollback"

	choreTries = 3
	// leaveWait is longer than the engine gives the phone to stop.
	leaveWait = time.Minute
)

// ErrGivenUp says that work a server left behind did not end in several tries.
var ErrGivenUp = errors.New("fleet: the work was given up after several tries")

// ErrComing is an ErrState: this phone would begin empty, and the one of another server is to take its place.
var ErrComing = fmt.Errorf("%w: the phone of the other server is not here yet", devices.ErrState)

// ErrHalf says that a copy was put back in part. The phone stays off and Popcan tries again, a few times by itself.
var ErrHalf = errors.New("fleet: the phone's data is not whole")

// chore is work of Popcan's own on the phone's data or image. It stands in the phone's row while it runs, so that a
// server that ended in the middle finishes it.
type chore struct {
	Kind     string   `json:"kind"`
	Snapshot string   `json:"snapshot,omitempty"`
	Image    string   `json:"image,omitempty"`
	Size     int64    `json:"size,omitempty"`
	Known    []string `json:"known,omitempty"`
	Tries    int      `json:"tries,omitempty"`
	// Half says that the data was touched and is not whole. The phone does not start before a copy is back.
	Half bool `json:"half,omitempty"`
	// Held says that nobody goes on with it but the owner, with another restore.
	Held bool `json:"held,omitempty"`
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
	if err := m.q.SetDeviceMaintenance(ctx, db.SetDeviceMaintenanceParams{Maintenance: string(b), ID: PhoneID}); err != nil {
		return err
	}
	m.secure(ctx)
	return nil
}

func (m *Manager) secure(ctx context.Context) {
	if err := m.flush(ctx); err != nil {
		m.log.Warn("the phone's maintenance may be forgotten after a power cut", "device", PhoneID)
	}
}

// note records a chore unless the last one still waits to be finished.
func (m *Manager) note(ctx context.Context, c chore) error {
	r, err := m.row(ctx)
	if err != nil {
		return err
	}
	if last, _ := leftover(r); r.Maintenance != "" && (!last.Held || c.Kind != choreRestore) {
		return devices.ErrState
	}
	return m.write(ctx, c)
}

func (m *Manager) forget(ctx context.Context) {
	if err := m.q.SetDeviceMaintenance(ctx, db.SetDeviceMaintenanceParams{ID: PhoneID}); err != nil {
		m.log.Warn("the end of the phone's maintenance is not stored", "device", PhoneID)
		return
	}
	m.secure(ctx)
}

// conclude tells how a chore ended and forgets it after that, so that a server that ends in between tells it again.
func (m *Manager) conclude(ctx context.Context, c chore, err error) {
	switch c.Kind {
	case choreRestore:
		m.restored(ctx, c.Snapshot, err)
	case choreUpdate, choreRollback:
		m.tellCopy(ctx, c)
		if c.Kind == choreRollback && err == nil {
			m.swapped(false)
		}
	}
	m.forget(ctx)
}

func (m *Manager) swapped(ok bool) {
	if m.onSwap != nil {
		m.onSwap(ok)
	}
}

func (m *Manager) tellCopy(ctx context.Context, c chore) {
	snaps, err := m.p.ListSnapshots(ctx, PhoneID)
	if err != nil {
		return
	}
	for _, s := range snaps {
		if s.ID == c.Snapshot {
			s.Size = max(s.Size, c.Size)
			m.copied(ctx, s)
		}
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
	return m.haltLocked(ctx)
}

func (m *Manager) haltLocked(ctx context.Context) error {
	m.drop(PhoneID)
	if err := m.told(m.stop(ctx)); err != nil && !errors.Is(err, devices.ErrNotFound) {
		if waits(err) {
			m.resumed.Store(false)
		}
		return err
	}
	m.refresh(ctx, PhoneID)
	return nil
}

func (m *Manager) power(ctx context.Context) error {
	return m.powerIf(ctx, func(db.Device) bool { return true })
}

// powerIf asks under the lock of the phone, so that a stop by the owner comes before or after it.
func (m *Manager) powerIf(ctx context.Context, wanted func(db.Device) bool) error {
	defer m.lock(PhoneID)()
	r, err := m.row(ctx)
	if err != nil || !wanted(r) {
		return err
	}
	err = m.ensureContainer(ctx)
	if err == nil {
		m.fresh()
		err = m.turnOn(ctx, r)
	}
	if err != nil {
		if waits(err) {
			m.resumed.Store(false)
		}
		return err
	}
	m.refresh(ctx, PhoneID)
	return nil
}

func (m *Manager) powerWanted(ctx context.Context) error {
	return m.powerIf(ctx, func(r db.Device) bool { return r.State == desiredRunning && r.Maintenance == "" })
}

// turnOn starts the container with the token of the phone's row, whatever the container had before.
func (m *Manager) turnOn(ctx context.Context, r db.Device) error {
	if w, ok := m.p.(devices.TokenWriter); ok {
		if err := w.WriteToken(ctx, PhoneID, r.SidecarToken); err != nil {
			m.log.Warn("the token of the phone's sidecar is not written", "device", PhoneID)
		}
	}
	err := m.started(m.p.Start(ctx, PhoneID))
	m.mu.Lock()
	defer m.mu.Unlock()
	switch {
	case !errors.Is(err, devices.ErrState):
		m.leaving = time.Time{}
	case m.leaving.IsZero():
		m.leaving = m.now()
	}
	if m.isLeaving() {
		m.startErr = nil
	}
	return err
}

func (m *Manager) started(err error) error {
	if waits(m.told(err)) {
		return err
	}
	m.mu.Lock()
	m.startErr = err
	if err == nil {
		m.up = m.now()
	}
	m.mu.Unlock()
	return err
}

// goingDown says that the phone cannot be started yet because its last stop is not over, which is no fault.
func (m *Manager) goingDown() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.isLeaving()
}

// isLeaving is goingDown for a caller that holds m.mu.
func (m *Manager) isLeaving() bool {
	return !m.leaving.IsZero() && m.now().Sub(m.leaving) < leaveWait
}

// copyData makes a copy. For an update of the image, was is the image to go back to, and the update takes the place of
// the copy in the phone's row at once.
func (m *Manager) copyData(ctx context.Context, name, was string) (devices.Snapshot, error) {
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
	bg := context.WithoutCancel(ctx)
	r, err := m.known(ctx)
	var s devices.Snapshot
	if err == nil {
		s, err = m.p.CreateSnapshot(ctx, PhoneID, name, peerOf(r))
		if uncertain(m.told(err)) {
			return s, err
		}
	}
	if err != nil || was == "" {
		m.forget(bg)
		return s, err
	}
	if err := m.write(bg, chore{Kind: choreUpdate, Snapshot: s.ID, Size: s.Size, Image: was}); err != nil {
		_ = m.p.DeleteSnapshot(bg, PhoneID, s.ID)
		m.forget(bg)
		return devices.Snapshot{}, err
	}
	return s, nil
}

// haltUnwanted turns the phone off when the owner stopped it during an update, whose Stop leaves that to the update.
func (m *Manager) haltUnwanted(ctx context.Context) error {
	defer m.lock(PhoneID)()
	r, err := m.row(ctx)
	if err != nil || r.State == desiredRunning {
		return err
	}
	return m.haltLocked(ctx)
}

// settle keeps the new image if the phone comes up on it and goes back to the old image and data if not.
func (m *Manager) settle(ctx context.Context, u devices.ImageUpdater, c chore, health time.Duration) error {
	bg := context.WithoutCancel(ctx)
	err := m.healthy(ctx, health)
	if err == nil {
		m.log.Info("device image updated", "device", PhoneID)
		m.forgetOrder()
		m.tidyAfterUpdate(bg, c.Image, c.Snapshot)
		m.swapped(true)
		m.conclude(bg, c, nil)
		return m.haltUnwanted(bg)
	}
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	cut := errors.Is(err, errUnsure) || errors.Is(err, wire.ErrUnknown)
	if ctx.Err() != nil || waits(err) && !cut || cut && c.Tries < choreTries {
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
	m.conclude(bg, c, nil)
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
	if c, ok := leftover(r); ok && c.Held {
		return
	} else if ok && (c.Kind == choreCopy || c.Kind == choreRestore) {
		kind = WorkKind(c.Kind)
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
		if waits(err) && !errors.Is(err, wire.ErrUnknown) {
			m.mu.Lock()
			m.finished = revival{}
			m.mu.Unlock()
			return
		}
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
		defer m.lock(PhoneID)()
		m.resumeLocked(ctx)
	})
}

func leftover(r db.Device) (chore, bool) {
	var c chore
	err := json.Unmarshal([]byte(r.Maintenance), &c)
	return c, err == nil
}

// hold leaves a phone whose data is not whole off until the owner puts another copy back.
func (m *Manager) hold(ctx context.Context, c chore, why error) error {
	m.restored(ctx, c.Snapshot, errors.Join(ErrHalf, why))
	c.Held = true
	return m.write(ctx, c)
}

func (m *Manager) finish(ctx context.Context) error {
	r, err := m.row(ctx)
	if err != nil || r.Maintenance == "" {
		return err
	}
	c, ok := leftover(r)
	if c.Held {
		return nil
	}
	if c.Half && c.Tries >= choreTries {
		m.log.Error("the phone's data is not whole and it stays off until a copy is back", "device", PhoneID)
		return m.hold(ctx, c, ErrGivenUp)
	}
	if !ok || c.Tries >= choreTries {
		m.log.Error("the phone's maintenance is given up", "device", PhoneID, "kind", c.Kind)
		m.conclude(ctx, c, ErrGivenUp)
		m.forgetOrder()
		return nil
	}
	// An engine that does not answer yet, as after a boot of the host, is no try.
	if _, err := m.look(ctx); err != nil && !errors.Is(err, devices.ErrNotFound) {
		return err
	}
	c.Tries++
	if err := m.write(ctx, c); err != nil {
		return err
	}
	m.log.Info("finishing the phone's maintenance", "device", PhoneID, "kind", c.Kind)
	if err := m.ensureContainer(ctx); err != nil {
		m.untry(ctx, err)
		return err
	}
	err = m.carryOn(ctx, c)
	if waits(m.told(err)) {
		m.untry(ctx, err)
		return err
	}
	if errors.Is(err, ErrHalf) {
		// An update that went back meanwhile stands in the row as a rollback.
		if r, rerr := m.row(context.WithoutCancel(ctx)); rerr == nil {
			if now, ok := leftover(r); ok {
				c.Kind = now.Kind
			}
		}
		c.Half = true
		return errors.Join(err, m.write(context.WithoutCancel(ctx), c))
	}
	if c.Half && errors.Is(err, devices.ErrNotFound) {
		return m.hold(ctx, c, err)
	}
	if err != nil && !errors.Is(err, devices.ErrNotFound) && !errors.Is(err, ErrUpdateFailed) {
		return err
	}
	if c.Kind == choreRollback || errors.Is(err, ErrUpdateFailed) {
		m.forgetOrder()
	}
	if r, rerr := m.row(ctx); rerr == nil && r.Maintenance == "" {
		return nil
	}
	m.conclude(ctx, c, err)
	return nil
}

// untry takes back a try that a machine which was away or refused cut short.
func (m *Manager) untry(ctx context.Context, err error) {
	if !waits(err) || errors.Is(err, wire.ErrUnknown) {
		return
	}
	r, err := m.row(ctx)
	if err != nil {
		return
	}
	if c, ok := leftover(r); ok && c.Tries > 0 {
		c.Tries--
		if err := m.write(ctx, c); err != nil {
			m.log.Warn("a try that was cut short counts", "device", PhoneID)
		}
	}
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
