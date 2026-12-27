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
	"github.com/popcan-app/popcan/internal/machines/wire"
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
	// moveSoon is moveAgain while the phone is off for its move.
	moveSoon = 5 * time.Second
	// bootAsk is how long a phone waits at the start of this server for machines that may have a newer one.
	bootAsk = 20 * time.Second
	// offAsk is the most one try of asking a machine takes.
	offAsk = 5 * time.Second
	// livelyAsk is the same for a look at a phone that opens a window.
	livelyAsk = 20 * time.Second
	// offNow is that question right before another phone starts. offMinute is how long the machine is asked on beside the
	// start, every offEach.
	offNow    = 2 * time.Second
	offMinute = time.Minute
	offEach   = 3 * time.Second
	// moveDue is how long the week of an old side has to be over before it goes: a clock can be wrong for a while.
	moveDue = time.Hour
	// moveEnds is how often a phone on trial has to be seen off before its trial is over.
	moveEnds = 3
	// moveRests is about what a phone needs to stop, to be compared and to start again, moveFits what a change of the
	// processor adds. Both are in seconds.
	moveRests = 30
	moveFits  = 15
	// restShare is which part of the data changes between the first copy and the last, about.
	restShare = 50
	// copyTells is how much a copy has to be to tell the speed of the next one.
	copyTells = 32 << 20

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
	// codeBroken is a disk that did not take what was written.
	codeBroken = "broken"
	// codeUnfinished is data that a copy did not finish.
	codeUnfinished = "unfinished"
	// codeNewer is a phone that was in use after what this server remembers.
	codeNewer = "newer"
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
	// LineSpeed is what a copy between two machines was measured with, in bits a second. It may be nil.
	LineSpeed func(ctx context.Context, from, to string) int64
	// Highest is the highest number that phone was given, as anything outside the database knows it. It may be nil.
	Highest func(data string) int64
	// Trial is how long a phone may run at the other side without a word, moveTrial when it is 0.
	Trial time.Duration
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
	// silence is awayAfter, minute offMinute and each offEach but in tests.
	silence, minute, each time.Duration
	hushes                sync.WaitGroup
	// met are the machines on which copies nobody knows were ended. The turn guards it.
	met map[string]bool
	// checked is the job whose machines were asked whether the phone is newer than it. fresh says that the phone is held
	// since began because this server is just up and did not ask yet. The turn guards them.
	checked string
	fresh   bool
	began   time.Time
	// sure is the owner's word that no newer phone lies on a machine that does not answer.
	sure bool
	// flush brings to the disk what was written down.
	flush func() error

	// turn is held while a move or the look after old phones works.
	turn sync.Mutex

	mu sync.Mutex
	// release gives the phone back, which the move holds from its stop to its end.
	release func()
	cut     context.CancelFunc
	copying carry.Carrying
	// asking ends a question to a machine that may be turned off, and said is the owner's word on its way.
	asking context.CancelFunc
	said   bool
	// older says that the owner is asked because the phone was in use after what this server remembers.
	older bool
	// due is since when the week of an old side is over, by the job that left it.
	due      map[string]time.Time
	dueAfter time.Duration
	others   []machines.PhoneOther
}

var _ machines.PhoneMover = (*Mover)(nil)

func NewMover(o MoverOptions) *Mover {
	if o.Moved == nil {
		o.Moved = func(context.Context, bool) {}
	}
	if o.Trial <= 0 {
		o.Trial = moveTrial
	}
	return &Mover{o: o, due: map[string]time.Time{}, dueAfter: moveDue, wake: make(chan struct{}, 1), hook: func(machines.PhoneStep, string) {}, up: moveUp, poll: healthPoll, silence: awayAfter, minute: offMinute, each: offEach, met: map[string]bool{}, flush: o.Store.Flush}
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
	// Kept are the apps that get the files they had at the other side, and Saved says that those were put aside there.
	Kept  []string `json:"kept,omitempty"`
	Saved bool     `json:"saved,omitempty"`
	// Image is what the phone ran on when the other side was put on the image of that time.
	Image string `json:"image,omitempty"`
	// Based says that the other side had the data before. Since is the clock of the giving side before the first warm pass.
	Based  bool  `json:"based,omitempty"`
	Since  int64 `json:"since,omitempty"`
	WarmBy int64 `json:"warmBy,omitempty"`
	// Warmed is what the copy beside the phone in use took over, in WarmFor milliseconds.
	Warmed  int64 `json:"warmed,omitempty"`
	WarmFor int64 `json:"warmFor,omitempty"`
	LastBy  int64 `json:"lastBy,omitempty"`
	Moved   int64 `json:"moved,omitempty"`
	All     int64 `json:"all,omitempty"`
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

// Hold takes the phone until the other machines were asked for a newer one, or for a move that had stopped it when the
// last server ended. It has to come before Manager.Run, which would start the phone at its old side.
func (m *Mover) Hold(ctx context.Context) error {
	j, d, err := m.running(ctx)
	if err != nil {
		return err
	}
	if j.ID == "" || !d.Halted {
		if !m.o.On(ctx) {
			return nil
		}
		r, err := m.o.Store.Q.GetDevice(ctx, PhoneID)
		if errors.Is(err, sql.ErrNoRows) || err == nil && r.DataID == "" {
			return nil
		}
		if err != nil {
			return err
		}
		if list, err := m.o.Ground.Targets(ctx); err != nil || len(list) < 2 {
			return err
		}
	}
	m.fresh, m.began = true, time.Now()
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
	defer m.hushes.Wait()
	for {
		if err := m.round(ctx); err != nil && ctx.Err() == nil {
			m.o.Log.Warn("a move of the phone rests and will be tried again", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-m.wake:
		case <-time.After(m.pause()):
		}
	}
}

func (m *Mover) pause() time.Duration {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.release != nil {
		return moveSoon
	}
	return moveAgain
}

func (m *Mover) round(ctx context.Context) error {
	m.turn.Lock()
	defer m.turn.Unlock()
	// The owner's word waits for the turn and comes first.
	if m.word() {
		return nil
	}
	j, d, err := m.running(ctx)
	if err != nil {
		return err
	}
	if on := m.o.On(ctx); !on && !d.Halted {
		if m.fresh {
			m.freed(ctx)
		}
		return nil
	} else if j.ID == "" {
		if ok, err := m.first(ctx); err != nil || !ok {
			return err
		}
		return m.watch(ctx)
	}
	err = m.work(ctx, j, d)
	if now, _, rerr := m.running(ctx); rerr == nil && now.ID == "" {
		if m.fresh {
			m.freed(ctx)
		}
		m.kick()
	}
	return err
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
	out := machines.PhoneMoveState{Targets: []machines.PhoneTarget{}, Others: []machines.PhoneOther{}, Asks: []string{}}
	targets, err := m.targets(ctx)
	if err != nil {
		return out, err
	}
	out.Targets, out.Asks = targets, m.silent(targets)
	at, err := m.o.Store.Q.PhonePlaced(ctx, PhoneID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	here, err := m.o.Ground.IDOf(ctx, at.Machine)
	if err != nil {
		return out, err
	}
	m.mu.Lock()
	out.Others = append(out.Others, m.others...)
	m.mu.Unlock()
	// The list can be from before the last move.
	out.Others = slices.DeleteFunc(out.Others, func(o machines.PhoneOther) bool { return o.Machine == here })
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
	arch, moves, from := "", true, ""
	for _, t := range list {
		if t.Here {
			arch, moves, from = t.Arch, t.Moves, t.Machine
		}
	}
	ways, err := m.o.Store.Q.WaysBackOf(ctx, MoveThing)
	if err != nil {
		return nil, err
	}
	jobs, err := m.o.Store.Q.ServerJobsOf(ctx, MoveThing)
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].Here {
			continue
		}
		list[i].Bytes = bytes
		list[i].Crosses = arch != "" && list[i].Arch != "" && arch != list[i].Arch
		if err := m.about(ctx, &list[i], from, ways, jobs); err != nil {
			return nil, err
		}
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

// about adds what an owner has to know before a move there.
func (m *Mover) about(ctx context.Context, t *machines.PhoneTarget, from string, ways []db.WaysBack, jobs []db.ServerJob) error {
	to, err := m.o.Ground.KeyOf(ctx, t.Machine)
	if err != nil {
		return err
	}
	t.Way = slices.ContainsFunc(ways, func(w db.WaysBack) bool { return w.Machine == to && w.DeleteAt > 0 })
	// The list of others can be from before the last move.
	left := slices.ContainsFunc(ways, func(w db.WaysBack) bool { return w.Machine == to })
	if o := m.other(t.Machine); o != nil && (!o.Known && !left || !o.Same && !o.Half) {
		t.Problems = append(slices.Clone(t.Problems), machines.Problem{Code: machines.ProblemTaken, Hard: true})
	}
	if from == "" {
		return nil
	}
	at, err := m.o.Ground.KeyOf(ctx, from)
	if err != nil {
		return err
	}
	speed := copiedAt(jobs, at, to)
	if speed == 0 && m.o.LineSpeed != nil {
		speed = m.o.LineSpeed(ctx, at, to) / 8
	}
	if speed <= 0 {
		return nil
	}
	if t.Bytes > 0 {
		t.Seconds = max(1, t.Bytes/speed)
	}
	t.Pause = moveRests + min(carry.Enough, t.Bytes/restShare)/speed
	if t.Crosses {
		t.Pause += moveFits
	}
	return nil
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
	if j, _, err := m.running(ctx); err != nil || j.ID != "" {
		return machines.PhoneMove{}, errors.Join(err, movingIf(j.ID != ""))
	}
	if at, err := m.o.Store.Q.PhonePlaced(ctx, PhoneID); err == nil && at.Machine != to {
		if half, err := m.halfAt(ctx, at.Machine); err == nil && half {
			return machines.PhoneMove{}, devices.ErrUnfinished
		}
	}
	if lies, err := m.lies(ctx, to); err == nil && lies == liesHalf {
		return machines.PhoneMove{}, devices.ErrUnfinished
	} else if err == nil && lies == liesNewer {
		return machines.PhoneMove{}, m.unlink(ctx, to)
	} else if err == nil && lies != "" && lies != liesOld {
		return machines.PhoneMove{}, machines.ErrTaken
	}
	m.learn(ctx, to)
	return m.write(ctx, machines.PhoneMoves, to)
}

const (
	// liesOld is what a move left, liesSame the phone of now where no move left it, liesOther any other one.
	liesOld   = "old"
	liesSame  = "same"
	liesOther = "other"
	// liesHalf is a copy that was not finished and that no way back leads to.
	liesHalf = "half"
	// liesNewer is one a move left that was in use again since.
	liesNewer = "newer"
)

// lies says which phone lies at a machine, nothing when there is none.
func (m *Mover) lies(ctx context.Context, key string) (string, error) {
	r, err := m.o.Store.Q.GetDevice(ctx, PhoneID)
	if err != nil || r.DataID == "" || r.Machine == key {
		return "", err
	}
	ways, err := m.o.Store.Q.WaysBackOf(ctx, MoveThing)
	if err != nil {
		return "", err
	}
	p, free, err := m.o.Ground.PhoneAt(ctx, key, r.Placement)
	if err != nil {
		return "", err
	}
	defer func() { _ = free() }()
	short, stop := context.WithTimeout(ctx, offAsk)
	defer stop()
	has, err := p.DataID(short, PhoneID)
	switch {
	case errors.Is(err, devices.ErrNotFound):
		return "", nil
	case err != nil:
		return "", err
	case has != r.DataID:
		return liesOther, nil
	}
	mark, err := markOf(short, p)
	i := slices.IndexFunc(ways, func(w db.WaysBack) bool { return w.Machine == key })
	switch {
	case err != nil:
		return "", err
	case i >= 0 && !mark.Half && mark.Number > ways[i].Placement:
		return liesNewer, nil
	case i >= 0:
		return liesOld, nil
	case mark.Half:
		return liesHalf, nil
	}
	return liesSame, nil
}

// unlink keeps a phone that was in use after it was left from being written over or deleted as an old side. It is listed as
// one the owner can use instead.
func (m *Mover) unlink(ctx context.Context, key string) error {
	ways, err := m.o.Store.Q.WaysBackOf(ctx, MoveThing)
	if err != nil {
		return err
	}
	for _, w := range ways {
		if w.Machine == key {
			if _, err := m.o.Store.Q.WayBackDelete(ctx, w.Job); err != nil {
				return err
			}
		}
	}
	id, err := m.o.Ground.IDOf(ctx, key)
	if err != nil {
		return err
	}
	m.mu.Lock()
	m.others = slices.DeleteFunc(m.others, func(o machines.PhoneOther) bool { return o.Machine == id })
	m.others = append(m.others, machines.PhoneOther{Machine: id, Same: true, State: string(devices.Stopped), Copies: -1})
	m.mu.Unlock()
	m.kick()
	return errors.Join(machines.ErrNewer, m.secure())
}

func (m *Mover) Take(ctx context.Context, machine string) (machines.PhoneMove, error) {
	to, err := m.o.Ground.KeyOf(ctx, machine)
	if err != nil {
		return machines.PhoneMove{}, err
	}
	list, err := m.o.Ground.Targets(ctx)
	if err != nil {
		return machines.PhoneMove{}, err
	}
	if removed(list) {
		return machines.PhoneMove{}, machines.ErrKept
	}
	if lost(list) {
		return machines.PhoneMove{}, wire.ErrAway
	}
	if slices.ContainsFunc(list, func(t machines.PhoneTarget) bool { return !t.Moves && (t.Here || t.Machine == machine) }) {
		return machines.PhoneMove{}, machines.ErrNotBuilt
	}
	if lies, err := m.lies(ctx, to); err != nil {
		return machines.PhoneMove{}, err
	} else if lies == liesHalf {
		return machines.PhoneMove{}, devices.ErrUnfinished
	} else if lies != liesSame {
		return machines.PhoneMove{}, machines.ErrNoWay
	}
	m.learn(ctx, to)
	return m.write(ctx, machines.PhoneTakes, to)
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
	if kind == machines.PhoneMoves {
		if lies, err := m.lies(ctx, w.Machine); err == nil && lies == liesNewer {
			return machines.PhoneMove{}, m.unlink(ctx, w.Machine)
		}
	}
	m.learn(ctx, w.Machine)
	at, err := m.o.Store.Q.PhonePlaced(ctx, PhoneID)
	if err != nil {
		return machines.PhoneMove{}, err
	}
	half := false
	if kind == machines.PhoneMoves {
		if half, err = m.halfAt(ctx, at.Machine); err != nil && !waits(err) {
			return machines.PhoneMove{}, err
		}
	}
	// Half a copy gives nothing back, so the old side is taken as it is.
	if half {
		if old, err := m.halfAt(ctx, w.Machine); err != nil {
			return machines.PhoneMove{}, err
		} else if old {
			return machines.PhoneMove{}, devices.ErrUnfinished
		}
		if _, err := m.o.Store.Q.WayBackDelete(ctx, w.Job); err != nil {
			return machines.PhoneMove{}, err
		}
		kind = machines.PhoneTakes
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
		if err := machines.MainBusy(ctx, q); err != nil {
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

// Off ends the question the step that asks for it still has open, and waits for that step, which would write over it.
func (m *Mover) Off(ctx context.Context) (machines.PhoneMove, error) {
	m.mu.Lock()
	older := m.older
	m.mu.Unlock()
	if older {
		m.turn.Lock()
		m.sure = true
		m.turn.Unlock()
		m.kick()
		return machines.PhoneMove{Steps: []machines.PhoneStep{}}, nil
	}
	if _, _, err := m.waitsForOff(ctx); err != nil {
		return machines.PhoneMove{}, err
	}
	m.mu.Lock()
	m.said = true
	if m.asking != nil {
		m.asking()
	}
	m.mu.Unlock()
	m.turn.Lock()
	defer m.turn.Unlock()
	m.mu.Lock()
	m.said = false
	m.mu.Unlock()
	m.kick()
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
