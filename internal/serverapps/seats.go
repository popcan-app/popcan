package serverapps

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/popcan-app/popcan/internal/disks/rooms"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/store/db"
)

// forgotten says that the owner took a disk off the list for good. What lay there counts as gone.
func forgotten(ctx context.Context, q *db.Queries, seat string) (bool, error) {
	if seat == "" {
		return false, nil
	}
	_, err := q.DiskGet(ctx, seat)
	if errors.Is(err, sql.ErrNoRows) {
		return true, nil
	}
	return false, err
}

// seatAway is run.ErrAway for a disk nothing can be read from or written to now. A forgotten one is not away.
func seatAway(ctx context.Context, q *db.Queries, seat string) error {
	if seat == "" {
		return nil
	}
	d, err := some(q.DiskGet(ctx, seat))
	if err == nil && d != nil && d.State != string(wire.DiskHere) {
		err = run.ErrAway
	}
	return err
}

// standing leaves out the apps whose disk the owner forgot: their machine still knows them, and their data is gone.
func (m *Manager) standing(ctx context.Context, all []run.AppState, err error) ([]run.AppState, error) {
	if err != nil {
		return nil, err
	}
	out := make([]run.AppState, 0, len(all))
	for _, st := range all {
		if st.Why == run.WhyAway {
			gone, err := forgotten(ctx, m.o.Store.Q, st.Seat)
			if err != nil {
				return nil, err
			}
			if gone {
				continue
			}
		}
		out = append(out, st)
	}
	return out, nil
}

// removeData deletes an app with its data. Of a disk the owner forgot there is nothing to delete any more.
func (m *Manager) removeData(ctx context.Context, rt run.Runtime, app string, placement int64, seat string) error {
	err := rt.Remove(ctx, app, placement, true)
	if !errors.Is(err, run.ErrAway) {
		return err
	}
	if gone, bad := forgotten(ctx, m.o.Store.Q, seat); bad != nil || !gone {
		return firstOf(bad, err)
	}
	return rt.Remove(ctx, app, placement, false)
}

func (m *Manager) allSeats(ctx context.Context) []rooms.DiskRoom {
	if m.o.Seats == nil {
		return nil
	}
	all, err := m.o.Seats(ctx)
	if err != nil {
		m.warn(ctx, "the disks for server apps are not known", "", err)
	}
	return all
}

// seats are the disks a new app can go to, nil while there is nothing to choose. The one an agent named is suggested.
func (m *Manager) seats(ctx context.Context, r record) ([]rooms.DiskRoom, error) {
	if free, err := m.free(ctx, m.o.Store.Q, r.ServerApp); err != nil || !free {
		return nil, err
	}
	out := rooms.Offer(m.allSeats(ctx), rooms.App)
	if State(r.State) != Draft || r.Seat == "" {
		return out, nil
	}
	i := slices.IndexFunc(out, func(x rooms.DiskRoom) bool { return x.Machine == "" && x.Disk == r.Seat && x.Why == "" })
	if i >= 0 {
		for j := range out {
			out[j].Suggested = j == i
		}
	}
	return out, nil
}

// diskCode tells a disk that is not connected from one that is and cannot be used: a cable helps only with the first.
func (m *Manager) diskCode(ctx context.Context, seat string) (string, error) {
	d, err := some(m.o.Store.Q.DiskGet(ctx, seat))
	if err == nil && d != nil && !slices.Contains([]string{string(wire.DiskHere), string(wire.DiskAway), string(wire.DiskHeld)}, d.State) {
		return CodeDiskTrouble, nil
	}
	return CodeDiskAway, err
}

// takesSeat says whether a new app can go to a disk of a machine, as the rows name both.
func (m *Manager) takesSeat(ctx context.Context, machine, seat string) error {
	if seat == "" {
		return nil
	}
	if !run.ValidSeat(seat) {
		return ErrInvalid
	}
	x, ok := rooms.Find(m.allSeats(ctx), machine, seat)
	switch {
	case !ok:
		return ErrFit
	case x.Why == rooms.WhyAway:
		return run.ErrAway
	case x.Why != "":
		return ErrFit
	}
	return nil
}

func machineOf(chosen *machines.AppMachine) string {
	if chosen == nil {
		return ""
	}
	return key(*chosen)
}

// seatAt is the disk an app that is installed goes to. It is part of the step that writes the job down. An app that
// begins without the data it had goes to the main disk: what still lies on the other one is not touched.
func seatAt(ctx context.Context, q *db.Queries, now db.ServerApp, chosen string, free, empty bool) error {
	to := now.Seat
	switch {
	case free || empty:
		to = chosen
	case chosen != "" && chosen != now.Seat:
		return ErrState
	}
	if to == now.Seat {
		return nil
	}
	_, err := q.ServerAppSeatSet(ctx, db.ServerAppSeatSetParams{Seat: to, ID: now.ID})
	return err
}

// comesTo is the disk an app that is nowhere comes to with a copy: the one that has its data from before, and else the main
// one.
func comesTo(ctx context.Context, q *db.Queries, now db.ServerApp, old []db.WaysBack, machine string, stays bool) (string, error) {
	seat := ""
	if stays && machine == now.Machine {
		seat = now.Seat
	}
	if i := slices.IndexFunc(old, func(r db.WaysBack) bool { return r.Kind == WayMove && r.Machine == machine }); i >= 0 {
		seat = old[i].Seat
	}
	if left, err := forgotten(ctx, q, seat); err != nil || left {
		return "", err
	}
	return seat, seatAway(ctx, q, seat)
}

// roomAt is what is free where the folders of an app lie, 0 when nobody knows.
func (m *Manager) roomAt(ctx context.Context, machine, seat string) int64 {
	if seat == "" {
		return m.o.Room(ctx, machine).Disk
	}
	x, _ := rooms.Find(m.allSeats(ctx), machine, seat)
	return max(x.Free, 0)
}

// seatNames are the owner's words for the disks the apps lie on.
func (m *Manager) seatNames(ctx context.Context, rows ...db.ServerApp) map[string]string {
	out := map[string]string{}
	if !slices.ContainsFunc(rows, func(r db.ServerApp) bool { return r.Seat != "" }) {
		return out
	}
	all, err := m.o.Store.Q.Disks(ctx)
	if err != nil {
		m.warn(ctx, "the names of the disks are not known", "", err)
	}
	for _, d := range all {
		out[d.ID] = d.Name
	}
	return out
}

// stand stops what its machine still has to run on a disk the app leaves. Nothing is prepared elsewhere before.
func (w *work) stand(ctx context.Context, rt run.Runtime) error {
	all, err := rt.State(ctx)
	if err != nil {
		return err
	}
	st := pick(all, w.app)
	if st == nil || st.Before || st.Seat == w.d.Seat || st.Placement >= w.d.Placement {
		return nil
	}
	return rt.Stop(ctx, w.app, st.Placement)
}

// followSeat keeps the disk a machine has an app on, as after a restore of Popcan.
func followSeat(ctx context.Context, q *db.Queries, r db.ServerApp, st *run.AppState) error {
	if st == nil || st.Before || st.Placement != r.Placement || st.Seat == r.Seat || !run.ValidSeat(st.Seat) {
		return nil
	}
	_, err := q.ServerAppSeatSet(ctx, db.ServerAppSeatSetParams{Seat: st.Seat, ID: r.ID})
	return err
}

// startWaiting starts what should run and waited for its disk, when its machine does not do that by itself: there it was
// stopped, by a job that did not come to its end.
func (m *Manager) startWaiting(ctx context.Context, rows []db.ServerApp, all []run.AppState) {
	for _, r := range rows {
		st := pick(all, r.ID)
		if r.Wanted != 1 || r.Code != CodeDiskAway || st == nil || st.Why != "" || st.Before || st.Placement != r.Placement || st.State != run.Stopped && st.State != run.Prepared {
			continue
		}
		if _, err := m.Start(ctx, r.ID, By{Key: ownersKey, Owner: true}); err != nil && !errors.Is(err, ErrBusy) {
			m.warn(ctx, "a server app whose disk is back did not start", r.ID, err)
		}
	}
}
