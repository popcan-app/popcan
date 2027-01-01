package serverapps

import (
	"context"
	"errors"

	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

// Adopted is an app as a machine has it.
type Adopted struct {
	App       string
	Machine   string
	Placement int64
	Runs      bool
	// Plan is what it runs there, nil when the plan of the rows stays.
	Plan *spec.Plan
	// Off turns the app off first where the rows have it.
	Off bool
}

// Adopt is the owner's yes to an app that a machine has otherwise than the rows say, after a restore. It orders nothing but
// the end of the one that runs elsewhere, when Off says so, and the start of an old side whose app was on or lost its data.
// A plan has no value of a secret: one that Stash lacks is asked for at the next change.
func (m *Manager) Adopt(ctx context.Context, a Adopted) error {
	if !spec.ValidApp(a.App) || a.Placement <= 0 || a.Plan != nil && (a.Plan.App != a.App || spec.Check(*a.Plan) != nil) {
		return ErrInvalid
	}
	if a.Off {
		if err := m.offBefore(ctx, a); err != nil {
			return err
		}
	}
	now, seat := m.o.Now().Unix(), ""
	if st, err := m.stateOf(ctx, a.Machine, a.App); err == nil && st != nil && st.Placement == a.Placement && run.ValidSeat(st.Seat) {
		seat = st.Seat
	}
	err := m.o.Store.Tx(ctx, func(q *db.Queries) error {
		last, err := some(q.ServerJobLast(ctx, thingPrefix+a.App))
		if err != nil || last != nil && last.Status == string(JobRunning) {
			return firstOf(err, ErrBusy)
		}
		row, err := some(q.ServerAppGet(ctx, a.App))
		if err != nil {
			return err
		}
		if a.Plan == nil && row == nil {
			return ErrNotFound
		}
		if a.Plan != nil {
			if row == nil {
				if err := q.ServerAppCreate(ctx, db.ServerAppCreateParams{ID: a.App, Title: a.Plan.Title, State: string(Stopped), Now: now}); err != nil {
					return err
				}
			}
			if err := adoptPlan(ctx, q, *a.Plan, now); err != nil {
				return err
			}
		}
		// An old side was turned off by the move that left it, not by the owner.
		start := !a.Runs && a.Plan != nil && row != nil && a.Placement < row.Placement && State(row.State) != Removed && (row.Wanted == 1 || row.Code == CodeNoData)
		wanted := int64(0)
		if a.Runs || start {
			wanted = 1
		}
		if start {
			if err := m.startAdopted(ctx, q, a, seat, last, now); err != nil {
				return err
			}
		}
		_, err = q.ServerAppMachineSet(ctx, db.ServerAppMachineSetParams{Machine: a.Machine, ID: a.App})
		_, err2 := q.ServerAppPlacementSet(ctx, db.ServerAppPlacementSetParams{Placement: a.Placement, ID: a.App})
		_, err3 := q.ServerAppWantedSet(ctx, db.ServerAppWantedSetParams{Wanted: wanted, ID: a.App})
		_, err4 := q.ServerAppStateSet(ctx, db.ServerAppStateSetParams{State: string(Stopped), Now: now, ID: a.App})
		_, err5 := q.ServerAppSeatSet(ctx, db.ServerAppSeatSetParams{Seat: seat, ID: a.App})
		return errors.Join(err, err2, err3, err4, err5, q.ServerAppPlacementRaise(ctx, db.ServerAppPlacementRaiseParams{App: a.App, Placement: a.Placement}))
	})
	if err != nil {
		return err
	}
	m.kick()
	select {
	case m.asked <- struct{}{}:
	default:
	}
	return nil
}

// startAdopted writes the job itself: write refuses an app that waits for the very answer that is given here.
func (m *Manager) startAdopted(ctx context.Context, q *db.Queries, a Adopted, seat string, last *db.ServerJob, now int64) error {
	row, err := q.ServerAppGet(ctx, a.App)
	if err != nil {
		return err
	}
	d := jobData{Plan: row.Plan, Machine: a.Machine, Placement: a.Placement, Seat: seat, Was: Stopped}
	if last != nil {
		d.Beside = m.beside(*last)
	}
	return q.ServerJobCreate(ctx, db.ServerJobCreateParams{
		ID: newJobID(), Thing: thingPrefix + a.App, Kind: string(Start), Step: string(Steps[Start][0]), Data: d.encode(), Actor: ownersKey, StartedAt: now,
	})
}

func (m *Manager) offBefore(ctx context.Context, a Adopted) error {
	if last, err := some(m.o.Store.Q.ServerJobLast(ctx, thingPrefix+a.App)); err != nil || last != nil && last.Status == string(JobRunning) {
		return firstOf(err, ErrBusy)
	}
	row, err := some(m.o.Store.Q.ServerAppGet(ctx, a.App))
	if err != nil || row == nil || row.Machine == a.Machine || row.Placement == 0 || row.Wanted == 0 && State(row.State) == Stopped {
		return err
	}
	rt, err := m.o.Runtimes.Apps(ctx, row.Machine)
	if err == nil {
		err = rt.Stop(ctx, a.App, row.Placement)
	}
	if errors.Is(err, run.ErrNotFound) || errors.Is(err, run.ErrPlacement) || errors.Is(err, ErrLost) {
		return nil
	}
	return err
}

func adoptPlan(ctx context.Context, q *db.Queries, p spec.Plan, now int64) error {
	hash, err := spec.Hash(p)
	if err != nil {
		return ErrInvalid
	}
	b, err := spec.Encode(p)
	if err != nil {
		return ErrInvalid
	}
	kept, err := some(q.ServerAppPlanGet(ctx, db.ServerAppPlanGetParams{App: p.App, Hash: hash}))
	if err != nil {
		return err
	}
	if kept == nil {
		if err := q.ServerAppPlanPut(ctx, db.ServerAppPlanPutParams{App: p.App, Hash: hash, Plan: string(b), CreatedAt: now}); err != nil {
			return err
		}
	}
	if _, err := q.ServerAppPlanApprove(ctx, db.ServerAppPlanApproveParams{ApprovedAt: now, ApprovedBy: "owner", App: p.App, Hash: hash}); err != nil {
		return err
	}
	ok, err := switchPlan(ctx, q, p.App, hash, p)
	if err == nil && !ok {
		err = ErrState
	}
	return err
}

func (m *Manager) held(ctx context.Context, app string) bool {
	return m.o.Held != nil && m.o.Held(ctx, app)
}

// AdoptedError is what an error of Adopt means for who asks about the machines.
func AdoptedError(err error) error {
	switch {
	case errors.Is(err, ErrBusy), errors.Is(err, ErrState), errors.Is(err, ErrInvalid):
		return machines.ErrState
	case errors.Is(err, ErrNotFound):
		return machines.ErrNotFound
	case errors.Is(err, ErrUnavailable), errors.Is(err, run.ErrUnavailable):
		return wire.ErrAway
	}
	return err
}
