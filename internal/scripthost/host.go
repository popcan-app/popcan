package scripthost

import (
	"context"
	"encoding/json"
	"errors"
	"path"
	"strings"
	"time"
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
}

func DefaultLimits() Limits {
	return Limits{
		Timeout:        30 * time.Second,
		MaxHostCalls:   10000,
		MaxValueBytes:  4 << 20,
		MaxSourceBytes: 512 << 10,
		MaxFiles:       256,
		MaxLogLines:    500,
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
	return l
}

type Func struct {
	Need    string
	Mutates bool
	// Changes, when set, says by its arguments that a call mutates although others of the function do not.
	Changes func(args []any) bool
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
	// Slug names whose files these are, so the runner can write refs and page links; Layout is LayoutModule for a widget module.
	Slug   string
	Layout string
	// Packages are a widget module's vetted npm packages, when it has any (internal/npmget).
	Packages *Packages
}

// Packages are the names a module's lock lets its code import and the bundle made of them.
type Packages struct {
	Imports []string
	Code    string
}

const (
	LayoutModule = "module"
	// ModuleEntry is the entry of a widget module; a skill's is index.ts.
	ModuleEntry = "index.tsx"
)

// Granted reports whether the grants cover need: the need itself, "*", or a wildcard like "apps:*".
func Granted(granted []string, need string) bool {
	if need == "" {
		return true
	}
	for _, g := range granted {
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

type FnSpec struct {
	Name    string          `json:"name"`
	Why     string          `json:"why"`
	Params  json.RawMessage `json:"params,omitempty"`
	Returns json.RawMessage `json:"returns,omitempty"`
	Needs   []string        `json:"needs"`
	Mutates bool            `json:"mutates"`
	Risk    []string        `json:"risk"`
	Timeout int             `json:"timeoutMs,omitempty"`
	View    *ViewSpec       `json:"view,omitempty" doc:"Set when the function draws a widget or a page or fills the Wallet from its database; Popcan calls it itself"`
	Source  *SourceSpec     `json:"source,omitempty" doc:"Set when the function loads data for a widget module's views; Popcan runs it on its schedule"`
	Action  *ActionSpec     `json:"action,omitempty" doc:"Set when the function is an action of a widget module, run by a tap"`
	Tool    bool            `json:"tool,omitempty" doc:"Set when the function is a tool of a service, for programs to call over MCP"`
}

// SourceSpec makes a function a source: the server runs it every so often and keeps what it answers for the views.
type SourceSpec struct {
	Every   string   `json:"every" doc:"10m, 15m, 30m, hourly, 2h, 6h, daily or weekly"`
	Minutes int      `json:"minutes"`
	Around  string   `json:"around,omitempty" doc:"HH:MM, with daily or weekly"`
	Window  string   `json:"window,omitempty" enum:",service"`
	Retry   string   `json:"retry" enum:"transient,none"`
	Hosts   []string `json:"hosts" doc:"The hosts it may reach, a part of meta.hosts"`
}

// ActionSpec makes a function an action of a widget module.
type ActionSpec struct {
	Pays  bool     `json:"pays"`
	Hosts []string `json:"hosts" doc:"The hosts it may reach, a part of meta.hosts"`
}

const (
	ViewWidget = "widget"
	ViewWallet = "wallet"
	ViewPage   = "page"
)

// ViewSpec makes a function a view: the server calls it after its data or code changed and keeps what it answers.
type ViewSpec struct {
	Kind    string          `json:"kind" enum:"widget,wallet,page"`
	Sizes   []string        `json:"sizes"`
	ID      string          `json:"id,omitempty"`
	Clock   int             `json:"clock,omitempty" doc:"Given the time and drawn again every so many minutes"`
	Weather bool            `json:"weather,omitempty" doc:"Given the weather and drawn again when it changes"`
	TTL     int             `json:"ttl,omitempty" doc:"Drawn again after so many minutes at the latest"`
	Config  json.RawMessage `json:"config,omitempty" doc:"The settings of the view with their defaults"`
	Name    string          `json:"name,omitempty" doc:"For a page: the name links open it by, when it is not the function's"`
	// Params are what a page may be opened with; links that carry others are refused.
	Params PageParams `json:"params,omitempty" doc:"For a page: the params links may carry, each \"text\" or a list of values"`
}

// Database is what defineDatabase declares: the file, its migrations in order and the columns the code expects.
type Database struct {
	File       string                       `json:"file"`
	Migrations []string                     `json:"migrations"`
	Tables     map[string]map[string]string `json:"tables"`
}

type Description struct {
	Meta      json.RawMessage `json:"meta"`
	Functions []FnSpec        `json:"functions"`
	Databases []Database      `json:"databases"`
	Settings  []Setting       `json:"settings"`
}

// Setting is what defineSettings names: something the owner can set. The server keeps the value.
type Setting struct {
	Name    string `json:"name"`
	Label   string `json:"label"`
	Kind    string `json:"kind"`
	Default any    `json:"default"`
	Needed  bool   `json:"needed,omitempty"`
}

type TestOutcome struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Error  string `json:"error,omitempty"`
	Millis int64  `json:"millis"`
}

type CompileError struct {
	File     string
	Messages []string
	Problems []Problem
}

func (e *CompileError) Error() string {
	return "scripthost: compile " + e.File + ": " + strings.Join(e.Messages, "; ")
}

func (e *CompileError) Unwrap() error { return ErrCompile }

// ImportHint tells an author what an import may name.
const ImportHint = `the SDK module is "popcan" (import { fn, s, devices } from "popcan") and the skill's own files are imported with ./ or ../`
