package check

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/takes"
	"github.com/popcan-app/popcan/internal/workspace"
)

const (
	codePrivate   = "private"
	codeSecret    = "secret"
	codeHosts     = "wide-hosts"
	codeFetched   = "fetched-code"
	codeMinified  = "minified"
	codeBroken    = "code"
	codeTest      = "test-fails"
	codeUntested  = "untested"
	codeTake      = "bad-take"
	codeTakeFails = "take-fails"
	codeSetup     = "setup"
	codeMigration = "migration"
	codeServer    = "server-app"
	codeReadme    = "old-readme"
	codeWith      = "unknown-pack"

	maxProblems = 200
	maxLook     = 100
)

type module struct {
	workspace.Module
	files scripthost.Files
}

// at is the path of a file of the module, in the pack and in the workspace alike.
func (m module) at(file string) string { return path.Join(m.Dir(), file) }

type checking struct {
	pack   packfile.Pack
	before *packfile.Pack
	mods   []module
	fns    map[string][]scripthost.FnSpec // by slug
	took   map[string]bool                // functions with a take that counts, slug#name
	rep    Report
}

func (c *checking) refuse(file string, line int, code, format string, args ...any) {
	if len(c.rep.Problems) < maxProblems {
		c.rep.Problems = append(c.rep.Problems, packfile.Problem{File: file, Line: line, Code: code, Text: fmt.Sprintf(format, args...)})
	}
}

func (c *checking) look(format string, args ...any) {
	if s := fmt.Sprintf(format, args...); len(c.rep.Look) < maxLook && !slices.Contains(c.rep.Look, s) {
		c.rep.Look = append(c.rep.Look, s)
	}
}

// Pack checks what packfile cannot see. before is the version it follows, if any, and others are the packs beside it. Without s
// nothing runs: no types, tests and takes. An error says that the check itself did not work, which is no word about the pack.
func Pack(ctx context.Context, s Skills, before *packfile.Pack, p packfile.Pack, others []packfile.Header) (Report, error) {
	c := &checking{pack: p, before: before, mods: modules(p), fns: map[string][]scripthost.FnSpec{}, took: map[string]bool{}, rep: Report{Pack: p.ID, Problems: []packfile.Problem{}, Look: []string{}}}
	c.rep.Problems = append(c.rep.Problems, packfile.Clashes(p.Header, others)...)
	if before != nil {
		c.rep.Problems = append(c.rep.Problems, packfile.Compare(before, p)...)
	}
	c.people(others)
	c.texts()
	c.code()
	recorded := c.takes()
	c.serverApp()
	if s != nil {
		if err := c.run(ctx, s, recorded); err != nil {
			return Report{}, err
		}
	}
	slices.SortStableFunc(c.rep.Problems, func(a, b packfile.Problem) int {
		return cmp.Or(cmp.Compare(a.File, b.File), cmp.Compare(a.Line, b.Line))
	})
	c.rep.Problems = slices.Compact(c.rep.Problems)
	return c.rep, nil
}

// Community are its own rules for a pack beside the others there: the packs it names exist, and its README is made.
func Community(p packfile.Pack, others []packfile.Header) []packfile.Problem {
	out, names := []packfile.Problem{}, map[string]string{}
	for _, o := range others {
		names[o.ID] = o.Name
	}
	for _, by := range []struct {
		field string
		packs map[string]string
	}{{"goes_with", p.GoesWith}, {"similar", p.Similar}} {
		for _, id := range slices.Sorted(maps.Keys(by.packs)) {
			if _, ok := names[id]; !ok || id == p.ID {
				out = append(out, packfile.Problem{File: packfile.File, Line: packfile.LineOf(p.Files[packfile.File], by.field+"."+id), Code: codeWith, Text: fmt.Sprintf("%s names %q, which is no other pack here.", by.field, id)})
			}
		}
	}
	if !bytes.Equal(p.Files[packfile.ReadmeFile], packfile.Readme(p.Header, p.Files, names)) {
		out = append(out, packfile.Problem{File: packfile.ReadmeFile, Code: codeReadme, Text: "It is made from the other files, and it is not what they say now. Do not edit it; run: make readme ID=" + p.ID})
	}
	return out
}

func modules(p packfile.Pack) []module {
	byDir := map[string]*module{}
	for at, text := range p.Installed() {
		m, rest, ok := workspace.Split(at)
		if !ok {
			continue
		}
		if byDir[m.Dir()] == nil {
			byDir[m.Dir()] = &module{Module: m, files: scripthost.Files{}}
		}
		byDir[m.Dir()].files[rest] = string(text)
	}
	var out []module
	for _, dir := range slices.Sorted(maps.Keys(byDir)) {
		out = append(out, *byDir[dir])
	}
	return out
}

// people is what a person has to know of who made the pack and what it is called.
func (c *checking) people(others []packfile.Header) {
	for _, o := range others {
		if o.ID != c.pack.ID && !packfile.Alike(o.ID, c.pack.ID) && !packfile.Alike(o.Name, c.pack.Name) && (packfile.Near(o.ID, c.pack.ID) || packfile.Near(o.Name, c.pack.Name)) {
			c.look("The name is close to the pack %s (%s).", o.ID, o.Name)
		}
	}
	if c.before == nil {
		return
	}
	names := func(p packfile.Header) []string {
		var out []string
		for _, a := range p.Authors {
			out = append(out, cmp.Or(a.GitHub, a.Name))
		}
		return out
	}
	was, now := names(c.before.Header), names(c.pack.Header)
	for _, n := range now {
		if !slices.Contains(was, n) {
			c.look("New author: %s.", n)
		}
	}
	for _, n := range was {
		if !slices.Contains(now, n) {
			c.look("No author any more: %s.", n)
		}
	}
}

// texts looks for what should not be public in every file.
func (c *checking) texts() {
	files := map[string]string{}
	for at, text := range c.pack.Files {
		if utf8.Valid(text) {
			files[at] = string(text)
		}
	}
	for _, f := range takes.FindPrivate(files, nil) {
		switch {
		case f.Secret:
			c.refuse(f.File, f.Line, codeSecret, "This looks like %s. What was public once has to be changed where it is used, then take it out here.", f.Text)
		case f.Kind == takes.KindMail:
			c.refuse(f.File, f.Line, codePrivate, "%s is a mail address. Write one of example.org.", f.Text)
		case f.Kind == takes.KindNumber:
			c.refuse(f.File, f.Line, codePrivate, "%s is a valid number of a card or an account. Write 4111 1111 1111 1111 or DE89 3704 0044 0532 0130 00.", f.Text)
		default:
			c.look("%s:%d: %s looks like a phone number.", f.File, f.Line, f.Text)
		}
	}
}

func (c *checking) serverApp() {
	if c.pack.Kind() != packfile.Server {
		return
	}
	c.rep.Problems = append(c.rep.Problems, packfile.Choices(c.pack)...)
	if _, _, err := shelf.FromPack(c.pack); errors.Is(err, errors.ErrUnsupported) {
		c.look("The server app was not planned: this Popcan cannot read it out of a pack.")
	} else if err != nil {
		c.refuse(packfile.File, 0, codeServer, "Popcan cannot offer this app: %v", err)
	} else {
		c.setsUp()
	}
}

// setsUp names what people will have to do by themselves. It may be meant.
func (c *checking) setsUp() {
	var runs struct {
		Popcan struct {
			First spec.First `yaml:"first"`
		} `yaml:"x-popcan"`
	}
	var does map[string]any
	if yaml.Unmarshal(c.pack.Files[packfile.ComposeFile], &runs) != nil || yaml.Unmarshal(c.pack.Files[packfile.SetupFile], &does) != nil {
		return
	}
	if does["signin"] == nil && runs.Popcan.First != spec.FirstNone {
		c.look("This pack has no signin in %s, so people sign in to the app themselves. Say why under know.", packfile.SetupFile)
	}
	if does["settings"] == nil {
		c.look("This pack has no settings in %s, so the owner sets everything up. Look whether something can be ready from the start.", packfile.SetupFile)
	}
}

type recorded struct {
	file string
	mod  module
	take takes.Take
}

// takes reads the takes. That their names, versions and functions fit each other is for packfile.
func (c *checking) takes() []recorded {
	var out []recorded
	for at, text := range c.pack.Takes() {
		file := path.Join(packfile.TakesFolder, at)
		slug, _, _ := strings.Cut(at, "/")
		i := slices.IndexFunc(c.mods, func(m module) bool { return m.Slug == slug })
		t, err := takes.Parse(text)
		if err != nil || i < 0 {
			c.refuse(file, 0, codeTake, "%s. Record it again.", reason(err, "it is of no code in this pack"))
			continue
		}
		out = append(out, recorded{file: file, mod: c.mods[i], take: t})
		if c.pack.App == nil || len(c.pack.App.Tried) == 0 || t.App != nil && t.App.Code == c.pack.App.Tried[0].Code {
			c.took[t.Ref] = true
		}
		if t.StoppedBefore != "" {
			c.look("%s: the last step was never tried. The run stopped before %s.", t.Ref, t.StoppedBefore)
		}
	}
	slices.SortFunc(out, func(a, b recorded) int { return strings.Compare(a.file, b.file) })
	return out
}

func reason(err error, otherwise string) string {
	text := otherwise
	if err != nil {
		text = strings.TrimPrefix(err.Error(), takes.ErrTake.Error()+": ")
	}
	return "The take cannot be read: " + text
}
