package fleet

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/serverapps/carry"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	// MoveThing is how the jobs and the ways back of the phone name it.
	MoveThing = "phone"

	moveKeeps = 7 * 24 * time.Hour
	moveWarm  = 24 * time.Hour
	moveLast  = 30 * time.Minute
	moveTrial = 10 * time.Minute
	moveAgain = time.Minute

	codeInterrupted = "interrupted"
	codeNotBuilt    = "not-built"
)

// MoverOptions is what a Mover stands on.
type MoverOptions struct {
	Fleet  *Manager
	Store  *store.Store
	Ground machines.PhoneGround
	// Carry may be nil: a move then fails as not built.
	Carry carry.Opener
	On    func(ctx context.Context) bool
	Now   func() time.Time
	Log   *slog.Logger
}

// Mover is machines.PhoneMover over the jobs of the server.
type Mover struct {
	o    MoverOptions
	wake chan struct{}
	// hook is told before a step begins, and in the tests ends the server there.
	hook func(step machines.PhoneStep, when string)
}

var _ machines.PhoneMover = (*Mover)(nil)

func NewMover(o MoverOptions) *Mover {
	return &Mover{o: o, wake: make(chan struct{}, 1), hook: func(machines.PhoneStep, string) {}}
}

// moveData is what the job of a move has to know after a restart.
type moveData struct {
	From carry.Slot `json:"from"`
	To   carry.Slot `json:"to"`
	// Way is the job whose way back this one takes.
	Way string `json:"way,omitempty"`
	// Based says that the other side had the data before. Since is the clock of the giving side before the first warm pass.
	Based  bool   `json:"based,omitempty"`
	Since  int64  `json:"since,omitempty"`
	WarmBy int64  `json:"warmBy,omitempty"`
	Trial  int64  `json:"trial,omitempty"`
	Moved  int64  `json:"moved,omitempty"`
	All    int64  `json:"all,omitempty"`
	WasOn  bool   `json:"wasOn,omitempty"`
	Back   string `json:"back,omitempty"`
	Waits  string `json:"waits,omitempty"`
}

func (d moveData) encode() string {
	b, _ := json.Marshal(d)
	return string(b)
}

// Run does the moves that are written down until ctx ends. While the part is off it rests.
func (m *Mover) Run(ctx context.Context) {
	t := time.NewTicker(moveAgain)
	defer t.Stop()
	for {
		if m.o.On(ctx) {
			if err := m.round(ctx); err != nil && ctx.Err() == nil {
				m.o.Log.Warn("a move of the phone rests and will be tried again", "error", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-m.wake:
		case <-t.C:
		}
	}
}

func (m *Mover) round(ctx context.Context) error {
	rows, err := m.o.Store.Q.ServerJobsRunning(ctx)
	if err != nil {
		return err
	}
	for _, j := range rows {
		if j.Thing == MoveThing {
			return m.work(ctx, j)
		}
	}
	return nil
}

func (m *Mover) work(ctx context.Context, j db.ServerJob) error {
	var d moveData
	if err := json.Unmarshal([]byte(j.Data), &d); err != nil {
		return m.end(ctx, j.ID, "failed", codeInterrupted)
	}
	steps := machines.PhoneMoveSteps[machines.PhoneMoveKind(j.Kind)]
	i := slices.Index(steps, machines.PhoneStep(j.Step))
	if i < 0 {
		return m.end(ctx, j.ID, "failed", codeInterrupted)
	}
	for ; i < len(steps); i++ {
		if !m.o.On(ctx) {
			return nil
		}
		if _, err := m.o.Store.Q.ServerJobStep(ctx, db.ServerJobStepParams{Step: string(steps[i]), Data: d.encode(), ID: j.ID}); err != nil {
			return err
		}
		m.hook(steps[i], "before")
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := m.step(ctx, machines.PhoneMoveKind(j.Kind), steps[i], &d); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			m.o.Log.Warn("a move of the phone failed", "step", string(steps[i]), "error", err)
			code := string(steps[i])
			if errors.Is(err, machines.ErrNotBuilt) {
				code = codeNotBuilt
			}
			return m.end(ctx, j.ID, "failed", code)
		}
	}
	return m.end(ctx, j.ID, "done", "")
}

// step does one step. It can be repeated, and the server can end at any moment in it.
func (m *Mover) step(context.Context, machines.PhoneMoveKind, machines.PhoneStep, *moveData) error {
	return machines.ErrNotBuilt
}

func (m *Mover) end(ctx context.Context, id, status, code string) error {
	_, err := m.o.Store.Q.ServerJobEnd(ctx, db.ServerJobEndParams{Status: status, Code: code, EndedAt: m.o.Now().Unix(), ID: id})
	return err
}

// State leaves the targets out until they are built.
func (m *Mover) State(ctx context.Context) (machines.PhoneMoveState, error) {
	out := machines.PhoneMoveState{Targets: []machines.PhoneTarget{}}
	j, err := m.o.Store.Q.ServerJobLast(ctx, MoveThing)
	if err == nil {
		x, err := m.shown(ctx, j)
		if err != nil {
			return out, err
		}
		out.Job = &x
	} else if !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	w, err := m.way(ctx)
	if errors.Is(err, machines.ErrNoWay) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	id, err := m.o.Ground.IDOf(ctx, w.Machine)
	if err != nil {
		return out, err
	}
	out.Back = &machines.PhoneBack{Machine: id, Since: w.LeftAt, Until: w.DeleteAt}
	return out, nil
}

func (m *Mover) way(ctx context.Context) (db.WaysBack, error) {
	w, err := m.o.Store.Q.WayBackNewest(ctx, db.WayBackNewestParams{Thing: MoveThing, Now: m.o.Now().Unix()})
	if errors.Is(err, sql.ErrNoRows) {
		err = machines.ErrNoWay
	}
	return w, err
}

func (m *Mover) shown(ctx context.Context, j db.ServerJob) (machines.PhoneMove, error) {
	var d moveData
	_ = json.Unmarshal([]byte(j.Data), &d)
	from, err := m.o.Ground.IDOf(ctx, d.From.Machine)
	if err != nil {
		return machines.PhoneMove{}, err
	}
	to, err := m.o.Ground.IDOf(ctx, d.To.Machine)
	out := machines.PhoneMove{
		ID: j.ID, Kind: machines.PhoneMoveKind(j.Kind), Step: machines.PhoneStep(j.Step), Steps: machines.PhoneMoveSteps[machines.PhoneMoveKind(j.Kind)],
		Status: j.Status, Code: j.Code, Stopping: j.Stopping == 1, From: from, To: to, Started: j.StartedAt, Ended: j.EndedAt, Bytes: d.Moved, Total: d.All,
	}
	if out.Steps == nil {
		out.Steps = []machines.PhoneStep{}
	}
	if out.Status == "running" {
		if out.Code = d.Waits; out.Code == "" {
			out.Code = d.Back
		}
	}
	return out, err
}

// Move takes the new placement in the transaction of the job, so that a job taken up again has the same one.
func (m *Mover) Move(ctx context.Context, machine string) (machines.PhoneMove, error) {
	to, err := m.o.Ground.KeyOf(ctx, machine)
	if err != nil {
		return machines.PhoneMove{}, err
	}
	return m.write(ctx, to, "")
}

func (m *Mover) Back(ctx context.Context) (machines.PhoneMove, error) {
	w, err := m.way(ctx)
	if err != nil {
		return machines.PhoneMove{}, err
	}
	return m.write(ctx, w.Machine, w.Job)
}

func (m *Mover) write(ctx context.Context, to, way string) (machines.PhoneMove, error) {
	var row db.ServerJob
	err := m.o.Store.Tx(ctx, func(q *db.Queries) error {
		p, err := q.GetDevice(ctx, PhoneID)
		if errors.Is(err, sql.ErrNoRows) || err == nil && p.DataID == "" {
			return machines.ErrNoPhone
		}
		if err != nil {
			return err
		}
		if p.Machine == to {
			return machines.ErrState
		}
		if last, err := q.ServerJobLast(ctx, MoveThing); err == nil && last.Status == "running" {
			return machines.ErrState
		} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		n, err := q.PhonePlacementNext(ctx, PhoneID)
		if err != nil {
			return err
		}
		d := moveData{From: carry.Slot{Machine: p.Machine, Placement: p.Placement}, To: carry.Slot{Machine: to, Placement: n}, Way: way, Based: way != ""}
		id := ids.New("sjob_")
		if err := q.ServerJobCreate(ctx, db.ServerJobCreateParams{
			ID: id, Thing: MoveThing, Kind: string(machines.PhoneMoves), Step: string(machines.StepCheck), Data: d.encode(), Actor: "owner", StartedAt: m.o.Now().Unix(),
		}); err != nil {
			return err
		}
		row, err = q.ServerJobGet(ctx, id)
		return err
	})
	if err != nil {
		return machines.PhoneMove{}, err
	}
	select {
	case m.wake <- struct{}{}:
	default:
	}
	return m.shown(ctx, row)
}

// Stop is not built: no move comes so far that something of it could be undone.
func (m *Mover) Stop(ctx context.Context) (machines.PhoneMove, error) {
	return machines.PhoneMove{}, machines.ErrNoWay
}
