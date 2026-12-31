package packs

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/errtext"
	"github.com/popcan-app/popcan/internal/packs/check"
	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/packs/sources"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/takes"
)

const recipeFile = packfile.TestFile

// making is one share on its way from the owner's files to the files of a pack.
type making struct {
	x   *Sharer
	st  shareState
	c   *collected
	own private
	// known is what Popcan knows of the owner.
	known []takes.Private
	out   *Share
	// files are by their path in the workspace, and recorded the takes by theirs below takes/.
	files, recorded map[string]string
	values          map[string]map[string]json.RawMessage
	metas           map[string]skills.Meta
	others          []packfile.Header
}

func (x *Sharer) build(ctx context.Context, st shareState) (*Share, map[string]string, int, error) {
	c, err := x.collect(ctx, st.Slug)
	if err != nil {
		return nil, nil, 0, err
	}
	if st.Source == "" {
		if st.Source = c.source; st.Source == "" {
			st.Source = sources.Community
		}
	}
	src, err := x.source(ctx, st.Source)
	if err != nil {
		return nil, nil, 0, err
	}
	before, err := x.newest(ctx, st.Source, c.id)
	if err != nil {
		return nil, nil, 0, err
	}
	known, err := x.o.Known(ctx)
	if err != nil {
		return nil, nil, 0, err
	}
	m := &making{
		x: x, st: st, c: c, known: known, own: private{answers: st.Answers, given: givenIn(known)}, files: maps.Clone(c.files), recorded: map[string]string{},
		values: map[string]map[string]json.RawMessage{}, metas: map[string]skills.Meta{},
		out: &Share{
			Source: src.ID, SourceName: src.Name, Missing: []string{}, Mattered: []ShareMattered{}, LeftOut: []string{}, Stayed: []string{}, Problems: []packfile.Problem{}, Look: []string{},
		},
	}
	if c.source != "" {
		from, err := x.source(ctx, c.source)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return nil, nil, 0, err
		}
		if from.Access == sources.Key {
			m.out.Private = from.Name
		}
	}
	made, err := m.clean(ctx)
	if err != nil {
		return nil, nil, 0, err
	}
	if err := m.read(ctx); err != nil {
		return nil, nil, 0, err
	}
	listed, err := x.s.o.From.Packs(ctx)
	if err != nil {
		return nil, nil, 0, err
	}
	for _, l := range listed {
		if l.Source == st.Source && l.Header.ID != c.id {
			m.others = append(m.others, l.Header)
		}
	}
	pack, err := m.pack(ctx, before)
	if err != nil {
		return nil, nil, 0, err
	}
	if c.had != nil && c.source == src.ID {
		switch {
		case before != nil && c.had.Version < before.Version:
			m.refuse("behind", "The source has version "+strconv.Itoa(before.Version)+" and yours was made from "+strconv.Itoa(c.had.Version)+". Update yours first, so that nobody's change is lost.")
		case !made && maps.Equal(m.files, filesOf(c.id, c.base)):
			m.refuse("nothing-new", "Nothing differs from the version of the source.")
		}
	}
	if err := m.check(ctx, before, pack); err != nil {
		return nil, nil, 0, err
	}
	return m.out, pack, versionOf(before), nil
}

func (m *making) refuse(code, text string) {
	m.out.Problems = append(m.out.Problems, packfile.Problem{File: packfile.File, Code: code, Text: text})
}

func (m *making) module(slug string) *codeOf {
	all := modules(m.files)
	i := slices.IndexFunc(all, func(c codeOf) bool { return c.Slug == slug })
	if i < 0 {
		return nil
	}
	return &all[i]
}

func (m *making) put(c codeOf, files map[string]string) {
	for p := range c.files {
		delete(m.files, c.Dir()+"/"+p)
	}
	for p, s := range files {
		m.files[c.Dir()+"/"+p] = s
	}
}

// clean takes everything of the owner out of the files and makes the takes. made says that there is a new take.
func (m *making) clean(ctx context.Context) (made bool, err error) {
	m.own.secrets(m.files)
	set := map[string]bool{}
	for _, c := range modules(m.files) {
		files, values := m.own.settings(c)
		m.put(c, files)
		m.values[c.Slug] = values
		for name := range values {
			set[name] = true
		}
	}
	for _, a := range m.own.chosen(doSetting) {
		if !set[a.Setting] {
			m.out.Look = append(m.out.Look, "No text of the code could become the setting "+a.Setting+", so the text was replaced.")
		}
	}
	cleaner := takes.NewCleaner(m.own.spoken(m.files), m.st.Keep)
	m.own.learn(cleaner)
	m.own.replace(m.files)
	if made, err = m.takes(ctx, cleaner); err != nil {
		return false, err
	}
	return made, m.data(ctx, cleaner)
}

func (m *making) takes(ctx context.Context, cleaner *takes.Cleaner) (made bool, err error) {
	fresh := map[string]bool{}
	for _, ref := range slices.Sorted(maps.Keys(m.st.Tried)) {
		t := m.st.Tried[ref]
		slug, name, _ := strings.Cut(ref, "#")
		mod := m.module(slug)
		if t.Run == "" || mod == nil || t.Code != m.c.sums[slug] {
			continue
		}
		raw, err := m.x.o.Tries.Take(ctx, t.Work, t.Run)
		if err != nil {
			if ctx.Err() != nil {
				return false, ctx.Err()
			}
			continue
		}
		if raw.Settings, err = joinedSettings(raw.Settings, m.values[slug]); err != nil {
			return false, err
		}
		take, stayed, err := check.MakeTake(ctx, m.x.s.o.Code, cleaner, mod.files, raw)
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		if err != nil {
			lost := ShareMattered{Function: ref, Why: errtext.Of(err), Texts: []string{}}
			if mattered, ok := errors.AsType[*check.Mattered](err); ok {
				lost.Why, lost.Texts = mattered.Why, append(lost.Texts, mattered.Texts...)
			}
			m.out.Mattered = append(m.out.Mattered, lost)
			continue
		}
		text, err := json.MarshalIndent(take, "", "  ")
		if err != nil {
			return false, err
		}
		at := slug + "/" + name + ".json"
		if take.App != nil {
			at = slug + "/" + name + "." + strconv.FormatInt(take.App.Code, 10) + ".json"
		}
		m.recorded[at], fresh[ref], made = string(text)+"\n", true, true
		m.out.Stayed = append(m.out.Stayed, stayed...)
	}
	slices.Sort(m.out.Stayed)
	m.out.Stayed = slices.Compact(m.out.Stayed)
	return made, m.earlier(ctx, fresh)
}

func joinedSettings(of json.RawMessage, more map[string]json.RawMessage) (json.RawMessage, error) {
	if len(more) == 0 {
		return of, nil
	}
	all := map[string]json.RawMessage{}
	if len(of) > 0 {
		if err := json.Unmarshal(of, &all); err != nil {
			return nil, err
		}
	}
	maps.Copy(all, more)
	return json.Marshal(all)
}

// earlier keeps the takes of the version before that still replay: beside a new one the oldest, else all of them.
func (m *making) earlier(ctx context.Context, fresh map[string]bool) error {
	had := takesOf(m.c.base)
	kept := map[string]string{}
	codes := map[string]int64{}
	for _, at := range slices.Sorted(maps.Keys(had)) {
		if _, again := m.recorded[at]; again {
			continue
		}
		t, err := takes.Parse([]byte(had[at]))
		if err != nil {
			continue
		}
		slug, _, _ := strings.Cut(t.Ref, "#")
		mod := m.module(slug)
		if mod == nil {
			continue
		}
		res, _ := m.x.s.o.Code.PlayTake(ctx, mod.files, t, takes.Loose)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !res.OK {
			continue
		}
		var code int64
		if t.App != nil {
			code = t.App.Code
		}
		if !fresh[t.Ref] {
			m.recorded[at] = had[at]
			continue
		}
		if old, ok := codes[t.Ref]; t.App != nil && (!ok || code < old) {
			kept[t.Ref], codes[t.Ref] = at, code
		}
	}
	for _, at := range kept {
		m.recorded[at] = had[at]
	}
	return nil
}

// data cleans fixtures and tests with the stand-ins of the takes, and leaves out tests that then no longer pass.
func (m *making) data(ctx context.Context, cleaner *takes.Cleaner) error {
	public := filesOf(m.c.id, m.c.base)
	in, was := map[string]string{}, maps.Clone(m.files)
	for p, s := range m.files {
		if !ofServer(p) && (takes.IsTest(p) || takes.IsData(p) && public[p] != s) {
			in[p] = s
		}
	}
	maps.Copy(m.files, cleaner.Files(in))
	for _, c := range modules(m.files) {
		if m.same(c, was) {
			continue
		}
		failed := failing(m.x.s.o.Code.TestFiles(ctx, c.Slug, c.files))
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if len(failed) == 0 {
			continue
		}
		files := scripthost.Files{}
		for p := range c.files {
			files[p] = was[c.Dir()+"/"+p]
		}
		always := failing(m.x.s.o.Code.TestFiles(ctx, c.Slug, files))
		for p := range failed {
			at := c.Dir() + "/" + p
			if _, ok := m.files[at]; ok && !always[p] && takes.IsTest(p) {
				delete(m.files, at)
				m.out.LeftOut = append(m.out.LeftOut, at)
			}
		}
	}
	slices.Sort(m.out.LeftOut)
	return ctx.Err()
}

func (m *making) same(c codeOf, was map[string]string) bool {
	for p, s := range c.files {
		if was[c.Dir()+"/"+p] != s {
			return false
		}
	}
	return true
}

func failing(run skills.TestRun) map[string]bool {
	out := map[string]bool{}
	for _, r := range run.Results {
		if !r.OK {
			file, _, _ := strings.Cut(r.Name, " › ")
			out[file] = true
		}
	}
	return out
}

// read asks the code what it is. Code that is broken says nothing here; the check names what is wrong.
func (m *making) read(ctx context.Context) error {
	for _, c := range modules(m.files) {
		meta, _, _, err := m.x.s.o.Code.CheckProblems(ctx, c.files)
		if errors.Is(err, scripthost.ErrUnavailable) || ctx.Err() != nil {
			return errors.Join(err, ctx.Err())
		}
		if err != nil {
			continue
		}
		m.metas[c.Slug] = meta
	}
	return nil
}

func (m *making) pack(ctx context.Context, before *packfile.Pack) (map[string]string, error) {
	h, err := m.x.header(ctx, m.st, m.c, before, m.metas, m.recorded)
	if err != nil {
		return nil, err
	}
	m.out.Header = h
	placed, err := packfile.Packed(m.c.id, raw(m.files))
	if err != nil {
		m.refuse("place", "These files cannot go into a pack: "+errtext.Of(err)+".")
	}
	out := texts(placed)
	for p, s := range m.recorded {
		out[path.Join(packfile.TakesFolder, p)] = s
	}
	for _, p := range []string{packfile.IconFile, recipeFile} {
		if s, ok := m.c.base[p]; ok {
			out[p] = s
		}
	}
	if m.st.Recipe != nil && h.Server != nil {
		recipe := map[string]string{recipeFile: *m.st.Recipe}
		m.own.secrets(recipe)
		out[recipeFile] = m.own.without(recipe[recipeFile])
	}
	text, err := packfile.Write(h)
	if err != nil {
		m.refuse("header", "What was written about the pack cannot be kept. Use plain text.")
		text = nil
	}
	out[packfile.File] = string(text)
	names := map[string]string{}
	for _, o := range m.others {
		names[o.ID] = o.Name
	}
	out[packfile.ReadmeFile] = string(packfile.Readme(h, raw(out), names))
	m.out.Readme, m.out.Recipe = out[packfile.ReadmeFile], out[recipeFile]
	return out, nil
}

func (m *making) check(ctx context.Context, before *packfile.Pack, files map[string]string) error {
	bytes, o := raw(files), m.x.s.o
	pack, problems := packfile.Read(m.c.id, bytes, m.st.Source == sources.Community)
	rep, err := check.Pack(ctx, o.Code, before, pack, m.others)
	if err != nil {
		return err
	}
	if m.st.Source == sources.Community {
		problems = append(problems, check.Community(pack, m.others)...)
	}
	// The README says again what stands in the other files.
	written := maps.Clone(files)
	delete(written, packfile.ReadmeFile)
	m.out.Finds = m.own.finds(written, m.known, m.out.Header.Authors)
	for _, p := range slices.Concat(problems, rep.Problems) {
		open := (p.Code == "secret" || p.Code == "private") && slices.ContainsFunc(m.out.Finds, func(f takes.Find) bool { return f.File == p.File && f.Line == p.Line })
		if (p.Code == "secret" || p.Code == "private") && p.File == packfile.ReadmeFile {
			continue
		}
		if !open && !slices.Contains(m.out.Problems, p) {
			m.out.Problems = append(m.out.Problems, p)
		}
	}
	m.out.Look = append(m.out.Look, rep.Look...)
	m.out.Can, m.out.Missing = rep.Can, append(m.out.Missing, rep.Untested...)
	m.out.Constants = constants(m.files)
	m.out.Files = slices.Sorted(maps.Keys(files))
	for at, s := range files {
		if !utf8.ValidString(s) {
			m.out.Look = append(m.out.Look, at+" is no text. Nobody looked into it for what is private.")
		}
	}
	slices.Sort(m.out.Look)
	m.out.Digest = packfile.Digest(bytes)
	return nil
}
