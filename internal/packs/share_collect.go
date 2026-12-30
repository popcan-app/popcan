package packs

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/packs/sources"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/workspace"
)

const (
	sharedLib = "lib"
	// oldestPopcan is what a Popcan built from the branch main writes, which has no number itself.
	oldestPopcan = "0.1.0"
)

var (
	inQuotes = regexp.MustCompile("([\"'`])(\\.{1,2}/[^\"'`\\\\\\r\\n]{1,200})([\"'`])")
	released = regexp.MustCompile(`^v?([0-9]+\.[0-9]+\.[0-9]+)$`)
)

// collected is what a share begins with: the owner's files by their path in the workspace, before anything is cleaned.
type collected struct {
	id    string
	files map[string]string
	// sums say whether the code of a module is still the one of a run.
	sums map[string]string
	app  string
	// had is the installed pack the code came with, and base its untouched files by their path in the pack.
	had    *packfile.Header
	source string
	base   map[string]string
}

func (x *Sharer) source(ctx context.Context, id string) (sources.Source, error) {
	all, err := x.s.o.From.List(ctx)
	if err != nil {
		return sources.Source{}, err
	}
	i := slices.IndexFunc(all, func(s sources.Source) bool { return s.ID == id })
	if i < 0 {
		return sources.Source{}, ErrNotFound
	}
	return all[i], nil
}

func (x *Sharer) newest(ctx context.Context, source, id string) (*packfile.Pack, error) {
	p, err := x.s.o.From.Pack(ctx, source, id)
	if errors.Is(err, sources.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func versionOf(p *packfile.Pack) int {
	if p == nil {
		return 0
	}
	return p.Version
}

func (x *Sharer) collect(ctx context.Context, slug string) (*collected, error) {
	where, err := x.o.Where(ctx, slug)
	if err != nil {
		return nil, err
	}
	if len(where) == 0 {
		return nil, ErrNotFound
	}
	c := &collected{id: slug, base: map[string]string{}, sums: map[string]string{}}
	r, err := x.s.PackOf(ctx, slug)
	if err == nil && r == nil && ofServer(where[0]+"/") {
		r, err = x.s.row(ctx, slug)
	}
	if err != nil {
		return nil, err
	}
	if r != nil {
		h := headerOf(*r)
		c.id, c.had, c.source = r.ID, &h, r.Source
		if c.base, err = x.s.base(ctx, r.ID); err != nil {
			return nil, err
		}
		where = slices.Compact(slices.Sorted(slices.Values(append(where, folders(filesOf(c.base))...))))
	}
	if c.files, err = x.s.mine(ctx, where); err != nil {
		return nil, err
	}
	maps.DeleteFunc(c.files, func(p, _ string) bool { return strings.HasSuffix(p, "/"+skills.TapesFile) })
	shared, err := x.s.o.Workspace.Files(ctx, []string{workspace.Shared})
	if err != nil {
		return nil, err
	}
	for _, m := range modules(c.files) {
		c.sums[m.Slug] = digest(m.files)
		inlined := inline(m.files, shared)
		for p := range m.files {
			delete(c.files, m.Dir()+"/"+p)
		}
		for p, s := range inlined {
			c.files[m.Dir()+"/"+p] = s
		}
		if m.Kind == workspace.App {
			c.app = m.Name
		}
	}
	return c, nil
}

// inline puts what a module uses of shared/ into its lib/, and makes the imports follow.
func inline(files, shared map[string]string) map[string]string {
	used := workspace.Closure(files, func(p string) (string, bool) {
		s, ok := shared[workspace.Shared+"/"+p]
		return s, ok
	})
	if len(used) == 0 {
		return files
	}
	to := sharedLib
	for p := range used {
		if _, taken := files[sharedLib+"/"+p]; taken {
			to = sharedLib + "/" + workspace.Shared
		}
	}
	up := strings.TrimSuffix(workspace.SharedUp, "/")
	follow := func(at, now, src string) string {
		return inQuotes.ReplaceAllStringFunc(src, func(m string) string {
			spec := m[1 : len(m)-1]
			rest, ok := strings.CutPrefix(path.Join(path.Dir(at), spec), up+"/")
			if !ok || !slices.ContainsFunc(slices.Collect(maps.Keys(used)), func(p string) bool {
				return p == rest || strings.TrimSuffix(p, path.Ext(p)) == rest || strings.HasPrefix(p, rest+"/index.")
			}) {
				return m
			}
			return m[:1] + relative(path.Dir(now), path.Join(to, rest)) + m[len(m)-1:]
		})
	}
	out := make(map[string]string, len(files)+len(used))
	for p, s := range files {
		out[p] = follow(p, p, s)
	}
	for p, s := range used {
		now := to + "/" + p
		out[now] = follow(up+"/"+p, now, s)
	}
	return out
}

// relative is the import of a file of a module, written in the folder from of it.
func relative(from, file string) string {
	var a []string
	if from != "." && from != "" {
		a = strings.Split(from, "/")
	}
	b := strings.Split(file, "/")
	for len(a) > 0 && len(b) > 1 && a[0] == b[0] {
		a, b = a[1:], b[1:]
	}
	if len(a) == 0 {
		return "./" + strings.Join(b, "/")
	}
	return strings.Repeat("../", len(a)) + strings.Join(b, "/")
}

// header is pack.yaml as far as Popcan knows it. What people write in it comes from the owner, else from the version before.
func (x *Sharer) header(ctx context.Context, st shareState, c *collected, before *packfile.Pack, metas map[string]skills.Meta, recorded map[string]string) (packfile.Header, error) {
	var h packfile.Header
	switch {
	case c.had != nil:
		h = *c.had
	case before != nil:
		h = before.Header
	}
	h.News, h.Broken = "", nil
	if c.had == nil && before == nil {
		for _, slug := range slices.Sorted(maps.Keys(metas)) {
			h.Name, h.Text = oneLine(metas[slug].Name, 40), oneLine(metas[slug].Description, 140)
			break
		}
		if h.Name == "" {
			h.Name = c.id
		}
	}
	if o := st.Header; o != nil {
		if o.Name != "" {
			h.Name, h.Text = o.Name, o.Text
			h.Authors, h.Licence, h.From, h.Setup, h.Server = o.Authors, o.Licence, o.From, o.Setup, o.Server
		}
		h.News = o.News
	}
	h.ID, h.Format, h.Version, h.App = c.id, packfile.Format, 1, nil
	switch {
	case before != nil:
		h.Version = before.Version + 1
	case c.had != nil && c.source == st.Source:
		h.Version = c.had.Version + 1
	}
	h.Popcan = oldestPopcan
	if m := released.FindStringSubmatch(x.s.o.Version); m != nil {
		h.Popcan = m[1]
	}
	if len(h.Authors) == 0 {
		fork, err := x.o.Out.Fork(ctx, st.Source)
		if err != nil && !errors.Is(err, sources.ErrNotFound) {
			return h, err
		}
		if err == nil {
			h.Authors = []packfile.Author{{GitHub: fork.Login}}
		}
	}
	if c.had != nil && c.source != st.Source {
		if err := x.fromElsewhere(ctx, c, &h); err != nil {
			return h, err
		}
	}
	if st.Source == sources.Community {
		h.Licence = ""
	}
	if c.app != "" {
		return h, x.app(ctx, c, before, recorded, &h)
	}
	return h, nil
}

// fromElsewhere names the source a pack came from when it is shared with another one.
func (x *Sharer) fromElsewhere(ctx context.Context, c *collected, h *packfile.Header) error {
	src, err := x.source(ctx, c.source)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil || slices.ContainsFunc(h.From, func(o packfile.Inside) bool { return o.Address == src.Address }) {
		return err
	}
	licence := c.had.Licence
	if c.source == sources.Community {
		licence = "Apache-2.0"
	}
	h.From = append(slices.Clone(h.From), packfile.Inside{Address: src.Address, Licence: licence, What: "The pack this one was made from."})
	return nil
}

func (x *Sharer) app(ctx context.Context, c *collected, before *packfile.Pack, recorded map[string]string, h *packfile.Header) error {
	here, err := x.s.o.Phone.App(ctx, c.app)
	if err != nil {
		return err
	}
	a := packfile.PhoneApp{Package: c.app, Signers: []string{}, From: here.Code}
	add := func(list []string) {
		for _, s := range list {
			if s = strings.ToLower(strings.ReplaceAll(s, ":", "")); !slices.Contains(a.Signers, s) {
				a.Signers = append(a.Signers, s)
			}
		}
	}
	add(here.Signers)
	for _, old := range []*packfile.Header{c.had, headerIn(before)} {
		if old != nil && old.App != nil {
			add(old.App.Signers)
			if old.App.From > 0 && (a.From == 0 || old.App.From < a.From) {
				a.From = old.App.From
			}
		}
	}
	takes := map[string][]byte{}
	for p, s := range recorded {
		takes[p] = []byte(s)
	}
	if a.Tried = packfile.TriedOf(takes); a.Tried == nil {
		a.Tried = []packfile.Tried{}
	}
	for _, t := range a.Tried {
		a.From = min(a.From, t.Code)
	}
	h.App = &a
	return nil
}

func headerIn(p *packfile.Pack) *packfile.Header {
	if p == nil {
		return nil
	}
	return &p.Header
}

func oneLine(s string, most int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > most {
		s = strings.TrimSpace(string(r[:most]))
	}
	return s
}

func readmeOf(h packfile.Header, fns []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n%s\n", h.Name, h.Text)
	if h.App != nil {
		fmt.Fprintf(&b, "\nYou need the app %s on the phone.\n", h.App.Package)
	}
	if len(fns) > 0 {
		b.WriteString("\nWhat it has:\n\n")
		for _, f := range fns {
			b.WriteString("- " + f + "\n")
		}
	}
	return b.String()
}
