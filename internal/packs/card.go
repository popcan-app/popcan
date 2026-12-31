package packs

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/takes"
	"github.com/popcan-app/popcan/internal/workspace"
)

const maxCards = 16

// card is what comes of a pack here: the files that would land and all the owner has to know of them.
type card struct {
	merged
	can      skills.Can
	failing  []string
	settings map[string][]skills.SkillSetting
	wishes   []spec.Wish
	notes    []Note
}

type offer struct {
	id      string
	sides   sides
	was     map[string]string // the takes of the installed version
	takes   map[string]string // those of the new one
	choices map[string]string
	texts   map[string]string
	fresh   bool
}

func (o offer) key() string {
	choices, _ := json.Marshal(o.choices)
	return sum(strings.Join([]string{o.id, digest(o.sides.base), digest(o.sides.mine), digest(o.sides.next), digest(o.was), digest(o.takes), string(choices), strconv.FormatBool(o.texts != nil), digest(o.texts), strconv.FormatBool(o.fresh)}, " "))
}

// card is computed once for the same files and answers, since tests and takes run for it.
func (s *Service) card(ctx context.Context, o offer) (*card, error) {
	select {
	case s.room <- struct{}{}:
		defer func() { <-s.room }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	key := o.key()
	s.mu.Lock()
	c := s.kept[key]
	s.mu.Unlock()
	if c == nil {
		var err error
		if c, err = s.compute(ctx, o); err != nil {
			return nil, err
		}
		s.mu.Lock()
		if s.kept[key] = c; len(s.order) >= maxCards {
			delete(s.kept, s.order[0])
			s.order = s.order[1:]
		}
		s.order = append(s.order, key)
		s.mu.Unlock()
	}
	return s.aroundIt(ctx, o, c)
}

// aroundIt adds what depends on more than the files: values of settings and the server app as it is now.
func (s *Service) aroundIt(ctx context.Context, o offer, c *card) (*card, error) {
	out := *c
	out.notes, out.failing = slices.Clone(c.notes), slices.Clone(c.failing)
	settings, err := s.settings(ctx, code(c.files))
	if err != nil {
		return nil, err
	}
	out.settings = settings
	for _, app := range serverAppsOf(c.files) {
		if s.o.Server == nil {
			continue
		}
		f, _ := serverPart(app, c.files)
		look, err := s.o.Server.Look(ctx, app, f)
		if errors.Is(err, errors.ErrUnsupported) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out.wishes = append(out.wishes, look.Wishes...)
		if look.Refused != "" {
			out.failing = append(out.failing, fmt.Sprintf("The compose file of %s cannot be used: %s", app, look.Refused))
		}
		if look.Misfit {
			out.notes = append(out.notes, Note{Code: "override", What: app})
		}
	}
	return &out, nil
}

func serverAppsOf(files map[string]string) []string {
	var out []string
	for _, p := range slices.Sorted(maps.Keys(files)) {
		if app, plan, ok := workspace.ServerFile(p); ok && plan && path.Base(p) == workspace.ComposeFile {
			out = append(out, app)
		}
	}
	return out
}

func (s *Service) compute(ctx context.Context, o offer) (*card, error) {
	c := &card{merged: merge(o.sides, o.choices, o.texts)}
	if o.fresh {
		c.merged = merged{files: maps.Clone(o.sides.next)}
	} else if err := s.ordered(ctx, o, &c.merged); err != nil {
		return nil, err
	}
	own := slices.ContainsFunc(c.changes, func(x Change) bool { return x.Mine && !ofServer(x.Path) })
	if own && !c.open() {
		if err := s.together(ctx, o, c); err != nil {
			return nil, err
		}
	}
	can, problems, err := s.can(ctx, code(c.files))
	if err != nil {
		return nil, err
	}
	c.failing = append(c.failing, problems...)
	if !o.fresh && len(code(o.sides.mine)) > 0 {
		was, _, err := s.can(ctx, code(o.sides.mine))
		if err != nil {
			return nil, err
		}
		can = marked(was, can)
	}
	c.can = can
	c.notes = append(c.notes, images(o.sides, c.files)...)
	return c, nil
}

// marked puts what is new first and says so.
func marked(was, now skills.Can) skills.Can {
	lines := slices.Clone(now.Lines)
	for i := range lines {
		lines[i].New = !slices.ContainsFunc(was.Lines, func(l skills.CanLine) bool {
			return l.Kind == lines[i].Kind && l.What == lines[i].What && l.To == lines[i].To
		})
	}
	slices.SortStableFunc(lines, func(a, b skills.CanLine) int {
		switch {
		case a.New == b.New:
			return 0
		case a.New:
			return -1
		}
		return 1
	})
	now.Lines = lines
	return now
}

func (s *Service) can(ctx context.Context, files map[string]string) (skills.Can, []string, error) {
	can := skills.Can{Lines: []skills.CanLine{}, Functions: []string{}}
	if len(files) == 0 {
		return can, nil, nil
	}
	got, problems, err := s.o.Code.Can(ctx, files)
	if errors.Is(err, scripthost.ErrUnavailable) || errors.Is(err, errors.ErrUnsupported) || ctx.Err() != nil {
		return can, nil, errors.Join(err, ctx.Err())
	}
	var bad []string
	for _, p := range problems {
		if p.Severity == scripthost.SeverityError {
			bad = append(bad, fmt.Sprintf("%s:%d: %s", p.File, p.Line, p.Message))
		}
	}
	if err != nil {
		if len(bad) == 0 {
			bad = []string{err.Error()}
		}
		return can, bad, nil
	}
	can.Hash = got.Hash
	can.Lines = append(can.Lines, got.Lines...)
	can.Functions = append(can.Functions, got.Functions...)
	return can, bad, nil
}

type codeOf struct {
	workspace.Module
	files scripthost.Files
}

func modules(files map[string]string) []codeOf {
	byDir := map[string]*codeOf{}
	for at, text := range files {
		m, rest, ok := workspace.Split(at)
		if !ok {
			continue
		}
		if byDir[m.Dir()] == nil {
			byDir[m.Dir()] = &codeOf{Module: m, files: scripthost.Files{}}
		}
		byDir[m.Dir()].files[rest] = text
	}
	out := make([]codeOf, 0, len(byDir))
	for _, d := range slices.Sorted(maps.Keys(byDir)) {
		out = append(out, *byDir[d])
	}
	return out
}

func slugs(files map[string]string) []string {
	var out []string
	for _, m := range modules(files) {
		if _, ok := m.files[m.EntryFile()]; ok {
			out = append(out, m.Slug)
		}
	}
	return out
}

// steps are the migrations of each database by the file that declares it. A module that cannot be read has none.
func (s *Service) steps(ctx context.Context, files map[string]string) (map[string][]string, error) {
	out := map[string][]string{}
	for _, m := range modules(files) {
		if !slices.ContainsFunc(slices.Collect(maps.Values(m.files)), func(t string) bool { return strings.Contains(t, "defineDatabase") }) {
			continue
		}
		meta, _, _, err := s.o.Code.CheckProblems(ctx, m.files)
		if errors.Is(err, scripthost.ErrUnavailable) || ctx.Err() != nil {
			return nil, errors.Join(err, ctx.Err())
		}
		if err != nil {
			continue
		}
		for _, d := range meta.Databases {
			out[path.Join(m.Dir(), d.File)] = d.Migrations
		}
	}
	return out, nil
}

func begins(list, with []string) bool {
	return len(list) >= len(with) && slices.Equal(list[:len(with)], with)
}

// ordered holds the migrations that ran here against those that would land: none of them may be missing or moved.
func (s *Service) ordered(ctx context.Context, o offer, m *merged) error {
	if maps.Equal(code(o.sides.mine), code(o.sides.next)) || maps.Equal(code(o.sides.base), code(o.sides.next)) {
		return nil
	}
	ran, err := s.steps(ctx, o.sides.mine)
	if err != nil || len(ran) == 0 {
		return err
	}
	base, err := s.steps(ctx, o.sides.base)
	if err != nil {
		return err
	}
	next, err := s.steps(ctx, o.sides.next)
	if err != nil {
		return err
	}
	for _, file := range slices.Sorted(maps.Keys(ran)) {
		if _, stays := o.sides.next[file]; !stays {
			continue
		}
		i := slices.IndexFunc(m.changes, func(c Change) bool { return c.Path == file })
		clash := i >= 0 && m.changes[i].Conflict
		fits := begins(next[file], ran[file])
		moved := !slices.Equal(ran[file], base[file]) && !slices.Equal(next[file], base[file])
		if fits && (!clash || !moved) {
			continue
		}
		if !clash && i >= 0 && !m.changes[i].New {
			continue
		}
		offers := []string{mine}
		if fits {
			offers = append(offers, theirs)
		}
		m.refuse(file, whyMigrations, append(offers, join), o.sides, o.choices, o.texts)
	}
	if m.open() {
		return nil
	}
	lands, err := s.steps(ctx, m.files)
	if err != nil {
		return err
	}
	for _, file := range slices.Sorted(maps.Keys(ran)) {
		if _, stays := m.files[file]; stays && !begins(lands[file], ran[file]) {
			i := slices.IndexFunc(m.changes, func(c Change) bool { return c.Path == file })
			if i >= 0 && m.changes[i].Choice == joined {
				m.changes[i].Choice = ""
			}
		}
	}
	return nil
}

// together runs the tests and takes of the merged state when the owner changed code, and compares what fails with what failed
// before.
func (s *Service) together(ctx context.Context, o offer, c *card) error {
	before, err := s.fails(ctx, o.sides.mine, o.was)
	if err != nil {
		return err
	}
	for _, what := range slices.Sorted(maps.Keys(before)) {
		c.notes = append(c.notes, Note{Code: "own-broken", What: what})
	}
	if maps.Equal(c.files, o.sides.mine) {
		return nil
	}
	after, err := s.fails(ctx, c.files, o.takes)
	if err != nil {
		return err
	}
	if c.failing = newly(before, after); len(c.failing) == 0 {
		return nil
	}
	tried := maps.Clone(c.files)
	for i := range c.changes {
		x := &c.changes[i]
		if x.Mine && !x.Conflict && !ofServer(x.Path) {
			c.refuse(x.Path, whyFailing, []string{mine, theirs, join}, o.sides, o.choices, o.texts)
		}
	}
	if c.open() || maps.Equal(tried, c.files) {
		return nil
	}
	if after, err = s.fails(ctx, c.files, o.takes); err != nil {
		return err
	}
	c.failing = newly(before, after)
	return nil
}

func newly(before, after map[string]string) []string {
	var out []string
	for _, what := range slices.Sorted(maps.Keys(after)) {
		if _, had := before[what]; !had {
			out = append(out, what)
		}
	}
	return out
}

// fails are the tests and functions with a take that do not pass, by a name that stays the same from version to version.
func (s *Service) fails(ctx context.Context, files, recorded map[string]string) (map[string]string, error) {
	out := map[string]string{}
	mods := modules(files)
	for _, m := range mods {
		run := s.o.Code.TestFiles(ctx, m.Slug, m.files)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if run.Error != "" {
			out[m.Dir()] = run.Error
		}
		for _, t := range run.Results {
			if !t.OK {
				out[path.Join(m.Dir(), t.Name)] = t.Error
			}
		}
	}
	for _, at := range slices.Sorted(maps.Keys(recorded)) {
		slug, _, _ := strings.Cut(at, "/")
		i := slices.IndexFunc(mods, func(m codeOf) bool { return m.Slug == slug })
		t, err := takes.Parse([]byte(recorded[at]))
		if i < 0 || err != nil {
			continue
		}
		res, _ := s.o.Code.PlayTake(ctx, mods[i].files, t, takes.Loose)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if !res.OK {
			out[t.Ref] = cmp.Or(res.Diverged, res.Error)
		}
	}
	return out, nil
}

// settings are those the code asks for, with the values of the owner where it is here already.
func (s *Service) settings(ctx context.Context, files map[string]string) (map[string][]skills.SkillSetting, error) {
	if s.o.Declares == nil || len(files) == 0 {
		return map[string][]skills.SkillSetting{}, nil
	}
	out, err := s.o.Declares.Declared(ctx, files)
	if errors.Is(err, errors.ErrUnsupported) {
		return map[string][]skills.SkillSetting{}, nil
	}
	return out, err
}

func allSettings(by map[string][]skills.SkillSetting) []skills.SkillSetting {
	var out []skills.SkillSetting
	for _, slug := range slices.Sorted(maps.Keys(by)) {
		for _, x := range by[slug] {
			if !slices.ContainsFunc(out, func(o skills.SkillSetting) bool { return o.Name == x.Name }) {
				out = append(out, x)
			}
		}
	}
	return out
}

func empty(v any) bool {
	switch v := v.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(v) == ""
	case []any:
		return len(v) == 0
	case []string:
		return len(v) == 0
	}
	return false
}

// lacking are the needed settings nobody gave a value.
func lacking(by map[string][]skills.SkillSetting, given map[string]any) []string {
	var out []string
	for _, x := range allSettings(by) {
		v, ok := given[x.Name]
		if !ok {
			v = x.Value
		}
		if x.Needed && empty(v) {
			out = append(out, x.Name)
		}
	}
	return out
}

var imageLine = regexp.MustCompile(`(?m)^\s*(?:-\s+)?image:\s*["']?([^\s"'#]+)`)

func places(files map[string]string) []string {
	var out []string
	for _, app := range serverAppsOf(files) {
		for _, m := range imageLine.FindAllStringSubmatch(files[composeAt(app)], -1) {
			at, _, _ := strings.Cut(m[1], "@")
			if i := strings.LastIndexByte(at, ':'); i > strings.LastIndexByte(at, '/') {
				at = at[:i]
			}
			if !slices.Contains(out, at) {
				out = append(out, at)
			}
		}
	}
	slices.Sort(out)
	return out
}

// images says that the programs of a server app come from another place than before.
func images(o sides, lands map[string]string) []Note {
	was, now := places(o.mine), places(lands)
	if len(was) == 0 {
		return nil
	}
	var out []Note
	gone := slices.DeleteFunc(slices.Clone(was), func(p string) bool { return slices.Contains(now, p) })
	for _, p := range now {
		if !slices.Contains(was, p) {
			out = append(out, Note{Code: "image", What: p, Was: strings.Join(gone, ", ")})
		}
	}
	return out
}

func names(h packfile.Header) []string {
	var out []string
	for _, a := range h.Authors {
		out = append(out, cmp.Or(a.Name, a.GitHub))
	}
	return out
}

func authors(was, now packfile.Header) []Note {
	id := func(h packfile.Header) []string {
		var out []string
		for _, a := range h.Authors {
			out = append(out, strings.ToLower(cmp.Or(a.GitHub, a.Name)))
		}
		slices.Sort(out)
		return out
	}
	if slices.Equal(id(was), id(now)) {
		return nil
	}
	return []Note{{Code: "authors", What: strings.Join(names(now), ", "), Was: strings.Join(names(was), ", ")}}
}
