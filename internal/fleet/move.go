package fleet

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/phonefit"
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
	// moveUp is less than moveTrial, so that the word to go on comes before the phone there stops by itself.
	moveUp    = 5 * time.Minute
	moveAgain = time.Minute

	statusDone   = "done"
	statusFailed = "failed"
	statusBack   = "back"

	codeInterrupted = "interrupted"
	codeNotBuilt    = "not-built"
	codeStopped     = "stopped"
	// codeBusy, codeAway and codeOff are what a move waits for: other work on the phone, a machine that does not answer,
	// and the owner's word that this machine is turned off.
	codeBusy = "busy"
	codeAway = "away"
	codeOff  = "off"
	// codeTaken is another phone at the other side, codeGone data that is not there, codeReturned a machine that is not lost.
	codeTaken    = "taken"
	codeGone     = "gone"
	codeReturned = "returned"
	codeDisk     = "disk"
	codeLine     = "line"
	codeDiffers  = "differs"
	codeApps     = "apps"
)

// errNotKept is a step that could not be brought to the disk. Nothing is undone or done after it before that works.
var errNotKept = errors.New("fleet: the move could not be written down for good")

// Swaps are the files that apps get for another type of processor.
type Swaps interface {
	// Find says which of the apps get one, and from where.
	Find(ctx context.Context, arch string, apps []phonefit.App) (map[string]machines.PhoneApp, error)
	// Bring puts the files into phonefit.Drop on the phone, which has to be on. It can be repeated.
	Bring(ctx context.Context, arch string, apps []phonefit.App) ([]phonefit.Swap, error)
	// Take keeps the owner's file for an app until Clear, which takes all files from the phone.
	Take(ctx context.Context, arch string, app phonefit.App, size int64, body io.Reader) error
	// Clear with keep leaves the owner's files for the next try, which takes one only for the same version of its app.
	Clear(ctx context.Context, keep bool) error
}

// MoverOptions is what a Mover stands on.
type MoverOptions struct {
	Fleet  *Manager
	Store  *store.Store
	Ground machines.PhoneGround
	// Carry may be nil: a move then fails as not built.
	Carry carry.Opener
	// Swaps may be nil: every app without code for the other processor is then switched off.
	Swaps Swaps
	// Moved is told after the phone runs on another machine, with crossed when that has another type of processor.
	Moved func(ctx context.Context, crossed bool)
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
	// up is moveUp but in tests, and poll how often the phone is asked there.
	up, poll time.Duration
	// flush brings to the disk what was written down.
	flush func() error

	// turn is held while a move or the look after old phones works.
	turn sync.Mutex

	mu sync.Mutex
	// release gives the phone back, which the move holds from its stop to its end.
	release func()
	cut     context.CancelFunc
	copying carry.Carrying
	others  []machines.PhoneOther
}

var _ machines.PhoneMover = (*Mover)(nil)

func NewMover(o MoverOptions) *Mover {
	if o.Moved == nil {
		o.Moved = func(context.Context, bool) {}
	}
	return &Mover{o: o, wake: make(chan struct{}, 1), hook: func(machines.PhoneStep, string) {}, up: moveUp, poll: healthPoll, flush: o.Store.Flush}
}

// moveData is what the job of a move has to know after a restart.
type moveData struct {
	From carry.Slot `json:"from"`
	To   carry.Slot `json:"to"`
	// Way is the job whose way back this one takes, and Data the phone that moves.
	Way  string `json:"way,omitempty"`
	Data string `json:"data"`
	// Cross is the processor of the other side when it is another one, Files what its apps get.
	Cross string          `json:"cross,omitempty"`
	Files []phonefit.Swap `json:"files,omitempty"`
	// Image is what the phone ran on when the other side was put on the image of that time.
	Image string `json:"image,omitempty"`
	// Based says that the other side had the data before. Since is the clock of the giving side before the first warm pass.
	Based  bool  `json:"based,omitempty"`
	Since  int64 `json:"since,omitempty"`
	WarmBy int64 `json:"warmBy,omitempty"`
	LastBy int64 `json:"lastBy,omitempty"`
	Moved  int64 `json:"moved,omitempty"`
	All    int64 `json:"all,omitempty"`
	// Made, Halted and Tried are written before the other side is touched, the phone is stopped, and one is started there.
	Made   bool `json:"made,omitempty"`
	Halted bool `json:"halted,omitempty"`
	Tried  bool `json:"tried,omitempty"`
	// Switched says that the phone is at the other side now, so nothing is undone any more.
	Switched bool `json:"switched,omitempty"`
	// Off is the owner's word that the machine that does not answer is turned off.
	Off bool `json:"off,omitempty"`
	// Back is why the move is undone, Waits what it waits for.
	Back  string `json:"back,omitempty"`
	Waits string `json:"waits,omitempty"`
}

func (d moveData) encode() string {
	b, _ := json.Marshal(d)
	return string(b)
}

// Hold takes the phone for a move that had stopped it when the last server ended. It has to come before Manager.Run,
// which would start the phone at its old side.
func (m *Mover) Hold(ctx context.Context) error {
	j, d, err := m.running(ctx)
	if err != nil || j.ID == "" || !d.Halted {
		return err
	}
	return m.hold()
}

func (m *Mover) hold() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.release != nil {
		return nil
	}
	r, err := m.o.Fleet.claim(WorkMove)
	m.release = r
	return err
}

func (m *Mover) letGo() {
	m.mu.Lock()
	r := m.release
	m.release = nil
	m.mu.Unlock()
	if r != nil {
		r()
	}
}

func (m *Mover) running(ctx context.Context) (j db.ServerJob, d moveData, err error) {
	rows, err := m.o.Store.Q.ServerJobsRunning(ctx)
	if err != nil {
		return j, d, err
	}
	i := slices.IndexFunc(rows, func(j db.ServerJob) bool { return j.Thing == MoveThing })
	if i < 0 {
		return j, d, nil
	}
	j = rows[i]
	if json.Unmarshal([]byte(j.Data), &d) != nil {
		return db.ServerJob{}, moveData{}, m.end(ctx, j.ID, statusFailed, codeInterrupted)
	}
	return j, d, nil
}

// Run does the moves that are written down until ctx ends. A move that has stopped the phone goes on although the part
// is turned off meanwhile.
func (m *Mover) Run(ctx context.Context) {
	t := time.NewTicker(moveAgain)
	defer t.Stop()
	for {
		if err := m.round(ctx); err != nil && ctx.Err() == nil {
			m.o.Log.Warn("a move of the phone rests and will be tried again", "error", err)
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
	m.turn.Lock()
	defer m.turn.Unlock()
	j, d, err := m.running(ctx)
	if err != nil {
		return err
	}
	if on := m.o.On(ctx); !on && !d.Halted {
		return nil
	} else if j.ID == "" {
		return m.watch(ctx)
	}
	return m.work(ctx, j, d)
}

func (m *Mover) end(ctx context.Context, id, status, code string) error {
	_, err := m.o.Store.Q.ServerJobEnd(ctx, db.ServerJobEndParams{Status: status, Code: code, EndedAt: m.o.Now().Unix(), ID: id})
	return errors.Join(err, m.secure())
}

func (m *Mover) secure() error {
	if err := m.flush(); err != nil {
		return errors.Join(errNotKept, err)
	}
	return nil
}

func (m *Mover) State(ctx context.Context) (machines.PhoneMoveState, error) {
	out := machines.PhoneMoveState{Targets: []machines.PhoneTarget{}, Others: []machines.PhoneOther{}}
	targets, err := m.targets(ctx)
	if err != nil {
		return out, err
	}
	out.Targets = targets
	m.mu.Lock()
	out.Others = append(out.Others, m.others...)
	m.mu.Unlock()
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
	if r, rerr := m.o.Store.Q.GetDevice(ctx, PhoneID); rerr != nil || r.DataID == "" {
		return out, rerr
	}
	if err != nil {
		return out, err
	}
	id, err := m.o.Ground.IDOf(ctx, w.Machine)
	if err != nil {
		return out, err
	}
	out.Back = &machines.PhoneBack{Machine: id, Since: w.LeftAt, Until: w.DeleteAt, Loses: lost(targets)}
	if w.DeleteAt <= m.o.Now().Unix() {
		out.Back.Until = 0
	}
	return out, nil
}

func (m *Mover) targets(ctx context.Context) ([]machines.PhoneTarget, error) {
	list, err := m.o.Ground.Targets(ctx)
	if err != nil {
		return nil, err
	}
	bytes := int64(0)
	if m.o.Fleet != nil {
		short, stop := context.WithTimeout(ctx, glanceWait)
		bytes, _ = m.o.Fleet.DataUsage(short)
		stop()
	}
	arch, moves := "", true
	for _, t := range list {
		if t.Here {
			arch, moves = t.Arch, t.Moves
		}
	}
	for i := range list {
		if list[i].Here {
			continue
		}
		list[i].Bytes = bytes
		list[i].Crosses = arch != "" && list[i].Arch != "" && arch != list[i].Arch
		if !moves || !list[i].Moves {
			list[i].Problems = append(slices.Clone(list[i].Problems), machines.Problem{Code: machines.ProblemMove, Hard: true})
			continue
		}
		if !list[i].Crosses {
			continue
		}
		if ok, err := m.fits(ctx, list[i].Machine); err != nil {
			return nil, err
		} else if !ok {
			list[i].Problems = append(slices.Clone(list[i].Problems), machines.Problem{Code: machines.ProblemProcessor, Hard: true})
		}
	}
	return list, nil
}

// fits says that the data can be changed there for another type of processor.
func (m *Mover) fits(ctx context.Context, machine string) (bool, error) {
	key, err := m.o.Ground.KeyOf(ctx, machine)
	if err != nil {
		return false, err
	}
	p, free, err := m.o.Ground.PhoneAt(ctx, key, 0)
	if err != nil {
		return false, err
	}
	_, ok := devices.As[devices.DataFitter](p)
	return ok, free()
}

// lost says that the machine the phone is on does not answer or was removed, so that only its old side is left.
func lost(list []machines.PhoneTarget) bool {
	return removed(list) || slices.ContainsFunc(list, func(t machines.PhoneTarget) bool {
		return t.Here && slices.ContainsFunc(t.Problems, func(p machines.Problem) bool { return p.Code == machines.ProblemAway })
	})
}

func removed(list []machines.PhoneTarget) bool {
	return !slices.ContainsFunc(list, func(t machines.PhoneTarget) bool { return t.Here })
}

// way is open as long as the old side is there, also after its week while the phone in use is not well.
func (m *Mover) way(ctx context.Context) (db.WaysBack, error) {
	ways, err := m.o.Store.Q.WaysBackOf(ctx, MoveThing)
	if err != nil {
		return db.WaysBack{}, err
	}
	if i := slices.IndexFunc(ways, func(w db.WaysBack) bool { return w.DeleteAt > 0 }); i >= 0 {
		return ways[i], nil
	}
	return db.WaysBack{}, machines.ErrNoWay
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
		ID: j.ID, Kind: machines.PhoneMoveKind(j.Kind), Step: machines.PhoneStep(j.Step), Steps: []machines.PhoneStep{},
		Status: j.Status, Code: j.Code, Stopping: j.Stopping == 1, From: from, To: to, Started: j.StartedAt, Ended: j.EndedAt, Bytes: d.Moved, Total: d.All,
	}
	for _, s := range machines.PhoneMoveSteps[out.Kind] {
		if s != machines.StepFit || d.Cross != "" {
			out.Steps = append(out.Steps, s)
		}
	}
	if out.Status == "running" {
		if out.Code = d.Waits; out.Code == "" {
			out.Code = d.Back
		}
		m.mu.Lock()
		if m.copying != nil {
			out.Bytes += m.copying.Moved()
		}
		m.mu.Unlock()
	}
	return out, err
}

func (m *Mover) Move(ctx context.Context, machine string) (machines.PhoneMove, error) {
	to, err := m.o.Ground.KeyOf(ctx, machine)
	if err != nil {
		return machines.PhoneMove{}, err
	}
	if _, err := m.able(ctx, to, false); err != nil {
		return machines.PhoneMove{}, err
	}
	return m.write(ctx, machines.PhoneMoves, to)
}

// able refuses what cannot work before anything is ordered. With back a phone whose machine is lost is a reclaim.
func (m *Mover) able(ctx context.Context, to string, back bool) (machines.PhoneMoveKind, error) {
	kind := machines.PhoneMoves
	list, err := m.o.Ground.Targets(ctx)
	if err != nil {
		return kind, err
	}
	if back && lost(list) {
		kind = machines.PhoneReclaims
	} else if removed(list) {
		return kind, machines.ErrKept
	}
	if m.o.Carry == nil && kind == machines.PhoneMoves {
		return kind, machines.ErrNotBuilt
	}
	id, err := m.o.Ground.IDOf(ctx, to)
	if err != nil {
		return kind, err
	}
	for _, t := range list {
		if !t.Moves && (t.Machine == id || t.Here && kind == machines.PhoneMoves) {
			return kind, machines.ErrNotBuilt
		}
	}
	return kind, nil
}

// Back is a move like any other while the machine of the phone answers, else the phone starts at its old side as it was.
func (m *Mover) Back(ctx context.Context) (machines.PhoneMove, error) {
	w, err := m.way(ctx)
	if err != nil {
		return machines.PhoneMove{}, err
	}
	kind, err := m.able(ctx, w.Machine, true)
	if err != nil {
		return machines.PhoneMove{}, err
	}
	return m.write(ctx, kind, w.Machine)
}

// write takes the new placement in the transaction of the job, so that a job taken up again has the same one.
func (m *Mover) write(ctx context.Context, kind machines.PhoneMoveKind, to string) (machines.PhoneMove, error) {
	var row db.ServerJob
	err := m.o.Store.Tx(ctx, func(q *db.Queries) error {
		p, err := q.GetDevice(ctx, PhoneID)
		if errors.Is(err, sql.ErrNoRows) || err == nil && p.DataID == "" {
			return machines.ErrNoPhone
		}
		if err != nil {
			return err
		}
		if last, err := q.ServerJobLast(ctx, MoveThing); err == nil && last.Status == "running" {
			return machines.ErrMoving
		} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if p.Machine == to {
			return machines.ErrState
		}
		n, err := q.PhonePlacementNext(ctx, PhoneID)
		if err != nil {
			return err
		}
		ways, err := q.WaysBackOf(ctx, MoveThing)
		if err != nil {
			return err
		}
		d := moveData{From: carry.Slot{Machine: p.Machine, Placement: p.Placement}, To: carry.Slot{Machine: to, Placement: n}, Data: p.DataID}
		if i := slices.IndexFunc(ways, func(w db.WaysBack) bool { return w.Machine == to }); i >= 0 {
			d.Way = ways[i].Job
		}
		id := ids.New("sjob_")
		if err := q.ServerJobCreate(ctx, db.ServerJobCreateParams{
			ID: id, Thing: MoveThing, Kind: string(kind), Step: string(machines.StepCheck), Data: d.encode(), Actor: "owner", StartedAt: m.o.Now().Unix(),
		}); err != nil {
			return err
		}
		row, err = q.ServerJobGet(ctx, id)
		return err
	})
	if err != nil {
		return machines.PhoneMove{}, err
	}
	if err := m.secure(); err != nil {
		return machines.PhoneMove{}, errors.Join(err, m.end(context.WithoutCancel(ctx), row.ID, statusFailed, codeInterrupted))
	}
	m.kick()
	return m.shown(ctx, row)
}

func (m *Mover) kick() {
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

// Stop works until the phone is at the other side. From then on Back is the way.
func (m *Mover) Stop(ctx context.Context) (machines.PhoneMove, error) {
	j, d, err := m.running(ctx)
	if err != nil {
		return machines.PhoneMove{}, err
	}
	if j.ID == "" || d.Switched {
		return machines.PhoneMove{}, machines.ErrNoWay
	}
	if n, err := m.o.Store.Q.ServerJobStop(ctx, j.ID); err != nil || n == 0 {
		return machines.PhoneMove{}, errors.Join(err, noWay(n))
	}
	if err := m.secure(); err != nil {
		return machines.PhoneMove{}, err
	}
	m.mu.Lock()
	if m.cut != nil {
		m.cut()
	}
	m.mu.Unlock()
	m.kick()
	return m.again(ctx, j.ID)
}

func noWay(n int64) error {
	if n == 0 {
		return machines.ErrNoWay
	}
	return nil
}

func (m *Mover) again(ctx context.Context, id string) (machines.PhoneMove, error) {
	j, err := m.o.Store.Q.ServerJobGet(ctx, id)
	if err != nil {
		return machines.PhoneMove{}, err
	}
	return m.shown(ctx, j)
}

// Off waits for the step that asks for it, which would write over it.
func (m *Mover) Off(ctx context.Context) (machines.PhoneMove, error) {
	if _, _, err := m.waitsForOff(ctx); err != nil {
		return machines.PhoneMove{}, err
	}
	m.turn.Lock()
	defer m.turn.Unlock()
	j, d, err := m.waitsForOff(ctx)
	if err != nil {
		return machines.PhoneMove{}, err
	}
	d.Off, d.Waits = true, ""
	if err := m.note(ctx, j.ID, machines.PhoneStep(j.Step), d); err != nil {
		return machines.PhoneMove{}, err
	}
	m.kick()
	return m.again(ctx, j.ID)
}

func (m *Mover) waitsForOff(ctx context.Context) (db.ServerJob, moveData, error) {
	j, d, err := m.running(ctx)
	if err == nil && (j.ID == "" || d.Waits != codeOff) {
		err = machines.ErrNoWay
	}
	return j, d, err
}

// note is on the disk when it returns nil. Only then may the other side be touched, the phone stop, or one start there.
func (m *Mover) note(ctx context.Context, id string, step machines.PhoneStep, d moveData) error {
	n, err := m.o.Store.Q.ServerJobStep(ctx, db.ServerJobStepParams{Step: string(step), Data: d.encode(), ID: id})
	if err := errors.Join(err, noWay(n)); err != nil {
		return err
	}
	return m.secure()
}
