package serverapps

import (
	"context"
	"errors"
	"slices"
)

// CodeNoData is an app that had data and whose machine has nothing of it, as after a restore on another server.
const CodeNoData = "no-data"

// ErrNoData: the app would start empty, because its data is still to be brought back.
var ErrNoData = errors.New("serverapps: the data of the app is not here; it comes from a copy")

// mayHaveData is true for whatever ran: an image can keep data at places its file does not name.
func (r record) mayHaveData() bool { return r.runs != nil }

func (m *Manager) presentNow(ctx context.Context, app string) error {
	r, err := m.find(ctx, app)
	if err != nil {
		return err
	}
	return m.present(ctx, r)
}

// present is ErrNoData for an app that would begin empty. A machine that does not answer is asked again by the job.
func (m *Manager) present(ctx context.Context, r record) error {
	if last, err := some(m.o.Store.Q.ServerJobLast(ctx, thingPrefix+r.ID)); err != nil || last != nil && last.Status == string(JobRunning) {
		return err
	}
	switch {
	case State(r.State) == Removed:
		if m.o.Waits(ctx, r.ID) {
			return ErrNoData
		}
		return nil
	case !r.mayHaveData() || r.Placement == 0:
		return nil
	}
	if st, err := m.stateOf(ctx, r.Machine, r.ID); err == nil && st == nil {
		return ErrNoData
	}
	return nil
}

// fromData are the jobs that begin with the data an app has.
var fromData = []JobKind{Start, Restart, Change, Copy, Update, Downgrade, Move, Restore}

func (w *work) present(ctx context.Context) error {
	if !slices.Contains(fromData, w.kind) || w.d.Empty || w.d.Copy != nil && w.d.Copy.Again {
		return nil
	}
	r, err := w.m.find(ctx, w.app)
	if err != nil || !r.mayHaveData() {
		return err
	}
	st, err := w.look(ctx)
	if err == nil && st == nil {
		err = ErrNoData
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
	return j, nil
}
