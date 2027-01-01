package serverapps

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

// Codes of a job or an app that say more than the step it ended at, which is a code too.
const (
	CodeInterrupted = "interrupted"
	CodeStopped     = "stopped"
	CodeAway        = "away"
	// CodeRefuses is a job whose machine answers and does not do what it is asked for. Popcan tries again for a while.
	CodeRefuses = "refuses"
	// CodeHost is a machine without something its setup brings.
	CodeHost = "host"
	// CodeQueued is a job that waits for others to end, two at a time work on a machine.
	CodeQueued = "queued"
	// CodeTurn is a job that waits for another backup before it stops the app.
	CodeTurn      = "turn"
	CodeMemory    = "memory"
	CodeDisk      = "disk"
	CodeValue     = "value"
	CodePlacement = "placement"
	// CodeLimit is a service that was ended because it reached its memory limit.
	CodeLimit = "memory-limit"
	// CodeEnded is an app that ended again and again.
	CodeEnded     = "ended"
	CodeUnhealthy = "unhealthy"
	CodeGone      = "gone"
	CodeOtherPlan = "other-plan"
	// CodeUnreadable is an app whose kept plan cannot be read. Its file sent again makes a new one.
	CodeUnreadable = "unreadable"
)

var (
	errOff       = errors.New("serverapps: turned off")
	errStopped   = errors.New("serverapps: the owner stopped the job")
	errAway      = errors.New("serverapps: the machine did not answer for too long")
	errMemory    = errors.New("serverapps: not enough memory")
	errLimit     = errors.New("serverapps: a service reached its memory limit")
	errDisk      = errors.New("serverapps: ended because the disk was nearly full")
	errEnded     = errors.New("serverapps: a service ended")
	errUnhealthy = errors.New("serverapps: not healthy in time")
	errPlan      = errors.New("serverapps: the plan on the machine cannot be read")
)

// jobData is what a job has to know after a restart. It holds no secret.
type jobData struct {
	Plan      string `json:"plan,omitempty"`
	Old       string `json:"old,omitempty"`
	Machine   string `json:"machine,omitempty"`
	Placement int64  `json:"placement,omitempty"`
	// Seat is the disk the folders of the app lie on at Machine, empty for the main one.
	Seat string `json:"seat,omitempty"`
	Data bool   `json:"data,omitempty"`
	// Buckets goes with Data: the files the app has in buckets go too. Storage are the storages the owner chose, by slot.
	Buckets bool              `json:"buckets,omitempty"`
	Storage map[string]string `json:"storage,omitempty"`
	Wanted  bool              `json:"wanted,omitempty"`
	Was     State             `json:"was,omitempty"`
	By      string            `json:"by,omitempty"`
	Agent   bool              `json:"agent,omitempty"`
	Setup   bool              `json:"setup,omitempty"`
	Begun   bool              `json:"begun,omitempty"`
	// Back is why the job goes back. It is written before anything is undone.
	Back  string `json:"back,omitempty"`
	Waits string `json:"waits,omitempty"`
	// WaitsSince is when it began to wait for that.
	WaitsSince int64 `json:"waitsSince,omitempty"`
	Missing    int64 `json:"missing,omitempty"`
	// Claim is the room the job found and keeps for its app until it ends or goes back.
	Claim *claim `json:"claim,omitempty"`
	// Moved is a restart because the address of the app changed.
	Moved bool `json:"moved,omitempty"`
	// Left is an app that was removed on this machine and kept its data there.
	Left bool `json:"left,omitempty"`
	// Empty is a start without the data that is missing, as the owner said.
	Empty bool `json:"empty,omitempty"`
	// Again is an installation that restarted its app because it refused the sign-in Popcan made. It does so once.
	Again bool `json:"again,omitempty"`
	// Way is the job whose way back this one takes.
	Way    string      `json:"way,omitempty"`
	Copy   *copyData   `json:"copy,omitempty"`
	Update *updateData `json:"update,omitempty"`
	Move   *moveData   `json:"move,omitempty"`
	// Bytes and Total are what went over last, for a job that ended.
	Bytes int64 `json:"bytes,omitempty"`
	Total int64 `json:"total,omitempty"`
	// Beside are the jobs of this app that may have left folders beside its own, this one too.
	Beside []string `json:"beside,omitempty"`
	// Shared is a copy or a restore of the shared folders of Machine.
	Shared *sharedData `json:"shared,omitempty"`
	Away   *awayData   `json:"away,omitempty"`
	// Arrange is what an Arrange was ordered for.
	Arrange *arrangeData `json:"arrange,omitempty"`
}

func (d jobData) encode() string {
	b, _ := json.Marshal(d)
	return string(b)
}

func decodeJob(s string) jobData {
	var d jobData
	_ = json.Unmarshal([]byte(s), &d)
	return d
}

// uses says that the job works on a machine. A move works on both.
func (d jobData) uses(machine string) bool {
	return d.Machine == machine || d.Move != nil && (d.Move.From.Machine == machine || d.Move.To.Machine == machine)
}

// WorksOn says that a job works on a machine, empty for the one of the server.
func WorksOn(j db.ServerJob, machine string) bool { return decodeJob(j.Data).uses(machine) }

// Still says that the app stands still for a job that changes, updates, restores or moves it. Until then it works on.
func Still(j db.ServerJob) bool {
	kind, d := JobKind(j.Kind), decodeJob(j.Data)
	first, last := StepStop, StepSwitch
	switch kind {
	case Change, Downgrade:
	case Restore:
		if d.Copy != nil && d.Copy.Keep && !d.Copy.Halted {
			return false
		}
	case Update:
		if d.Update == nil || d.Update.Stopped == 0 {
			return false
		}
		first = StepCopy
	case Move:
		last = StepConfirm
	case PutAway:
		if d.Copy == nil || !d.Copy.Halted {
			return false
		}
		first = StepCopy
	default:
		return false
	}
	at := slices.Index(Steps[kind], Step(j.Step))
	return j.Status == string(JobRunning) && at >= slices.Index(Steps[kind], first) && at <= slices.Index(Steps[kind], last)
}

func (d jobData) actor() secrets.Actor {
	if !d.Agent {
		return secrets.Actor{}
	}
	return secrets.Actor{Kind: "mcp", Name: textcap.Line(d.By, 30)}
}

// work is one job while it is done.
type work struct {
	m       *Manager
	id, app string
	kind    JobKind
	step    Step
	d       jobData
	// leave gives the place among the heavy jobs back, once.
	leave func()
	// log is what a version that ended wrote last, read before its container goes.
	log []string
	// address is what the containers were made with last, empty when they do not depend on it.
	address string
}

func (m *Manager) begin(ctx context.Context, wg *sync.WaitGroup) {
	if ctx.Err() != nil || !m.o.On(ctx) {
		return
	}
	jobs, err := m.o.Store.Q.ServerJobsRunning(ctx)
	if err != nil {
		m.warn(ctx, "the jobs of the server apps were not read", "", err)
		return
	}
	for _, j := range jobs {
		if strings.HasPrefix(j.Thing, sharedPrefix) {
			m.beginShared(ctx, wg, j)
			continue
		}
		app, ours := strings.CutPrefix(j.Thing, thingPrefix)
		m.mu.Lock()
		if !ours || m.working[j.ID] {
			m.mu.Unlock()
			continue
		}
		m.working[j.ID] = true
		m.mu.Unlock()
		// It may have ended since the list was read, and then it is not done twice.
		if now, err := m.o.Store.Q.ServerJobGet(ctx, j.ID); err != nil || now.Status != string(JobRunning) {
			m.mu.Lock()
			delete(m.working, j.ID)
			m.mu.Unlock()
			continue
		}
		w := &work{m: m, id: j.ID, app: app, kind: JobKind(j.Kind), step: Step(j.Step), d: decodeJob(j.Data)}
		wg.Go(func() {
			err := w.run(ctx)
			if err != nil && !errors.Is(err, errOff) {
				m.warn(ctx, "a job of a server app rests and will be tried again", w.app, err)
			}
			if err == nil {
				m.arrangeEnded(ctx, w)
			}
			m.mu.Lock()
			delete(m.working, w.id)
			delete(m.fetched, w.id)
			delete(m.up, w.app)
			m.mu.Unlock()
			m.ring()
			m.clean()
			if w.d.Moved && ctx.Err() == nil {
				m.followAddresses(ctx, true)
			}
			if err == nil {
				m.follow(ctx)
			}
			m.try(ctx, w)
			m.trialOver(w.id)
		})
	}
}

func (m *Manager) at(ctx context.Context, step Step, when string) error {
	m.hook(step, when)
	return ctx.Err()
}

func (w *work) place(ctx context.Context) (func(), error) {
	if p, _ := partOf(w.kind); w.kind != Install && w.kind != Change && !p.heavy {
		return func() {}, nil
	}
	return w.seat(ctx, w.d.Machine, heavyJobs)
}

// seat waits for one of most places of a name.
func (w *work) seat(ctx context.Context, name string, most int) (func(), error) {
	w.m.mu.Lock()
	places := w.m.heavy[name]
	if places == nil {
		places = make(chan struct{}, most)
		w.m.heavy[name] = places
	}
	w.m.mu.Unlock()
	inner, leave := w.stoppable(ctx)
	defer leave()
	if err := w.stopping(ctx); errors.Is(err, errStopped) {
		return func() {}, nil
	}
	select {
	case places <- struct{}{}:
	default:
		if err := w.waits(ctx, CodeQueued); err != nil {
			return nil, err
		}
		select {
		case places <- struct{}{}:
		case <-inner.Done():
			return func() {}, ctx.Err()
		}
	}
	free := func() { <-places }
	if err := w.waits(ctx, ""); err != nil {
		free()
		return nil, err
	}
	return free, nil
}

// run answers an error only when the job stays as it is and has to be taken up again.
func (w *work) run(ctx context.Context) error {
	if err := w.m.endTrial(ctx, w.app); err != nil {
		return err
	}
	if p, _ := partOf(w.kind); p.single && w.step == StepCheck {
		free, err := w.seat(ctx, string(w.kind)+" "+w.d.Machine, 1)
		if err != nil {
			return err
		}
		defer free()
	}
	leave, err := w.place(ctx)
	if err != nil {
		return err
	}
	w.leave = sync.OnceFunc(leave)
	defer w.leave()
	steps := Steps[w.kind]
	i := slices.Index(steps, w.step)
	if i < 0 {
		return w.end(ctx, JobFailed, CodeInterrupted, nil)
	}
	if w.d.Back == "" && w.step == StepCheck && w.d.Begun {
		return w.end(ctx, JobFailed, CodeInterrupted, w.before())
	}
	for ; i < len(steps) && w.d.Back == ""; i++ {
		if !w.m.o.On(ctx) {
			return errOff
		}
		w.step, w.d.Begun = steps[i], true
		if err := w.save(ctx); err != nil {
			return err
		}
		err := w.m.at(ctx, w.step, "before")
		if err == nil {
			err = w.do(ctx)
		}
		if err == nil {
			err = w.m.at(ctx, w.step, "after")
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, errOff) {
			return err
		}
		if err != nil {
			if over, err := w.failed(ctx, err); over || err != nil {
				return err
			}
		}
	}
	if w.d.Back == "" {
		err := w.end(ctx, JobDone, "", w.after())
		if !errors.Is(err, errStopped) {
			return err
		}
		w.d.Back = CodeStopped
		if err := w.save(ctx); err != nil {
			return err
		}
	}
	return w.undo(ctx)
}

// count writes down how far the last download or copy came.
func (w *work) count() {
	if v := w.d.Move; v != nil && v.Moved > 0 {
		w.d.Bytes, w.d.Total = v.Moved, max(v.Moved, v.All)
		return
	}
	if w.kind == Restore && w.d.Bytes > 0 {
		// The copy it makes of the data of now comes later and is not what was asked for.
		return
	}
	w.m.mu.Lock()
	defer w.m.mu.Unlock()
	if f, ok := w.m.fetched[w.id]; ok {
		w.d.Bytes, w.d.Total = f.Bytes, f.Total
	}
}

func (w *work) save(ctx context.Context) error {
	_, err := w.m.o.Store.Q.ServerJobStep(ctx, db.ServerJobStepParams{Step: string(w.step), Data: w.d.encode(), ID: w.id})
	w.m.ring()
	return err
}

// waits says what the job waits for, "" for nothing.
func (w *work) waits(ctx context.Context, code string) error {
	if w.d.Waits == code {
		return nil
	}
	w.d.Waits, w.d.WaitsSince = code, 0
	if code != "" {
		w.d.WaitsSince = w.m.o.Now().Unix()
	}
	return w.save(ctx)
}

// stoppable is a context that StopJob ends too.
func (w *work) stoppable(ctx context.Context) (context.Context, func()) {
	ctx, cancel := context.WithCancel(ctx)
	w.m.mu.Lock()
	w.m.stops[w.id] = cancel
	w.m.mu.Unlock()
	return ctx, func() {
		w.m.mu.Lock()
		delete(w.m.stops, w.id)
		w.m.mu.Unlock()
		cancel()
	}
}

func (w *work) stopping(ctx context.Context) error {
	if !canStop(w.kind, w.step) {
		return nil
	}
	j, err := w.m.o.Store.Q.ServerJobGet(ctx, w.id)
	if err == nil && j.Stopping == 1 {
		err = errStopped
	}
	return err
}

func (w *work) do(ctx context.Context) error {
	inner, leave := w.stoppable(ctx)
	defer leave()
	if err := w.stopping(ctx); err != nil {
		return err
	}
	err := w.off(ctx, w.perform(inner))
	if p, _ := partOf(w.kind); w.step == StepSwitch || w.step == p.truth || ctx.Err() != nil {
		return err
	}
	if stopped := w.stopping(ctx); stopped != nil {
		return stopped
	}
	return err
}

// off makes nothing of an error that came while the part was turned off: root ended the engine under the job.
func (w *work) off(ctx context.Context, err error) error {
	if err != nil && ctx.Err() == nil && !w.m.o.On(ctx) {
		return errOff
	}
	return err
}

func (w *work) perform(ctx context.Context) error {
	if w.step == Steps[w.kind][0] {
		if err := w.present(ctx); err != nil {
			return err
		}
	}
	if w.step == StepSweep {
		if err := w.forgetsNewer(ctx); err != nil {
			return err
		}
	}
	if p, ok := partOf(w.kind); ok {
		return p.perform(ctx, w)
	}
	return w.usual(ctx)
}

// usual is a step as an installation or a change does it. The parts use it for what is not their own.
func (w *work) usual(ctx context.Context) error {
	switch w.step {
	case StepCheck:
		return w.check(ctx)
	case StepPull:
		return w.pull(ctx)
	case StepPrepare:
		return w.prepare(ctx)
	case StepStop:
		return w.stop(ctx)
	case StepStart:
		if err := w.start(ctx, w.d.Plan); err != nil {
			return err
		}
		return w.signsIn(ctx)
	case StepSwitch:
		return w.change(ctx)
	case StepSweep:
		return w.sweep(ctx)
	case StepRemove:
		return w.remove(ctx)
	}
	return ErrInvalid
}

func (w *work) plan(ctx context.Context, hash string) (spec.Plan, error) {
	row, err := found(w.m.o.Store.Q.ServerAppPlanGet(ctx, db.ServerAppPlanGetParams{App: w.app, Hash: hash}))
	if err != nil {
		return spec.Plan{}, err
	}
	return spec.Decode([]byte(row.Plan))
}

// call repeats f while the machine does not answer: for a quarter of an hour, and without an end when the job goes back,
// since only then the old state can be had again. What the machine refuses it is asked for a minute, or a quarter of an hour
// on the way back. The way back waits for the disk of the app too.
func (w *work) call(ctx context.Context, f func(rt run.Runtime) error) error {
	since, first := w.m.o.Now(), time.Time{}
	for {
		if !w.m.o.On(ctx) {
			return firstOf(ctx.Err(), errOff)
		}
		rt, err := w.m.o.Runtimes.Apps(ctx, w.d.Machine)
		if err == nil {
			err = f(rt)
		}
		gone, refused := errors.Is(err, run.ErrUnavailable) || errors.Is(err, ErrUnavailable), errors.Is(err, run.ErrRefused)
		if errors.Is(err, run.ErrAway) && w.d.Back != "" && w.d.Seat != "" {
			left, bad := forgotten(ctx, w.m.o.Store.Q, w.d.Seat)
			if bad != nil {
				return bad
			}
			gone = !left
		}
		if ctx.Err() == nil {
			code := ""
			if gone {
				code = awayCode(err)
			}
			if err := w.waits(ctx, code); err != nil {
				return err
			}
		}
		if !gone {
			return err
		}
		if !refused {
			first = time.Time{}
		} else if first.IsZero() {
			first = w.m.o.Now()
		}
		most := refusedFor
		if w.d.Back != "" || w.step == StepSweep {
			most = patience
		}
		if refused && w.m.o.Now().Sub(first) >= most {
			return err
		}
		if w.d.Back == "" && w.step != StepSweep && w.m.o.Now().Sub(since) >= patience {
			return errAway
		}
		if err := w.m.wait(ctx, retryEvery); err != nil {
			return err
		}
	}
}

func (w *work) look(ctx context.Context) (*run.AppState, error) {
	var out *run.AppState
	err := w.call(ctx, func(rt run.Runtime) error {
		all, err := rt.State(ctx)
		all, err = w.m.standing(ctx, all, err)
		out = pick(all, w.app)
		return err
	})
	return out, err
}

func pick(all []run.AppState, app string) *run.AppState {
	for i := range all {
		if all[i].App == app {
			return &all[i]
		}
	}
	return nil
}

func (m *Manager) stateOf(ctx context.Context, machine, app string) (*run.AppState, error) {
	rt, err := m.o.Runtimes.Apps(ctx, machine)
	if err != nil {
		return nil, err
	}
	all, err := rt.State(ctx)
	all, err = m.standing(ctx, all, err)
	return pick(all, app), err
}

func (w *work) check(ctx context.Context) error {
	p, err := w.plan(ctx, w.d.Plan)
	if err != nil {
		return err
	}
	lacks, err := w.m.lacks(ctx, w.app, p, nil)
	if err != nil {
		return err
	}
	if lacks {
		return ErrValue
	}
	if err := w.m.makeSecrets(ctx, p, w.d.actor()); err != nil {
		return err
	}
	if err := w.m.at(ctx, w.step, "during"); err != nil {
		return err
	}
	if far, err := w.m.elsewhere(ctx, w.m.o.Store.Q, p, w.d.Machine); err != nil || len(far) > 0 {
		return firstOf(err, errElsewhere)
	}
	if _, err := w.m.given(ctx, p, w.d.Storage); err != nil {
		return err
	}
	return w.claim(ctx, p)
}

// fetch tries a registry that had some trouble twice more. One that gives no more for a while says the same in a minute.
func (w *work) fetch(ctx context.Context, p spec.Plan) error {
	for tries := 1; ; tries++ {
		err := w.call(ctx, func(rt run.Runtime) error { return rt.Pull(ctx, images(p), w.said(ctx)) })
		if !errors.Is(err, run.ErrRegistry) && !errors.Is(err, devices.ErrDownload) || tries == registryAgain {
			return err
		}
		w.m.warn(ctx, "the images of a server app are asked for again", w.app, err)
		if err := w.m.wait(ctx, retryEvery); err != nil {
			return err
		}
	}
}

// said keeps how far a download or a copy is.
func (w *work) said(ctx context.Context) func(devices.Fetched) {
	return func(f devices.Fetched) {
		w.m.mu.Lock()
		w.m.fetched[w.id] = f
		w.m.mu.Unlock()
		if err := w.waits(ctx, ""); err != nil {
			w.m.warn(ctx, "a job still says that it waits", w.app, err)
		}
		w.m.ring()
	}
}

func (w *work) pull(ctx context.Context) error {
	p, err := w.plan(ctx, w.d.Plan)
	if err != nil {
		return err
	}
	if err := w.fetch(ctx, p); err != nil {
		return err
	}
	return w.m.at(ctx, w.step, "during")
}

func (w *work) slot(ctx context.Context, p spec.Plan) (run.Slot, error) {
	have, _, err := w.m.values(ctx, w.app)
	if err != nil {
		return run.Slot{}, err
	}
	s := run.Slot{Plan: p, Placement: w.d.Placement, Seat: w.d.Seat, Secrets: map[string]string{}, Came: w.kind == Move || w.kind == Restore}
	for _, x := range p.Secrets {
		v, ok := have[x.Name]
		if !ok {
			return run.Slot{}, ErrValue
		}
		s.Secrets[x.Ref] = v
	}
	if s.Given, err = w.m.given(ctx, p, w.d.Storage); err != nil {
		return run.Slot{}, err
	}
	if p.Web != nil {
		if s.Address, err = w.m.opensAt(ctx, w.app, *p.Web); err != nil {
			return run.Slot{}, err
		}
	}
	w.m.withSignIn(&s, w.d.Machine)
	if err := w.m.withWays(ctx, &s, w.d.Machine); err != nil {
		return run.Slot{}, err
	}
	if s.Address == "" && p.HoldsAddress() {
		return run.Slot{}, errAddress
	}
	return s, nil
}

// bringFiles gives the machine those of the owner's own files it does not have, from the version the plan was made of.
func (w *work) bringFiles(ctx context.Context, rt run.Runtime, p spec.Plan) error {
	if len(p.Files) == 0 {
		return nil
	}
	names := map[string]string{}
	for _, f := range p.Files {
		names[f.Sum] = f.Path
	}
	missing, err := rt.MissingFiles(ctx, w.app, slices.Sorted(maps.Keys(names)))
	if err != nil || len(missing) == 0 {
		return err
	}
	hash, err := spec.Hash(p)
	if err != nil {
		return err
	}
	row, err := found(w.m.o.Store.Q.ServerAppPlanGet(ctx, db.ServerAppPlanGetParams{App: w.app, Hash: hash}))
	if err != nil {
		return err
	}
	for _, sum := range missing {
		data, err := w.m.o.Files.Data(ctx, w.app, row.Tree, names[sum])
		if err != nil {
			return err
		}
		if err := rt.PutFile(ctx, w.app, sum, data); err != nil {
			return err
		}
	}
	return nil
}

// ready makes the containers of a plan, with its images when somebody removed them meanwhile.
func (w *work) ready(ctx context.Context, p spec.Plan) error {
	s, err := w.slot(ctx, p)
	if err != nil {
		return err
	}
	prepare := func(rt run.Runtime) error {
		if err := w.bringFiles(ctx, rt, p); err != nil {
			return err
		}
		if err := w.stand(ctx, rt); err != nil {
			return err
		}
		return rt.Prepare(ctx, s)
	}
	err = w.call(ctx, prepare)
	if errors.Is(err, run.ErrMissing) {
		if err = w.fetch(ctx, p); err == nil {
			err = w.call(ctx, prepare)
		}
	}
	if w.address = ""; p.HoldsAddress() {
		w.address = s.Address
	}
	return err
}

// started writes down what the containers that run now were made with.
func (w *work) started(ctx context.Context) error {
	_, err := w.m.o.Store.Q.ServerAppAddressSet(ctx, db.ServerAppAddressSetParams{Address: w.address, ID: w.app})
	return err
}

func (w *work) prepare(ctx context.Context) error {
	p, err := w.plan(ctx, w.d.Plan)
	if err != nil {
		return err
	}
	if w.kind == Install && (w.d.Was == Draft || w.d.Was == Removed) {
		if err := w.clear(ctx); err != nil {
			return err
		}
	}
	if err := w.ready(ctx, p); err != nil {
		return err
	}
	return w.m.at(ctx, w.step, "during")
}

func (w *work) halt(ctx context.Context) error {
	if w.d.Placement == 0 {
		return nil
	}
	err := w.call(ctx, func(rt run.Runtime) error { return rt.Stop(ctx, w.app, w.d.Placement) })
	if errors.Is(err, run.ErrNotFound) || errors.Is(err, ErrLost) {
		return nil
	}
	return err
}

func (w *work) stop(ctx context.Context) error {
	if err := w.halt(ctx); err != nil {
		return err
	}
	return w.m.at(ctx, w.step, "during")
}

// start leaves the plan running and healthy, whatever ran before.
func (w *work) start(ctx context.Context, hash string) error {
	p, err := w.plan(ctx, hash)
	if err != nil {
		return err
	}
	if err := w.ready(ctx, p); err != nil {
		return err
	}
	st, err := w.look(ctx)
	if err != nil {
		return err
	}
	row, err := w.m.o.Store.Q.ServerAppGet(ctx, w.app)
	if err != nil {
		return err
	}
	if st != nil && (st.Plan != hash || st.Next != "" || row.Address != w.address) && slices.Contains([]run.State{run.Starting, run.Healthy, run.Failing}, st.State) {
		if err := w.halt(ctx); err != nil {
			return err
		}
	}
	w.leave()
	err = w.call(ctx, func(rt run.Runtime) error { return rt.Start(ctx, w.app, w.d.Placement, 0) })
	if errors.Is(err, run.ErrMemory) {
		w.d.Missing = w.m.short(ctx, w.app, w.d.Machine, p)
	}
	if err == nil {
		err = w.started(ctx)
	}
	if err != nil {
		return err
	}
	if w.d.Back == "" {
		if err := w.m.at(ctx, w.step, "during"); err != nil {
			return err
		}
	}
	return w.healthy(ctx, hash)
}

// healthy waits long: a busy machine is no fault of the app. One that lacks memory gets well by no waiting.
func (w *work) healthy(ctx context.Context, hash string) error {
	until := w.m.o.Now().Add(healthyIn)
	var starved time.Time
	for {
		st, err := w.look(ctx)
		switch {
		case err != nil:
			return err
		case st == nil:
			return run.ErrNotFound
		case st.State == run.Healthy && st.Plan == hash:
			if st.Host == "" && (w.d.Old == "" || w.d.Old == w.d.Plan) {
				return nil
			}
			_, err := w.m.o.Store.Q.ServerAppInnerHostSet(ctx, db.ServerAppInnerHostSetParams{InnerHost: st.Host, ID: w.app})
			return err
		case st.State == run.Failing || st.State == run.Stopped:
			if err := why(st); !errors.Is(err, errUnhealthy) {
				return err
			}
		case slices.ContainsFunc(st.Services, func(s run.ServiceState) bool { return s.Memory }):
			if starved.IsZero() {
				starved = w.m.o.Now()
			}
			if w.m.o.Now().Sub(starved) >= starvedFor {
				return errLimit
			}
		}
		if !w.m.o.Now().Before(until) {
			return errUnhealthy
		}
		if err := w.m.wait(ctx, pollEvery); err != nil {
			return err
		}
	}
}

// why an app does not run as it should.
func why(st *run.AppState) error {
	switch st.Why {
	case run.WhyDisk:
		return errDisk
	case run.WhyRoom:
		return errMemory
	case run.WhyPlan:
		return errPlan
	case run.WhyEngine:
		return run.ErrEngine
	case run.WhyHost:
		return run.ErrHost
	case run.WhyAway:
		return run.ErrAway
	case run.WhyGone:
		return run.ErrGone
	}
	out := errUnhealthy
	if st.State == run.Stopped || st.Why == run.WhyEnded {
		out = errEnded
	}
	for _, s := range st.Services {
		switch {
		case s.State != run.Failing && s.State != run.Stopped:
		case s.Memory:
			return errLimit
		case s.Exit != 0:
			out = errEnded
		}
	}
	return out
}

// change is the one point where the truth changes. The next step is written with it, so that a job that stopped here is
// either before it or after it. also is what a part writes with it.
func (w *work) change(ctx context.Context, also ...func(q *db.Queries) error) error {
	p, err := w.plan(ctx, w.d.Plan)
	if err != nil {
		return err
	}
	return w.m.o.Store.Tx(ctx, func(q *db.Queries) error {
		j, err := q.ServerJobGet(ctx, w.id)
		if err != nil {
			return err
		}
		if j.Stopping == 1 {
			return errStopped
		}
		if ok, err := switchPlan(ctx, q, w.app, w.d.Plan, p); err != nil || !ok {
			return firstOf(err, ErrYes)
		}
		if err := w.m.at(ctx, w.step, "during"); err != nil {
			return err
		}
		if _, err := q.ServerAppWantedSet(ctx, db.ServerAppWantedSetParams{Wanted: 1, ID: w.app}); err != nil {
			return err
		}
		if _, err := q.ServerAppStateSet(ctx, db.ServerAppStateSetParams{State: string(Running), Now: w.m.o.Now().Unix(), ID: w.app}); err != nil {
			return err
		}
		// What was found newer was about the images of before.
		if _, err := q.ServerAppVersionsForget(ctx, w.app); err != nil {
			return err
		}
		for _, f := range also {
			if err := f(q); err != nil {
				return err
			}
		}
		_, err = q.ServerJobStep(ctx, db.ServerJobStepParams{Step: string(StepSweep), Data: w.d.encode(), ID: w.id})
		return err
	})
}

func (w *work) sweep(ctx context.Context) error {
	before := w.m.o.Now().Add(-keepRecords).Unix()
	if _, err := w.m.o.Store.Q.ServerAppPlanPrune(ctx, db.ServerAppPlanPruneParams{App: w.app, Before: before}); err != nil {
		return err
	}
	if err := w.m.at(ctx, w.step, "during"); err != nil {
		return err
	}
	if _, err := w.m.o.Store.Q.ServerJobPrune(ctx, before); err != nil {
		return err
	}
	w.m.tidy(ctx, w.d.Machine)
	return nil
}

func (w *work) drop(ctx context.Context) error {
	if w.d.Placement == 0 {
		return nil
	}
	err := w.call(ctx, func(rt run.Runtime) error { return rt.Remove(ctx, w.app, w.d.Placement, false) })
	if errors.Is(err, run.ErrNotFound) || errors.Is(err, ErrLost) {
		return nil
	}
	return err
}

// wipe deletes the data too. An installation that ended before prepare took a placement its machine never heard of, and
// the data is still under an earlier one.
func (w *work) wipe(ctx context.Context) error {
	for p := w.d.Placement; p > 0; p-- {
		err := w.call(ctx, func(rt run.Runtime) error { return w.m.removeData(ctx, rt, w.app, p, w.d.Seat) })
		if errors.Is(err, ErrLost) {
			return nil
		}
		if !errors.Is(err, run.ErrNotFound) {
			return err
		}
	}
	return nil
}

func (w *work) remove(ctx context.Context) error {
	drop := w.drop
	if w.d.Data {
		drop = w.wipe
	}
	if err := drop(ctx); err != nil {
		return err
	}
	if err := w.m.at(ctx, w.step, "during"); err != nil {
		return err
	}
	if w.d.Data {
		if _, err := w.m.o.Store.Q.WaysBackEnd(ctx, thingPrefix+w.app); err != nil {
			return err
		}
		if err := w.endBuckets(ctx, w.d.Buckets); err != nil {
			return err
		}
		if err := w.m.forget(ctx, w.app); err != nil {
			return err
		}
		if c := w.m.o.Copier; c != nil {
			if err := c.Forget(ctx, w.app); err != nil {
				return err
			}
		}
	}
	w.m.tidy(ctx, w.d.Machine)
	return nil
}

// tidy removes the images of a machine that no kept plan needs. What stays goes with the next time.
func (m *Manager) tidy(ctx context.Context, machine string) {
	if err := m.sweepImages(ctx, machine); err != nil && !errors.Is(err, ErrLost) {
		m.warn(ctx, "unused images were not removed", "", err)
	}
}

func (m *Manager) sweepImages(ctx context.Context, machine string) error {
	rt, err := m.o.Runtimes.Apps(ctx, machine)
	if err != nil {
		return err
	}
	plans, err := m.o.Store.Q.ServerAppPlansOf(ctx, machine)
	if err != nil {
		return err
	}
	keep := []spec.Image{}
	for _, b := range plans {
		p, err := spec.Decode([]byte(b))
		if err != nil {
			// The runtime spares what its containers use.
			continue
		}
		for _, s := range p.Services {
			keep = append(keep, s.Image)
		}
	}
	return rt.Sweep(ctx, keep)
}
