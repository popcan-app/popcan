package skills

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/trace"
)

var (
	ErrStopped      = errors.New("skills: a dry run stops before a step that pays, sends or deletes")
	errTapeEnd      = errors.New("skills: the tape has no more calls")
	errTapeDiverged = errors.New("skills: the run left the tape")
)

const (
	TraceTape    = "tape"
	MaxTapeBytes = 4 << 20
	MaxTapes     = 20
	TapesFile    = "fixtures/tapes.json"
	maxTapeNow   = 1000
	tapeVersion  = 1

	tapeCall  = "call"
	tapeCheck = "check"
	tapeSkip  = "skip"
)

type TapeError struct {
	Text  string                      `json:"text"`
	Check *scripthost.CheckpointError `json:"check,omitempty"`
}

func (e *TapeError) err() error {
	if e.Check != nil {
		c := *e.Check
		return &c
	}
	return fmt.Errorf("%w: %s", scripthost.ErrScript, e.Text)
}

// TapeCall is one host call, checkpoint or skipped step of a recorded run, in order.
type TapeCall struct {
	Kind   string          `json:"kind" enum:"call,check,skip"`
	Name   string          `json:"name"`
	Args   json.RawMessage `json:"args,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *TapeError      `json:"error,omitempty"`
	Step   int             `json:"step,omitempty"`
}

type Tape struct {
	Version    int             `json:"version"`
	Run        string          `json:"run"`
	Ref        string          `json:"ref"`
	TreeHash   string          `json:"treeHash"`
	Params     json.RawMessage `json:"params"`
	Now        []int64         `json:"now,omitempty"`
	Calls      []TapeCall      `json:"calls"`
	Stopped    string          `json:"stoppedBefore,omitempty"`
	Truncated  bool            `json:"truncated,omitempty"`
	Failed     bool            `json:"failed,omitempty"`
	FailedStep int             `json:"failedStep,omitempty"`
	Scratch    bool            `json:"scratch,omitempty"`
	Returns    json.RawMessage `json:"returns,omitempty"`
}

type TapeInfo struct {
	Run       string `json:"run"`
	Ref       string `json:"ref"`
	TreeHash  string `json:"treeHash"`
	Calls     int    `json:"calls"`
	SHA256    string `json:"sha256"`
	Stopped   string `json:"stoppedBefore,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
	Failed    bool   `json:"failed,omitempty"`
}

// TapeRef is one entry of a skill's fixtures/tapes.json: where the tape lives in the
// server's traces and the hash it must still have.
type TapeRef struct {
	Name   string `json:"name"`
	Ref    string `json:"ref"`
	Work   string `json:"work"`
	Record int64  `json:"record"`
	SHA256 string `json:"sha256"`
}

func hashText(s string) map[string]string {
	sum := sha256.Sum256([]byte(s))
	return map[string]string{"sha256": hex.EncodeToString(sum[:8])}
}

// maskArgs is what a tape keeps of a call's arguments: typed text and request bodies only as
// hashes (after a sign-in code in them became its stub), credential headers not at all.
func maskArgs(name string, args []any, codes map[string]string) json.RawMessage {
	out := slices.Clone(args)
	stubbed := func(s string) string {
		for _, real := range slices.Sorted(maps.Keys(codes)) {
			s = strings.ReplaceAll(s, real, codes[real])
		}
		return s
	}
	switch name {
	case "devices.text", "devices.paste":
		for i := range out {
			if s, ok := out[i].(string); ok {
				out[i] = hashText(stubbed(s))
			}
		}
	case "devices.act":
		for i := range out {
			if m, ok := out[i].(map[string]any); ok && (i > 1 || m["kind"] != nil) {
				if s, ok := m["text"].(string); ok {
					m = maps.Clone(m)
					m["text"] = hashText(stubbed(s))
					out[i] = m
				}
			}
		}
	case "widgets.define", "widgets.update":
		for i := range out {
			out[i] = withoutSecrets(out[i], stubbed)
		}
	case "ai.text", "ai.extract", "ai.vision", "ai.image", "ai.transcribe", "ai.speak", "ai.embed":
		for i := range out {
			out[i] = aiTape(out[i], stubbed)
		}
	case "http.fetch":
		if len(out) > 1 {
			if m, ok := out[1].(map[string]any); ok {
				m = maps.Clone(m)
				for name, v := range m {
					if b, ok := v.(string); ok && strings.EqualFold(name, "body") {
						m[name] = hashText(stubbed(b))
					}
					if h, ok := v.(map[string]any); ok && strings.EqualFold(name, "headers") {
						h = maps.Clone(h)
						for k := range h {
							if credentialHeader(k) {
								h[k] = "***"
							}
						}
						m[name] = h
					}
				}
				out[1] = m
			}
		}
	}
	b, err := json.Marshal(out)
	if err != nil {
		return json.RawMessage("[]")
	}
	return b
}

// withoutSecrets copies a widget argument with what its reveal blocks hide only as hashes.
func withoutSecrets(v any, stubbed func(string) string) any {
	switch x := v.(type) {
	case map[string]any:
		m := make(map[string]any, len(x))
		for k, val := range x {
			if strings.EqualFold(k, "secret") {
				b, _ := json.Marshal(val)
				m[k] = hashText(stubbed(string(b)))
				continue
			}
			m[k] = withoutSecrets(val, stubbed)
		}
		return m
	case []any:
		list := make([]any, len(x))
		for i := range x {
			list[i] = withoutSecrets(x[i], stubbed)
		}
		return list
	}
	return v
}

func credentialHeader(k string) bool {
	k = strings.ToLower(k)
	return slices.ContainsFunc([]string{"auth", "cookie", "key", "token", "secret", "session", "csrf", "xsrf", "password"}, func(w string) bool { return strings.Contains(k, w) })
}

type tapeRecorder struct {
	mu    sync.Mutex
	tape  Tape
	bytes int
	codes map[string]string
}

func newTapeRecorder(run, ref, tree string, params json.RawMessage) *tapeRecorder {
	return &tapeRecorder{tape: Tape{Version: tapeVersion, Run: run, Ref: ref, TreeHash: tree, Params: params, Calls: []TapeCall{}}, codes: map[string]string{}}
}

func (r *tapeRecorder) add(c TapeCall) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	size := len(c.Name) + len(c.Args) + len(c.Result) + 64
	if c.Error != nil {
		size += len(c.Error.Text) + 256
	}
	if r.tape.Truncated || r.bytes+size > MaxTapeBytes {
		r.tape.Truncated = true
		return
	}
	r.bytes += size
	r.tape.Calls = append(r.tape.Calls, c)
}

func (r *tapeRecorder) now(t time.Time) {
	if r == nil {
		return
	}
	r.mu.Lock()
	if len(r.tape.Now) < maxTapeNow {
		r.tape.Now = append(r.tape.Now, t.UnixNano())
	}
	r.mu.Unlock()
}

func tapeErr(err error) *TapeError {
	if err == nil {
		return nil
	}
	e := &TapeError{Text: truncate(problemText(err), 500)}
	if ce, ok := errors.AsType[*scripthost.CheckpointError](err); ok {
		c := *ce
		e.Check = &c
	}
	return e
}

func (r *tapeRecorder) call(module, fn string, args []any, v any, err error, step int) {
	if r == nil {
		return
	}
	r.mu.Lock()
	masked := maskArgs(module+"."+fn, args, r.codes)
	r.mu.Unlock()
	c := TapeCall{Kind: tapeCall, Name: module + "." + fn, Args: masked, Error: tapeErr(err), Step: step}
	if err == nil {
		b, merr := json.Marshal(v)
		if merr != nil {
			b = json.RawMessage("null")
		}
		if module == "codes" {
			b = r.stubCodes(b)
		}
		c.Result = b
	}
	r.add(c)
}

func (r *tapeRecorder) stubCodes(b []byte) []byte {
	var v any
	if json.Unmarshal(b, &v) != nil {
		return b
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	var walk func(v any) any
	walk = func(v any) any {
		switch x := v.(type) {
		case map[string]any:
			for k, val := range x {
				if s, ok := val.(string); ok && k == "code" && s != "" {
					stub, ok := r.codes[s]
					if !ok {
						stub = fmt.Sprintf("code-%d", len(r.codes)+1)
						r.codes[s] = stub
					}
					x[k] = stub
					continue
				}
				x[k] = walk(val)
			}
		case []any:
			for i := range x {
				x[i] = walk(x[i])
			}
		}
		return v
	}
	out, err := json.Marshal(walk(v))
	if err != nil {
		return b
	}
	return out
}

func (r *tapeRecorder) finish(stopped string, failed bool, failedStep int, hide func([]byte) []byte) (Tape, []byte, string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.tape.Stopped, r.tape.Failed, r.tape.FailedStep = stopped, failed, failedStep
	b, err := json.Marshal(r.tape)
	if err != nil {
		return Tape{}, nil, ""
	}
	if hide != nil {
		b = hide(b)
	}
	sum := sha256.Sum256(b)
	return r.tape, b, hex.EncodeToString(sum[:])
}

type replayer struct {
	mu         sync.Mutex
	tape       *Tape
	pos        int
	nowAt      int
	diverged   string
	divergedAt int
	ended      bool
}

func renderArgs(args json.RawMessage) string {
	var list []json.RawMessage
	if json.Unmarshal(args, &list) != nil {
		return ""
	}
	parts := make([]string, 0, len(list))
	for _, a := range list {
		parts = append(parts, string(a))
	}
	s := strings.Join(parts, ", ")
	if len(s) > 160 {
		s = s[:160] + "…"
	}
	return s
}

func renderCall(kind, name string, args json.RawMessage) string {
	switch kind {
	case tapeCheck:
		return fmt.Sprintf("checkpoint(%q)", name)
	case "":
		return "the end of the function"
	}
	return name + "(" + renderArgs(args) + ")"
}

func (r *replayer) next(kind, name string, args json.RawMessage) (TapeCall, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.diverged != "" {
		return TapeCall{}, errTapeDiverged
	}
	if r.ended || r.pos >= len(r.tape.Calls) {
		r.ended = true
		return TapeCall{}, errTapeEnd
	}
	e := r.tape.Calls[r.pos]
	if e.Kind == tapeSkip || e.Kind != kind || e.Name != name || kind == tapeCall && !sameJSON(e.Args, args) {
		r.diverge(kind, name, args)
		return TapeCall{}, errTapeDiverged
	}
	r.pos++
	return e, nil
}

func (r *replayer) diverge(kind, name string, args json.RawMessage) {
	e := r.tape.Calls[r.pos]
	r.diverged = scripthost.ProblemMessage(fmt.Sprintf("diverged at call %d: recorded %s, got %s", r.pos+1, renderCall(e.Kind, e.Name, e.Args), renderCall(kind, name, args)))
	r.divergedAt = r.pos
}

func (r *replayer) now() time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.tape.Now) == 0 {
		return fixedTestClock()
	}
	t := r.tape.Now[min(r.nowAt, len(r.tape.Now)-1)]
	r.nowAt++
	return time.Unix(0, t).UTC()
}

func (r *replayer) run() *scripthost.Run {
	return &scripthost.Run{
		Checkpoint: func(_ context.Context, cp scripthost.Checkpoint) (json.RawMessage, error) {
			e, err := r.next(tapeCheck, cp.Name, nil)
			if err != nil {
				return nil, err
			}
			if e.Error != nil {
				return nil, e.Error.err()
			}
			return e.Result, nil
		},
		Begin: func(_ context.Context, name string) (json.RawMessage, bool, error) {
			r.mu.Lock()
			defer r.mu.Unlock()
			if r.pos < len(r.tape.Calls) && r.tape.Calls[r.pos].Kind == tapeSkip && r.tape.Calls[r.pos].Name == name {
				res := r.tape.Calls[r.pos].Result
				r.pos++
				return res, true, nil
			}
			return nil, false, nil
		},
	}
}

func (r *replayer) finished() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.diverged == "" && !r.ended && r.pos < len(r.tape.Calls) {
		r.diverge("", "", nil)
	}
}

// ReplayResult says how far a function's code followed a tape.
type ReplayResult struct {
	OK         bool   `json:"ok"`
	Calls      int    `json:"calls"`
	Of         int    `json:"of"`
	Diverged   string `json:"diverged,omitempty"`
	DivergedAt int    `json:"-"`
	Ended      bool   `json:"ended,omitempty"`
	Error      string `json:"error,omitempty"`
}

// Replay runs a function of the files against a tape: every host call and checkpoint must come
// in the recorded order with the recorded arguments, and gets the recorded answer. Nothing
// reaches a device, the network or any store.
func (s *Service) Replay(ctx context.Context, files scripthost.Files, t *Tape) ReplayResult {
	slug, fn, err := ParseRef(t.Ref)
	if err != nil {
		return ReplayResult{Error: "the tape names no function"}
	}
	r := &replayer{tape: t}
	mods := s.modules(slug, nil, nil, 0)
	mods["signin"] = signInModule(nil, SignInCaller{}, signInScope{}, 0)
	mods["ask"] = testAskModule(nil)
	mods["artifacts"] = s.runArtifacts(slug, nil, Hooks{}, &life{ended: true})
	for name, m := range mods {
		for fname, f := range m {
			if f.Call == nil {
				continue
			}
			full := name + "." + fname
			f.Call = func(_ context.Context, a []any) (any, error) {
				e, err := r.next(tapeCall, full, maskArgs(full, a, nil))
				if err != nil {
					return nil, err
				}
				if e.Error != nil {
					return nil, e.Error.err()
				}
				return e.Result, nil
			}
			m[fname] = f
		}
	}
	params := t.Params
	if len(params) == 0 {
		params = json.RawMessage("{}")
	}
	env := scripthost.Env{Modules: nameCalls(mods, false), Granted: []string{"*"}, Now: r.now, Limits: scripthost.Limits{Timeout: testTimeout}, Run: r.run(), Slug: slug}
	_, cerr := s.host.Call(ctx, files, "index.ts", fn, params, true, env)
	if cerr == nil {
		r.finished()
	}
	res := ReplayResult{Calls: r.pos, Of: len(t.Calls), Diverged: r.diverged, DivergedAt: r.divergedAt, Ended: r.ended}
	switch {
	case r.diverged != "":
	case r.ended:
		res.OK = t.Stopped != "" || t.Truncated
		if !res.OK {
			res.Error = fmt.Sprintf("the code went on after the tape ended at call %d", len(t.Calls))
		}
	case cerr != nil:
		res.Error = truncate(problemText(cerr), 500)
	default:
		res.OK = true
	}
	return res
}

// Regression replays the tape of a failed run: the code must follow it up to the step that
// broke (or, outside steps, up to the last checkpoint that passed). What happens from there on
// is the fix.
func (s *Service) Regression(ctx context.Context, files scripthost.Files, t *Tape) ReplayResult {
	res := s.Replay(ctx, files, t)
	boundary := regressionBoundary(t)
	if res.Diverged != "" {
		res.OK = res.DivergedAt >= boundary
	} else {
		res.OK = res.Calls >= boundary
		if !res.OK && res.Error == "" {
			res.Error = fmt.Sprintf("the code stopped at call %d, before the step that broke at call %d", res.Calls, boundary+1)
		}
	}
	if res.OK {
		res.Diverged, res.Error = "", ""
	}
	return res
}

func regressionBoundary(t *Tape) int {
	if t.FailedStep > 0 {
		for i, c := range t.Calls {
			if c.Step >= t.FailedStep {
				return i
			}
		}
		return len(t.Calls)
	}
	b := 0
	for i, c := range t.Calls {
		if c.Kind == tapeCheck && c.Error == nil && i < len(t.Calls)-1 {
			b = i + 1
		}
	}
	return b
}

func (s *Service) loadTape(ctx context.Context, work string, record int64, sha string) (*Tape, error) {
	if s.deps.Traces == nil || !trace.ValidWork(work) || record <= 0 {
		return nil, ErrNotFound
	}
	b, err := s.deps.Traces.Blob(ctx, work, record)
	if err != nil {
		return nil, ErrNotFound
	}
	sum := sha256.Sum256(b)
	if sha != "" && hex.EncodeToString(sum[:]) != sha {
		return nil, ErrChanged
	}
	var t Tape
	if json.Unmarshal(b, &t) != nil || t.Version != tapeVersion {
		return nil, ErrNotFound
	}
	return &t, nil
}

// RunTape finds the tape a run left in its work's trace.
func (s *Service) RunTape(ctx context.Context, wk, run string) (TapeRef, *Tape, error) {
	var ref TapeRef
	dropped := false
	err := s.records(ctx, wk, func(r trace.TraceRecord) bool {
		if r.Kind == TraceTape && !r.Blob && traceRun(r.Data) == run {
			dropped = true
		}
		if r.Kind == TraceTape && r.Blob && traceRun(r.Data) == run {
			var info TapeInfo
			if json.Unmarshal(r.Data, &info) == nil {
				ref = TapeRef{Ref: info.Ref, Work: wk, Record: r.ID, SHA256: info.SHA256}
			}
		}
		return true
	})
	if err != nil {
		return TapeRef{}, nil, err
	}
	if ref.Record == 0 && dropped {
		return TapeRef{}, nil, ErrTapeDropped
	}
	if ref.Record == 0 {
		return TapeRef{}, nil, ErrNotFound
	}
	t, err := s.loadTape(ctx, wk, ref.Record, ref.SHA256)
	return ref, t, err
}

func tapeRefs(files scripthost.Files) []TapeRef {
	var refs []TapeRef
	if raw, ok := files[TapesFile]; ok && json.Unmarshal([]byte(raw), &refs) == nil && len(refs) > MaxTapes {
		refs = refs[:MaxTapes]
	}
	return refs
}

func (s *Service) tapeOutcomes(ctx context.Context, slug string, files scripthost.Files) []scripthost.TestOutcome {
	var out []scripthost.TestOutcome
	for _, ref := range tapeRefs(files) {
		name := TapesFile + " › " + truncate(ref.Name, 80)
		start := s.now()
		o := scripthost.TestOutcome{Name: name}
		rslug, _, err := ParseRef(ref.Ref)
		switch {
		case err != nil || rslug != slug:
			o.Error = "the tape is of another skill"
		default:
			t, err := s.loadTape(ctx, ref.Work, ref.Record, ref.SHA256)
			switch {
			case errors.Is(err, ErrChanged):
				o.Error = "the tape changed since it was pinned"
			case err != nil:
				o.OK, o.Name = true, name+" (no longer kept, skipped)"
			case t.Ref != ref.Ref:
				o.Error = "the tape is of another function"
			default:
				r := s.Replay(ctx, files, t)
				o.OK = r.OK
				o.Error = r.Diverged
				if o.Error == "" {
					o.Error = r.Error
				}
			}
		}
		o.Millis = s.now().Sub(start).Milliseconds()
		out = append(out, o)
	}
	return out
}

// PinTape writes a run's tape into the caller's draft as an entry of fixtures/tapes.json.
func (s *Service) PinTape(ctx context.Context, c Caller, author, slug, name string, ref TapeRef) (DraftRef, []CodeProblem, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 80 {
		return DraftRef{}, nil, ErrInvalid
	}
	files, _, _, err := s.Working(c, slug)
	if err != nil {
		return DraftRef{}, nil, err
	}
	refs := slices.DeleteFunc(tapeRefs(files), func(r TapeRef) bool { return r.Name == name })
	if len(refs) >= MaxTapes {
		return DraftRef{}, nil, fmt.Errorf("%w: at most %d tapes", ErrInvalid, MaxTapes)
	}
	ref.Name = name
	refs = append(refs, ref)
	b, _ := json.MarshalIndent(refs, "", "  ")
	content := string(b) + "\n"
	return s.SaveDraft(ctx, c, author, slug, []FileChange{{Path: TapesFile, Content: &content}}, false, "Pin the tape "+name)
}

// RunMarks lists the checkpoints a run passed or failed, in order.
func (s *Service) RunMarks(ctx context.Context, wk, run string) []Mark {
	out := []Mark{}
	_ = s.records(ctx, wk, func(r trace.TraceRecord) bool {
		if r.Kind == TraceCheck && traceRun(r.Data) == run && len(out) < 200 {
			var m Mark
			if json.Unmarshal(r.Data, &m) == nil {
				out = append(out, m)
			}
		}
		return true
	})
	return out
}
