package fleet

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/store/db"
)

// errOver is a job that ended because the world is newer than what this server remembers.
var errOver = errors.New("fleet: the move is of an older time")

// sight is what a machine says of the phone that lies there.
type sight struct {
	key  string
	gone bool
	lies bool
	same bool
	on   bool
	mark devices.Mark
	// placed is the highest number the machine was given for the phone, also when none lies there.
	placed int64
}

// used says that the phone of now was taken into use there under a number above n.
func (s sight) used(n int64) bool { return s.same && !s.mark.Half && s.mark.Number > n }

func (m *Mover) see(ctx context.Context, key, data string) (sight, error) {
	s := sight{key: key}
	p, free, err := m.o.Ground.PhoneAt(ctx, key, 1)
	if errors.Is(err, machines.ErrNotFound) {
		s.gone = true
		return s, nil
	}
	if err != nil {
		return s, err
	}
	defer func() { _ = free() }()
	short, stop := context.WithTimeout(ctx, offAsk)
	defer stop()
	err = s.read(short, p, data)
	if err != nil && short.Err() != nil && ctx.Err() == nil {
		err = wire.ErrAway
	}
	return s, err
}

func (s *sight) read(ctx context.Context, p devices.Provider, data string) error {
	if x, ok := p.(facts); ok {
		f, err := x.Facts(ctx)
		if err != nil {
			return err
		}
		s.placed = f.Placed
	}
	has, err := p.DataID(ctx, PhoneID)
	if errors.Is(err, devices.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	s.lies, s.same = true, has != "" && has == data
	if s.mark, err = markOf(ctx, p); err != nil {
		return err
	}
	d, err := p.Get(ctx, PhoneID)
	if errors.Is(err, devices.ErrNotFound) {
		return nil
	}
	s.on = err == nil && d.State != devices.Stopped && d.State != devices.Failed
	return err
}

// around asks every machine but those named, and says whether one gave no answer.
func (m *Mover) around(ctx context.Context, data string, but ...string) (seen []sight, silent bool, err error) {
	list, err := m.o.Ground.Targets(ctx)
	if err != nil {
		return nil, false, err
	}
	for _, t := range list {
		key, err := m.o.Ground.KeyOf(ctx, t.Machine)
		if err != nil {
			return nil, false, err
		}
		if slices.Contains(but, key) {
			continue
		}
		s, err := m.see(ctx, key, data)
		if err != nil {
			silent = true
			continue
		}
		seen = append(seen, s)
	}
	return seen, silent, ctx.Err()
}

func newest(seen []sight, n int64) *sight {
	var best *sight
	for i := range seen {
		if seen[i].used(n) {
			best, n = &seen[i], seen[i].mark.Number
		}
	}
	return best
}

// gate asks both sides once for each job and process before anything is written, stopped, started or deleted there.
// The database can be of an older time than the phone.
func (t *trip) gate(ctx context.Context) error {
	if t.checked == t.id {
		return nil
	}
	over, err := t.outdated(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !waits(err) {
			return err
		}
		if t.d.Off && t.kind != machines.PhoneReclaims {
			if t.at == machines.StepTrial || t.at == machines.StepStart {
				return nil
			}
			return moveFails{code: codeAway, off: true}
		}
		if t.fresh && !t.d.Made && !t.d.Tried && !t.d.Halted && time.Since(t.began) >= bootAsk {
			t.freed(ctx)
		}
		if t.d.Waits == codeOff || t.fresh && t.kind != machines.PhoneReclaims && time.Since(t.began) >= t.silence {
			return moveWaits{codeOff}
		}
		return moveWaits{codeAway}
	}
	if over {
		return errOver
	}
	t.checked = t.id
	if t.fresh && !t.d.Halted {
		t.freed(ctx)
	}
	t.fresh = false
	return nil
}

func (t *trip) outdated(ctx context.Context) (bool, error) {
	to, err := t.see(ctx, t.d.To.Machine, t.d.Data)
	if err != nil {
		return false, err
	}
	seen := []sight{to}
	from, err := t.see(ctx, t.d.From.Machine, t.d.Data)
	if err == nil {
		seen = append(seen, from)
	} else if t.kind != machines.PhoneReclaims && !t.d.Switched {
		return false, err
	}
	if t.fresh {
		more, silent, err := t.around(ctx, t.d.Data, t.d.To.Machine, t.d.From.Machine)
		if err != nil {
			return false, err
		}
		if silent && time.Since(t.began) < bootAsk {
			return false, wire.ErrAway
		}
		seen = append(seen, more...)
	}
	n := t.d.To.Placement
	if !t.d.Switched {
		n--
	}
	if best := newest(seen, n); best != nil {
		return true, t.overtaken(ctx, seen, best)
	}
	if t.d.Switched || t.d.Back != "" || to.gone {
		return false, nil
	}
	if left, err := t.leftNewer(ctx, to); err != nil {
		return false, err
	} else if left {
		return true, t.overtaken(ctx, seen, nil)
	}
	steps := machines.PhoneMoveSteps[t.kind]
	step := slices.Index(steps, t.at)
	touched := t.d.Made || t.d.Tried
	old := touched && to.placed > t.d.To.Placement
	if t.kind == machines.PhoneMoves {
		old = old || t.d.Made && !to.lies && step >= slices.Index(steps, machines.StepWarm) ||
			to.same && !to.mark.Half && to.mark.Job == t.id && step < slices.Index(steps, machines.StepCompare) ||
			to.same && to.on && !t.d.Tried
		if !old && to.mark.Half && to.mark.Job != t.id {
			known, err := t.knows(ctx, to.mark.Job)
			if err != nil {
				return false, err
			}
			old = !known
		}
	}
	if old {
		return true, t.overtaken(ctx, seen, nil)
	}
	if to.placed <= t.d.To.Placement {
		return false, nil
	}
	if t.d.To.Placement, err = t.above(ctx, to.placed); err != nil {
		return false, err
	}
	if err := t.rest(ctx, ""); err != nil {
		return false, err
	}
	t.kick()
	return false, moveWaits{""}
}

// leftNewer says that the old side this move goes to was in use again after it was left.
func (t *trip) leftNewer(ctx context.Context, to sight) (bool, error) {
	if t.kind != machines.PhoneMoves || t.d.Made || t.d.Way == "" {
		return false, nil
	}
	ways, err := t.o.Store.Q.WaysBackOf(ctx, MoveThing)
	i := slices.IndexFunc(ways, func(w db.WaysBack) bool { return w.Job == t.d.Way })
	return i >= 0 && to.used(ways[i].Placement), err
}

// knows says that a copy was one of a move this server knows and that did not end well.
func (m *Mover) knows(ctx context.Context, job string) (bool, error) {
	j, err := m.o.Store.Q.ServerJobGet(ctx, job)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil && j.Thing == MoveThing && j.Status != statusDone, err
}

// above is a new number for the phone that is higher than n.
func (m *Mover) above(ctx context.Context, n int64) (int64, error) {
	if err := m.o.Store.Q.PhonePlacementRaise(ctx, db.PhonePlacementRaiseParams{Placement: n, ID: PhoneID}); err != nil {
		return 0, err
	}
	return m.o.Store.Q.PhonePlacementNext(ctx, PhoneID)
}

// overtaken ends a job of an older time. Nothing is deleted. The newest phone goes on, unless this server started
// another one since it is up.
func (t *trip) overtaken(ctx context.Context, seen []sight, best *sight) error {
	keep := t.d.From.Machine
	if t.d.Switched {
		keep = t.d.To.Machine
	}
	code := codeInterrupted
	if best != nil {
		code = codeNewer
		if t.fresh {
			keep = best.key
		}
	}
	t.o.Log.Warn("a move of the phone is of an older time than the phone, and ends", "step", string(t.at), "code", code)
	if err := t.quiet(ctx, seen, keep); err != nil {
		return err
	}
	if best != nil && t.fresh {
		return t.adopt(ctx, *best, t.id, t.d.Cross != "")
	}
	if err := t.end(ctx, t.id, statusFailed, code); err != nil {
		return err
	}
	t.freed(ctx)
	return nil
}

// quiet turns off every phone that was seen but one.
func (m *Mover) quiet(ctx context.Context, seen []sight, but string) error {
	for _, s := range seen {
		if !s.on || s.key == but {
			continue
		}
		p, free, err := m.o.Ground.PhoneAt(ctx, s.key, max(s.placed, s.mark.Number, 1))
		if err == nil {
			err = errors.Join(p.Stop(ctx, PhoneID), free())
		}
		if err != nil && !errors.Is(err, devices.ErrNotFound) && !errors.Is(err, machines.ErrNotFound) {
			return err
		}
	}
	return nil
}

// adopt takes the phone where it is newer than this server remembers. What it had for the phone in use stays, off.
func (m *Mover) adopt(ctx context.Context, s sight, job string, crossed bool) error {
	if err := m.hold(); err != nil {
		return err
	}
	r, err := m.o.Fleet.row(ctx)
	if err != nil {
		return err
	}
	n := max(s.mark.Number, s.placed, r.Placement+1)
	err = m.o.Store.Tx(context.WithoutCancel(ctx), func(q *db.Queries) error {
		if err := q.PhonePlacementRaise(ctx, db.PhonePlacementRaiseParams{Placement: n, ID: PhoneID}); err != nil {
			return err
		}
		moved, err := q.PhoneMove(ctx, db.PhoneMoveParams{Machine: s.key, Placement: n, ID: PhoneID, Was: r.Placement})
		if err := errors.Join(err, noWay(moved)); err != nil {
			return err
		}
		ways, err := q.WaysBackOf(ctx, MoveThing)
		if err != nil {
			return err
		}
		for _, w := range ways {
			if w.Machine == s.key {
				if _, err := q.WayBackDelete(ctx, w.Job); err != nil {
					return err
				}
			}
		}
		if s.key != "" {
			if err := q.PhoneFillsForget(ctx, s.key); err != nil {
				return err
			}
		}
		if job == "" {
			return nil
		}
		_, err = q.ServerJobEnd(ctx, db.ServerJobEndParams{Status: statusFailed, Code: codeNewer, EndedAt: m.o.Now().Unix(), ID: job})
		return err
	})
	if err == nil {
		err = m.secure()
	}
	if err != nil {
		return err
	}
	m.o.Log.Warn("a newer phone was found and goes on in place of the one that was known", "machine", s.key)
	if err := m.o.Ground.PhoneMoved(ctx); err != nil {
		m.o.Log.Warn("the new place of the phone is not read yet", "error", err)
	}
	m.o.Fleet.arrivedElsewhere()
	if err := m.settleIn(ctx, s.key, n); err != nil {
		m.o.Log.Warn("the phone that was found is not marked as the one in use", "error", err)
	}
	m.freed(ctx)
	m.o.Moved(context.WithoutCancel(ctx), crossed)
	return nil
}

// settleIn says at the machine that the phone there is the one in use.
func (m *Mover) settleIn(ctx context.Context, key string, n int64) error {
	p, free, err := m.o.Ground.PhoneAt(ctx, key, n)
	if err != nil {
		return err
	}
	defer func() { _ = free() }()
	if err := inUse(ctx, p, n); err != nil {
		return err
	}
	if t, ok := devices.As[devices.Trier](p); ok {
		if err := t.ConfirmTrial(ctx, PhoneID); err != nil && !errors.Is(err, devices.ErrState) && !errors.Is(err, devices.ErrNotFound) {
			return err
		}
	}
	return nil
}

func inUse(ctx context.Context, p devices.Provider, n int64) error {
	c, ok := devices.As[devices.CopyMarker](p)
	if !ok {
		return nil
	}
	if err := c.Used(ctx, PhoneID, n); err != nil && !errors.Is(err, devices.ErrNotFound) {
		return err
	}
	return nil
}

// goOn gives the phone in use a number above that of a newer one which came too late to take its place. Without it the
// next start of this server would take the other one.
func (m *Mover) goOn(ctx context.Context, r db.Device, over int64) error {
	n, err := m.above(ctx, over)
	if err != nil {
		return err
	}
	if err := m.settleIn(ctx, r.Machine, n); err != nil {
		return err
	}
	if _, err := m.o.Store.Q.PhoneMove(ctx, db.PhoneMoveParams{Machine: r.Machine, Placement: n, ID: PhoneID, Was: r.Placement}); err != nil {
		return err
	}
	return errors.Join(m.secure(), m.o.Ground.PhoneMoved(ctx))
}

// freed lets the phone start that was held since this server began.
func (m *Mover) freed(ctx context.Context) {
	m.fresh = false
	m.letGo()
	if !m.o.Fleet.resume(ctx) {
		m.o.Fleet.wakeUp()
	}
}

// highest is the highest number of the phone that is known outside the database.
func (m *Mover) highest(data string) int64 {
	if m.o.Highest == nil {
		return 0
	}
	return m.o.Highest(data)
}

func (m *Mover) asks(on bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.older != on && on {
		m.o.Log.Warn("the phone was in use after what this server remembers, and a machine that may have it does not answer")
	}
	m.older = on
}

// silent are the machines that do not answer while one of them may have a newer phone.
func (m *Mover) silent(targets []machines.PhoneTarget) []string {
	out := []string{}
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.older {
		return out
	}
	for _, t := range targets {
		if slices.ContainsFunc(t.Problems, func(p machines.Problem) bool { return p.Code == machines.ProblemAway }) {
			out = append(out, t.Machine)
		}
	}
	return out
}

// first looks for a newer phone before the one that is known starts, and says when that is settled.
func (m *Mover) first(ctx context.Context) (bool, error) {
	if !m.fresh {
		return true, nil
	}
	r, err := m.o.Store.Q.GetDevice(ctx, PhoneID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	if err == nil && r.DataID != "" {
		seen, silent, err := m.around(ctx, r.DataID)
		if err != nil {
			return false, err
		}
		if best := newest(seen, r.Placement); best != nil {
			if err := m.quiet(ctx, seen, best.key); err != nil {
				return false, err
			}
			return true, m.adopt(ctx, *best, "", false)
		}
		if silent && time.Since(m.began) < bootAsk {
			return false, nil
		}
		if n := m.highest(r.DataID); n > r.Placement {
			if silent && !m.sure {
				m.asks(true)
				return false, nil
			}
			if err := m.goOn(ctx, r, n); err != nil {
				return false, err
			}
		}
	}
	m.asks(false)
	m.freed(ctx)
	return true, nil
}
