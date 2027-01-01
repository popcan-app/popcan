package serverapps

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/serverapps/carry"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	// KeepsBack is how long the old side of a move and the copy of before an update stay.
	KeepsBack = 7 * 24 * time.Hour
	// WarmLimit and LastLimit are the most the two passes of a move may take. The app stands still during the last one.
	WarmLimit = 24 * time.Hour
	LastLimit = 30 * time.Minute
	// TrialTime is how long the app runs at the new side unless the main machine confirms it.
	TrialTime = 10 * time.Minute

	WayMove   = "move"
	WayUpdate = "update"
)

// ServerAppBack is the way back that is open now.
type ServerAppBack struct {
	Kind    string `json:"kind" enum:"move,update"`
	Since   int64  `json:"since" doc:"When it was left"`
	Until   int64  `json:"until" doc:"When it is deleted"`
	Machine string `json:"machine" doc:"Where it goes back to after a move; empty is the machine of the server"`
	// Loses says that what was written since Since is lost.
	Loses    bool              `json:"loses" doc:"What the app wrote since then is lost: after an update, and after a move to a machine that is gone"`
	Switches []ServerAppSwitch `json:"switches,omitempty" doc:"What it would switch on and off, against now; absent when nothing"`
	plan     string
}

// ServerAppTarget is a machine an app that runs can move to.
type ServerAppTarget struct {
	ServerAppPlace
	Here    bool     `json:"here" doc:"The app is on this one"`
	Shared  []string `json:"shared" doc:"The shared folders that go with it, . for all of them. No other app uses them, or it could not go"`
	Bytes   int64    `json:"bytes" doc:"What has to go over, 0 when that is not known"`
	Seconds int64    `json:"seconds" doc:"How long the copy takes while the app runs, 0 when the line was never measured"`
	Pause   int64    `json:"pause" doc:"How long the app stands still, in seconds, 0 when that is not known"`
}

type ServerAppMove struct {
	Machine string `json:"machine" minLength:"1" maxLength:"40" doc:"The id of the machine, as in the list of where it can go"`
}

// MoveService is the part of Service for moves. The file move.go has all of it.
type MoveService interface {
	Targets(ctx context.Context, app string) ([]ServerAppTarget, error)
	Move(ctx context.Context, app string, in ServerAppMove, by By) (ServerJob, error)
	// GoBack takes the newest way back, of a move or of an update.
	GoBack(ctx context.Context, app string, by By) (ServerJob, error)
	// DropBefore deletes what a machine has of an app of this name from an earlier bond. Without it that name is ErrBefore
	// there for ever.
	DropBefore(ctx context.Context, app, machine string, by By) error
}

// moveData is what a Move keeps. jobData.Machine and Placement stay those the app has while the job begins.
type moveData struct {
	From carry.Slot `json:"from"`
	To   carry.Slot `json:"to"`
	// Since is the clock of the giving side before the first warm pass, 0 when the other side had a folder before.
	Since int64 `json:"since,omitempty"`
	// Based says that the other side had a folder before.
	Based bool `json:"based,omitempty"`
	// WarmBy is when the warm pass is given up, Trial when the other side stops by itself.
	WarmBy int64 `json:"warmBy,omitempty"`
	Trial  int64 `json:"trial,omitempty"`
	Moved  int64 `json:"moved,omitempty"`
	All    int64 `json:"all,omitempty"`
	// Begun says that the first pass may have written at the other side.
	Begun bool `json:"begun,omitempty"`
	// LastBy is when the last pass and the comparison are given up.
	LastBy int64 `json:"lastBy,omitempty"`
	// Back is the placement the giving side got when the job went back.
	Back int64 `json:"back,omitempty"`
	// Left is when the side a Reclaim goes back to was left.
	Left int64 `json:"left,omitempty"`
}

func (m *Manager) Targets(ctx context.Context, app string) ([]ServerAppTarget, error) {
	r, err := m.find(ctx, app)
	if err != nil {
		return nil, err
	}
	if r.runs == nil {
		return []ServerAppTarget{}, nil
	}
	p := r.runs.plan
	m.mu.Lock()
	takes := m.sizes[app]
	m.mu.Unlock()
	bytes := takes.own + takes.shared
	shared := sharedOf(p)
	out := []ServerAppTarget{}
	for _, x := range m.machines(ctx) {
		t := ServerAppTarget{Here: key(x) == r.Machine, Bytes: bytes, Shared: shared}
		if t.ServerAppPlace, err = m.placeOf(ctx, p, x); err != nil {
			return nil, err
		}
		here, err := m.stays(ctx, app, r.Machine, key(x))
		if err != nil {
			return nil, err
		}
		t.Problems = append(t.Problems, here...)
		if t.Here {
			t.Problems = []machines.Problem{}
		} else if err := m.tight(ctx, app, takes, &t.ServerAppPlace, key(x)); err != nil {
			return nil, err
		}
		if m.o.LineSpeed != nil && !t.Here {
			if speed := m.o.LineSpeed(ctx, r.Machine, key(x)); speed > 0 && bytes > 0 {
				t.Seconds = max(1, bytes/max(1, speed/8))
			}
		}
		if bytes > 0 && !t.Here {
			t.Pause = pauseLeast + bytes>>30
		}
		out = append(out, t)
	}
	return out, nil
}

// moveSpare is what has to stay free beside a copy, which needs a tenth more than what it copies.
const moveSpare = 1 << 30

// tight adds what speaks against a move for want of room. A folder the app left there before is the base of the copy, and
// its images may be there still, so only what is new counts then.
func (m *Manager) tight(ctx context.Context, app string, takes size, at *ServerAppPlace, machine string) error {
	bytes, free := takes.own+takes.shared, at.Room.Disk
	if bytes == 0 || free <= 0 || slices.ContainsFunc(at.Problems, func(p machines.Problem) bool { return p.Code == machines.ProblemDisk }) {
		return nil
	}
	old, err := oldSideAt(ctx, m.o.Store.Q, app, machine, m.o.Now().Unix())
	if err != nil {
		return err
	}
	need := bytes/10 + moveSpare
	if old == nil {
		need += bytes + takes.images
	}
	if free < need {
		at.Problems = append(at.Problems, machines.Problem{Code: machines.ProblemDisk, Hard: true, Need: need, Have: free})
	}
	return nil
}

// pauseLeast is what stopping, the last pass and the start of a small app take, in seconds.
const pauseLeast = 15

// Move takes the new placement in the transaction of the job, so that a job taken up again has the same one.
func (m *Manager) Move(ctx context.Context, app string, in ServerAppMove, by By) (ServerJob, error) {
	if !by.Owner {
		return ServerJob{}, ErrYes
	}
	if err := m.presentNow(ctx, app); err != nil {
		return ServerJob{}, err
	}
	to, err := m.target(ctx, app, in.Machine)
	if err != nil {
		return ServerJob{}, err
	}
	return m.orderPart(ctx, app, Move, by, func(q *db.Queries, now db.ServerApp, d *jobData) error {
		if now.Machine == to {
			return ErrState
		}
		if isBroken(now) {
			return ErrCopy
		}
		old, err := oldSideAt(ctx, q, app, to, m.o.Now().Unix())
		if err != nil {
			return err
		}
		seat := ""
		if old != nil {
			seat = old.Seat
		}
		if err := seatAway(ctx, q, seat); err != nil {
			return err
		}
		n, err := q.ServerAppPlacementNext(ctx, app)
		d.Move = &moveData{From: carry.Slot{Machine: now.Machine, Placement: now.Placement, Seat: now.Seat}, To: carry.Slot{Machine: to, Placement: n, Seat: seat}, Based: old != nil}
		return err
	}, Running, Starting, Failing, Stopped)
}

// target answers how the rows name a machine of the list, when nothing hard speaks against the app there.
func (m *Manager) target(ctx context.Context, app, id string) (string, error) {
	r, err := m.find(ctx, app)
	if err != nil {
		return "", err
	}
	list, err := m.awaited(ctx, id)
	if err != nil {
		return "", err
	}
	for _, x := range list {
		if x.ID != id {
			continue
		}
		at, err := m.placeOf(ctx, r.shown(), x)
		if err != nil {
			return "", err
		}
		here, err := m.stays(ctx, app, r.Machine, key(x))
		if err != nil {
			return "", err
		}
		at.Problems = append(at.Problems, here...)
		m.mu.Lock()
		takes := m.sizes[app]
		m.mu.Unlock()
		if key(x) != r.Machine {
			if err := m.tight(ctx, app, takes, &at, key(x)); err != nil {
				return "", err
			}
		}
		if slices.ContainsFunc(at.Problems, func(p machines.Problem) bool { return p.Hard }) {
			return "", ErrFit
		}
		return key(x), nil
	}
	return "", ErrFit
}

// back is the newest way back of an app, nil without one.
func (m *Manager) back(ctx context.Context, app string) (*db.WaysBack, error) {
	r, err := some(m.o.Store.Q.WayBackNewest(ctx, db.WayBackNewestParams{Thing: thingPrefix + app, Now: m.o.Now().Unix()}))
	if err != nil || r == nil || r.Seat == "" {
		return r, err
	}
	if left, err := forgotten(ctx, m.o.Store.Q, r.Seat); err != nil || left {
		return nil, err
	}
	return r, nil
}

func (m *Manager) backOf(ctx context.Context, app string) (*ServerAppBack, error) {
	r, err := m.back(ctx, app)
	if err != nil || r == nil {
		return nil, err
	}
	out := &ServerAppBack{Kind: r.Kind, Since: r.LeftAt, Until: r.DeleteAt, Machine: r.Machine, Loses: r.Kind == WayUpdate, plan: r.Plan}
	if !out.Loses {
		row, err := found(m.o.Store.Q.ServerAppGet(ctx, app))
		if err != nil {
			return nil, err
		}
		if out.Loses, err = lost(ctx, m.o.Store.Q, row.Machine); err != nil {
			return nil, err
		}
		if here, err := m.stays(ctx, app, row.Machine, r.Machine); err != nil || len(here) > 0 && !out.Loses {
			return nil, err
		}
	}
	return out, nil
}

func (m *Manager) GoBack(ctx context.Context, app string, by By) (ServerJob, error) {
	if !by.Owner {
		return ServerJob{}, ErrYes
	}
	if _, err := m.find(ctx, app); err != nil {
		return ServerJob{}, err
	}
	r, err := m.back(ctx, app)
	switch {
	case err != nil:
		return ServerJob{}, err
	case r == nil:
		return ServerJob{}, ErrState
	case r.Kind == WayUpdate:
		return m.downgrade(ctx, app, *r, by)
	}
	return m.moveBack(ctx, app, *r, by)
}

// moveBack is a Move the other way with the old folder as its base, or a Reclaim when the machine of the app is lost.
func (m *Manager) moveBack(ctx context.Context, app string, r db.WaysBack, by By) (ServerJob, error) {
	row, err := found(m.o.Store.Q.ServerAppGet(ctx, app))
	if err != nil {
		return ServerJob{}, err
	}
	gone, err := lost(ctx, m.o.Store.Q, row.Machine)
	if err != nil {
		return ServerJob{}, err
	}
	if here, err := m.stays(ctx, app, row.Machine, r.Machine); err != nil || len(here) > 0 && !gone {
		return ServerJob{}, firstOf(err, ErrFit)
	}
	if err := seatAway(ctx, m.o.Store.Q, r.Seat); err != nil {
		return ServerJob{}, err
	}
	if !gone {
		if err := m.presentNow(ctx, app); errors.Is(err, run.ErrAway) {
			return ServerJob{}, err
		}
	}
	kind, states := Move, []State{Running, Starting, Failing, Stopped}
	if gone {
		kind, states = Reclaim, append(states, Removed)
	}
	return m.orderPart(ctx, app, kind, by, func(q *db.Queries, now db.ServerApp, d *jobData) error {
		if !gone && isBroken(now) {
			return ErrCopy
		}
		n, err := q.ServerAppPlacementNext(ctx, app)
		d.Way = r.Job
		d.Move = &moveData{From: carry.Slot{Machine: now.Machine, Placement: now.Placement, Seat: now.Seat}, To: carry.Slot{Machine: r.Machine, Placement: n, Seat: r.Seat}, Based: true, Left: r.LeftAt}
		if gone && r.Plan != "" {
			d.Plan = r.Plan
		}
		return err
	}, states...)
}

// sharedOf are the shared folders of a plan, . for all of them.
func sharedOf(p spec.Plan) []string {
	out := []string{}
	for _, f := range p.Folders {
		if f.Kind == spec.Shared {
			out = append(out, f.Name)
		}
	}
	return out
}
