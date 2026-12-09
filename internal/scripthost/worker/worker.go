package worker

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/scripthost"
)

const (
	MaxChecks   = 4
	MaxLint     = 15 * time.Second
	MaxLintFile = 5 * time.Second

	grace       = time.Second
	stderrBytes = 4 << 10
)

type Options struct {
	Command []string
	Env     []string
}

type Host struct {
	o      Options
	checks chan struct{}
}

var _ scripthost.Engine = (*Host)(nil)

func New(o Options) *Host { return &Host{o: o, checks: make(chan struct{}, MaxChecks)} }

type headWriter struct{ b []byte }

func (w *headWriter) Write(p []byte) (int, error) {
	w.b = append(w.b, p[:min(len(p), stderrBytes-len(w.b))]...)
	return len(p), nil
}

type process struct {
	cmd    *exec.Cmd
	in     io.WriteCloser
	out    *bufio.Reader
	stderr *headWriter
	cancel context.CancelFunc
	ended  bool
}

func (h *Host) start(ctx context.Context) (*process, error) {
	if len(h.o.Command) == 0 {
		return nil, fmt.Errorf("%w: no worker", scripthost.ErrPanic)
	}
	ctx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(ctx, h.o.Command[0], h.o.Command[1:]...)
	cmd.Env = append([]string{}, h.o.Env...)
	cmd.Dir = "/"
	cmd.WaitDelay = grace
	p := &process{cmd: cmd, stderr: &headWriter{}, cancel: cancel}
	cmd.Stderr = p.stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return nil, fmt.Errorf("%w: worker", scripthost.ErrPanic)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return nil, fmt.Errorf("%w: worker", scripthost.ErrPanic)
	}
	p.in, p.out = in, bufio.NewReader(out)
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, fmt.Errorf("%w: worker", scripthost.ErrPanic)
	}
	return p, nil
}

func (p *process) stop() {
	if !p.ended {
		p.ended = true
		p.cancel()
		_ = p.cmd.Wait()
	}
}

func (p *process) died() error {
	p.ended = true
	_ = p.in.Close()
	werr := p.cmd.Wait()
	p.cancel()
	if _, ok := errors.AsType[*exec.ExitError](werr); ok {
		switch head := string(p.stderr.b); {
		case strings.Contains(head, "stack overflow"), strings.Contains(head, "goroutine stack exceeds"):
			return fmt.Errorf("%w: nested too deeply", scripthost.ErrTooLarge)
		case strings.Contains(head, errMemory.Error()), strings.Contains(head, "out of memory"), p.cmd.ProcessState.ExitCode() < 0:
			return fmt.Errorf("%w: memory", scripthost.ErrTooLarge)
		}
	}
	return scripthost.ErrPanic
}

type session struct {
	env  scripthost.Env
	lim  scripthost.Limits
	errs []error
}

func (s *session) hostCall(ctx context.Context, m fromWorker) fromParent {
	fail := s.failed
	f, ok := s.env.Modules[m.Module][m.Fn]
	if !ok {
		return fail(fmt.Errorf("%w: host function", scripthost.ErrNotFound))
	}
	args := make([]any, len(m.Args))
	for i, a := range m.Args {
		if json.Unmarshal(a, &args[i]) != nil {
			return fail(fmt.Errorf("%w: argument", scripthost.ErrScript))
		}
	}
	v, err := f.Call(ctx, args)
	if err != nil {
		return fail(err)
	}
	b, err := json.Marshal(v)
	if err != nil {
		return fail(fmt.Errorf("%w: host result", scripthost.ErrScript))
	}
	if len(b) > s.lim.MaxValueBytes {
		return fail(fmt.Errorf("%w: host result too large", scripthost.ErrTooLarge))
	}
	return fromParent{Value: b}
}

func (s *session) failed(err error) fromParent {
	s.errs = append(s.errs, err)
	w := encodeError(err)
	w.Host, w.Compile = len(s.errs), nil
	return fromParent{Err: w}
}

func (s *session) run(ctx context.Context, m fromWorker) fromParent {
	r := s.env.Run
	switch {
	case r == nil:
		return s.failed(fmt.Errorf("%w: no run", scripthost.ErrScript))
	case m.Kind == kindCheck && r.Checkpoint != nil && m.Checkpoint != nil:
		v, err := r.Checkpoint(ctx, *m.Checkpoint)
		if ce, ok := errors.AsType[*scripthost.CheckpointError](err); ok && ce.File == "" {
			ce.File, ce.Line = m.Checkpoint.File, m.Checkpoint.Line
		}
		if err != nil {
			return s.failed(err)
		}
		return fromParent{Value: v}
	case m.Kind == kindBegin && r.Begin != nil:
		v, skip, err := r.Begin(ctx, m.Label)
		if err != nil {
			return s.failed(err)
		}
		return fromParent{Value: v, Skip: skip}
	}
	return fromParent{}
}

func (s *session) answer(ctx context.Context, m fromWorker) (fromParent, bool) {
	switch m.Kind {
	case kindHost:
		return s.hostCall(ctx, m), true
	case kindCheck, kindBegin:
		return s.run(ctx, m), true
	case kindEnd:
		if s.env.Run != nil && s.env.Run.End != nil {
			s.env.Run.End(ctx, m.Label, m.Value, m.Failed)
		}
	case kindNow:
		if s.env.Now != nil {
			return fromParent{Nanos: s.env.Now().UnixNano()}, true
		}
		return fromParent{}, true
	case kindRand:
		if s.env.Rand != nil {
			return fromParent{Number: s.env.Rand()}, true
		}
		return fromParent{}, true
	case kindLog:
		if s.env.Log != nil {
			s.env.Log(m.Line)
		}
	case kindStep:
		if s.env.Step != nil {
			s.env.Step(m.Label)
		}
	}
	return fromParent{}, false
}

func (s *session) talk(ctx context.Context, p *process, r *request) (fromWorker, error) {
	lost := func() error {
		err := p.died()
		if ctx.Err() != nil {
			return scripthost.ErrTimeout
		}
		return err
	}
	if err := writeFrame(p.in, fromParent{Request: r}); err != nil {
		if errors.Is(err, scripthost.ErrTooLarge) {
			return fromWorker{}, fmt.Errorf("%w: files", scripthost.ErrTooLarge)
		}
		return fromWorker{}, lost()
	}
	for {
		var m fromWorker
		if err := readFrame(p.out, &m); err != nil {
			return fromWorker{}, lost()
		}
		if m.Kind == kindDone {
			return m, s.resolve(m.Err)
		}
		reply, wanted := s.answer(ctx, m)
		if !wanted {
			continue
		}
		if (m.Kind == kindHost || m.Kind == kindCheck || m.Kind == kindBegin) && ctx.Err() != nil {
			return fromWorker{}, scripthost.ErrTimeout
		}
		if err := writeFrame(p.in, reply); err != nil {
			return fromWorker{}, lost()
		}
	}
}

func (s *session) resolve(w *wireError) error {
	if w != nil && w.Host > 0 && w.Host <= len(s.errs) {
		return s.errs[w.Host-1]
	}
	return decodeError(w)
}

func (h *Host) run(ctx context.Context, files scripthost.Files, env scripthost.Env, r request) (out fromWorker, err error) {
	lim := env.Limits.WithDefaults()
	r.Files, r.Limits, r.Granted, r.Modules = encodeFiles(files), lim, env.Granted, map[string]map[string]hostFunc{}
	r.Now, r.Rand, r.Log, r.Step, r.Run = env.Now != nil, env.Rand != nil, env.Log != nil, env.Step != nil, env.Run != nil
	for name, m := range env.Modules {
		r.Modules[name] = make(map[string]hostFunc, len(m))
		for fn, f := range m {
			r.Modules[name][fn] = hostFunc{Need: f.Need, Mutates: f.Mutates, JS: f.JS}
		}
	}
	soft, cancelSoft := context.WithTimeout(ctx, lim.Timeout)
	defer cancelSoft()
	hard, cancelHard := context.WithTimeout(ctx, lim.Timeout+grace)
	defer cancelHard()
	p, err := h.start(hard)
	if err != nil {
		if ctx.Err() != nil {
			return fromWorker{}, scripthost.ErrTimeout
		}
		return fromWorker{}, err
	}
	defer p.stop()
	defer func() {
		if recover() != nil {
			err = scripthost.ErrPanic
		}
	}()
	s := &session{env: env, lim: lim}
	return s.talk(soft, p, &r)
}

func encodeFiles(files scripthost.Files) map[string][]byte {
	out := make(map[string][]byte, len(files))
	for name, src := range files {
		out[name] = []byte(src)
	}
	return out
}

func (h *Host) check(ctx context.Context) (func(), error) {
	select {
	case h.checks <- struct{}{}:
		return func() { <-h.checks }, nil
	case <-ctx.Done():
		return nil, scripthost.ErrTimeout
	}
}

func (h *Host) Describe(ctx context.Context, files scripthost.Files, entry string, env scripthost.Env) (scripthost.Description, error) {
	release, err := h.check(ctx)
	if err != nil {
		return scripthost.Description{}, err
	}
	defer release()
	env.Now, env.Rand, env.Log, env.Step, env.Run = nil, nil, nil, nil, nil
	out, err := h.run(ctx, files, env, request{Op: opDescribe, Entry: entry})
	if err != nil {
		return scripthost.Description{}, err
	}
	if out.Description == nil {
		return scripthost.Description{}, scripthost.ErrPanic
	}
	return *out.Description, nil
}

func (h *Host) Call(ctx context.Context, files scripthost.Files, entry, fn string, params json.RawMessage, mutates bool, env scripthost.Env) (json.RawMessage, error) {
	out, err := h.run(ctx, files, env, request{Op: opCall, Entry: entry, Fn: fn, Params: params, Mutates: mutates})
	if err != nil {
		return nil, err
	}
	if len(out.Value) == 0 {
		return json.RawMessage("null"), nil
	}
	return bytes.Clone(out.Value), nil
}

func (h *Host) Test(ctx context.Context, files scripthost.Files, testFile string, env scripthost.Env) ([]scripthost.TestOutcome, error) {
	release, err := h.check(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	out, err := h.run(ctx, files, env, request{Op: opTest, Entry: testFile})
	return out.Outcomes, err
}

func (h *Host) Lint(ctx context.Context, files scripthost.Files) []scripthost.Problem {
	release, err := h.check(ctx)
	if err != nil {
		return nil
	}
	defer release()
	ctx, cancel := context.WithTimeout(ctx, MaxLint)
	defer cancel()
	var out []scripthost.Problem
	var p *process
	defer func() {
		if p != nil {
			p.stop()
		}
	}()
	for _, name := range slices.Sorted(maps.Keys(files)) {
		if len(out) >= scripthost.MaxProblems {
			break
		}
		if !scripthost.Lintable(name, files[name]) {
			continue
		}
		if p == nil || p.ended {
			if p, err = h.start(ctx); err != nil {
				p = nil
				out = append(out, unchecked(name, ctx.Err(), err))
				break
			}
		}
		found, err := h.lintFile(ctx, p, name, files[name])
		if err != nil {
			p.stop()
			out = append(out, unchecked(name, ctx.Err(), err))
			if ctx.Err() != nil {
				break
			}
			continue
		}
		out = append(out, found...)
	}
	return scripthost.SortProblems(out)
}

func (h *Host) Checks(ctx context.Context, files scripthost.Files) ([]scripthost.Check, error) {
	release, err := h.check(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	out, err := h.run(ctx, files, scripthost.Env{Limits: scripthost.Limits{Timeout: MaxLint}}, request{Op: opChecks})
	if err != nil {
		return nil, err
	}
	if out.Checks == nil {
		out.Checks = []scripthost.Check{}
	}
	return out.Checks, nil
}

func (h *Host) Analyze(ctx context.Context, files scripthost.Files, spec scripthost.LintSpec) ([]scripthost.Problem, error) {
	release, err := h.check(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	out, err := h.run(ctx, files, scripthost.Env{Limits: scripthost.Limits{Timeout: MaxLint}}, request{Op: opAnalyze, Spec: &spec})
	if err != nil {
		return nil, err
	}
	if out.Problems == nil {
		out.Problems = []scripthost.Problem{}
	}
	return out.Problems, nil
}

func (h *Host) lintFile(ctx context.Context, p *process, name, src string) ([]scripthost.Problem, error) {
	ctx, cancel := context.WithTimeout(ctx, MaxLintFile)
	defer cancel()
	defer context.AfterFunc(ctx, p.cancel)()
	out, err := (&session{}).talk(ctx, p, &request{Op: opLint, Files: map[string][]byte{name: []byte(src)}})
	return out.Problems, err
}

func unchecked(name string, total, err error) scripthost.Problem {
	msg := "This file could not be checked"
	switch {
	case total != nil:
		msg = "Checking took too long; this file and the ones after it were not checked"
	case errors.Is(err, scripthost.ErrTimeout):
		msg = "Checking this file took too long"
	case errors.Is(err, scripthost.ErrTooLarge):
		msg = "This file is nested too deeply or needs too much memory to check"
	}
	return scripthost.Problem{File: name, Line: 1, Column: 1, Severity: scripthost.SeverityError, Message: msg}
}
