package handover

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/role"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	statusRunning = "running"
	statusDone    = "done"
	statusFailed  = "failed"
	statusBack    = "back"

	codeStopped = "stopped"
	codeBusy    = "busy"
	codeAway    = "away"
	codeImage   = "image"
	codeRoot    = "root"
	codeDisk    = "disk"
	codeState   = "state"
	codeShelf   = "shelf"
	codeAddress = "address"

	// warmMost passes are made while everything runs, fewer once a pass brought less than warmLittle.
	warmMost   = 5
	warmLittle = 64 << 20
	// reachTries are for a container that has just been made.
	reachTries = 3
	// firstLook is how long a look waits for a line that nobody measured yet, a little more than that takes.
	firstLook = 5 * time.Second
	// sweepRests is how many rounds lie between two looks for leftovers.
	sweepRests = 6
)

type Options struct {
	Store  *store.Store
	Ground Ground
	// Data is the data folder and Dir the machine's own one in it, with the role.
	Data, Dir string
	// Phone is the id of the phone in the rows.
	Phone  string
	Digest func(ctx context.Context) (string, error)
	// Quiet is machines.ErrState, or ErrCopying for a backup, while something runs that must come to its end before.
	Quiet func(ctx context.Context) error
	// Same says that the address of the panel goes along with a tunnel, Origin what it is, and Changes what else hangs on it.
	Same    func(ctx context.Context) bool
	Origin  func(ctx context.Context) string
	Changes func(ctx context.Context) []machines.MainChange
	// Reach asks for the panel of the other machine at an address, as a browser will.
	Reach func(ctx context.Context, panel string) error
	// Restart ends the process, which begins anew in the role that is on the disk.
	Restart func()
	// Saved is when the last good backup was made.
	Saved func(ctx context.Context) (time.Time, error)
	On    func(ctx context.Context) bool
	Now   func() time.Time
	Log   *slog.Logger
}

// pace is how long a Mover waits, all of it on the real clock.
type pace struct {
	look, ask, away, root, heard time.Duration
}

var usual = pace{look: 10 * time.Second, ask: 2 * time.Second, away: 12 * time.Minute, root: 3 * time.Minute, heard: 3 * time.Minute}

type Mover struct {
	o    Options
	pace pace
	wake chan struct{}
	// at is told before each write, for tests that end the machine there.
	at func(point string)

	mu    sync.Mutex
	cut   context.CancelFunc
	bytes int64
	keeps bool
	size  int64
	sized time.Time
	// speeds are the lines measured since this server runs, in bits a second, and measures the ones measured now.
	speeds   map[string]int64
	measures map[string]chan struct{}
	// swept is when leftovers were looked for. Only Run uses it.
	swept time.Time
}

var _ machines.MainMover = (*Mover)(nil)

func New(o Options) *Mover {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.Quiet == nil {
		o.Quiet = func(context.Context) error { return nil }
	}
	if o.Same == nil {
		o.Same = func(context.Context) bool { return false }
	}
	if o.Origin == nil {
		o.Origin = func(context.Context) string { return "" }
	}
	if o.Changes == nil {
		o.Changes = func(context.Context) []machines.MainChange { return []machines.MainChange{} }
	}
	if o.Reach == nil {
		o.Reach = func(context.Context, string) error { return nil }
	}
	return &Mover{o: o, pace: usual, wake: make(chan struct{}, 1), at: func(string) {}, speeds: map[string]int64{}, measures: map[string]chan struct{}{}}
}

// Run goes on with a move that this server began or got.
func (m *Mover) Run(ctx context.Context) {
	t := time.NewTicker(m.pace.look)
	defer t.Stop()
	began := time.Now()
	for {
		if err := m.round(ctx, began); err != nil && ctx.Err() == nil {
			m.o.Log.Warn("the move of Popcan rests and will be tried again", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-m.wake:
		case <-t.C:
		}
	}
}

func (m *Mover) kick() {
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

func (m *Mover) running(ctx context.Context) (j db.ServerJob, d Data, err error) {
	j, err = m.o.Store.Q.ServerJobLast(ctx, Thing)
	if errors.Is(err, sql.ErrNoRows) || err == nil && j.Status != statusRunning {
		return db.ServerJob{}, Data{}, nil
	}
	if err != nil {
		return db.ServerJob{}, Data{}, err
	}
	if json.Unmarshal([]byte(j.Data), &d) != nil {
		return db.ServerJob{}, Data{}, m.end(ctx, j.ID, statusFailed, codeInterrupted)
	}
	return j, d, nil
}

func (m *Mover) end(ctx context.Context, id, status, code string) error {
	_, err := m.o.Store.Q.ServerJobEnd(ctx, db.ServerJobEndParams{Status: status, Code: code, EndedAt: m.o.Now().Unix(), ID: id})
	return errors.Join(err, m.o.Store.Flush())
}

func (m *Mover) note(ctx context.Context, j *db.ServerJob, step machines.MainStep, d Data) error {
	b, err := json.Marshal(d)
	if err != nil {
		return err
	}
	m.at("note " + string(step))
	n, err := m.o.Store.Q.ServerJobStep(ctx, db.ServerJobStepParams{Step: string(step), Data: string(b), ID: j.ID})
	if err = errors.Join(err, m.o.Store.Flush()); err != nil || n != 1 {
		return errors.Join(err, notOne(n))
	}
	j.Step, j.Data = string(step), string(b)
	return nil
}

func (m *Mover) round(ctx context.Context, began time.Time) error {
	if !m.o.On(ctx) {
		return nil
	}
	self, _ := m.o.Ground.MainSelf()
	if self == "" {
		return nil
	}
	// After the freeze this process only ends, which takes a while.
	if r, err := role.Read(m.o.Dir); err != nil || !r.Orders() {
		return err
	}
	j, d, err := m.running(ctx)
	switch {
	case err != nil:
		return err
	case j.ID == "":
		return m.after(ctx, self)
	case self == d.To:
		return m.follow(ctx, j, d, began)
	case self != d.Was:
		return m.end(ctx, j.ID, statusFailed, codeInterrupted)
	case d.Back != "":
		return m.undo(ctx, j, d, d.Back)
	}
	switch machines.MainStep(j.Step) {
	case machines.MainChecks, machines.MainPrepares, machines.MainWarms:
	default:
		// Whoever runs here has the role, so this server took it up again.
		code := codeInterrupted
		if p, err := readPlan(m.o.Dir); err == nil && p.Job == j.ID && p.Code != "" {
			code = p.Code
		}
		return m.undo(ctx, j, d, code)
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	m.mu.Lock()
	m.cut, m.bytes = stop, 0
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.cut = nil
		m.mu.Unlock()
	}()
	err = m.steps(ctx, &j, &d)
	if why, ok := errors.AsType[halted](err); ok || m.stopping(ctx, j.ID) {
		if !ok {
			why = codeStopped
		}
		return m.undo(context.WithoutCancel(ctx), j, d, string(why))
	}
	return err
}

// halted is a move that cannot go on, with its code.
type halted string

func (h halted) Error() string { return "handover: the move ends here: " + string(h) }

func (m *Mover) stopping(ctx context.Context, id string) bool {
	j, err := m.o.Store.Q.ServerJobGet(context.WithoutCancel(ctx), id)
	return err == nil && j.Stopping == 1
}

func (m *Mover) steps(ctx context.Context, j *db.ServerJob, d *Data) error {
	if m.stopping(ctx, j.ID) {
		return halted(codeStopped)
	}
	digest, err := m.check(ctx, d)
	if err != nil {
		return err
	}
	if err := m.note(ctx, j, machines.MainPrepares, *d); err != nil {
		return err
	}
	to, err := m.o.Ground.MainAt(ctx, d.To)
	if err != nil {
		return err
	}
	if err := m.patient(ctx, func() error { return to.MainGround(ctx, wire.MainGrounds{Job: j.ID, Digest: digest}) }); err != nil {
		return err
	}
	at, err := m.ready(ctx, to, j.ID)
	if err != nil {
		return err
	}
	if err := m.reached(ctx, d, at); err != nil {
		return err
	}
	if err := m.note(ctx, j, machines.MainWarms, *d); err != nil {
		return err
	}
	m.o.Ground.MainNews(ctx, &wire.Addresses{UDP: d.UDP, Panel: d.Panel})
	if err := m.warm(ctx, to, j, d); err != nil {
		return err
	}
	return m.freeze(ctx, j, d)
}

func (m *Mover) check(ctx context.Context, d *Data) (string, error) {
	bytes, err := m.measure(ctx)
	if err != nil {
		return "", halted(codeData)
	}
	d.Total = bytes
	list, err := m.o.Ground.MainTargets(ctx, bytes, m.o.Same(ctx))
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(list, func(t machines.MainTarget) bool { return t.Machine == d.To })
	if i < 0 {
		return "", halted(codeAway)
	}
	if p := hard(list[i]); p != "" && p != machines.ProblemAway {
		return "", halted(p)
	}
	if err := m.o.Quiet(ctx); err != nil {
		return "", halted(busyCode(err))
	}
	if m.o.Digest == nil {
		return "", halted(codeImage)
	}
	digest, err := m.o.Digest(ctx)
	if err != nil {
		return "", halted(codeImage)
	}
	if _, err := mainKey(m.o.Dir); err != nil {
		return "", halted(codeData)
	}
	return digest, nil
}

func hard(t machines.MainTarget) machines.ProblemCode {
	for _, p := range t.Problems {
		if p.Hard {
			return p.Code
		}
	}
	return ""
}

func (m *Mover) measure(ctx context.Context) (int64, error) {
	list, err := tree(ctx, m.o.Data)
	if err != nil {
		return 0, err
	}
	for part := range slices.Chunk(list, wire.MaxMainFiles) {
		if err := (wire.MainList{Files: part}).Check(); err != nil {
			return 0, err
		}
	}
	n := size(list)
	m.mu.Lock()
	m.size, m.sized = n, time.Now()
	m.mu.Unlock()
	return n, nil
}

// patient waits for a machine that says nothing, and turns a refusal into a code.
func (m *Mover) patient(ctx context.Context, do func() error) error {
	until := time.Now().Add(m.pace.away)
	for {
		err := do()
		switch {
		case err == nil:
			return nil
		case ctx.Err() != nil:
			return ctx.Err()
		case errors.Is(err, devices.ErrDiskFull):
			return halted(codeDisk)
		case errors.Is(err, wire.ErrProtocol), errors.Is(err, errors.ErrUnsupported):
			return halted(codeImage)
		case errors.Is(err, wire.ErrShelf):
			return halted(codeShelf)
		case !errors.Is(err, devices.ErrUnavailable) && !errors.Is(err, wire.ErrUnknown):
			return halted(codeState)
		case time.Now().After(until):
			return halted(codeAway)
		}
		if err := m.rest(ctx); err != nil {
			return err
		}
	}
}

func (m *Mover) rest(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(m.pace.ask):
		return nil
	}
}

// ready waits until root gave the other machine the ports of a server.
func (m *Mover) ready(ctx context.Context, to Orders, job string) (wire.Addresses, error) {
	until := time.Now().Add(m.pace.root)
	for {
		if side, err := to.MainSide(ctx); err == nil && side != nil && side.Job == job && side.Ready {
			return side.Addresses, nil
		}
		if time.Now().After(until) {
			return wire.Addresses{}, halted(codeRoot)
		}
		if err := m.rest(ctx); err != nil {
			return wire.Addresses{}, err
		}
	}
}

// reached asks for the panel where the owner will open it, before anything is copied for nothing.
func (m *Mover) reached(ctx context.Context, d *Data, at wire.Addresses) error {
	d.UDP, d.At = at.UDP, at.Panel
	if m.o.Same(ctx) {
		d.Panel = m.o.Origin(ctx)
		return nil
	}
	if d.Panel = at.Panel; d.Panel == "" {
		return halted(codeAddress)
	}
	for range reachTries {
		if m.o.Reach(ctx, d.Panel) == nil {
			return nil
		}
		if err := m.rest(ctx); err != nil {
			return err
		}
	}
	return halted(codeAddress)
}

func (m *Mover) warm(ctx context.Context, to Orders, j *db.ServerJob, d *Data) error {
	l := m.o.Ground.MainDoor(d.To)
	srv := &http.Server{Handler: newGiver(m.o.Data, j.ID, false).Handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: time.Minute, MaxHeaderBytes: 8 << 10}
	served := make(chan struct{})
	go func() {
		defer close(served)
		_ = srv.Serve(l)
	}()
	defer func() {
		_, _ = l.Close(), srv.Close()
		<-served
	}()
	for range warmMost {
		var got wire.MainCopied
		err := m.patient(ctx, func() (err error) {
			got, err = to.MainFetch(ctx, wire.MainFetches{Job: j.ID}, func(f devices.Fetched) {
				m.mu.Lock()
				m.bytes = f.Bytes
				m.mu.Unlock()
			})
			return err
		})
		if err != nil {
			return err
		}
		if got.Bytes < warmLittle {
			break
		}
	}
	return nil
}

func busyCode(err error) string {
	if errors.Is(err, machines.ErrCopying) {
		return string(machines.ProblemCopying)
	}
	return codeBusy
}

// freeze writes down all that the standing server needs, and then what it is.
func (m *Mover) freeze(ctx context.Context, j *db.ServerJob, d *Data) error {
	if err := m.o.Quiet(ctx); err != nil {
		return halted(busyCode(err))
	}
	row, err := m.o.Store.Q.MachineGet(ctx, d.To)
	if err != nil {
		return err
	}
	was, err := m.o.Store.Q.MachineGet(ctx, d.Was)
	if err != nil {
		return err
	}
	p := plan{Job: j.ID, Name: was.Name, To: row.Name}
	d.Address = row.Address
	_, d.Term = m.o.Ground.MainSelf()
	if p.Peer, err = wire.ParseKey(row.PublicKey); err != nil {
		return err
	}
	if p.Own, err = newOwn(); err != nil {
		return err
	}
	if at, err := m.o.Store.Q.GetDevice(ctx, m.o.Phone); err == nil && at.Machine == "" && at.DataID != "" {
		p.Phone, p.Placement = m.o.Phone, at.Placement
	} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if p.Data = *d; ctx.Err() != nil {
		return ctx.Err()
	}
	if err := writePlan(m.o.Dir, p); err != nil {
		return err
	}
	// Until the role is written a stop still counts.
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stopping(ctx, j.ID) {
		return halted(codeStopped)
	}
	if err := m.note(ctx, j, machines.MainFreezes, *d); err != nil {
		return err
	}
	m.at("freeze")
	if err := role.Change(m.o.Dir, role.Role{State: role.Frozen, Job: j.ID, To: d.To, Name: row.Name, Panel: d.Panel}, false, m.o.Now()); err != nil {
		return err
	}
	m.o.Restart()
	return nil
}

// undo waits for the word of the other machine while that is there. Whoever is here has the role, so one that is away
// holds up nothing: sweep clears its copy once it is back, and one that began hears of the later term.
func (m *Mover) undo(ctx context.Context, j db.ServerJob, d Data, code string) error {
	m.o.Ground.MainNews(ctx, nil)
	if j.Step == string(machines.MainChecks) {
		return m.end(ctx, j.ID, statusFailed, code)
	}
	if d.Back == "" {
		d.Back, d.BackAt = code, m.o.Now().Unix()
		if err := m.note(ctx, &j, machines.MainStep(j.Step), d); err != nil {
			return err
		}
	}
	to, err := m.o.Ground.MainAt(ctx, d.To)
	if err == nil {
		err = to.MainDrop(ctx, j.ID)
	}
	late := m.o.Now().Sub(time.Unix(d.BackAt, 0)).Abs() >= m.pace.away
	if err != nil && !late && !errors.Is(err, devices.ErrUnavailable) && !errors.Is(err, machines.ErrNotFound) && !errors.Is(err, devices.ErrState) {
		return err
	}
	return m.end(ctx, j.ID, statusBack, code)
}

// follow is done by the new main server. The old one hears of it with the first order.
func (m *Mover) follow(ctx context.Context, j db.ServerJob, d Data, began time.Time) error {
	if err := tidied(m.o.Data, m.o.Dir); err != nil {
		return err
	}
	told, err := m.told(ctx)
	if err != nil {
		return err
	}
	if !told && time.Since(began) < m.pace.heard {
		time.AfterFunc(m.pace.ask, m.kick)
		return nil
	}
	return m.end(ctx, j.ID, statusDone, "")
}

func (m *Mover) before(ctx context.Context) (db.MachineMain, bool, error) {
	was, err := m.o.Store.Q.MachineMain(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return was, false, nil
	}
	return was, err == nil && was.Way == "move", err
}

// told says whether the server before knows that this one is the main one.
func (m *Mover) told(ctx context.Context) (bool, error) {
	was, moved, err := m.before(ctx)
	if err != nil || !moved {
		return true, err
	}
	to, err := m.o.Ground.MainAt(ctx, was.Was)
	if err != nil {
		return was.ToldAt > 0, nil //nolint:nilerr // it was removed
	}
	side, err := to.MainSide(ctx)
	if err != nil || side == nil {
		return was.ToldAt > 0, nil //nolint:nilerr // it is away
	}
	m.mu.Lock()
	m.keeps = side.Keeps
	m.mu.Unlock()
	if was.ToldAt == 0 && (side.State == string(role.Helps) || side.State == string(role.Waits)) {
		_, err := m.o.Store.Q.MachineMainTold(ctx, m.o.Now().Unix())
		return true, err
	}
	return was.ToldAt > 0, nil
}

// after looks after the server before: whether it heard, and when it may forget.
func (m *Mover) after(ctx context.Context, self string) error {
	was, moved, err := m.before(ctx)
	if err != nil {
		return err
	}
	told, saved := false, false
	if moved = moved && was.Was != self; moved {
		if told, err = m.told(ctx); err != nil {
			return err
		}
	}
	if told && m.o.Saved != nil {
		at, err := m.o.Saved(ctx)
		if err != nil {
			return err
		}
		saved = at.Unix() > was.Since
	}
	if err := m.sweep(ctx, self, was.Was, saved); err != nil {
		return err
	}
	if !saved || was.ClearAt == 0 || m.o.Now().Unix() < was.ClearAt {
		return nil
	}
	return m.clear(ctx, was.Was)
}

// sweep ends what a machine that was away did not hear of: the copy of a move that was undone, and once this server has
// a backup of its own the data of one that was the main machine before the last one. Of a job that is in no row here,
// or that a lost server began, nothing is known, so its copy may be the only one and stays.
func (m *Mover) sweep(ctx context.Context, self, before string, saved bool) error {
	if time.Since(m.swept) < sweepRests*m.pace.look {
		return nil
	}
	m.swept = time.Now()
	rows, err := m.o.Store.Q.MachineList(ctx)
	if err != nil {
		return err
	}
	at, sides := make([]Orders, len(rows)), make([]*wire.MainSide, len(rows))
	var wg sync.WaitGroup
	for i, r := range rows {
		if r.ID == self {
			continue
		}
		wg.Go(func() {
			ctx, stop := context.WithTimeout(ctx, max(m.pace.look, time.Second))
			defer stop()
			if to, err := m.o.Ground.MainAt(ctx, r.ID); err == nil {
				if side, err := to.MainSide(ctx); err == nil {
					at[i], sides[i] = to, side
				}
			}
		})
	}
	wg.Wait()
	// After the answers: a server that was lost meanwhile may have left the copy one of them tells of.
	lost, err := m.o.Store.Q.MachineMain(ctx)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	var errs []error
	for i, side := range sides {
		if side == nil {
			continue
		}
		if side.State == string(role.Waits) && side.Job != "" && side.Code == "" {
			j, err := m.o.Store.Q.ServerJobGet(ctx, side.Job)
			// The server that was lost may have stood still for this copy, which is newer than the backup then.
			if errors.Is(err, sql.ErrNoRows) || err == nil && lost.Way == "loss" && j.StartedAt <= lost.Since {
				continue
			}
			if err != nil || j.Status == statusRunning {
				errs = append(errs, err)
				continue
			}
			errs = append(errs, at[i].MainDrop(ctx, side.Job))
		}
		if saved && side.Keeps && rows[i].ID != before {
			errs = append(errs, at[i].MainClear(ctx))
		}
	}
	return errors.Join(errs...)
}

func (m *Mover) clear(ctx context.Context, machine string) error {
	to, err := m.o.Ground.MainAt(ctx, machine)
	if err != nil {
		return err
	}
	if err := to.MainClear(ctx); err != nil {
		return err
	}
	m.mu.Lock()
	m.keeps = false
	m.mu.Unlock()
	_, err = m.o.Store.Q.MachineMainClearAt(ctx, 0)
	return err
}

func (m *Mover) State(ctx context.Context) (machines.MainMoveState, error) {
	out := machines.MainMoveState{Targets: []machines.MainTarget{}, Changes: m.o.Changes(ctx)}
	if m.o.Ground != nil {
		m.mu.Lock()
		bytes, old := m.size, time.Since(m.sized) > time.Minute
		m.mu.Unlock()
		if old {
			if n, err := m.measure(ctx); err == nil {
				bytes = n
			}
		}
		same := m.o.Same(ctx)
		list, err := m.o.Ground.MainTargets(ctx, bytes, same)
		if err != nil {
			return out, err
		}
		if same {
			for i := range list {
				list[i].Same, list[i].Panel = true, m.o.Origin(ctx)
			}
		}
		m.estimate(ctx, list)
		if errors.Is(m.o.Quiet(ctx), machines.ErrCopying) {
			for i := range list {
				list[i].Problems = append(list[i].Problems, machines.Problem{Code: machines.ProblemCopying, Hard: true})
			}
		}
		out.Targets = list
	}
	j, err := m.o.Store.Q.ServerJobLast(ctx, Thing)
	if err == nil {
		x := m.shown(j)
		out.Job = &x
	} else if !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	was, err := m.o.Store.Q.MachineMain(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	m.mu.Lock()
	keeps := m.keeps
	m.mu.Unlock()
	_, err = m.o.Store.Q.MachineGet(ctx, was.Was)
	out.Before = &machines.MainBefore{
		Machine: was.Was, Name: was.Name, Way: was.Way, Since: was.Since, Back: err == nil && was.Way == "move", Keeps: keeps, ClearAt: was.ClearAt, Heard: was.ToldAt > 0,
	}
	return out, nil
}

// estimate says how long the copy takes also where nobody measured the line yet. The first look waits a moment for that; a
// line that needs longer is shown to whoever looks again.
func (m *Mover) estimate(ctx context.Context, list []machines.MainTarget) {
	j, _, err := m.running(ctx)
	wait, stop := context.WithTimeout(ctx, firstLook)
	defer stop()
	for _, over := range m.speedsOf(ctx, list, err == nil && j.ID == "") {
		select {
		case <-over:
		case <-wait.Done():
			return
		}
	}
	m.speedsOf(ctx, list, false)
}

// speedsOf fills in what is known and answers what is still measured.
func (m *Mover) speedsOf(ctx context.Context, list []machines.MainTarget, quiet bool) (waits []<-chan struct{}) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range list {
		t := &list[i]
		if t.Seconds != 0 || hard(*t) != "" {
			continue
		}
		if speed := m.speeds[t.Machine]; speed > 0 {
			t.Seconds = t.Bytes*8/speed + 1
			continue
		}
		if !quiet {
			continue
		}
		if over := m.measures[t.Machine]; over != nil {
			waits = append(waits, over)
			continue
		}
		to, err := m.o.Ground.MainAt(ctx, t.Machine)
		line, ok := to.(interface {
			Speed(ctx context.Context) (int64, error)
		})
		if err != nil || !ok {
			continue
		}
		over := make(chan struct{})
		m.measures[t.Machine], waits = over, append(waits, over)
		go func() {
			defer close(over)
			speed, err := line.Speed(context.WithoutCancel(ctx))
			m.mu.Lock()
			defer m.mu.Unlock()
			delete(m.measures, t.Machine)
			if err == nil {
				m.speeds[t.Machine] = speed
			}
		}()
	}
	return waits
}

func (m *Mover) shown(j db.ServerJob) machines.MainMove {
	var d Data
	_ = json.Unmarshal([]byte(j.Data), &d)
	out := machines.MainMove{
		ID: j.ID, Step: machines.MainStep(j.Step), Steps: slices.Clone(machines.MainMoveSteps), Status: j.Status, Code: j.Code, Stopping: j.Stopping == 1,
		From: d.Was, To: d.To, Keep: d.Keep, Started: j.StartedAt, Ended: j.EndedAt, Bytes: d.Bytes, Total: d.Total,
	}
	if j.Status == statusRunning {
		out.Code = d.Back
		m.mu.Lock()
		out.Bytes = m.bytes
		m.mu.Unlock()
	}
	return out
}

func (m *Mover) Move(ctx context.Context, machine string, keep bool) (machines.MainMove, error) {
	self, term := m.o.Ground.MainSelf()
	if machine == self {
		return machines.MainMove{}, machines.ErrMain
	}
	if m.o.Digest == nil {
		return machines.MainMove{}, machines.ErrNotBuilt
	}
	bytes, err := m.measure(ctx)
	if err != nil {
		return machines.MainMove{}, err
	}
	list, err := m.o.Ground.MainTargets(ctx, bytes, m.o.Same(ctx))
	if err != nil {
		return machines.MainMove{}, err
	}
	i := slices.IndexFunc(list, func(t machines.MainTarget) bool { return t.Machine == machine })
	if i < 0 {
		return machines.MainMove{}, machines.ErrNotFound
	}
	switch hard(list[i]) {
	case "":
	case machines.ProblemAway:
		return machines.MainMove{}, wire.ErrAway
	default:
		return machines.MainMove{}, machines.ErrFit
	}
	if err := m.o.Quiet(ctx); err != nil {
		return machines.MainMove{}, err
	}
	text, err := json.Marshal(Data{Was: self, To: machine, Keep: keep, Term: term, Total: bytes})
	if err != nil {
		return machines.MainMove{}, err
	}
	var row db.ServerJob
	err = m.o.Store.Tx(ctx, func(q *db.Queries) error {
		if err := machines.MainBusy(ctx, q); err != nil {
			return err
		}
		if jobs, err := q.ServerJobsRunning(ctx); err != nil || len(jobs) > 0 {
			return errors.Join(err, machines.ErrState)
		}
		id := ids.New(wire.JobID)
		if err := q.ServerJobCreate(ctx, db.ServerJobCreateParams{ID: id, Thing: Thing, Kind: Kind, Step: string(machines.MainChecks), Data: string(text), Actor: "owner", StartedAt: m.o.Now().Unix()}); err != nil {
			return err
		}
		row, err = q.ServerJobGet(ctx, id)
		return err
	})
	if err == nil {
		err = m.o.Store.Flush()
	}
	if err != nil {
		return machines.MainMove{}, err
	}
	m.kick()
	return m.shown(row), nil
}

func (m *Mover) Stop(ctx context.Context) (machines.MainMove, error) {
	m.mu.Lock()
	j, d, err := m.running(ctx)
	if err == nil && (j.ID == "" || d.Was == "" || !slices.Contains([]machines.MainStep{machines.MainChecks, machines.MainPrepares, machines.MainWarms}, machines.MainStep(j.Step))) {
		err = machines.ErrNoWay
	}
	if err == nil {
		_, err = m.o.Store.Q.ServerJobStop(ctx, j.ID)
	}
	if err == nil && m.cut != nil {
		m.cut()
	}
	m.mu.Unlock()
	if err != nil {
		return machines.MainMove{}, err
	}
	m.kick()
	j.Stopping = 1
	return m.shown(j), nil
}

func (m *Mover) Back(ctx context.Context) (machines.MainMove, error) {
	was, moved, err := m.before(ctx)
	if err != nil {
		return machines.MainMove{}, err
	}
	if _, gerr := m.o.Store.Q.MachineGet(ctx, was.Was); !moved || errors.Is(gerr, sql.ErrNoRows) {
		return machines.MainMove{}, machines.ErrNoWay
	}
	return m.Move(ctx, was.Was, true)
}

func (m *Mover) Clear(ctx context.Context) error {
	was, moved, err := m.before(ctx)
	if err != nil {
		return err
	}
	if !moved {
		return machines.ErrNoWay
	}
	if j, _, err := m.running(ctx); err != nil || j.ID != "" {
		return errors.Join(err, machines.ErrMainMoves)
	}
	return m.clear(ctx, was.Was)
}
