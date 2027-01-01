package runner

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/scripthost"
)

const (
	MaxChecks   = 4
	MaxLint     = 15 * time.Second
	MaxLintFile = 5 * time.Second

	maxLine  = 2000
	maxLabel = 200
	maxTests = 500

	frameExtra = 64 << 10
)

// Conn is one session with a runner. Closing it, more than once too, ends the script at once.
type Conn io.ReadWriteCloser

type Starter interface {
	Start(ctx context.Context) (Conn, error)
}

type Host struct {
	starter Starter
	checks  chan struct{}
	answers *answers
}

var _ scripthost.Engine = (*Host)(nil)

func New(s Starter) *Host {
	return &Host{starter: s, checks: make(chan struct{}, MaxChecks), answers: newAnswers(maxCached)}
}

type session struct {
	env     scripthost.Env
	lim     scripthost.Limits
	op      string
	mutates bool
	errs    []error
	calls   int
	lines   int
}

func (s *session) fail(err error) reply {
	if len(s.errs) >= s.lim.MaxHostCalls {
		return reply{Err: encodeError(err, 0)}
	}
	s.errs = append(s.errs, err)
	return reply{Err: encodeError(err, len(s.errs))}
}

func (s *session) spend(what string) error {
	if s.op == opDescribe {
		return fmt.Errorf("%w: %s", scripthost.ErrDescribe, what)
	}
	s.calls++
	if s.calls > s.lim.MaxHostCalls {
		return fmt.Errorf("%w: %s is one host call too many; a run makes at most %d", scripthost.ErrTooLarge, what, s.lim.MaxHostCalls)
	}
	return nil
}

func (s *session) hostCall(ctx context.Context, m message) (json.RawMessage, error) {
	name := clip(m.Module+"."+m.Fn, maxLabel)
	f, ok := s.env.Modules[m.Module][m.Fn]
	if !ok || f.Call == nil {
		return nil, fmt.Errorf("%w: %s is no function of the SDK here; skills_types lists them", scripthost.ErrNotFound, name)
	}
	if err := s.spend(name); err != nil {
		return nil, err
	}
	if !scripthost.Granted(s.env.Granted, f.Need) {
		return nil, fmt.Errorf("%w: %s needs %s", scripthost.ErrCapability, name, f.Need)
	}
	refused := fmt.Errorf("%w: %s", scripthost.ErrMutates, name)
	if f.Mutates && !s.mutates {
		return nil, refused
	}
	args := make([]any, len(m.Args))
	for i, a := range m.Args {
		if len(a) > s.lim.MaxValueBytes {
			return nil, fmt.Errorf("%w: %s: argument %d is over %d bytes", scripthost.ErrTooLarge, name, i+1, s.lim.MaxValueBytes)
		}
		if json.Unmarshal(a, &args[i]) != nil {
			return nil, fmt.Errorf("%w: %s: argument %d is not JSON", scripthost.ErrScript, name, i+1)
		}
	}
	if f.Changes != nil && !s.mutates && f.Changes(args) {
		return nil, refused
	}
	v, err := f.Call(ctx, args)
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("%w: %s: its answer is not JSON", scripthost.ErrScript, name)
	}
	if len(b) > s.lim.MaxValueBytes {
		return nil, fmt.Errorf("%w: %s: its answer is over %d bytes; ask for less", scripthost.ErrTooLarge, name, s.lim.MaxValueBytes)
	}
	return b, nil
}

func (s *session) checkpoint(ctx context.Context, m message) (json.RawMessage, error) {
	if err := s.spend("checkpoint"); err != nil {
		return nil, err
	}
	if s.env.Run == nil || s.env.Run.Checkpoint == nil {
		return nil, fmt.Errorf("%w: checkpoints are not available here", scripthost.ErrScript)
	}
	if len(m.Opts) > s.lim.MaxValueBytes {
		return nil, fmt.Errorf("%w: checkpoint: its options are over %d bytes", scripthost.ErrTooLarge, s.lim.MaxValueBytes)
	}
	c := scripthost.Checkpoint{Name: clip(m.Name, scripthost.MaxCheckName), Soft: m.Soft, Opts: orNull(m.Opts), File: clip(m.File, 200), Line: max(m.Line, 0)}
	v, err := s.env.Run.Checkpoint(ctx, c)
	if ce, ok := errors.AsType[*scripthost.CheckpointError](err); ok && ce.File == "" {
		ce.File, ce.Line = c.File, c.Line
	}
	return v, err
}

func orNull(b json.RawMessage) json.RawMessage {
	if len(b) == 0 {
		return json.RawMessage("null")
	}
	return b
}

func (s *session) begin(ctx context.Context, m message) reply {
	if s.op == opDescribe {
		return s.fail(fmt.Errorf("%w: step", scripthost.ErrDescribe))
	}
	if s.env.Run == nil || s.env.Run.Begin == nil {
		return reply{}
	}
	v, skip, err := s.env.Run.Begin(ctx, clip(m.Label, maxLabel))
	if err != nil {
		return s.fail(err)
	}
	return reply{Value: v, Skip: skip}
}

func (s *session) answer(ctx context.Context, m message) (reply, bool) {
	switch m.Kind {
	case kindHost, kindCheck:
		f := s.hostCall
		if m.Kind == kindCheck {
			f = s.checkpoint
		}
		v, err := f(ctx, m)
		if err != nil {
			return s.fail(err), true
		}
		return reply{Value: orNull(v)}, true
	case kindBegin:
		return s.begin(ctx, m), true
	case kindNow:
		if s.env.Now == nil {
			return reply{}, true
		}
		return reply{Number: float64(s.env.Now().UnixMilli())}, true
	case kindRand:
		if s.env.Rand == nil {
			return reply{}, true
		}
		return reply{Number: s.env.Rand()}, true
	}
	s.note(ctx, m)
	return reply{}, false
}

func (s *session) note(ctx context.Context, m message) {
	if s.op == opDescribe {
		return
	}
	switch m.Kind {
	case kindEnd:
		if s.env.Run != nil && s.env.Run.End != nil {
			v := m.Value
			if m.Failed || len(v) > s.lim.MaxValueBytes {
				v = nil
			}
			s.env.Run.End(ctx, clip(m.Label, maxLabel), v, m.Failed)
		}
	case kindLog:
		if s.env.Log != nil && s.lines < s.lim.MaxLogLines {
			s.lines++
			level := "info"
			if m.Level == "warn" {
				level = "warn"
			}
			s.env.Log(scripthost.Line{Level: level, Text: clip(m.Text, maxLine)})
		}
	case kindStep:
		if s.env.Step != nil {
			s.env.Step(clip(m.Label, maxLabel))
		}
	}
}

func (s *session) result(w *wireError) error {
	switch {
	case w == nil:
		return nil
	case w.Host > 0 && w.Host <= len(s.errs):
		err := s.errs[w.Host-1]
		for _, k := range kinds {
			if errors.Is(err, k.err) {
				return err
			}
		}
		return fmt.Errorf("%w: %s", scripthost.ErrScript, clip(err.Error(), maxLine))
	}
	return decodeError(w)
}

func (s *session) talk(ctx context.Context, c Conn, r request) (message, error) {
	lost := func(err error) error {
		if ctx.Err() != nil {
			return scripthost.ErrTimeout
		}
		if e, ok := errors.AsType[*exitError](err); ok {
			switch e.reason {
			case "memory":
				return fmt.Errorf("%w: memory", scripthost.ErrTooLarge)
			case "busy":
				return fmt.Errorf("%w: too many scripts run at once; try again", scripthost.ErrUnavailable)
			case "failed":
				return fmt.Errorf("%w: the script's process did not start; try again", scripthost.ErrUnavailable)
			case "done", "crash":
				return fmt.Errorf("%w: the script ended its process", scripthost.ErrScript)
			}
		}
		switch {
		case errors.Is(err, errItems), errors.Is(err, errSize):
			return err
		case errors.Is(err, errLink):
			return errCut
		case errors.Is(err, errOverflow):
			return fmt.Errorf("%w: the script sent too much at once", scripthost.ErrTooLarge)
		}
		return scripthost.ErrPanic
	}
	if err := writeFrame(c, r); err != nil {
		if errors.Is(err, scripthost.ErrTooLarge) {
			return message{}, fmt.Errorf("%w: files", scripthost.ErrTooLarge)
		}
		return message{}, lost(err)
	}
	in, most := bufio.NewReader(c), MaxFrame
	if r.Op != opCall && r.Op != opTest {
		most = min(most, s.lim.MaxValueBytes+frameExtra)
	}
	for {
		var m message
		if err := readFrame(in, &m, most); err != nil {
			return message{}, lost(err)
		}
		if ctx.Err() != nil {
			return message{}, scripthost.ErrTimeout
		}
		if m.Kind == kindDone {
			return m, s.result(m.Err)
		}
		out, wanted := s.answer(ctx, m)
		if !wanted {
			continue
		}
		if ctx.Err() != nil {
			return message{}, scripthost.ErrTimeout
		}
		if err := writeFrame(c, out); err != nil {
			return message{}, lost(err)
		}
	}
}

func (h *Host) run(ctx context.Context, files scripthost.Files, env scripthost.Env, mutates bool, r request) (out message, err error) {
	lim := env.Limits.WithDefaults()
	if len(files) > lim.MaxFiles {
		return message{}, fmt.Errorf("%w: too many files", scripthost.ErrTooLarge)
	}
	r.Version, r.Files = Version, files
	if r.Slug == "" {
		r.Slug = env.Slug
	}
	if r.Layout == "" {
		r.Layout = env.Layout
	}
	if p := env.Packages; p != nil {
		imports := append([]string{}, p.Imports...)
		slices.Sort(imports)
		r.NPM = &npmRequest{Imports: imports, Code: p.Code}
	}
	r.Limits = limits{HostCalls: lim.MaxHostCalls, ValueBytes: lim.MaxValueBytes, SourceBytes: lim.MaxSourceBytes, Files: lim.MaxFiles, LogLines: lim.MaxLogLines}
	r.Now, r.Rand, r.Run = env.Now != nil, env.Rand != nil, env.Run != nil
	r.Modules, r.JS = map[string][]string{}, map[string]map[string]string{}
	for name, m := range env.Modules {
		r.Modules[name] = []string{}
		for fn, f := range m {
			if f.JS == "" {
				r.Modules[name] = append(r.Modules[name], fn)
				continue
			}
			if r.JS[name] == nil {
				r.JS[name] = map[string]string{}
			}
			r.JS[name][fn] = f.JS
		}
		slices.Sort(r.Modules[name])
	}
	if r.Op != opCall && r.Op != opTest {
		if k, ok := keyOf(r); ok {
			if m, ok := h.answers.get(k); ok {
				return m, nil
			}
			defer func() {
				if err == nil {
					h.answers.put(k, out)
				}
			}()
		}
	}
	c, err := h.starter.Start(ctx)
	switch {
	case err == nil:
	case ctx.Err() != nil:
		return message{}, scripthost.ErrTimeout
	case errors.Is(err, scripthost.ErrUnavailable):
		return message{}, err
	default:
		return message{}, scripthost.ErrUnavailable
	}
	defer func() { _ = c.Close() }()
	ctx, cancel := context.WithTimeout(ctx, lim.Timeout)
	defer cancel()
	defer context.AfterFunc(ctx, func() { _ = c.Close() })()
	defer func() {
		if recover() != nil {
			err = scripthost.ErrPanic
		}
	}()
	return (&session{env: env, lim: lim, op: r.Op, mutates: mutates}).talk(ctx, c, r)
}

// layoutOf tells a widget module by its files, for the operations that get no Env.
func layoutOf(files scripthost.Files) string {
	_, skill := files["index.ts"]
	if _, module := files[scripthost.ModuleEntry]; module && !skill {
		return scripthost.LayoutModule
	}
	return ""
}

func (h *Host) check(ctx context.Context) (func(), error) {
	select {
	case h.checks <- struct{}{}:
		return func() { <-h.checks }, nil
	case <-ctx.Done():
		return nil, scripthost.ErrTimeout
	}
}

func sortedUnique(in []string) []string {
	out := append([]string{}, in...)
	slices.Sort(out)
	return slices.Compact(out)
}

func (h *Host) Describe(ctx context.Context, files scripthost.Files, entry string, env scripthost.Env) (scripthost.Description, error) {
	release, err := h.check(ctx)
	if err != nil {
		return scripthost.Description{}, err
	}
	defer release()
	env.Now, env.Rand, env.Log, env.Step, env.Run = nil, nil, nil, nil, nil
	m, err := h.run(ctx, files, env, false, request{Op: opDescribe, Entry: entry})
	if err != nil {
		return scripthost.Description{}, err
	}
	out := scripthost.Description{Meta: m.Meta, Functions: m.Functions, Databases: m.Databases, Settings: m.Settings}
	if len(out.Meta) == 0 || string(out.Meta) == "null" {
		out.Meta = json.RawMessage("{}")
	}
	for i, f := range out.Functions {
		out.Functions[i].Needs, out.Functions[i].Risk = sortedUnique(f.Needs), sortedUnique(f.Risk)
	}
	slices.SortFunc(out.Functions, func(a, b scripthost.FnSpec) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

func (h *Host) Call(ctx context.Context, files scripthost.Files, entry, fn string, params json.RawMessage, mutates bool, env scripthost.Env) (json.RawMessage, error) {
	m, err := h.run(ctx, files, env, mutates, request{Op: opCall, Entry: entry, Fn: fn, Params: string(params)})
	if err != nil {
		return nil, err
	}
	if len(m.Value) > env.Limits.WithDefaults().MaxValueBytes {
		return nil, fmt.Errorf("%w: value too large", scripthost.ErrTooLarge)
	}
	return bytes.Clone(orNull(m.Value)), nil
}

func (h *Host) Test(ctx context.Context, files scripthost.Files, testFile string, env scripthost.Env) ([]scripthost.TestOutcome, error) {
	release, err := h.check(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	m, err := h.run(ctx, files, env, true, request{Op: opTest, Entry: testFile})
	if err != nil {
		return nil, err
	}
	got := m.Outcomes[:min(len(m.Outcomes), maxTests)]
	out := make([]scripthost.TestOutcome, len(got))
	for i, o := range got {
		out[i] = scripthost.TestOutcome{Name: clip(o.Name, maxLabel), OK: o.OK, Millis: o.Millis, Error: o.words()}
	}
	return out, nil
}

func (h *Host) static(ctx context.Context, files scripthost.Files, limit time.Duration, r request) (message, error) {
	release, err := h.check(ctx)
	if err != nil {
		return message{}, err
	}
	defer release()
	return h.run(ctx, files, scripthost.Env{Limits: scripthost.Limits{Timeout: limit}, Layout: layoutOf(files)}, false, r)
}

// Lint checks all files in one session. When a file ends it, each file gets a session of its own.
func (h *Host) Lint(ctx context.Context, files scripthost.Files) []scripthost.Problem {
	start := time.Now()
	m, err := h.static(ctx, files, MaxLintFile, request{Op: opLint})
	if err == nil {
		return scripthost.SortProblems(cleanProblems(m.Problems))
	}
	var out []scripthost.Problem
	for _, name := range lintable(files) {
		if ctx.Err() != nil {
			break
		}
		if errors.Is(err, scripthost.ErrUnavailable) || time.Since(start) > MaxLint-MaxLintFile {
			out = append(out, unchecked(name, true, err))
			break
		}
		m, err = h.static(ctx, scripthost.Files{name: files[name]}, MaxLintFile, request{Op: opLint})
		if err != nil {
			out = append(out, unchecked(name, false, err))
			continue
		}
		out = append(out, cleanProblems(m.Problems)...)
	}
	return scripthost.SortProblems(out)
}

func unchecked(name string, rest bool, err error) scripthost.Problem {
	msg := "This file could not be checked"
	switch {
	case errors.Is(err, scripthost.ErrUnavailable):
		msg = scripthost.ProblemMessage("The files were not checked: " + strings.TrimPrefix(err.Error(), "scripthost: "))
	case rest:
		msg = "Checking took too long; this file and the ones after it were not checked"
	case errors.Is(err, scripthost.ErrTimeout):
		msg = "Checking this file took too long"
	case errors.Is(err, scripthost.ErrTooLarge):
		msg = "This file is nested too deeply or needs too much memory to check"
	}
	return scripthost.Problem{File: name, Line: 1, Column: 1, Severity: scripthost.SeverityError, Message: msg}
}

func lintable(files scripthost.Files) []string {
	var names []string
	for n, src := range files {
		if scripthost.Lintable(n, src) {
			names = append(names, n)
		}
	}
	slices.Sort(names)
	return names
}

func (h *Host) Checks(ctx context.Context, files scripthost.Files) ([]scripthost.Check, error) {
	m, err := h.static(ctx, files, MaxLint, request{Op: opChecks})
	if err != nil {
		return nil, err
	}
	if len(m.Checks) > scripthost.MaxChecks {
		return nil, scripthost.ErrTooLarge
	}
	return append([]scripthost.Check{}, m.Checks...), nil
}

func (h *Host) Analyze(ctx context.Context, files scripthost.Files, spec scripthost.LintSpec) ([]scripthost.Problem, error) {
	m, err := h.static(ctx, files, MaxLint, request{Op: opAnalyze, Spec: &spec})
	if err != nil {
		return nil, err
	}
	return scripthost.SortProblems(cleanProblems(m.Problems)), nil
}
