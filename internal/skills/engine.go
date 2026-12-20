package skills

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/workspace"
)

// srcDir stands for the skill's folder, two levels deep like the real one, in what a runner gets.
const srcDir = "skill/src/"

// laidOut is the files as a runner may load them. A skill that loads nothing of shared/ is given as
// it is; another one at srcDir beside shared/, so ../../shared/x resolves. Files a run never loads
// (.agents/) stay behind. back undoes the layout in a file name or a text.
func laidOut(files scripthost.Files) (out scripthost.Files, at func(string) string, back func(string) string) {
	same := func(s string) string { return s }
	out = scripthost.Files{}
	_, shared := splitShared(files)
	for p, src := range files {
		rest, isShared := strings.CutPrefix(p, workspace.SharedUp)
		switch {
		case strings.HasPrefix(p, workspace.Agents+"/"):
		case len(shared) == 0:
			out[p] = src
		case isShared:
			out[workspace.Shared+"/"+rest] = src
		default:
			out[srcDir+p] = src
		}
	}
	if len(shared) == 0 {
		return out, same, same
	}
	names := make([]string, 0, 2*len(shared))
	for p := range shared {
		names = append(names, workspace.Shared+"/"+strings.TrimPrefix(p, workspace.SharedUp), p)
	}
	return out, func(p string) string { return srcDir + p }, func(s string) string {
		if rest, ok := strings.CutPrefix(s, srcDir); ok && !strings.Contains(rest, srcDir) {
			return rest
		}
		if i := slices.Index(names, s); i >= 0 && i%2 == 0 {
			return names[i+1]
		}
		return strings.ReplaceAll(s, srcDir, "")
	}
}

// placedError is an error of a runner with the file names its author knows.
type placedError struct {
	error
	text string
}

func (e placedError) Error() string { return e.text }

func (e placedError) Unwrap() error { return e.error }

func placed(err error, back func(string) string) error {
	if err == nil {
		return nil
	}
	if ce, ok := errors.AsType[*scripthost.CompileError](err); ok {
		c := *ce
		c.File, c.Problems = back(c.File), placedProblems(c.Problems, back)
		c.Messages = slices.Clone(c.Messages)
		for i, m := range c.Messages {
			c.Messages[i] = back(m)
		}
		return &c
	}
	if _, ok := errors.AsType[*scripthost.CheckpointError](err); ok {
		return err
	}
	if text := back(err.Error()); text != err.Error() {
		return placedError{err, text}
	}
	return err
}

func placedProblems(ps []scripthost.Problem, back func(string) string) []scripthost.Problem {
	ps = slices.Clone(ps)
	for i := range ps {
		ps[i].File, ps[i].Message = back(ps[i].File), back(ps[i].Message)
	}
	return ps
}

// engine runs skills that load files of shared/ through an engine that knows one folder, and gives widget
// modules their packages.
type engine struct {
	scripthost.Engine
	pkgs Packages
}

// isModule tells the files of a widget module, whose entry is index.tsx, from a skill's.
func isModule(files scripthost.Files) bool {
	_, skill := files[workspace.Entry]
	_, module := files[workspace.WidgetEntry]
	return module && !skill
}

// start points a call of index.ts at a widget module's index.tsx and lays it out as a module.
func start(files scripthost.Files, entry string, env scripthost.Env) (string, scripthost.Env) {
	if entry == workspace.Entry && isModule(files) {
		entry, env.Layout = workspace.WidgetEntry, scripthost.LayoutModule
	}
	return entry, env
}

func (e engine) env(env scripthost.Env, back func(string) string) scripthost.Env {
	if env.Run != nil && env.Run.Checkpoint != nil {
		run, inner := *env.Run, env.Run.Checkpoint
		run.Checkpoint = func(ctx context.Context, c scripthost.Checkpoint) (json.RawMessage, error) {
			c.File = back(c.File)
			return inner(ctx, c)
		}
		env.Run = &run
	}
	return env
}

func (e engine) Describe(ctx context.Context, files scripthost.Files, entry string, env scripthost.Env) (scripthost.Description, error) {
	entry, env = start(files, entry, env)
	env, needs, err := e.packages(ctx, files, env, false)
	if err != nil {
		return scripthost.Description{}, err
	}
	out, at, back := laidOut(files)
	d, err := e.Engine.Describe(ctx, out, at(entry), env)
	if err == nil && isModule(files) {
		d.Functions = withPackages(d.Functions, needs)
	}
	return d, placed(err, back)
}

func (e engine) Call(ctx context.Context, files scripthost.Files, entry, fn string, params json.RawMessage, mutates bool, env scripthost.Env) (json.RawMessage, error) {
	entry, env = start(files, entry, env)
	env, _, err := e.packages(ctx, files, env, true)
	if err != nil {
		return nil, err
	}
	out, at, back := laidOut(files)
	v, err := e.Engine.Call(ctx, out, at(entry), fn, params, mutates, e.env(env, back))
	return v, placed(err, back)
}

func (e engine) Test(ctx context.Context, files scripthost.Files, testFile string, env scripthost.Env) ([]scripthost.TestOutcome, error) {
	if isModule(files) {
		env.Layout = scripthost.LayoutModule
	}
	env, _, err := e.packages(ctx, files, env, false)
	if err != nil {
		return nil, err
	}
	out, at, back := laidOut(files)
	res, err := e.Engine.Test(ctx, out, at(testFile), e.env(env, back))
	for i := range res {
		res[i].Error = back(res[i].Error)
	}
	return res, placed(err, back)
}

func (e engine) Lint(ctx context.Context, files scripthost.Files) []scripthost.Problem {
	out, _, back := laidOut(files)
	return placedProblems(e.Engine.Lint(ctx, out), back)
}

func (e engine) Checks(ctx context.Context, files scripthost.Files) ([]scripthost.Check, error) {
	out, _, back := laidOut(files)
	cs, err := e.Engine.Checks(ctx, out)
	for i := range cs {
		cs[i].File = back(cs[i].File)
	}
	return cs, placed(err, back)
}

func (e engine) Analyze(ctx context.Context, files scripthost.Files, spec scripthost.LintSpec) ([]scripthost.Problem, error) {
	out, _, back := laidOut(files)
	ps, err := e.Engine.Analyze(ctx, out, spec)
	return placedProblems(ps, back), placed(err, back)
}
