package serverapps

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/store/db"
)

// oldSide is what ways_back.copy has for a move.
type oldSide struct {
	// Abandoned is a new side that was given up. It was never a way back.
	Abandoned bool `json:"abandoned,omitempty"`
	// Drop are the shared folders that go with it.
	Drop []string `json:"drop,omitempty"`
}

func (s oldSide) encode() string {
	b, _ := json.Marshal(s)
	return string(b)
}

func sideOf(r db.WaysBack) oldSide {
	var s oldSide
	_ = json.Unmarshal([]byte(r.Copy), &s)
	return s
}

// oldSideAt is the app as a machine still has it from when it left there, nil when it has not. One on a disk the owner forgot
// is none.
func oldSideAt(ctx context.Context, q *db.Queries, app, machine string, now int64) (*db.WaysBack, error) {
	rows, err := q.WaysBackOf(ctx, thingPrefix+app)
	i := slices.IndexFunc(rows, func(r db.WaysBack) bool {
		return r.Kind == WayMove && r.Machine == machine && r.DeleteAt > now && !sideOf(r).Abandoned
	})
	if err != nil || i < 0 {
		return nil, err
	}
	if left, err := forgotten(ctx, q, rows[i].Seat); err != nil || left {
		return nil, err
	}
	return &rows[i], nil
}

const (
	cleanEvery  = 10 * time.Minute
	cleanWithin = 30 * time.Minute
	// keepsOn is how much longer an old side stays, and can be gone back to, while the app is not well where it is.
	keepsOn = 24 * time.Hour
)

// leftSides is the removal of what moves left behind.
type leftSides struct {
	wake chan struct{}
	// busy is held while a side is removed.
	busy sync.Mutex
	// round is held while the list is gone through, tried says when each was tried last.
	round sync.Mutex
	tried map[string]time.Time
}

func (m *Manager) clean() {
	select {
	case m.left.wake <- struct{}{}:
	default:
	}
}

func (m *Manager) keepClean(ctx context.Context) {
	t := time.NewTicker(lookEvery)
	defer t.Stop()
	for {
		m.cleanUp(ctx)
		select {
		case <-ctx.Done():
			return
		case <-m.left.wake:
		case <-t.C:
		}
	}
}

func (m *Manager) cleanUp(ctx context.Context) {
	if ctx.Err() != nil || !m.o.On(ctx) {
		return
	}
	m.left.round.Lock()
	defer m.left.round.Unlock()
	now := m.o.Now()
	rows, err := m.o.Store.Q.WaysBackDue(ctx, now.Unix())
	if err != nil {
		m.warn(ctx, "the old sides of server apps were not read", "", err)
		return
	}
	for _, r := range rows {
		app, ours := strings.CutPrefix(r.Thing, thingPrefix)
		if at, ok := m.left.tried[r.Job]; !ours || r.Kind != WayMove || ok && now.Sub(at) < cleanEvery {
			continue
		}
		done, err := m.leave(ctx, app, r)
		if err != nil && !outOfReach(err) {
			m.warn(ctx, "an old side of a server app was not removed", app, err)
		}
		if done {
			delete(m.left.tried, r.Job)
		} else {
			m.left.tried[r.Job] = now
		}
	}
	m.clearBeside(ctx, now)
	m.tidyAway(ctx, now)
}

// leave deletes an old side whose time is over. One the owner could still want waits until the app is well where it is now.
func (m *Manager) leave(ctx context.Context, app string, r db.WaysBack) (bool, error) {
	if m.held(ctx, app) {
		return false, nil
	}
	m.left.busy.Lock()
	defer m.left.busy.Unlock()
	last, err := some(m.o.Store.Q.ServerJobLast(ctx, r.Thing))
	if err != nil || last != nil && last.Status == string(JobRunning) {
		return false, err
	}
	row, err := some(m.o.Store.Q.ServerAppGet(ctx, app))
	if err != nil {
		return false, err
	}
	if row != nil && State(row.State) != Draft {
		if row.Machine == r.Machine {
			_, err := m.o.Store.Q.WayBackDelete(ctx, r.Job)
			return err == nil, err
		}
		if r.DeleteAt > 0 && !sideOf(r).Abandoned {
			if well, err := m.wellAt(ctx, *row); !well {
				_, kept := m.o.Store.Q.WayBackKeep(ctx, db.WayBackKeepParams{DeleteAt: m.o.Now().Add(keepsOn).Unix(), Job: r.Job})
				return false, errors.Join(kept, err)
			}
		}
	}
	err = m.dropSide(ctx, app, r)
	return err == nil, err
}

// wellAt says that an app can do without its old side. One whose machine is lost has nothing else. One the owner stopped
// is well when its machine has it as it should be.
func (m *Manager) wellAt(ctx context.Context, row db.ServerApp) (bool, error) {
	if gone, err := lost(ctx, m.o.Store.Q, row.Machine); gone || err != nil {
		return false, err
	}
	st, err := m.stateOf(ctx, row.Machine, row.ID)
	return err == nil && (State(row.State) == Removed || st != nil && !st.Before && st.Placement == row.Placement &&
		(st.State == run.Healthy || State(row.State) == Stopped && row.Wanted == 0 && !isBroken(row) && st.State != run.Failing)), err
}

func (m *Manager) dropSide(ctx context.Context, app string, r db.WaysBack) error {
	ctx, stop := context.WithTimeout(ctx, cleanWithin)
	defer stop()
	rt, err := m.o.Runtimes.Apps(ctx, r.Machine)
	if err == nil {
		err = m.dropAt(ctx, rt, app, r)
	}
	if err != nil && !errors.Is(err, ErrLost) {
		return err
	}
	_, err = m.o.Store.Q.WayBackDelete(ctx, r.Job)
	return err
}

func (m *Manager) dropAt(ctx context.Context, rt run.Runtime, app string, r db.WaysBack) error {
	all, err := rt.State(ctx)
	if err != nil {
		return err
	}
	placement := r.Placement
	st := pick(all, app)
	// The record of an app that is gone may have a higher one.
	gone := func(err error) bool {
		return errors.Is(err, run.ErrNotFound) || st == nil && errors.Is(err, run.ErrPlacement)
	}
	if st != nil {
		if st.Before {
			return nil
		}
		// A move back that was given up may have left a higher one.
		placement = max(placement, st.Placement)
	}
	if err := rt.Stop(ctx, app, placement); err != nil && !gone(err) {
		return err
	}
	if err := m.removeData(ctx, rt, app, placement, r.Seat); err != nil && !gone(err) {
		return err
	}
	drop := sideOf(r).Drop
	if e, ok := rt.(run.EndsCarry); ok && len(drop) > 0 {
		return e.EndCarry(ctx, app, placement, run.Carry{Job: r.Job, Side: run.Take, Deep: []string{}, Drop: drop})
	}
	return nil
}

// clear makes room where the app, or an earlier one of its name, left something. It waits for a removal that began before.
// What the owner can still go back to is not taken away: a move takes it as its base.
func (w *work) clear(ctx context.Context) error {
	w.m.left.busy.Lock()
	defer w.m.left.busy.Unlock()
	rows, err := w.m.o.Store.Q.WaysBackOf(ctx, thingPrefix+w.app)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if r.Kind != WayMove || r.Machine != w.d.Machine || w.d.Move != nil && w.d.Move.Based {
			continue
		}
		if !sideOf(r).Abandoned && r.DeleteAt > w.m.o.Now().Unix() {
			if left, err := forgotten(ctx, w.m.o.Store.Q, r.Seat); err != nil || !left {
				return firstOf(err, run.ErrBefore)
			}
		}
		if err := w.call(ctx, func(rt run.Runtime) error { return w.m.dropAt(ctx, rt, w.app, r) }); err != nil {
			return err
		}
		if _, err := w.m.o.Store.Q.WayBackDelete(ctx, r.Job); err != nil {
			return err
		}
	}
	return nil
}

func (m *Manager) DropBefore(ctx context.Context, app, machine string, by By) error {
	if !by.Owner {
		return ErrYes
	}
	list := m.machines(ctx)
	i := slices.IndexFunc(list, func(x machines.AppMachine) bool { return x.ID == machine })
	if i < 0 {
		return ErrNotFound
	}
	last, err := some(m.o.Store.Q.ServerJobLast(ctx, thingPrefix+app))
	if err != nil {
		return err
	}
	if last != nil && last.Status == string(JobRunning) {
		return ErrBusy
	}
	rt, err := m.o.Runtimes.Apps(ctx, key(list[i]))
	if err != nil {
		return outside(err)
	}
	all, err := rt.State(ctx)
	if err != nil {
		return outside(err)
	}
	st := pick(all, app)
	if st == nil || !st.Before {
		return ErrNotFound
	}
	return outside(rt.Remove(ctx, app, st.Placement, true))
}
