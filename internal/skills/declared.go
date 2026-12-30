package skills

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/declare"
	"github.com/popcan-app/popcan/internal/hooks"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/store/db"
)

const declaredEntry = "popcan-declared.ts"

// declaredIn are the declaration files of a skill, without what it loads from shared/.
func declaredIn(files scripthost.Files) []string {
	return slices.DeleteFunc(slices.Clone(declare.Files), func(f string) bool { _, ok := files[f]; return !ok })
}

// declared reads what the declaration files export. They run apart from index.ts, so the code of a run never loads them
// for this and the skill's own meta cannot claim a declaration.
func (s *Service) declared(ctx context.Context, files scripthost.Files, meta Meta) (*declare.Declared, error) {
	names := declaredIn(files)
	if len(names) == 0 {
		return nil, nil
	}
	var src strings.Builder
	var all []string
	for i, f := range names {
		fmt.Fprintf(&src, "import * as d%d from %q;\n", i, "./"+strings.TrimSuffix(f, ".ts"))
		all = append(all, "d"+strconv.Itoa(i))
	}
	fmt.Fprintf(&src, `export const meta = { declared: [%s].flatMap((m) => Object.values(m)).flat().filter((v: any) => v && typeof v === "object" && "__popcan" in v) };`, strings.Join(all, ", "))
	with := maps.Clone(files)
	with[declaredEntry] = src.String()
	d, err := s.host.Describe(ctx, with, declaredEntry, scripthost.Env{Modules: s.stubModules(), Limits: scripthost.Limits{Timeout: 10 * time.Second}})
	if err != nil {
		return nil, err
	}
	var out struct {
		Declared json.RawMessage `json:"declared"`
	}
	if json.Unmarshal(d.Meta, &out) != nil {
		return nil, fmt.Errorf("%w: %s", ErrInvalid, strings.Join(names, ", "))
	}
	got, err := declare.Parse(out.Declared, meta.App, meta.Apps)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrInvalid, strings.TrimPrefix(err.Error(), declare.ErrInvalid.Error()+": "))
	}
	if got.Empty() {
		return nil, nil
	}
	return &got, nil
}

func (m Meta) declared() declare.Declared {
	if m.Declared == nil {
		return declare.Declared{}
	}
	return *m.Declared
}

// InForce is what the owner agreed to for every skill: the declaration of its latest approval. What a newer version
// declares has no effect before it is approved. Hooks have the values of the settings they take.
func (s *Service) InForce(ctx context.Context) (map[string]declare.Declared, error) {
	all, err := InForce(ctx, s.q)
	if err != nil {
		return nil, err
	}
	return s.withSettings(ctx, all)
}

// InForce reads the same before there is a Service, for what has to hold from the start of the server.
func InForce(ctx context.Context, q *db.Queries) (map[string]declare.Declared, error) {
	rows, err := q.ListDeclared(ctx, "")
	if err != nil {
		return nil, ErrStorage
	}
	out := map[string]declare.Declared{}
	seen := map[string]bool{}
	for _, r := range rows {
		if seen[r.Slug] {
			continue
		}
		seen[r.Slug] = true
		if d := declare.Decode(r.Declared); !d.Empty() {
			out[r.Slug] = d
		}
	}
	return out, nil
}

func (s *Service) inForce(ctx context.Context, slug string) (declare.Declared, error) {
	rows, err := s.q.ListDeclared(ctx, slug)
	if err != nil {
		return declare.Declared{}, ErrStorage
	}
	if len(rows) == 0 {
		return declare.Declared{}, nil
	}
	return declare.Decode(rows[0].Declared), nil
}

// OnDeclared runs after what is in force may have changed. It must be safe to run at any time.
func (s *Service) OnDeclared(f func(ctx context.Context)) {
	s.mu.Lock()
	s.onDeclared = append(s.onDeclared, f)
	s.mu.Unlock()
}

func (s *Service) declaredChanged(ctx context.Context) {
	s.mu.RLock()
	fs := slices.Clone(s.onDeclared)
	s.mu.RUnlock()
	for _, f := range fs {
		f(context.WithoutCancel(ctx))
	}
}

// meetsOthers says where d meets what is there already: slots other skills use or an entry fills, and apps other skills
// declare too. was is what is in force for the skill itself.
func (s *Service) meetsOthers(ctx context.Context, slug string, was, d declare.Declared) ([]string, error) {
	all, err := s.InForce(ctx)
	if err != nil {
		return nil, err
	}
	delete(all, slug)
	slugs := slices.Sorted(maps.Keys(all))
	var out []string
	for _, sl := range d.Slots {
		var with, other []string
		for _, o := range slugs {
			if x, ok := all[o].Slot(sl.Key); ok && x.Kind == sl.Kind {
				with = append(with, o)
			} else if ok {
				other = append(other, o)
			}
		}
		_, had := was.Slot(sl.Key)
		switch {
		case len(other) > 0:
			out = append(out, "The Stash slot "+sl.Key+" will not work for this skill: "+strings.Join(other, ", ")+" uses it for something else")
		case len(with) > 0:
			out = append(out, "The Stash slot "+sl.Key+" is the same one that "+strings.Join(with, ", ")+" uses")
		case !had && s.deps.SlotFilled != nil && s.deps.SlotFilled(ctx, sl.Key):
			out = append(out, "The Stash slot "+sl.Key+" is already filled, and this skill will use what is in it")
		}
	}
	also := func(app, what string, has func(declare.Declared) bool) {
		for _, o := range slugs {
			if has(all[o]) {
				out = append(out, o+" also declares the "+what+" of "+app+"; the limits of both hold, for the rest the skill of the app itself comes first")
			}
		}
	}
	for _, n := range d.Networks {
		also(n.App, "network", func(x declare.Declared) bool {
			return slices.ContainsFunc(x.Networks, func(y declare.DeclaredNetwork) bool { return y.App == n.App })
		})
	}
	for _, m := range d.Media {
		also(m.App, "camera and sound", func(x declare.Declared) bool {
			return slices.ContainsFunc(x.Media, func(y declare.DeclaredMedia) bool { return y.App == m.App })
		})
	}
	return out, nil
}

// widensDeclared says what of a new declaration the owner has not agreed to yet.
func (s *Service) widensDeclared(ctx context.Context, slug string, next declare.Declared) ([]string, error) {
	old, err := s.inForce(ctx, slug)
	if err != nil {
		return nil, err
	}
	fresh := declare.Declared{
		Slots: slices.DeleteFunc(slices.Clone(next.Slots), func(sl declare.DeclaredSlot) bool { _, had := old.Slot(sl.Key); return had }),
		Networks: slices.DeleteFunc(slices.Clone(next.Networks), func(n declare.DeclaredNetwork) bool {
			return slices.ContainsFunc(old.Networks, func(x declare.DeclaredNetwork) bool { return x.App == n.App })
		}),
		Media: slices.DeleteFunc(slices.Clone(next.Media), func(m declare.DeclaredMedia) bool {
			return slices.ContainsFunc(old.Media, func(x declare.DeclaredMedia) bool { return x.App == m.App })
		}),
	}
	met, err := s.meetsOthers(ctx, slug, old, fresh)
	return append(declare.Widens(old, next), met...), err
}

// slotFor is the approved slot a run may ask for.
func (s *Service) slotFor(ctx context.Context, slug, key string) (declare.DeclaredSlot, error) {
	d, err := s.inForce(ctx, slug)
	if err != nil {
		return declare.DeclaredSlot{}, err
	}
	sl, ok := d.Slot(key)
	if !ok {
		return declare.DeclaredSlot{}, askErr("the owner has not approved the Stash slot %s for this skill; export it from stash.ts and have the version approved", strconv.Quote(truncate(key, 64)))
	}
	return sl, nil
}

// defineJS marks what a define function was given, so the server can tell a declaration from any other export.
func defineJS(kind string) scripthost.Func {
	return scripthost.Func{JS: `function (spec) {
  if (spec !== undefined && (spec === null || typeof spec !== "object" || Array.isArray(spec))) throw new Error("a declaration takes an object");
  return Object.freeze(Object.assign({}, spec, { __popcan: ` + strconv.Quote(kind) + ` }));
}`}
}

func declareModules() map[string]scripthost.Module {
	return map[string]scripthost.Module{
		"stash":   {"defineAccount": defineJS(declare.KindAccount), "defineSecret": defineJS(declare.KindSecret), "defineCard": defineJS(declare.KindCard)},
		"network": {"defineNetwork": defineJS("network")},
		"media":   {"defineMedia": defineJS("media")},
		"hooks":   hookDefines(),
	}
}

func hookDefines() scripthost.Module {
	m := scripthost.Module{}
	for kind := range declare.HookKinds {
		m[kind] = defineJS(kind)
	}
	return m
}

// checkHooks: a hook starts a function the skill has, and that function may read what the hook gives it.
func checkHooks(meta Meta, fns []scripthost.FnSpec) error {
	for _, h := range meta.declared().Hooks {
		i := slices.IndexFunc(fns, func(f scripthost.FnSpec) bool { return f.Name == h.Run })
		if i < 0 {
			return fmt.Errorf("%w: tasks.ts starts %s, which index.ts does not export", ErrInvalid, h.Run)
		}
		if fns[i].View != nil {
			return fmt.Errorf("%w: tasks.ts starts %s, which is a view; Popcan draws it by itself", ErrInvalid, h.Run)
		}
		if need := hooks.Need(h.On); !slices.Contains(fns[i].Needs, need) {
			return fmt.Errorf("%w: tasks.ts starts %s on %s, so the function needs %q", ErrInvalid, h.Run, h.Text(), need)
		}
	}
	return nil
}

// reviewDeclared compares what waits with what is in force.
func (s *Service) reviewDeclared(ctx context.Context, rv *SkillReview, meta Meta) error {
	old, err := s.inForce(ctx, rv.Slug)
	if err != nil {
		return err
	}
	next := meta.declared()
	rv.Declared = compareSets(old.Words(), next.Words())
	rv.Missed = next.Missed()
	met, err := s.meetsOthers(ctx, rv.Slug, old, next)
	rv.Declared.Added = append(rv.Declared.Added, met...)
	return err
}

// geometry is the screen a run of the skill asks for.
func (s *Service) Geometry(ctx context.Context, slug string) (declare.DeclaredDisplay, bool) {
	d, err := s.inForce(ctx, slug)
	if err != nil {
		return declare.DeclaredDisplay{}, false
	}
	return d.DisplayFor()
}

// NetworkFor and MediaFor are what is in force for an app. The skill made for the app comes before others that only move to it.
func pickFor[T any](all map[string]declare.Declared, items func(declare.Declared) []T, app func(T) string) map[string]T {
	out := map[string]T{}
	owner := map[string]string{}
	for _, slug := range slices.Sorted(maps.Keys(all)) {
		for _, it := range items(all[slug]) {
			a := app(it)
			if _, ok := out[a]; ok && (owner[a] == AppSlug(a) || slug != AppSlug(a)) {
				continue
			}
			out[a], owner[a] = it, slug
		}
	}
	return out
}

// NetworkFor also keeps the limits any of the skills declared for an app: offline and not inspected.
func NetworkFor(all map[string]declare.Declared) map[string]declare.DeclaredNetwork {
	out := pickFor(all, func(d declare.Declared) []declare.DeclaredNetwork { return d.Networks }, func(n declare.DeclaredNetwork) string { return n.App })
	for _, d := range all {
		for _, n := range d.Networks {
			o := out[n.App]
			if n.Transport == declare.Offline && o.Transport != declare.Offline {
				o = declare.DeclaredNetwork{App: n.App, Transport: declare.Offline, Inspect: o.Inspect}
			}
			if n.Inspect != nil && !*n.Inspect {
				o.Inspect = n.Inspect
			}
			out[n.App] = o
		}
	}
	return out
}

// MediaFor also keeps a camera or microphone off that any of the skills switched off for an app.
func MediaFor(all map[string]declare.Declared) map[string]declare.DeclaredMedia {
	out := pickFor(all, func(d declare.Declared) []declare.DeclaredMedia { return d.Media }, func(m declare.DeclaredMedia) string { return m.App })
	for _, d := range all {
		for _, m := range d.Media {
			o := out[m.App]
			if m.Camera == declare.MediaDisabled {
				o.Camera = m.Camera
			}
			if m.Microphone == declare.MediaDisabled {
				o.Microphone = m.Microphone
			}
			out[m.App] = o
		}
	}
	return out
}

// networkReady lets a run start only when the network it declared is there.
func (s *Service) networkReady(ctx context.Context, slug string) error {
	if s.deps.NetworkReady == nil {
		return nil
	}
	d, err := s.inForce(ctx, slug)
	if err != nil || len(d.Networks) == 0 {
		return err
	}
	if why := s.deps.NetworkReady(ctx, d.Networks); why != "" {
		return fmt.Errorf("%w: %s", scripthost.ErrScript, cmp.Or(why, "the network is not ready"))
	}
	return nil
}
