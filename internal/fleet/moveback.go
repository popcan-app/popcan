package fleet

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/phonefit"
	"github.com/popcan-app/popcan/internal/store/db"
)

// gone is a machine that was taken out while a move had to do with it.
type gone struct{ devices.Provider }

func (gone) Get(context.Context, string) (devices.Device, error) {
	return devices.Device{}, machines.ErrNotFound
}
func (gone) DataID(context.Context, string) (string, error) { return "", machines.ErrNotFound }
func (gone) Stop(context.Context, string) error             { return machines.ErrNotFound }
func (gone) Delete(context.Context, string) error           { return machines.ErrNotFound }

// undo leaves the phone where it was. The old side starts only after the other one said that its phone is off, or after
// the owner said that this machine is.
func (t *trip) undo(ctx context.Context) error {
	if t.checked != t.id {
		over, err := t.outdated(ctx)
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case err == nil && over:
			return nil
		case err == nil:
			t.checked = t.id
		case t.fresh && !t.d.Off && waits(err) && time.Since(t.began) < bootAsk:
			return nil
		}
	}
	silent := false
	if t.d.Tried {
		var err error
		if t.d.Off && !t.asked {
			err = t.ask(ctx, func(ctx context.Context) error {
				_, err := t.to.Get(ctx, PhoneID)
				return err
			})
			// A machine that answers may still run the phone, and to stop it can take longer than the question.
			t.d.Off = dark(err)
		}
		if silent = t.d.Off; !silent {
			err = t.ask(ctx, func(ctx context.Context) error {
				if err := t.to.Stop(ctx, PhoneID); err != nil {
					return err
				}
				return t.isOff(ctx, t.to)
			})
		}
		if ctx.Err() != nil || err != nil && !errors.Is(err, devices.ErrNotFound) && !silent {
			return errors.Join(ctx.Err(), t.rest(ctx, codeOff))
		}
	}
	t.d.Waits = ""
	if t.kind != machines.PhoneReclaims && t.d.Tried {
		if err := t.renumber(ctx); err != nil {
			return err
		}
	}
	if t.d.Made {
		if !silent {
			t.endCopy(ctx)
		}
		if err := t.discard(ctx, silent); err != nil {
			return err
		}
	}
	if silent {
		t.hush(ctx, t.d.To)
	}
	if t.d.Halted {
		t.letGo()
		if err := t.o.Fleet.powerWanted(ctx); err != nil {
			t.o.Fleet.resumed.Store(false)
			t.o.Fleet.wakeUp()
		}
	}
	if t.d.Made && silent {
		short, stop := context.WithTimeout(ctx, offAsk)
		t.endCopy(short)
		stop()
	}
	if t.d.Cross != "" && t.o.Swaps != nil && t.o.Fleet.Ready() {
		if err := t.o.Swaps.Clear(ctx, true); err != nil {
			t.o.Log.Warn("files of a move stay on the phone", "error", err)
		}
	}
	status := statusFailed
	if t.d.Made || t.d.Halted {
		status = statusBack
	}
	return t.end(ctx, t.id, status, t.d.Back)
}

func (t *trip) endCopy(ctx context.Context) {
	if t.o.Carry == nil {
		return
	}
	if err := t.o.Carry.End(ctx, t.job()); err != nil {
		t.o.Log.Warn("the containers of a copy of the phone stay for now", "error", err)
	}
}

// renumber gives the old side a placement above that of the trial, which no late order of it can pass.
func (t *trip) renumber(ctx context.Context) error {
	if t.d.From.Placement > t.d.To.Placement {
		return errors.Join(t.secure(), t.o.Ground.PhoneMoved(ctx))
	}
	err := t.o.Store.Tx(ctx, func(q *db.Queries) error {
		n, err := q.PhonePlacementNext(ctx, PhoneID)
		if err != nil {
			return err
		}
		moved, err := q.PhoneMove(ctx, db.PhoneMoveParams{Machine: t.d.From.Machine, Placement: n, ID: PhoneID, Was: t.d.From.Placement})
		if err != nil {
			return err
		}
		if moved != 1 {
			return moveFails{code: codeGone}
		}
		t.d.From.Placement = n
		_, err = q.ServerJobStep(ctx, db.ServerJobStepParams{Step: string(t.at), Data: t.d.encode(), ID: t.id})
		return err
	})
	if err == nil {
		err = t.secure()
	}
	if err != nil {
		return err
	}
	return t.o.Ground.PhoneMoved(ctx)
}

// discard deletes what the move made at the other side, or leaves it to watch when that machine does not answer or has
// copies of the phone beside it.
func (t *trip) discard(ctx context.Context, silent bool) error {
	has, err := "", wire.ErrAway
	if !silent {
		has, err = t.to.DataID(ctx, PhoneID)
	}
	if errors.Is(err, devices.ErrNotFound) || errors.Is(err, machines.ErrNotFound) {
		return nil
	}
	left := db.WayBackPutParams{
		Job: t.id, Thing: MoveThing, Kind: "move", Machine: t.d.To.Machine, Placement: t.d.To.Placement, LeftAt: t.o.Now().Unix(),
	}
	// The side that gave may have died meanwhile, and then this copy is all that is left.
	if here, herr := t.from.DataID(ctx, PhoneID); herr != nil || here != t.d.Data {
		if t.whole() {
			left.DeleteAt = t.o.Now().Add(moveKeeps).Unix()
		}
		return errors.Join(t.o.Store.Q.WayBackPut(ctx, left), t.secure())
	}
	copies := 0
	if err == nil && has == t.d.Data {
		made, merr := t.made(ctx)
		if merr == nil && !made {
			return nil
		}
		err = merr
	}
	if err == nil && has == t.d.Data {
		if copies, err = t.copies(ctx, t.to); err == nil && copies == 0 {
			err = t.to.Delete(ctx, PhoneID)
		}
	}
	if err == nil && copies == 0 || errors.Is(err, devices.ErrNotFound) || errors.Is(err, machines.ErrNotFound) {
		return nil
	}
	// A time of 0 is due at once and is no way back: the data there may be half a copy.
	return t.o.Store.Q.WayBackPut(ctx, left)
}

// made says that what lies at the other side is what this move made there, and nobody used it since.
func (t *trip) made(ctx context.Context) (bool, error) {
	mark, err := markOf(ctx, t.to)
	switch {
	case err != nil:
		return false, err
	case mark == devices.Mark{}:
		return !t.d.Based, nil
	case mark.Half && mark.Job != t.id:
		return t.knows(ctx, mark.Job)
	}
	return mark.Job == t.id && mark.Number == 0, nil
}

// whole says that the copy at the other side was compared, and that nothing changed half of it since.
func (t *trip) whole() bool {
	steps := machines.PhoneMoveSteps[t.kind]
	return t.at != machines.StepFit && slices.Index(steps, t.at) > slices.Index(steps, machines.StepCompare)
}

// checkLost never takes silence for "stopped": a machine that is only cut off still has the phone running.
func (t *trip) checkLost(ctx context.Context) error {
	r, err := t.o.Fleet.row(ctx)
	if err != nil {
		return err
	}
	if r.DataID != t.d.Data || t.d.Way == "" {
		return moveFails{code: codeGone}
	}
	err = t.ask(ctx, func(ctx context.Context) error {
		_, err := t.from.Get(ctx, PhoneID)
		return err
	})
	if errors.Is(err, machines.ErrNotFound) {
		// The owner removed it as lost, and Back asked whether it is off.
		return nil
	}
	if err == nil || errors.Is(err, devices.ErrNotFound) {
		return moveFails{code: codeReturned}
	}
	if t.d.Off = t.d.Off && dark(err); !t.d.Off {
		return moveWaits{codeOff}
	}
	t.asked = true
	return nil
}

// checkTaken never writes over the phone there: it is what no other machine has.
func (t *trip) checkTaken(ctx context.Context) error {
	r, err := t.o.Fleet.row(ctx)
	if err != nil {
		return err
	}
	if r.Maintenance != "" {
		return moveWaits{codeBusy}
	}
	has, err := t.to.DataID(ctx, PhoneID)
	if errors.Is(err, devices.ErrNotFound) || err == nil && (r.DataID != t.d.Data || has != t.d.Data || t.d.Way != "") {
		return moveFails{code: codeGone}
	}
	if err != nil {
		return err
	}
	return refuseHalf(ctx, t.to)
}

func (t *trip) prepareOld(ctx context.Context) error {
	has, err := t.to.DataID(ctx, PhoneID)
	if errors.Is(err, devices.ErrNotFound) || err == nil && has != t.d.Data {
		return moveFails{code: codeGone}
	}
	if err != nil {
		return err
	}
	if err := refuseHalf(ctx, t.to); err != nil {
		return err
	}
	if err := t.hold(); err != nil {
		return moveWaits{codeBusy}
	}
	t.d.Halted = true
	return t.save(ctx)
}

// copies counts those of the owner beside a phone, which go only with the owner's word.
func (m *Mover) copies(ctx context.Context, p devices.Provider) (int, error) {
	list, err := p.ListSnapshots(ctx, PhoneID)
	if errors.Is(err, devices.ErrNotFound) {
		return 0, nil
	}
	if err != nil {
		return -1, err
	}
	list = slices.DeleteFunc(list, func(s devices.Snapshot) bool {
		return (s.Name == updateSnapshotName || s.Name == savedSnapshotName) && !m.o.Fleet.keeps(ctx, s.ID)
	})
	return len(list), nil
}

// watch keeps phones off where this server does not have its phone, lists them, and deletes what a move left behind
// once its time is over and the phone in use is well.
func (m *Mover) watch(ctx context.Context) error {
	list, err := m.o.Ground.Targets(ctx)
	if err != nil {
		return err
	}
	r, err := m.o.Store.Q.GetDevice(ctx, PhoneID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	}
	ways, err := m.o.Store.Q.WaysBackOf(ctx, MoveThing)
	if err != nil {
		return err
	}
	others := []machines.PhoneOther{}
	for _, t := range list {
		key, err := m.o.Ground.KeyOf(ctx, t.Machine)
		if err != nil {
			return err
		}
		if t.Here {
			if err := m.at(ctx, key, r.Placement, func(p devices.Provider) error { return m.endLost(ctx, key, p) }); err != nil {
				m.o.Log.Warn("a copy of the phone that nobody knows stays for now", "error", err)
			}
			continue
		}
		i := slices.IndexFunc(ways, func(w db.WaysBack) bool { return w.Machine == key })
		if slices.ContainsFunc(t.Problems, func(p machines.Problem) bool {
			return slices.Contains([]machines.ProblemCode{machines.ProblemAway, machines.ProblemOutdated, machines.ProblemLeaving}, p.Code)
		}) {
			if at := m.other(t.Machine); at != nil {
				others = append(others, *at)
			}
			continue
		}
		var way *db.WaysBack
		if i >= 0 {
			way = &ways[i]
		}
		o, err := m.oversee(ctx, t.Machine, key, r, way)
		if err != nil {
			m.o.Log.Warn("a phone on a machine it is not placed on cannot be looked at", "machine", t.Machine, "error", err)
			if o == nil {
				o = m.other(t.Machine)
			}
		}
		if o != nil {
			others = append(others, *o)
		}
	}
	for _, w := range ways {
		if w.Machine == r.Machine {
			if _, err := m.o.Store.Q.WayBackDelete(ctx, w.Job); err != nil {
				return err
			}
		}
	}
	m.mu.Lock()
	m.others = others
	m.mu.Unlock()
	return m.free(ctx)
}

// free lets a new phone be made once nothing is left to go back to from a machine that was removed.
func (m *Mover) free(ctx context.Context) error {
	n, err := m.o.Store.Q.PhoneFree(ctx)
	if err != nil || n == 0 {
		return err
	}
	if err := m.secure(); err != nil {
		return err
	}
	return m.o.Ground.PhoneMoved(ctx)
}

func (m *Mover) other(machine string) *machines.PhoneOther {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, o := range m.others {
		if o.Machine == machine {
			return &o
		}
	}
	return nil
}

func (m *Mover) oversee(ctx context.Context, id, key string, r db.Device, way *db.WaysBack) (*machines.PhoneOther, error) {
	n := r.Placement
	if way != nil {
		n = way.Placement
	}
	var o *machines.PhoneOther
	err := m.at(ctx, key, n, func(p devices.Provider) error {
		var err error
		if o, err = m.inspect(ctx, id, p, r, way); err != nil {
			return err
		}
		return m.endLost(ctx, key, p)
	})
	return o, err
}

// at asks once more with the number the machine names, when this server forgot that it gave a higher one.
func (m *Mover) at(ctx context.Context, key string, n int64, do func(devices.Provider) error) error {
	for again := false; ; again = true {
		p, free, err := m.o.Ground.PhoneAt(ctx, key, n)
		if err != nil {
			return err
		}
		err = do(p)
		k := int64(0)
		if errors.Is(err, wire.ErrPlacement) && !again {
			k = m.named(ctx, p)
		}
		_ = free()
		if k <= 0 {
			return err
		}
		n = k
	}
}

func (m *Mover) inspect(ctx context.Context, id string, p devices.Provider, r db.Device, way *db.WaysBack) (*machines.PhoneOther, error) {
	data, err := p.DataID(ctx, PhoneID)
	if errors.Is(err, devices.ErrNotFound) {
		if way != nil {
			_, err = m.o.Store.Q.WayBackDelete(ctx, way.Job)
			return nil, err
		}
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	mark, herr := markOf(ctx, p)
	half := mark.Half
	if way != nil && herr == nil {
		mine, err := m.mayGo(ctx, mark, *way)
		if err != nil {
			return nil, err
		}
		if !mine {
			if _, err := m.o.Store.Q.WayBackDelete(ctx, way.Job); err != nil {
				return nil, err
			}
			way = nil
		}
	}
	o := &machines.PhoneOther{Machine: id, Copies: -1, Known: way != nil, Half: half, Same: herr == nil && !half && data != "" && data == r.DataID, State: string(devices.Stopped)}
	d, err := p.Get(ctx, PhoneID)
	if err != nil && !errors.Is(err, devices.ErrNotFound) {
		return o, err
	}
	if err == nil {
		o.State = string(d.State)
	}
	if err == nil && d.State != devices.Stopped && d.State != devices.Failed {
		if err := p.Stop(ctx, PhoneID); err != nil {
			return o, err
		}
		o.State = string(devices.Stopped)
	}
	if herr != nil {
		return nil, herr
	}
	if o.Same && mark.Number > r.Placement {
		if err := m.goOn(ctx, r, mark.Number); err != nil {
			return o, err
		}
	}
	if half && way != nil && way.DeleteAt > 0 {
		if _, err := m.o.Store.Q.WayBackKeep(ctx, db.WayBackKeepParams{Job: way.Job}); err != nil {
			return nil, err
		}
		way.DeleteAt = 0
	}
	if o.Copies, err = m.copies(ctx, p); err != nil {
		return o, err
	}
	if way == nil || o.Copies > 0 || !m.over(*way) || !m.settled(ctx, r) {
		return o, nil
	}
	if err := p.Delete(ctx, PhoneID); err != nil && !errors.Is(err, devices.ErrNotFound) {
		return o, err
	}
	_, err = m.o.Store.Q.WayBackDelete(ctx, way.Job)
	return nil, err
}

// mayGo says that what a way back leads to may be deleted without another word: half a copy of a move that is known, or
// a phone as it was left. One that was in use since is the owner's to decide on.
func (m *Mover) mayGo(ctx context.Context, mark devices.Mark, w db.WaysBack) (bool, error) {
	if mark.Half {
		return m.knows(ctx, mark.Job)
	}
	return mark.Number <= w.Placement && (w.DeleteAt > 0 || mark.Number == 0), nil
}

// over says that the week of an old side has been over for a while, by a clock nobody sets.
func (m *Mover) over(w db.WaysBack) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if w.DeleteAt > m.o.Now().Unix() {
		delete(m.due, w.Job)
		return false
	}
	since, ok := m.due[w.Job]
	if !ok {
		since = time.Now()
		m.due[w.Job] = since
	}
	return w.DeleteAt == 0 || time.Since(since) >= m.dueAfter
}

// settled says that the phone in use is well, or at least there while the owner has it off.
func (m *Mover) settled(ctx context.Context, r db.Device) bool {
	if r.Machine != "" {
		// A phone may still be heard for a moment after its machine was removed as lost.
		if _, err := m.o.Store.Q.MachineGet(ctx, r.Machine); err != nil {
			return false
		}
	}
	if r.State == desiredRunning {
		return m.o.Fleet.Ready()
	}
	if r.DataID == "" {
		return true
	}
	has, err := m.o.Fleet.p.DataID(ctx, PhoneID)
	if err != nil || has != r.DataID {
		return false
	}
	half, err := m.halfAt(ctx, r.Machine)
	return err == nil && !half
}

// Discard is the owner's word, which a phone nobody knows of needs before it goes.
func (m *Mover) Discard(ctx context.Context, machine string) error {
	key, err := m.o.Ground.KeyOf(ctx, machine)
	if err != nil {
		return err
	}
	if !m.turn.TryLock() {
		return machines.ErrState
	}
	defer m.turn.Unlock()
	j, _, err := m.running(ctx)
	if err != nil {
		return err
	}
	r, err := m.o.Fleet.row(ctx)
	if err != nil {
		return err
	}
	if j.ID != "" {
		return machines.ErrMoving
	}
	// Where the phone was deleted, an older one may be left.
	if r.Machine == key && r.DataID != "" {
		return machines.ErrState
	}
	m.learn(ctx, key)
	n := r.Placement
	if r.Machine != key {
		if n, err = m.o.Store.Q.PhonePlacementNext(ctx, PhoneID); err != nil {
			return err
		}
	}
	if err := m.secure(); err != nil {
		return err
	}
	p, free, err := m.o.Ground.PhoneAt(ctx, key, n)
	if err != nil {
		return err
	}
	defer func() { _ = free() }()
	// Stop names the new number there, and only an order with the number known there deletes.
	if err := p.Stop(ctx, PhoneID); err != nil && !errors.Is(err, devices.ErrNotFound) {
		return err
	}
	if err := p.Delete(ctx, PhoneID); err != nil && !errors.Is(err, devices.ErrNotFound) {
		return err
	}
	ways, err := m.o.Store.Q.WaysBackOf(ctx, MoveThing)
	if err != nil {
		return err
	}
	for _, w := range ways {
		if w.Machine == key {
			if _, err := m.o.Store.Q.WayBackDelete(ctx, w.Job); err != nil {
				return err
			}
		}
	}
	m.mu.Lock()
	m.others = slices.DeleteFunc(m.others, func(o machines.PhoneOther) bool { return o.Machine == machine })
	m.mu.Unlock()
	return errors.Join(m.free(ctx), m.secure())
}

// Apps looks at the data as it is now. It is empty for a machine with the same type of processor.
func (m *Mover) Apps(ctx context.Context, machine string) ([]machines.PhoneApp, error) {
	apps, arch, err := m.affected(ctx, machine)
	if err != nil || arch == "" {
		return []machines.PhoneApp{}, err
	}
	found := map[string]machines.PhoneApp{}
	if m.o.Swaps != nil {
		if found, err = m.o.Swaps.Find(ctx, arch, apps); err != nil {
			return nil, err
		}
	}
	for _, pkg := range m.lying(ctx, machine, arch, apps, found) {
		found[pkg] = machines.PhoneApp{Fate: machines.AppKept}
	}
	out := make([]machines.PhoneApp, 0, len(apps))
	for _, a := range apps {
		x := machines.PhoneApp{Package: a.Package, ABIs: a.ABIs, Fate: machines.AppRuns}
		if a.Fate == phonefit.Off {
			x.Fate = machines.AppOff
			if f, ok := found[a.Package]; ok {
				x.Fate, x.Name = f.Fate, f.Name
			}
		}
		out = append(out, x)
	}
	return out, nil
}

// lying are the apps whose files an old side still has. What cannot be looked at now promises nothing.
func (m *Mover) lying(ctx context.Context, machine, arch string, apps []phonefit.App, found map[string]machines.PhoneApp) []string {
	key, err := m.o.Ground.KeyOf(ctx, machine)
	if err != nil {
		return nil
	}
	if lies, err := m.lies(ctx, key); err != nil || lies != liesOld {
		return nil
	}
	p, free, err := m.o.Ground.PhoneAt(ctx, key, 0)
	if err != nil {
		return nil
	}
	defer func() { _ = free() }()
	old, err := m.look(ctx, p, arch)
	if err != nil {
		return nil
	}
	return keeps(apps, old, found)
}

func (m *Mover) affected(ctx context.Context, machine string) ([]phonefit.App, string, error) {
	if _, err := m.o.Ground.KeyOf(ctx, machine); err != nil {
		return nil, "", err
	}
	list, err := m.targets(ctx)
	if err != nil {
		return nil, "", err
	}
	i := slices.IndexFunc(list, func(t machines.PhoneTarget) bool { return t.Machine == machine })
	if i < 0 {
		return nil, "", machines.ErrNotFound
	}
	if !list[i].Crosses {
		return nil, "", nil
	}
	r, err := m.o.Fleet.row(ctx)
	if err != nil {
		return nil, "", err
	}
	if r.DataID == "" {
		return nil, "", machines.ErrNoPhone
	}
	p, free, err := m.o.Ground.PhoneAt(ctx, r.Machine, r.Placement)
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = free() }()
	apps, err := m.look(ctx, p, list[i].Arch)
	if _, ok := errors.AsType[moveFails](err); ok {
		err = machines.ErrNotBuilt
	}
	return apps, list[i].Arch, err
}

func (m *Mover) File(ctx context.Context, machine, pkg string, size int64, body io.Reader) error {
	if j, _, err := m.running(ctx); err != nil || j.ID != "" {
		return errors.Join(err, movingIf(j.ID != ""))
	}
	apps, arch, err := m.affected(ctx, machine)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(apps, func(a phonefit.App) bool { return a.Package == pkg && a.Fate == phonefit.Off })
	if i < 0 || m.o.Swaps == nil {
		return machines.ErrNotFound
	}
	return m.o.Swaps.Take(ctx, arch, apps[i], size, body)
}

func movingIf(busy bool) error {
	if busy {
		return machines.ErrMoving
	}
	return nil
}
