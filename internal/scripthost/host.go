package scripthost

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/dop251/goja"
)

var (
	ErrCompile    = errors.New("scripthost: compile error")
	ErrTimeout    = errors.New("scripthost: time limit reached")
	ErrCapability = errors.New("scripthost: capability not granted")
	ErrNotFound   = errors.New("scripthost: not found")
	ErrScript     = errors.New("scripthost: script error")
	ErrTooLarge   = errors.New("scripthost: limit exceeded")
	ErrPanic      = errors.New("scripthost: internal failure")
	ErrPending    = errors.New("scripthost: promise never settled")
	ErrBadPath    = errors.New("scripthost: bad module path")
	ErrDescribe   = errors.New("scripthost: host call during describe")
	ErrMutates    = errors.New("scripthost: mutating call from a function not marked mutates")
	// ErrUnavailable says nothing about the script: the runtime is starting, gone or cannot be reached, and the same call may work later.
	ErrUnavailable = errors.New("scripthost: scripts cannot run now")
)

type Limits struct {
	Timeout        time.Duration
	MaxHostCalls   int
	MaxValueBytes  int
	MaxSourceBytes int
	MaxFiles       int
	MaxLogLines    int
	MaxCallStack   int
}

func DefaultLimits() Limits {
	return Limits{
		Timeout:        30 * time.Second,
		MaxHostCalls:   10000,
		MaxValueBytes:  4 << 20,
		MaxSourceBytes: 512 << 10,
		MaxFiles:       256,
		MaxLogLines:    500,
		MaxCallStack:   512,
	}
}

func (l Limits) WithDefaults() Limits {
	d := DefaultLimits()
	if l.Timeout <= 0 {
		l.Timeout = d.Timeout
	}
	if l.MaxHostCalls <= 0 {
		l.MaxHostCalls = d.MaxHostCalls
	}
	if l.MaxValueBytes <= 0 {
		l.MaxValueBytes = d.MaxValueBytes
	}
	if l.MaxSourceBytes <= 0 {
		l.MaxSourceBytes = d.MaxSourceBytes
	}
	if l.MaxFiles <= 0 {
		l.MaxFiles = d.MaxFiles
	}
	if l.MaxLogLines <= 0 {
		l.MaxLogLines = d.MaxLogLines
	}
	if l.MaxCallStack <= 0 {
		l.MaxCallStack = d.MaxCallStack
	}
	return l
}

type Func struct {
	Need    string
	Mutates bool
	Call    func(ctx context.Context, args []any) (any, error)
	// JS, when set, is a trusted JavaScript function expression run inside the script
	// instead of a host call, with this bound to the module, so it can compose the
	// module's host functions (and take callbacks, which cannot cross the boundary).
	JS string
}

type Module map[string]Func

type Line struct {
	Level string `json:"level"`
	Text  string `json:"text"`
}

type Env struct {
	Modules map[string]Module
	Granted []string
	Now     func() time.Time
	Rand    func() float64
	Limits  Limits
	Log     func(Line)
	Step    func(label string)
	Run     *Run
}

func (e Env) granted(need string) bool {
	if need == "" {
		return true
	}
	for _, g := range e.Granted {
		if g == need || g == "*" {
			return true
		}
		if strings.HasSuffix(g, ":*") && strings.HasPrefix(need, strings.TrimSuffix(g, "*")) {
			return true
		}
	}
	return false
}

type Files map[string]string

type Engine interface {
	Describe(ctx context.Context, files Files, entry string, env Env) (Description, error)
	Call(ctx context.Context, files Files, entry, fn string, params json.RawMessage, mutates bool, env Env) (json.RawMessage, error)
	Test(ctx context.Context, files Files, testFile string, env Env) ([]TestOutcome, error)
	Lint(ctx context.Context, files Files) []Problem
	Checks(ctx context.Context, files Files) ([]Check, error)
	Analyze(ctx context.Context, files Files, spec LintSpec) ([]Problem, error)
}

type Host struct {
	compiler *Compiler
	heap     *HeapGuard
}

func New(c *Compiler, heap *HeapGuard) *Host {
	if c == nil {
		c = NewCompiler(0)
	}
	return &Host{compiler: c, heap: heap}
}

func CleanPath(p string) (string, error) {
	if p == "" || len(p) > 200 || strings.ContainsAny(p, "\\\x00:") || strings.HasPrefix(p, "/") {
		return "", ErrBadPath
	}
	c := path.Clean(p)
	if c == "." || c == ".." || strings.HasPrefix(c, "../") {
		return "", ErrBadPath
	}
	for seg := range strings.SplitSeq(c, "/") {
		if strings.HasPrefix(seg, ".") {
			return "", ErrBadPath
		}
	}
	return c, nil
}

func (h *Host) checkFiles(files Files, lim Limits) error {
	if len(files) > lim.MaxFiles {
		return fmt.Errorf("%w: too many files", ErrTooLarge)
	}
	for name, src := range files {
		if _, err := CleanPath(name); err != nil {
			return err
		}
		if len(src) > lim.MaxSourceBytes {
			return fmt.Errorf("%w: file too large", ErrTooLarge)
		}
	}
	return nil
}

type FnSpec struct {
	Name    string          `json:"name"`
	Why     string          `json:"why"`
	Params  json.RawMessage `json:"params,omitempty"`
	Returns json.RawMessage `json:"returns,omitempty"`
	Needs   []string        `json:"needs"`
	Mutates bool            `json:"mutates"`
	Risk    []string        `json:"risk"`
	Timeout int             `json:"timeoutMs,omitempty"`
}

type Description struct {
	Meta      json.RawMessage `json:"meta"`
	Functions []FnSpec        `json:"functions"`
}

type TestOutcome struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Error  string `json:"error,omitempty"`
	Millis int64  `json:"millis"`
}

func (h *Host) Describe(ctx context.Context, files Files, entry string, env Env) (Description, error) {
	var out Description
	env.Now, env.Rand, env.Granted, env.Log, env.Step, env.Run = frozen, zeroRand, nil, nil, nil, nil
	err := h.session(ctx, files, env, func(s *session) error {
		s.describe = true
		exp, err := s.require(entry, "")
		if err != nil {
			return err
		}
		raw, err := s.callPrelude("describe", exp)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(raw, &out); err != nil {
			return fmt.Errorf("%w: describe output", ErrScript)
		}
		return nil
	})
	if err != nil {
		return Description{}, err
	}
	if len(out.Meta) == 0 || string(out.Meta) == "null" {
		out.Meta = json.RawMessage("{}")
	}
	for i := range out.Functions {
		out.Functions[i].Needs = sortedUnique(out.Functions[i].Needs)
		out.Functions[i].Risk = sortedUnique(out.Functions[i].Risk)
	}
	slices.SortFunc(out.Functions, func(a, b FnSpec) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

func sortedUnique(in []string) []string {
	out := slices.Clone(in)
	if out == nil {
		out = []string{}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func (h *Host) Call(ctx context.Context, files Files, entry, fn string, params json.RawMessage, mutates bool, env Env) (json.RawMessage, error) {
	var out json.RawMessage
	err := h.session(ctx, files, env, func(s *session) error {
		s.mutates = mutates
		exp, err := s.require(entry, "")
		if err != nil {
			return err
		}
		if len(params) == 0 {
			params = json.RawMessage("{}")
		}
		raw, err := s.callPrelude("invoke", exp, s.vm.ToValue(fn), s.vm.ToValue(string(params)))
		if err != nil {
			return err
		}
		out = raw
		return nil
	})
	return out, err
}

func (h *Host) Test(ctx context.Context, files Files, testFile string, env Env) ([]TestOutcome, error) {
	var out []TestOutcome
	err := h.session(ctx, files, env, func(s *session) error {
		s.mutates = true
		if _, err := s.require(testFile, ""); err != nil {
			return err
		}
		names, err := s.callPrelude("testNames")
		if err != nil {
			return err
		}
		var list []string
		if err := json.Unmarshal(names, &list); err != nil {
			return fmt.Errorf("%w: test list", ErrScript)
		}
		for i, name := range list {
			if i >= 500 {
				break
			}
			start := s.env.Now()
			_, terr := s.callPrelude("runTest", s.vm.ToValue(i))
			r := TestOutcome{Name: truncate(name, 200), OK: terr == nil, Millis: s.env.Now().Sub(start).Milliseconds()}
			if terr != nil {
				if errors.Is(terr, ErrTimeout) || errors.Is(terr, ErrPanic) {
					return terr
				}
				r.Error = truncate(terr.Error(), 2000)
			}
			out = append(out, r)
		}
		return nil
	})
	return out, err
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

func frozen() time.Time { return time.Unix(0, 0).UTC() }

func zeroRand() float64 { return 0 }

func (h *Host) session(ctx context.Context, files Files, env Env, body func(*session) error) (err error) {
	env.Limits = env.Limits.WithDefaults()
	if env.Now == nil {
		env.Now = frozen
	}
	if env.Rand == nil {
		env.Rand = zeroRand
	}
	if err := h.checkFiles(files, env.Limits); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, env.Limits.Timeout)
	defer cancel()
	vm := goja.New()
	vm.SetMaxCallStackSize(env.Limits.MaxCallStack)
	vm.SetTimeSource(env.Now)
	vm.SetRandSource(env.Rand)
	vm.SetFieldNameMapper(goja.TagFieldNameMapper("json", true))
	stop := context.AfterFunc(ctx, func() { vm.Interrupt(ErrTimeout) })
	defer stop()
	if h.heap != nil {
		release := h.heap.watch(vm)
		defer release()
	}
	s := &session{host: h, vm: vm, ctx: ctx, env: env, files: files, cache: map[string]*goja.Object{}}
	defer func() {
		if r := recover(); r != nil {
			err = ErrPanic
		}
	}()
	if err := s.init(); err != nil {
		return err
	}
	return body(s)
}
