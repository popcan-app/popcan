package serverapps

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/store/db"
)

// CodeNoData is an app that had data and whose machine has nothing of it, as after a restore on another server.
const CodeNoData = "no-data"

// ErrNoData: the app would start empty, because its data is still to be brought back.
var ErrNoData = errors.New("serverapps: the data of the app is not here; it comes from a copy")

// mayHaveData is true for whatever ran: an image can keep data at places its file does not name.
func (r record) mayHaveData() bool { return r.runs != nil }

// goneWithData says that the machine or the disk that kept the data of a removed app is no longer one of Popcan's.
func (m *Manager) goneWithData(ctx context.Context, r record) (bool, error) {
	if !r.mayHaveData() || r.Placement == 0 {
		return false, nil
	}
	return m.free(ctx, m.o.Store.Q, r.ServerApp)
}

func (m *Manager) presentNow(ctx context.Context, app string) error {
	r, err := m.find(ctx, app)
	if err != nil {
		return err
	}
	return m.present(ctx, r)
}

// present is ErrNoData for an app that would begin empty, and run.ErrAway for one whose disk is not connected. A machine
// that does not answer is asked again by the job.
func (m *Manager) present(ctx context.Context, r record) error {
	if last, err := some(m.o.Store.Q.ServerJobLast(ctx, thingPrefix+r.ID)); err != nil || last != nil && last.Status == string(JobRunning) {
		return err
	}
	switch {
	case State(r.State) == Removed:
		if m.o.Waits(ctx, r.ID) {
			return ErrNoData
		}
		if gone, err := m.goneWithData(ctx, r); err != nil || gone {
			return firstOf(err, ErrNoData)
		}
		if !r.mayHaveData() || r.Placement == 0 {
			return nil
		}
		if never, err := m.neverHere(ctx, r.ID, r.Machine); err == nil && never {
			return ErrNoData
		}
		return seatAway(ctx, m.o.Store.Q, r.Seat)
	case !r.mayHaveData() || r.Placement == 0:
		return nil
	}
	if st, err := m.stateOf(ctx, r.Machine, r.ID); err == nil {
		return hasData(st)
	}
	return nil
}

// errEmptied is ErrNoData for an app whose disk is there without its files.
var errEmptied = fmt.Errorf("%w: its disk has nothing of it any more", ErrNoData)

func hasData(st *run.AppState) error {
	switch {
	case st == nil:
		return ErrNoData
	case st.Why == run.WhyGone:
		return errEmptied
	case st.Why == run.WhyAway:
		return run.ErrAway
	}
	return nil
}

// neverHere says that the machine of a removed app does not know it, so that nothing of its data can lie there. To remove
// once more what is removed changes nothing, and under the first number it only asks.
func (m *Manager) neverHere(ctx context.Context, app, machine string) (bool, error) {
	rt, err := m.o.Runtimes.Apps(ctx, machine)
	if err != nil {
		return false, err
	}
	switch err = rt.Remove(ctx, app, 1, false); {
	case errors.Is(err, run.ErrNotFound):
		return true, nil
	case errors.Is(err, run.ErrPlacement):
		return false, nil
	}
	return false, err
}

// fromData are the jobs that begin with the data an app has.
var fromData = []JobKind{Start, Restart, Change, Copy, Update, Downgrade, Move, Restore}

func (w *work) present(ctx context.Context) error {
	if w.kind == Install {
		if !w.d.Left {
			return nil
		}
		never := false
		err := w.call(ctx, func(run.Runtime) (err error) {
			never, err = w.m.neverHere(ctx, w.app, w.d.Machine)
			return err
		})
		if err == nil && never {
			err = ErrNoData
		}
		return err
	}
	if !slices.Contains(fromData, w.kind) || w.d.Empty || w.d.Copy != nil && w.d.Copy.Again {
		return nil
	}
	r, err := w.m.find(ctx, w.app)
	if err != nil || !r.mayHaveData() {
		return err
	}
	st, err := w.look(ctx)
	if err == nil {
		err = hasData(st)
	}
	return err
}

// StartEmpty is the owner's word that an app does without the data that is missing. Its copies stay.
func (m *Manager) StartEmpty(ctx context.Context, app string, by By) (ServerJob, error) {
	if !by.Owner {
		return ServerJob{}, ErrYes
	}
	r, err := m.find(ctx, app)
	if err != nil {
		return ServerJob{}, err
	}
	if err := m.present(ctx, r); !errors.Is(err, ErrNoData) {
		return ServerJob{}, firstOf(err, ErrState)
	}
	// The app begins with its first password again, and must not be open for a moment.
	if _, err := m.o.Store.Q.ServerAppKnownBack(ctx, db.ServerAppKnownBackParams{ID: app}); err != nil {
		return ServerJob{}, err
	}
	var j ServerJob
	if State(r.State) == Removed {
		if r.runs == nil {
			return ServerJob{}, ErrState
		}
		// This very plan ran before with the owner's yes.
		var got ServerAppApplied
		if got, err = m.apply(ctx, app, ServerAppApply{Plan: r.runs.Hash, Again: true, Yes: r.runs.ApprovedAt > 0}, by, true); err == nil && got.Job != nil {
			j = *got.Job
		}
	} else {
		j, err = m.order(ctx, app, Start, by, true, true, Stopped, Failing)
	}
	if err != nil {
		return ServerJob{}, err
	}
	m.o.Empty(ctx, app)
	if r.runs != nil {
		if err := m.waysAgain(ctx, app, r.runs.plan); err != nil {
			return j, err
		}
	}
	_, err = m.o.Store.Q.ServerAppOwnedSet(ctx, db.ServerAppOwnedSetParams{ID: app})
	return j, err
}
