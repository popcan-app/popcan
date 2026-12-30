package check

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/takes"
	"github.com/popcan-app/popcan/internal/workspace"
)

// run is the part of the check that runs code.
func (c *checking) run(ctx context.Context, s Skills, recs []recorded) error {
	for _, m := range c.mods {
		if err := c.module(ctx, s, m); err != nil {
			return err
		}
	}
	for _, r := range recs {
		if c.fns[r.mod.Slug] == nil {
			continue
		}
		if c.fn(r.take.Ref) == nil {
			c.refuse(r.file, 0, codeTake, "The code has no function %s.", r.take.Ref)
			continue
		}
		res, _ := s.PlayTake(ctx, r.mod.files, r.take, takes.Loose)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		switch {
		case !res.OK && res.Diverged != "":
			c.refuse(r.file, 0, codeTakeFails, "The code does not follow it: %s. Record it again if this was meant.", res.Diverged)
		case !res.OK:
			c.refuse(r.file, 0, codeTakeFails, "The code does not follow it: %s.", strings.TrimSuffix(res.Error, "."))
		case len(r.take.Calls) == 0 && outside(c.fn(r.take.Ref).Needs):
			c.refuse(r.file, 0, codeTake, "The take of %s has no call to anything outside, so it tests nothing. Record a run that gets as far as its work.", r.take.Ref)
			continue
		case r.take.StoppedBefore == "" && nothing(r.take.Returns):
			c.look("%s returns nothing, so its take hardly tests it.", r.take.Ref)
		}
		if res.OK && len(res.Unused) > 0 {
			c.look("%s never asks for what was recorded of %s.", r.take.Ref, strings.Join(res.Unused, ", "))
		}
	}
	c.setup()
	return c.rights(ctx, s)
}

func nothing(v []byte) bool {
	var x any
	return len(v) == 0 || json.Unmarshal(v, &x) == nil && bare(x)
}

// bare says whether a value holds nothing: an account without anything in it makes such a take.
func bare(v any) bool {
	switch v := v.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(v) == ""
	case []any:
		return !slices.ContainsFunc(v, func(x any) bool { return !bare(x) })
	case map[string]any:
		for _, x := range v {
			if !bare(x) {
				return false
			}
		}
		return true
	}
	return false
}

func (c *checking) fn(ref string) *scripthost.FnSpec {
	slug, name, _ := strings.Cut(ref, "#")
	i := slices.IndexFunc(c.fns[slug], func(f scripthost.FnSpec) bool { return f.Name == name })
	if i < 0 {
		return nil
	}
	return &c.fns[slug][i]
}

func (c *checking) module(ctx context.Context, s Skills, m module) error {
	meta, fns, problems, err := s.CheckProblems(ctx, m.files)
	if errors.Is(err, scripthost.ErrUnavailable) || ctx.Err() != nil {
		return errors.Join(err, ctx.Err())
	}
	broken := err != nil
	for _, p := range problems {
		if p.Severity == scripthost.SeverityError {
			broken = true
			c.refuse(m.at(p.File), p.Line, codeBroken, "%s", p.Message)
		} else {
			c.look("%s:%d: %s", m.at(p.File), p.Line, p.Message)
		}
	}
	if err != nil && len(problems) == 0 {
		c.refuse(m.at(m.EntryFile()), 0, codeBroken, "%v", err)
	}
	if broken {
		return nil
	}
	c.fns[m.Slug] = fns
	for _, h := range meta.Hosts {
		if skills.WideHost(h) {
			c.refuse(m.at(m.EntryFile()), 0, codeHosts, "%s lets in the pages of anybody. Name the hosts of the app.", h)
		}
	}
	run := s.TestFiles(ctx, m.Slug, m.files)
	for _, t := range run.Results {
		if !t.OK {
			file, _, _ := strings.Cut(t.Name, " › ")
			c.refuse(m.at(file), 0, codeTest, "The test %q fails: %s", t.Name, t.Error)
		}
	}
	if run.Error != "" {
		c.refuse(m.at(m.EntryFile()), 0, codeTest, "The tests did not run: %s", run.Error)
	}
	c.tested(m, fns, run.Results)
	c.unmarked(m, fns)
	return c.migrations(ctx, s, m, meta)
}

// outside are the needs of functions that ask a phone, an app or a site and so want a real run.
func outside(needs []string) bool {
	return slices.ContainsFunc(needs, func(n string) bool {
		n, _, _ = strings.Cut(n, ":")
		n, _, _ = strings.Cut(n, ".")
		return slices.Contains([]string{"devices", "traffic", "apps", "appdata", "net", "web", "files"}, n)
	})
}

// tested wants a take for every function that needs a real run, and a take or a test for the others.
func (c *checking) tested(m module, fns []scripthost.FnSpec, results []scripthost.TestOutcome) {
	named, drawn, any := map[string]bool{}, map[string]bool{}, false
	for file, src := range m.files {
		ran := slices.ContainsFunc(results, func(r scripthost.TestOutcome) bool { return r.OK && strings.HasPrefix(r.Name, file+" › ") })
		if !takes.IsTest(file) || !ran {
			continue
		}
		any = true
		draws := strings.Contains(src, "testWidget") || strings.Contains(src, "testPage")
		takes.Lex(src, func(t takes.Token) {
			if t.Kind == takes.TokName && t.Before != "void" && !imports(src[:t.From]) {
				named[t.Text] = true
				drawn[t.Text] = drawn[t.Text] || draws
			}
		})
	}
	at := m.at(m.EntryFile())
	for _, f := range fns {
		ref := m.Slug + "#" + f.Name
		runs := f.View == nil && f.Source == nil && f.Action == nil && !f.Tool && m.Kind != workspace.Widget && m.Kind != workspace.Service
		switch {
		case f.View != nil && !drawn[f.Name]:
			c.refuse(at, 0, codeUntested, "%s has no test that draws it. Write one with testWidget or testPage.", ref)
		case f.View != nil, c.took[ref]:
			continue
		case runs && outside(f.Needs) && c.pack.App != nil && len(c.pack.App.Tried) > 0:
			c.refuse(at, 0, codeUntested, "%s has no take of version %s of the app. Run it once and record it.", ref, c.pack.App.Tried[0].Version)
		case runs && outside(f.Needs):
			c.refuse(at, 0, codeUntested, "%s has no take. Run it once and record it.", ref)
		case !named[f.Name]:
			c.refuse(at, 0, codeUntested, "%s has neither a take nor a test that calls it.", ref)
		default:
			continue
		}
		if f.View == nil {
			c.rep.Untested = append(c.rep.Untested, ref)
		}
	}
	if m.Kind == workspace.Service && !any {
		c.refuse(at, 0, codeUntested, "The service %s has no test.", m.Slug)
	}
}

// imports says whether the end of a source is inside the braces of an import.
func imports(src string) bool {
	open := strings.LastIndexByte(src, '{')
	return open > strings.LastIndexByte(src, '}') && strings.HasSuffix(strings.TrimSpace(src[:open]), "import")
}

// unmarked names functions without a risk that look for buttons like Pay.
func (c *checking) unmarked(m module, fns []scripthost.FnSpec) {
	var free []string
	for _, f := range fns {
		if len(f.Risk) == 0 && f.Mutates && slices.ContainsFunc(f.Needs, func(n string) bool { return n == "devices.control" || n == "web" }) {
			free = append(free, f.Name)
		}
	}
	if len(free) == 0 {
		return
	}
	for _, say := range taps(m.files) {
		c.look("%s looks for %q on the screen, and these functions say nothing of paying, sending or deleting: %s.", m.Slug, say, strings.Join(free, ", "))
	}
}

// migrations lets a pack only add to the migrations of the version before.
func (c *checking) migrations(ctx context.Context, s Skills, m module, meta skills.Meta) error {
	if c.before == nil {
		return nil
	}
	i := slices.IndexFunc(modules(*c.before), func(o module) bool { return o.Dir() == m.Dir() })
	if i < 0 {
		return nil
	}
	was, _, _, err := s.CheckProblems(ctx, modules(*c.before)[i].files)
	if errors.Is(err, scripthost.ErrUnavailable) || ctx.Err() != nil {
		return errors.Join(err, ctx.Err())
	}
	if err != nil {
		c.look("The version before of %s could not be read, so its migrations were not compared.", m.Slug)
		return nil //nolint:nilerr // said to the person, and no end of the check
	}
	for _, old := range was.Databases {
		var now []string
		for _, d := range meta.Databases {
			if d.File == old.File {
				now = d.Migrations
			}
		}
		if len(now) < len(old.Migrations) || !slices.Equal(now[:len(old.Migrations)], old.Migrations) {
			c.refuse(m.at(m.EntryFile()), 0, codeMigration, "The migrations of the version before were changed. Leave them as they are and add new ones at the end.")
		}
	}
	return nil
}

func (c *checking) setup() {
	set := c.pack.Setup
	if set == nil {
		return
	}
	find := func(field, ref string) *scripthost.FnSpec {
		slug, _, _ := strings.Cut(ref, "#")
		if ref == "" || c.fns[slug] == nil && slices.ContainsFunc(c.mods, func(m module) bool { return m.Slug == slug }) {
			return nil
		}
		f := c.fn(ref)
		if f == nil {
			c.refuse(packfile.File, 0, codeSetup, "setup.%s names %s, which the code does not have.", field, ref)
		}
		return f
	}
	if f := find("ready", set.Ready); f != nil && (f.Mutates || len(f.Risk) > 0) {
		c.refuse(packfile.File, 0, codeSetup, "setup.ready may only read, and %s changes something.", set.Ready)
	}
	if f := find("first", set.First); f != nil && len(f.Risk) > 0 {
		c.refuse(packfile.File, 0, codeSetup, "setup.first may not pay, send or delete, and %s does.", set.First)
	}
	for _, home := range set.Home {
		if f := find("home", home); f != nil && (f.View == nil || f.View.Kind != scripthost.ViewWidget) {
			c.refuse(packfile.File, 0, codeSetup, "setup.home names %s, which is no widget.", home)
		}
	}
}

// rights says what the code can do, before and now.
func (c *checking) rights(ctx context.Context, s Skills) error {
	can, err := c.can(ctx, s, c.pack)
	if err != nil {
		return err
	}
	if c.before != nil {
		was, err := c.can(ctx, s, *c.before)
		if err != nil {
			return err
		}
		c.rep.Before = &was
		for i, l := range can.Lines {
			can.Lines[i].New = !slices.ContainsFunc(was.Lines, func(o skills.CanLine) bool { return o.Kind == l.Kind && o.What == l.What && o.To == l.To })
		}
	}
	c.rep.Can = can
	for _, l := range can.Lines {
		switch {
		case l.Kind == "pair":
			c.look("It reads %s and can send to %s.", l.What, l.To)
		case l.New && l.Kind == "host":
			c.look("New host: %s.", l.What)
		case l.New:
			c.look("New: %s %s.", l.Kind, l.What)
		}
	}
	return nil
}

func (c *checking) can(ctx context.Context, s Skills, p packfile.Pack) (skills.Can, error) {
	files := map[string]string{}
	for at, text := range p.Installed() {
		if _, _, ok := workspace.Split(at); ok {
			files[at] = string(text)
		}
	}
	if len(files) == 0 {
		return skills.Can{}, nil
	}
	can, _, err := s.Can(ctx, files)
	switch {
	case errors.Is(err, errors.ErrUnsupported):
		c.look("What it can do was not worked out: this Popcan cannot say it.")
		return skills.Can{}, nil
	case errors.Is(err, scripthost.ErrUnavailable) || ctx.Err() != nil:
		return skills.Can{}, errors.Join(err, ctx.Err())
	case err != nil:
		c.look("What it can do was not worked out: %v.", err)
		return skills.Can{}, nil
	}
	can.Lines = slices.Clone(can.Lines)
	return can, nil
}
