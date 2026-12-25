package skills

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/workspace"
)

// MaxServiceTools is how many tools one service has at most.
const MaxServiceTools = 32

// ServiceMeta is what a service says beyond a skill.
type ServiceMeta struct {
	Check *ServiceCheck `json:"check,omitempty" doc:"The harmless call Popcan makes once a day to see that the service still works"`
}

type ServiceCheck struct {
	Tool  string          `json:"tool"`
	Input json.RawMessage `json:"input"`
}

var (
	serviceImport = regexp.MustCompile(`\bfrom[ \t]*["']popcan/service["']`)
	serviceTool   = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]{0,47}$`)
)

// isService tells a service by its index.ts, which takes defineService from popcan/service.
func isService(files scripthost.Files) bool { return serviceImport.MatchString(files[workspace.Entry]) }

func checkService(files scripthost.Files, meta Meta, fns []scripthost.FnSpec) error {
	bad := func(format string, a ...any) error {
		return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, a...))
	}
	var tools []scripthost.FnSpec
	for _, f := range fns {
		if f.Tool {
			tools = append(tools, f)
		}
	}
	switch {
	case meta.Service == nil && isService(files):
		return bad(`index.ts loads popcan/service, so its default export must be defineService({ title, description })`)
	case meta.Service == nil && len(tools) > 0:
		return bad("%s is a tool, and only a service has tools: services/<name>/index.ts with export default defineService(...)", truncate(tools[0].Name, 64))
	case meta.Service == nil:
		return nil
	case !isService(files):
		return bad(`index.ts of a service takes defineService from "popcan/service"`)
	case len(tools) == 0:
		return bad("a service needs at least one exported tool(...)")
	case len(tools) > MaxServiceTools:
		return bad("a service has at most %d tools", MaxServiceTools)
	}
	for _, f := range tools {
		if !serviceTool.MatchString(f.Name) || f.Name == "runs_wait" {
			return bad("tool %s needs another name: letters, digits and _, at most 48, starting with a letter", truncate(f.Name, 64))
		}
		if i := slices.IndexFunc(f.Needs, NeverOutside); i >= 0 {
			return bad("tool %s needs %s, which no program from outside may have", f.Name, f.Needs[i])
		}
		if in, err := scripthost.ParseSchema(f.Params); err != nil || in.Type != "object" {
			return bad("tool %s: input is s.object({ ... })", f.Name)
		}
	}
	c := meta.Service.Check
	if c == nil {
		return nil
	}
	i := slices.IndexFunc(tools, func(f scripthost.FnSpec) bool { return f.Name == c.Tool })
	if i < 0 {
		return bad("check names %s, which is no tool of the service", truncate(c.Tool, 64))
	}
	if tools[i].Mutates || len(tools[i].Risk) > 0 {
		return bad("check runs every day by itself, and %s changes things; name a tool that only reads", c.Tool)
	}
	if err := scripthost.ValidateArgs(tools[i].Params, c.Input, 16<<10); err != nil {
		return bad("check.input does not fit %s: %s", c.Tool, problemText(err))
	}
	return nil
}

func serviceProblems(own scripthost.Files, meta Meta) []scripthost.Problem {
	if meta.Service == nil {
		return nil
	}
	for p := range own {
		if isTestFile(own, p) {
			return nil
		}
	}
	return []scripthost.Problem{{File: workspace.Entry, Line: 1, Column: 1, Severity: scripthost.SeverityError, Message: "A service needs a test: add test.ts that calls its tools against recorded answers in fixtures/http.json (skills_guide)"}}
}

// ServiceDraft is a service that is not on main yet: agents write it, or it was proposed and waits for the owner.
type ServiceDraft struct {
	DraftRef
	// Proposal is the pending proposal with this draft (skills-apply-take), empty while it is written.
	Proposal string
}

// ServiceDrafts lists the new services in drafts, the last touched first, one for each name.
func (s *Service) ServiceDrafts(ctx context.Context) ([]ServiceDraft, error) {
	all, err := s.repo.Drafts("")
	if err != nil {
		return nil, err
	}
	slices.SortFunc(all, func(a, b DraftRef) int { return cmp.Or(cmp.Compare(b.At, a.At), cmp.Compare(a.Slug, b.Slug)) })
	out := []ServiceDraft{}
	for _, d := range all {
		if d.Base != "" || slices.ContainsFunc(out, func(o ServiceDraft) bool { return o.Slug == d.Slug }) {
			continue
		}
		_, files, err := s.repo.Draft(d.Actor, d.Slug)
		if err != nil || !isService(files) {
			continue
		}
		if _, tree, err := s.mainCode(d.Slug); err != nil || tree != "" {
			continue
		}
		draft := ServiceDraft{DraftRef: d}
		applies, err := s.Applies(ctx, d.Slug, 0)
		if err != nil {
			return nil, err
		}
		if i := slices.IndexFunc(applies, func(a SkillApply) bool { return a.Kind == "proposal" && a.Status == "pending" && a.Actor == d.Actor }); i >= 0 {
			draft.Proposal = applies[i].ID
		}
		out = append(out, draft)
	}
	return out, nil
}

// toolBreaks says what a program that calls the approved tool old would find broken in next.
func toolBreaks(old Function, next *scripthost.FnSpec) []string {
	if !old.Tool || old.Status != StatusApproved {
		return nil
	}
	if next == nil || !next.Tool {
		return []string{"programs call " + old.Name + ", and it is gone"}
	}
	was, err1 := scripthost.ParseSchema(old.Params)
	is, err2 := scripthost.ParseSchema(next.Params)
	if err1 != nil || err2 != nil {
		return []string{"the input of " + old.Name + " cannot be compared"}
	}
	var out []string
	if next.Why != old.Why || redescribed(was, is) {
		out = append(out, old.Name+" describes itself differently to programs")
	}
	for _, why := range was.Narrowed(is, "") {
		out = append(out, "breaks programs that call "+old.Name+": "+why)
	}
	return out
}

// redescribed says whether an input that stays is described in other words. A new input says what it is.
func redescribed(was, is *scripthost.Schema) bool {
	if was == nil || is == nil {
		return false
	}
	if was.Description != is.Description || redescribed(was.Items, is.Items) {
		return true
	}
	for name, p := range was.Properties {
		if redescribed(p, is.Properties[name]) {
			return true
		}
	}
	for i, choice := range is.AnyOf {
		before := &scripthost.Schema{}
		if i < len(was.AnyOf) {
			before = was.AnyOf[i]
		}
		if redescribed(before, choice) {
			return true
		}
	}
	return false
}

func goneTools(old map[string]Function, fns []scripthost.FnSpec) []string {
	var out []string
	for _, name := range slices.Sorted(maps.Keys(old)) {
		if !slices.ContainsFunc(fns, func(f scripthost.FnSpec) bool { return f.Name == name }) {
			out = append(out, toolBreaks(old[name], nil)...)
		}
	}
	return out
}

// service says whether programs rely on the skill, before the change or after it. Then every right it gains waits for the
// owner, also one the caller holds itself: the service lends it to others.
func (s *Service) service(ctx context.Context, m landedModule) (bool, error) {
	if m.meta.Service != nil {
		return true, nil
	}
	sk, err := s.Get(ctx, m.Slug)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	return err == nil && sk.Meta.Service != nil, err
}

// misplaced finds a service outside services/ and other code inside it, which a push can bring.
func misplaced(dir string, meta Meta) []CodeProblem {
	m, ok := workspace.ModuleAt(dir)
	why := ""
	switch {
	case !ok || (m.Kind == workspace.Service) == (meta.Service != nil):
		return nil
	case meta.Service != nil:
		why = "a service lives in services/<name>/; move the folder there"
	default:
		why = `services/ holds services only: export default defineService({ title, description }) from "popcan/service"`
	}
	return numbered([]scripthost.Problem{{File: entryOf(nil), Line: 1, Column: 1, Severity: scripthost.SeverityError, Message: why}})
}
