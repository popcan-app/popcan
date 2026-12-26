package serverapps

import (
	"context"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/serverapps/carry"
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
	Loses bool `json:"loses" doc:"What the app wrote since then is lost: after an update, and after a move to a machine that is gone"`
}

// ServerAppTarget is a machine an app that runs can move to.
type ServerAppTarget struct {
	ServerAppPlace
	Here    bool  `json:"here" doc:"The app is on this one"`
	Bytes   int64 `json:"bytes" doc:"What has to go over, 0 when that is not known"`
	Seconds int64 `json:"seconds" doc:"How long the copy takes while the app runs, 0 when the line was never measured"`
	Pause   int64 `json:"pause" doc:"How long the app stands still, in seconds, 0 when that is not known"`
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
}

func (m *Manager) Targets(ctx context.Context, app string) ([]ServerAppTarget, error) {
	if _, err := m.find(ctx, app); err != nil {
		return nil, err
	}
	return nil, ErrNotBuilt
}

// Move takes the new placement in the transaction of the job, so that a job taken up again has the same one.
func (m *Manager) Move(ctx context.Context, app string, in ServerAppMove, by By) (ServerJob, error) {
	if !by.Owner {
		return ServerJob{}, ErrYes
	}
	to, err := m.target(ctx, app, in.Machine)
	if err != nil {
		return ServerJob{}, err
	}
	return m.orderPart(ctx, app, Move, by, func(q *db.Queries, now db.ServerApp, d *jobData) error {
		if now.Machine == to {
			return ErrState
		}
		n, err := q.ServerAppPlacementNext(ctx, app)
		d.Move = &moveData{From: carry.Slot{Machine: now.Machine, Placement: now.Placement}, To: carry.Slot{Machine: to, Placement: n}}
		return err
	}, Running, Starting, Failing, Stopped)
}

// target answers how the rows name a machine of the list, when nothing hard speaks against the app there.
func (m *Manager) target(ctx context.Context, app, id string) (string, error) {
	r, err := m.find(ctx, app)
	if err != nil {
		return "", err
	}
	p := r.shown()
	for _, x := range m.machines(ctx) {
		if x.ID != id {
			continue
		}
		room := m.room(ctx, app, key(x))
		against := machines.FitApp(x, p.Memory(), room.Memory, room.Disk)
		far, err := m.elsewhere(ctx, m.o.Store.Q, p, key(x))
		if err != nil {
			return "", err
		}
		if slices.ContainsFunc(append(against, far...), func(p machines.Problem) bool { return p.Hard }) {
			return "", ErrFit
		}
		return key(x), nil
	}
	return "", ErrFit
}

// back is the newest way back of an app, nil without one.
func (m *Manager) back(ctx context.Context, app string) (*db.WaysBack, error) {
	return some(m.o.Store.Q.WayBackNewest(ctx, db.WayBackNewestParams{Thing: thingPrefix + app, Now: m.o.Now().Unix()}))
}

func (m *Manager) backOf(ctx context.Context, app string) (*ServerAppBack, error) {
	r, err := m.back(ctx, app)
	if err != nil || r == nil {
		return nil, err
	}
	return &ServerAppBack{Kind: r.Kind, Since: r.LeftAt, Until: r.DeleteAt, Machine: r.Machine, Loses: r.Kind == WayUpdate}, nil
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
	kind := Move
	if gone {
		kind = Reclaim
	}
	return m.orderPart(ctx, app, kind, by, func(q *db.Queries, now db.ServerApp, d *jobData) error {
		n, err := q.ServerAppPlacementNext(ctx, app)
		d.Way = r.Job
		d.Move = &moveData{From: carry.Slot{Machine: now.Machine, Placement: now.Placement}, To: carry.Slot{Machine: r.Machine, Placement: n}, Based: true}
		return err
	}, Running, Starting, Failing, Stopped)
}

func movePart() part    { return part{heavy: true, perform: notBuilt} }
func reclaimPart() part { return part{perform: notBuilt} }
