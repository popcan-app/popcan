package skills

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/errtext"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/typecheck"
	"github.com/popcan-app/popcan/internal/workspace"
)

type CodeProblem struct {
	ID       string `json:"id"`
	File     string `json:"file"`
	Line     int    `json:"line"`
	Column   int    `json:"column"`
	Severity string `json:"severity" enum:"error,warning"`
	Message  string `json:"message"`
}

type ProblemsError struct {
	huma.ErrorModel
	Problems []CodeProblem `json:"problems"`
}

func problemText(err error) string {
	return scripthost.ProblemMessage(errtext.Of(err))
}

// entryOf is the file a problem of the whole code is shown at: index.tsx of a widget module, else index.ts.
func entryOf(files scripthost.Files) string {
	if isModule(files) {
		return workspace.WidgetEntry
	}
	return workspace.Entry
}

func numbered(ps []scripthost.Problem) []CodeProblem {
	ps = scripthost.SortProblems(ps)
	out := make([]CodeProblem, 0, len(ps))
	for i, p := range ps {
		out = append(out, CodeProblem{ID: fmt.Sprintf("p%d", i+1), File: p.File, Line: p.Line, Column: p.Column, Severity: p.Severity, Message: p.Message})
	}
	return out
}

func (s *Service) Problems(ctx context.Context, files scripthost.Files, err error) []CodeProblem {
	return numbered(s.problems(ctx, files, err))
}

func (s *Service) problems(ctx context.Context, files scripthost.Files, err error) []scripthost.Problem {
	cerr := CheckFiles(files)
	if he, ok := errors.AsType[*HiddenError](cerr); ok {
		return he.Problems
	}
	if cerr != nil {
		return []scripthost.Problem{{File: entryOf(files), Line: 1, Column: 1, Severity: scripthost.SeverityError, Message: problemText(cerr)}}
	}
	ps := s.host.Lint(ctx, files)
	if err != nil {
		hasError := false
		for _, p := range ps {
			hasError = hasError || p.Severity == scripthost.SeverityError
		}
		ae, apps := errors.AsType[*AppsError](err)
		switch {
		case apps:
			ps = append(ps, ae.Problems...)
		case errors.Is(err, scripthost.ErrCompile) && !hasError:
			ps = append(ps, scripthost.ProblemsOf(err)...)
		case !errors.Is(err, scripthost.ErrCompile):
			ps = append(ps, scripthost.Problem{File: entryOf(files), Line: 1, Column: 1, Severity: scripthost.SeverityError, Message: problemText(err)})
		}
	}
	return ps
}

// CheckProblems describes the files and lists every problem: compile and describe errors, the
// lints and, when the compiler is installed, type errors.
func (s *Service) CheckProblems(ctx context.Context, files scripthost.Files) (Meta, []scripthost.FnSpec, []CodeProblem, error) {
	meta, fns, err := s.Check(ctx, files)
	ps := s.problems(ctx, files, err)
	if err == nil && !slices.ContainsFunc(ps, func(p scripthost.Problem) bool { return p.Severity == scripthost.SeverityError }) {
		ps = append(ps, s.lint(ctx, files, meta, fns)...)
		own, _ := splitShared(files)
		ps = append(ps, styleProblems(own)...)
		ps = append(ps, strayProblems(own)...)
		ps = append(ps, serviceProblems(own, meta)...)
		if s.types.Available() {
			out, _, back := laidOut(files)
			found, terr := s.types.Check(ctx, out)
			found = placedProblems(found, back)
			if terr != nil {
				found = []scripthost.Problem{{File: entryOf(files), Line: 1, Column: 1, Severity: scripthost.SeverityWarning, Message: "The type check did not run: " + problemText(terr)}}
			}
			ps = append(ps, hintImports(found)...)
		}
	}
	return meta, fns, numbered(ps), err
}

// strayProblems warns of imports that leave the skill's folder: a run gets no file they name.
func strayProblems(own scripthost.Files) []scripthost.Problem {
	var out []scripthost.Problem
	for _, st := range workspace.Strays(own, false) {
		out = append(out, scripthost.Problem{File: st.File, Line: st.Line, Column: 1, Severity: scripthost.SeverityWarning, Message: scripthost.ProblemMessage(fmt.Sprintf("%q is outside the skill: a skill loads its own files and those of shared/ (%sname) only", st.Spec, workspace.SharedUp))})
	}
	return out
}

var missingModule = regexp.MustCompile(`^TS2307: Cannot find module '([^'.][^']*)'`)

var missingMember = regexp.MustCompile(`^TS2305: Module '"popcan"' has no exported member '([^']*)'`)

func hintImports(ps []scripthost.Problem) []scripthost.Problem {
	for i, p := range ps {
		if missingModule.MatchString(p.Message) {
			ps[i].Message = scripthost.ProblemMessage(p.Message + " Popcan has no npm packages: " + scripthost.ImportHint + "; skills_types shows the SDK's declarations.")
		}
		if m := missingMember.FindStringSubmatch(p.Message); m != nil {
			ps[i].Message = scripthost.ProblemMessage(p.Message + " " + memberHint(m[1]))
		}
	}
	return ps
}

func memberHint(name string) string {
	var vals []string
	for _, d := range declBlocks() {
		if d.module == "popcan" && d.exported && (d.kind == "const" || d.kind == "function") && !slices.Contains(vals, d.name) {
			vals = append(vals, d.name)
		}
	}
	h := "popcan exports " + strings.Join(vals, ", ") + "; its types are listed by skills_types (the type of meta is Meta)."
	switch name {
	case "test", "expect":
		return `test and expect come from "popcan/test". ` + h
	case "clock", "now", "time":
		return "For the time use Date.now(). " + h
	}
	return h
}

func (s *Service) TypeCheck() string {
	if s.types.Available() {
		return "on"
	}
	return "unavailable"
}

func (s *Service) SetTypeScript(bin string) {
	s.types = typecheck.Checker{Bin: bin, Decls: Declarations}
}

func (s *Service) lint(ctx context.Context, files scripthost.Files, meta Meta, fns []scripthost.FnSpec) []scripthost.Problem {
	spec := s.lintSpec(meta, fns)
	found, err := s.host.Analyze(ctx, files, spec)
	if err == nil {
		var more []scripthost.Problem
		more, err = s.lintBrowser(ctx, files, spec)
		found = append(append(found, more...), lintOpens(files, meta, fns)...)
	}
	if err != nil {
		return []scripthost.Problem{{File: entryOf(files), Line: 1, Column: 1, Severity: scripthost.SeverityError, Message: "The code could not be analyzed: " + problemText(err)}}
	}
	return found
}

func (s *Service) allModules() map[string]scripthost.Module {
	mods := s.stubModules()
	maps.Copy(mods, dataModules(nil, agentdata.Owner{}, nil))
	return mods
}

func (s *Service) lintSpec(meta Meta, fns []scripthost.FnSpec) scripthost.LintSpec {
	spec := scripthost.LintSpec{
		Modules:  map[string]map[string]scripthost.LintHost{},
		Hosts:    meta.Hosts,
		HostArgs: map[string]int{"http.fetch": 0},
		Packages: map[string]scripthost.LintPackage{
			"devices.launch": {Arg: 1, Need: "apps:"}, "devices.stop": {Arg: 0, Need: "apps:"},
			"appdata.query": {Arg: 0, Need: "appdata:"}, "appdata.summary": {Arg: 0, Need: "appdata:"},
			"db.from":  {Arg: 0, Need: DBReadNeed},
			"mcp.call": {Arg: 0, Need: MCPNeed},
		},
		Sources:   []string{"codes"},
		Sinks:     []string{"log", "warn", "step", "artifacts.*", "widgets.*", "notify.*", "ai.*", "mcp.*"},
		Sends:     []string{"http.*"},
		Actions:   []string{"devices"},
		MetaNeeds: meta.Needs,
	}
	for name, m := range s.allModules() {
		spec.Modules[name] = map[string]scripthost.LintHost{}
		for fn, f := range m {
			spec.Modules[name][fn] = scripthost.LintHost{Need: f.Need, Mutates: f.Mutates}
		}
	}
	for _, f := range fns {
		spec.Functions = append(spec.Functions, scripthost.LintFn{Name: f.Name, Needs: f.Needs, Mutates: f.Mutates})
	}
	return spec
}

func (s *Service) problemsErr(ctx context.Context, files scripthost.Files, err error) error {
	herr := ErrToHTTP(err)
	var em *huma.ErrorModel
	if !errors.As(herr, &em) || em.Status != http.StatusUnprocessableEntity {
		return herr
	}
	return &ProblemsError{ErrorModel: *em, Problems: s.Problems(ctx, files, err)}
}
