package skills

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/digest"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/textcap"
	"github.com/popcan-app/popcan/internal/trace"
	"github.com/popcan-app/popcan/internal/traffic/sketch"
	"github.com/popcan-app/popcan/internal/work"
)

var ErrResumeEffect = errors.New("skills: resuming would run a step that paid, sent or deleted again")

const (
	TraceStep     = "step"
	TraceCheck    = "checkpoint"
	TraceFailure  = "failure"
	TraceEffect   = "effect"
	maxMarks      = 20
	maxBundleLogs = 50
	maxBundleTree = 400
	maxBundleFlow = 30
	maxTraceRead  = 20000
)

type Traces interface {
	Add(ctx context.Context, work, kind string, data any, blob []byte) error
	Records(ctx context.Context, work string, after int64, limit int) ([]trace.TraceRecord, error)
	Blob(ctx context.Context, work string, id int64) ([]byte, error)
}

type Mark struct {
	Name string `json:"name"`
	OK   bool   `json:"ok"`
	Soft bool   `json:"soft,omitempty"`
	Kind string `json:"kind,omitempty"`
	Ms   int64  `json:"ms"`
	File string `json:"file,omitempty"`
	Line int    `json:"line,omitempty"`
}

type Failure struct {
	Run        string          `json:"run"`
	Ref        string          `json:"ref"`
	TreeHash   string          `json:"treeHash"`
	Checkpoint string          `json:"checkpoint,omitempty"`
	Kind       string          `json:"kind" doc:"A checkpoint kind (ui-timeout, flow-missing, flow-status, shape, sql, page, code, app, assert, returns), handoff when the code gave the problem to the agent, or error"`
	File       string          `json:"file,omitempty"`
	Line       int             `json:"line,omitempty"`
	Expected   json.RawMessage `json:"expected,omitempty"`
	Observed   json.RawMessage `json:"observed,omitempty"`
	Hint       string          `json:"hint,omitempty"`
	Ms         int64           `json:"ms,omitempty"`
	Message    string          `json:"message,omitempty"`
	Step       int             `json:"step,omitempty"`
	StepName   string          `json:"stepName,omitempty"`
	Near       []NearMatch     `json:"nearMatches,omitempty"`
	Drift      []Drift         `json:"contractDrift,omitempty"`
	Class      string          `json:"class,omitempty" enum:"transient,local,break" doc:"What the server's own errors say: transient (an outage, tried again later), local (needs the owner) or break (the code needs a repair); empty in failures older than it"`
	Host       string          `json:"host,omitempty" doc:"The host that did not answer, for a transient failure of a request"`
}

func (f Failure) Signature() string {
	what := f.Checkpoint
	if what == "" {
		what = f.Kind
	}
	return f.Ref + "\x00" + what + "\x00" + f.Kind
}

type Bundle struct {
	Failure
	Screen []string `json:"screen,omitempty"`
	App    string   `json:"app,omitempty"`
	Flows  []string `json:"flows,omitempty"`
	Marks  []Mark   `json:"marks,omitempty"`
	Logs   []string `json:"logs,omitempty"`
	Params []string `json:"params,omitempty"`
}

type RecordedStep struct {
	Step   int             `json:"step"`
	Name   string          `json:"name"`
	OK     bool            `json:"ok"`
	Effect bool            `json:"effect,omitempty"`
	Kept   bool            `json:"kept,omitempty"`
	Result json.RawMessage `json:"-"`
}

type Resume struct {
	From  int
	Steps []RecordedStep
}

func (r *Resume) at(i int) (RecordedStep, bool) {
	for _, s := range r.Steps {
		if s.Step == i {
			return s, true
		}
	}
	return RecordedStep{}, false
}

func (r *Resume) effectFrom(i int) bool {
	return slices.ContainsFunc(r.Steps, func(s RecordedStep) bool { return s.Step >= i && s.Effect })
}

type stepRecord struct {
	Run     string `json:"run"`
	Step    int    `json:"step"`
	Name    string `json:"name"`
	OK      bool   `json:"ok"`
	Effect  bool   `json:"effect,omitempty"`
	Skipped bool   `json:"skipped,omitempty"`
}

type runState struct {
	s       *Service
	check   checker
	traces  Traces
	work    string
	run     string
	ref     string
	tree    string
	risky   bool
	resume  *Resume
	hooks   Hooks
	params  json.RawMessage
	screen  bool
	replay  bool
	mu      sync.Mutex
	index   int
	current int
	name    string
	inStep  bool
	effect  bool
	outside bool
	mark    uint64
	passed  uint64
	marks   []Mark
	logs    []string
	fail    *checkFail
	failed  *scripthost.Checkpoint
	broke   int
	brokeAs string
	tape    *tapeRecorder
	dry     bool
	stopped string
	waiting bool
	// handed is why the run gave up and asked the agent.
	handed string
	risk   []string
	apps   []string
	why    string
	gateMu sync.Mutex
	// sendMu lets one message out at a time, so that the next one sees that the run already waits.
	sendMu sync.Mutex
	// changes counts the calls that set effect or outside.
	changes int
	// open lets every change of the run go ahead, paid the changes of one step (0 is outside steps).
	open     bool
	paid     map[int]bool
	harmless int
	asked    int
	refused  bool
	// last is what the run's last host call said (transient, local, ok or nothing); lastHost is the host it asked.
	last     string
	lastHost string
	// source marks the run of a source; failing are the addresses, servers and modules it asked whose latest answer was an outage.
	source  bool
	failing map[string]string
	// signsInAsked makes every sign-in a step the owner agrees to, as for callers from outside.
	signsInAsked bool
}

func (s *Service) newRun(ctx context.Context, g Grant, ref string, h Hooks, params json.RawMessage) *runState {
	st := &runState{
		s: s, traces: s.deps.Traces, run: h.RunID, ref: ref, tree: g.Skill.TreeHash, resume: h.Resume, hooks: h, params: params, replay: h.Resume != nil,
		risk: g.Function.Risk, apps: runTargets(g.Skill.Meta, g.Needs, h.Profile), why: g.Function.Why, paid: map[int]bool{}, source: g.Function.Source != nil,
		risky: slices.ContainsFunc(g.Function.Risk, func(r string) bool { return r == "pays" || r == "sends" || r == "deletes" }),
		check: checker{
			devices: s.deps.Devices, web: s.deps.WebContent, appdata: s.deps.AppData, codes: s.deps.Codes, granted: g.Needs, slug: g.Skill.Slug,
			profile: h.Profile, display: h.Display,
			flows: trafficSource{ring: s.deps.Traffic, work: runWork, mark: s.trafficMark},
		},
	}
	if w, ok := work.From(ctx); ok {
		st.work = w.ID
	}
	st.dry = h.DryRun
	if st.traces != nil && st.work != "" {
		st.tape = newTapeRecorder(h.RunID, ref, g.Skill.TreeHash, params)
		st.tape.tape.Scratch = h.Scratch
	}
	if s.deps.ScreenText != nil {
		st.screen = s.deps.ScreenText(ctx)
		st.check.quiet = !st.screen
	}
	return st
}

func (st *runState) seq() uint64 {
	if st.check.flows.ring == nil {
		return 0
	}
	return st.check.flows.ring.Seq()
}

func (st *runState) record(ctx context.Context, kind string, data any, blob []byte) {
	if st.traces == nil || st.work == "" {
		return
	}
	_ = st.traces.Add(context.WithoutCancel(ctx), st.work, kind, data, blob)
}

func (st *runState) wrap(mods map[string]scripthost.Module) {
	for mod, m := range mods {
		for name, f := range m {
			if f.Call == nil {
				continue
			}
			call, always, changes, full, need := f.Call, f.Mutates, f.Changes, mod+"."+name, f.Need
			module, fn := mod, name
			// What these send is never harmless, whatever the skill says.
			sends := mod == "mail" || mod == "sms"
			harmful := sends || mod == "signin" && st.signsInAsked
			f.Call = func(ctx context.Context, a []any) (any, error) {
				if err := st.s.may(ctx, runFrom(ctx).caller.owner(), need); err != nil {
					return nil, err
				}
				mutates := always || changes != nil && changes(a) || st.risky && full == "http.fetch" && writesSite(a)
				if sends && mutates {
					st.sendMu.Lock()
					defer st.sendMu.Unlock()
				}
				st.mu.Lock()
				if st.stopped != "" {
					st.mu.Unlock()
					return nil, ErrStopped
				}
				if st.waiting {
					st.mu.Unlock()
					return nil, ErrWaiting
				}
				alone, mine, agreed := false, 0, false
				if mutates && st.risky && (st.harmless == 0 || harmful) {
					if st.dry {
						st.stopped = st.where(full)
						st.mu.Unlock()
						return nil, ErrStopped
					}
					agreed = st.agreedTo()
					st.mu.Unlock()
					if sends && !agreed && st.onlySends() && !runFrom(ctx).caller.owner() {
						// The message itself is asked about, with its recipient. What the owner started sends as them, so there the run is.
						if err := st.refuses(ctx); err != nil {
							return nil, err
						}
					} else if err := st.gate(ctx); err != nil {
						st.mu.Lock()
						st.waiting = st.waiting || errors.Is(err, ErrWaiting)
						st.mu.Unlock()
						return nil, err
					} else {
						agreed = true
					}
					st.mu.Lock()
					alone = !st.outside && (!st.inStep || !st.effect)
					st.changes++
					mine = st.changes
					if st.inStep {
						st.effect = true
					} else {
						st.outside = true
					}
				}
				step := 0
				if st.inStep {
					step = st.current
				}
				st.mu.Unlock()
				if sends {
					ctx = context.WithValue(ctx, untouchedKey{}, alone && !st.hooks.Draft)
					if agreed {
						ctx = context.WithValue(ctx, agreedKey{}, true)
					}
				}
				v, err := call(ctx, a)
				if errors.Is(err, ErrWaiting) {
					st.mu.Lock()
					st.waiting = true
					// The message did not leave: the run that goes on makes this step again.
					if alone && st.changes == mine && (step == 0 || st.inStep && st.current == step) {
						st.effect, st.outside = false, false
					}
					st.mu.Unlock()
				}
				st.tape.call(module, fn, a, v, err, step)
				st.observe(module, fn, a, v, err)
				return v, err
			}
			m[name] = f
		}
	}
}

func (st *runState) observe(module, fn string, a []any, v any, err error) {
	host := fetchHost(module, fn, a)
	class := callClass(err, v)
	st.mu.Lock()
	st.last, st.lastHost = class, host
	if st.source {
		k := asked(module, a, host)
		delete(st.failing, k)
		if class == ClassTransient {
			if st.failing == nil {
				st.failing = map[string]string{}
			}
			st.failing[k] = host
		}
	}
	st.mu.Unlock()
	if host == "" {
		return
	}
	switch {
	case err == nil:
		st.s.reached(host, true)
	case class == ClassTransient:
		st.s.reached(host, false)
	}
}

// class is what the run's last host call says about its failure; a call that answered after an outage or a
// refusal makes the failure the code's own. The script's words never count. A source, whose outages never reach an
// agent, fails for an outage while anything it asked still does not answer, also when it asked something else since.
func (st *runState) class(kind string) (string, string) {
	st.mu.Lock()
	defer st.mu.Unlock()
	switch {
	case len(st.failing) > 0 && st.last != ClassLocal:
		if st.last == ClassTransient {
			return ClassTransient, st.lastHost
		}
		return ClassTransient, st.failing[slices.Min(slices.Collect(maps.Keys(st.failing)))]
	case kind == FailedHandoff:
		return ClassBreak, ""
	case st.last == ClassLocal:
		return ClassLocal, ""
	case st.last == ClassTransient:
		return ClassTransient, st.lastHost
	}
	return ClassBreak, ""
}

func (st *runState) nowFunc(now func() time.Time) func() time.Time {
	return func() time.Time {
		t := now()
		st.tape.now(t)
		return t
	}
}

// waits is true once the run needs the owner: nothing it does after that reaches the phone or the network.
func (st *runState) waits() bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.waiting
}

func (st *runState) stoppedBefore() string {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.stopped
}

func (st *runState) log(next func(scripthost.Line)) func(scripthost.Line) {
	return func(l scripthost.Line) {
		st.mu.Lock()
		if len(st.logs) >= maxBundleLogs {
			st.logs = st.logs[1:]
		}
		st.logs = append(st.logs, l.Level+": "+textcap.Line(l.Text, 300))
		st.mu.Unlock()
		if next != nil {
			next(l)
		}
	}
}

func (st *runState) env() *scripthost.Run {
	return &scripthost.Run{Checkpoint: func(ctx context.Context, cp scripthost.Checkpoint) (json.RawMessage, error) {
		v, err := st.checkpoint(ctx, cp)
		return v, nameCheck(cp, err)
	}, Begin: st.begin, End: st.end}
}

func (st *runState) begin(ctx context.Context, name string) (json.RawMessage, bool, error) {
	if st.waits() {
		return nil, false, ErrWaiting
	}
	st.mu.Lock()
	st.index++
	i := st.index
	st.current, st.name, st.inStep, st.effect = i, name, true, false
	st.mark = st.seq()
	replay := st.replay
	st.mu.Unlock()
	if !replay {
		return nil, false, nil
	}
	rec, ok := st.resume.at(i)
	if ok && rec.Name == name && i < st.resume.From && (rec.Effect || rec.OK && rec.Kept) {
		res := rec.Result
		if !rec.OK || !rec.Kept {
			res = nil
		}
		st.mu.Lock()
		st.inStep = false
		st.mu.Unlock()
		st.record(ctx, TraceStep, stepRecord{Run: st.run, Step: i, Name: name, OK: rec.OK, Effect: rec.Effect, Skipped: true}, res)
		st.tape.add(TapeCall{Kind: tapeSkip, Name: name, Result: res, Step: i})
		return res, true, nil
	}
	st.mu.Lock()
	st.replay = false
	st.mu.Unlock()
	if st.resume.effectFrom(i) {
		return nil, false, ErrResumeEffect
	}
	return nil, false, nil
}

func (st *runState) end(ctx context.Context, name string, result json.RawMessage, failed bool) {
	st.mu.Lock()
	i, effect := st.current, st.effect
	failed = failed || st.waiting
	st.inStep, st.effect = false, false
	if failed && st.broke == 0 {
		st.broke, st.brokeAs = i, name
	}
	st.mu.Unlock()
	if failed {
		result = nil
	}
	st.record(ctx, TraceStep, stepRecord{Run: st.run, Step: i, Name: name, OK: !failed, Effect: effect}, result)
}

func (st *runState) checkpoint(ctx context.Context, cp scripthost.Checkpoint) (json.RawMessage, error) {
	st.mu.Lock()
	since, stopped, waiting, step := st.mark, st.stopped, st.waiting, 0
	if st.inStep {
		step = st.current
	}
	st.mu.Unlock()
	if stopped != "" {
		return nil, ErrStopped
	}
	if waiting {
		return nil, ErrWaiting
	}
	res, err := st.evaluate(ctx, cp, since)
	tc := TapeCall{Kind: tapeCheck, Name: cp.Name, Result: res, Error: tapeErr(err), Step: step}
	if err != nil {
		tc.Result = nil
	}
	st.tape.add(tc)
	return res, err
}

func (st *runState) evaluate(ctx context.Context, cp scripthost.Checkpoint, since uint64) (json.RawMessage, error) {
	res, fail, took, err := st.check.evaluate(ctx, cp, since)
	if err != nil {
		return nil, err
	}
	var o checkOpts
	_ = json.Unmarshal(cp.Opts, &o)
	m := Mark{Name: cp.Name, OK: fail == nil, Soft: cp.Soft, Ms: took.Milliseconds(), File: cp.File, Line: cp.Line}
	if fail != nil {
		m.Kind = fail.kind
	}
	st.mu.Lock()
	if len(st.marks) >= maxMarks {
		st.marks = st.marks[1:]
	}
	st.marks = append(st.marks, m)
	if fail == nil {
		st.passed = st.seq()
	} else if !cp.Soft {
		st.fail, st.failed = fail, &cp
	}
	st.mu.Unlock()
	st.record(ctx, TraceCheck, struct {
		Run string `json:"run"`
		Mark
	}{st.run, m}, nil)
	timeout := checkDefault
	if o.TimeoutMs > 0 {
		timeout = min(time.Duration(o.TimeoutMs)*time.Millisecond, checkMax)
	}
	if fail == nil && took > timeout*8/10 && st.hooks.Log != nil {
		st.hooks.Log(scripthost.Line{Level: "warn", Text: fmt.Sprintf("checkpoint %s passed late: %d ms of %d ms", cp.Name, took.Milliseconds(), timeout.Milliseconds())})
	}
	if fail == nil {
		b, err := json.Marshal(res)
		if err != nil {
			return nil, errArgs
		}
		return b, nil
	}
	if cp.Soft {
		return json.RawMessage("null"), nil
	}
	return nil, &scripthost.CheckpointError{
		Name: cp.Name, Kind: fail.kind, Expected: capJSON(fail.expected), Observed: capJSON(fail.observed), Hint: textcap.Line(o.Hint, 300),
		Ms: took.Milliseconds(), File: cp.File, Line: cp.Line,
	}
}

func checkReturns(schema, out json.RawMessage) error {
	if len(schema) == 0 || string(schema) == "null" || string(schema) == "{}" {
		return nil
	}
	if err := scripthost.Validate(schema, out, scripthost.DefaultLimits().MaxValueBytes); err != nil {
		return &scripthost.CheckpointError{Name: "returns", Kind: scripthost.FailReturn, Expected: capJSON(schema), Observed: capJSON(err.Error()), File: "index.ts"}
	}
	return nil
}

func (st *runState) finish(ctx context.Context, err error) {
	st.mu.Lock()
	outside, stopped := st.outside, st.stopped
	cut := stepRecord{Run: st.run, Step: st.current, Name: st.name, Effect: err != nil && st.inStep && st.effect}
	if st.waiting && stopped == "" && st.handed == "" {
		stopped = "the owner's answer"
	}
	st.mu.Unlock()
	if cut.Effect {
		st.record(ctx, TraceStep, cut, nil)
	}
	if outside {
		st.record(ctx, TraceEffect, map[string]string{"run": st.run}, nil)
	}
	if err == nil || stopped != "" {
		st.writeTape(ctx, stopped, false, 0)
		return
	}
	if errors.Is(err, scripthost.ErrUnavailable) {
		return
	}
	b := st.bundle(ctx, err)
	b.Class, b.Host = st.class(b.Kind)
	st.writeTape(ctx, "", true, b.Step)
	if blob, merr := json.Marshal(b); merr == nil {
		st.record(ctx, TraceFailure, b.Failure, blob)
	}
	if st.hooks.Failed != nil {
		st.hooks.Failed(b.Failure)
	}
}

func (st *runState) writeTape(ctx context.Context, stopped string, failed bool, step int) {
	if st.tape == nil {
		return
	}
	t, blob, sum := st.tape.finish(stopped, failed, step, st.s.deps.Hide)
	if blob == nil {
		return
	}
	st.record(ctx, TraceTape, TapeInfo{Run: st.run, Ref: st.ref, TreeHash: st.tree, Calls: len(t.Calls), SHA256: sum, Stopped: stopped, Truncated: t.Truncated, Failed: failed}, blob)
}

func (st *runState) bundle(ctx context.Context, err error) Bundle {
	st.mu.Lock()
	fail, failed := st.fail, st.failed
	b := Bundle{
		Run: st.run, Ref: st.ref, TreeHash: st.tree, Kind: "error", Message: textcap.Line(err.Error(), 500),
		Marks: slices.Clone(st.marks), Logs: slices.Clone(st.logs),
	}
	if st.handed != "" {
		b.Kind, b.Message = FailedHandoff, st.handed
	}
	if st.inStep {
		b.Step, b.StepName = st.current, textcap.Line(st.name, 200)
	} else if st.broke > 0 {
		b.Step, b.StepName = st.broke, textcap.Line(st.brokeAs, 200)
	}
	passed := st.passed
	st.mu.Unlock()
	if ce, ok := errors.AsType[*scripthost.CheckpointError](err); ok {
		b.Checkpoint, b.Kind, b.File, b.Line, b.Expected, b.Observed, b.Hint, b.Ms = textcap.Line(ce.Name, scripthost.MaxCheckName), ce.Kind, ce.File, ce.Line, ce.Expected, ce.Observed, ce.Hint, ce.Ms
		b.Message = ""
	}
	if fail != nil && failed != nil && failed.Name == b.Checkpoint {
		b.Drift = fail.drift
		if fail.kind == scripthost.FailUI && fail.tree != nil {
			var o checkOpts
			if json.Unmarshal(failed.Opts, &o) == nil && o.UI != nil && !o.UI.Gone {
				b.Near = nearMatches(*fail.tree, *o.UI, 5)
			}
		}
	}
	disp := st.check.display
	if has(st.check.granted, "devices") && st.check.devices != nil {
		if root, err := st.check.devices.UITree(ctx, disp); err == nil {
			lines := digest.Screen(root, st.screen)
			if len(lines) > maxBundleTree {
				lines = lines[:maxBundleTree]
			}
			b.Screen, b.App = lines, topPackage(root)
		}
	}
	if ring := st.check.flows.ring; ring != nil && st.work != "" && has(st.check.granted, "traffic") {
		for _, f := range ring.OfWork(st.work, passed, maxBundleFlow) {
			b.Flows = append(b.Flows, fmt.Sprintf("%s %d", sketch.Endpoint(f.Method, f.Host, f.URL), f.Status))
		}
	}
	var params map[string]json.RawMessage
	if json.Unmarshal(st.params, &params) == nil {
		b.Params = slices.Sorted(maps.Keys(params))
	}
	return b
}

func traceRun(data json.RawMessage) string {
	var r struct {
		Run string `json:"run"`
	}
	_ = json.Unmarshal(data, &r)
	return r.Run
}

func (s *Service) records(ctx context.Context, wk string, f func(trace.TraceRecord) bool) error {
	if s.deps.Traces == nil || !trace.ValidWork(wk) {
		return ErrNotFound
	}
	after, seen := int64(0), 0
	for seen < maxTraceRead {
		recs, err := s.deps.Traces.Records(ctx, wk, after, 500)
		if err != nil {
			return ErrStorage
		}
		for _, r := range recs {
			if !f(r) {
				return nil
			}
			after = r.ID
		}
		seen += len(recs)
		if len(recs) < 500 {
			return nil
		}
	}
	return nil
}

// RunTrace is what a run recorded after the record after, oldest first. next is where to go on, 0 at the end.
func (s *Service) RunTrace(ctx context.Context, wk, run string, after int64, limit int) (out []trace.TraceRecord, next int64, err error) {
	err = s.records(ctx, wk, func(r trace.TraceRecord) bool {
		if r.ID <= after || traceRun(r.Data) != run {
			return true
		}
		if len(out) == limit {
			next = out[len(out)-1].ID
			return false
		}
		out = append(out, r)
		return true
	})
	return out, next, err
}

func (s *Service) RunSteps(ctx context.Context, wk, run string) (steps []RecordedStep, outside bool, err error) {
	byStep := map[int]RecordedStep{}
	blobs := map[int]int64{}
	err = s.records(ctx, wk, func(r trace.TraceRecord) bool {
		if r.Kind != TraceStep && r.Kind != TraceEffect || traceRun(r.Data) != run {
			return true
		}
		if r.Kind == TraceEffect {
			outside = true
			return true
		}
		var sr stepRecord
		if json.Unmarshal(r.Data, &sr) != nil || sr.Step <= 0 {
			return true
		}
		byStep[sr.Step] = RecordedStep{Step: sr.Step, Name: sr.Name, OK: sr.OK, Effect: sr.Effect}
		if sr.OK && r.Blob {
			blobs[sr.Step] = r.ID
		} else {
			delete(blobs, sr.Step)
		}
		return true
	})
	if err != nil {
		return nil, false, err
	}
	for _, i := range slices.Sorted(maps.Keys(byStep)) {
		rs := byStep[i]
		if id, ok := blobs[i]; ok {
			if b, err := s.deps.Traces.Blob(ctx, wk, id); err == nil && json.Valid(b) {
				rs.Result, rs.Kept = b, true
			}
		}
		steps = append(steps, rs)
	}
	return steps, outside, nil
}

func (s *Service) RunBundle(ctx context.Context, wk, run string) (json.RawMessage, error) {
	var id int64
	err := s.records(ctx, wk, func(r trace.TraceRecord) bool {
		if r.Kind == TraceFailure && r.Blob && traceRun(r.Data) == run {
			id = r.ID
		}
		return true
	})
	if err != nil {
		return nil, err
	}
	if id == 0 {
		return nil, ErrNotFound
	}
	b, err := s.deps.Traces.Blob(ctx, wk, id)
	if err != nil {
		return nil, ErrNotFound
	}
	return b, nil
}

func ResumeFrom(steps []RecordedStep, from int) (int, error) {
	if from <= 0 {
		from = 1
		for _, st := range steps {
			if st.Step != from {
				break
			}
			if st.OK || st.Effect {
				from++
				continue
			}
			break
		}
	}
	for _, st := range steps {
		if st.Step >= from && st.Effect {
			return 0, ErrResumeEffect
		}
	}
	return from, nil
}
