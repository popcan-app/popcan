package npmget

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

const (
	// MinAge is how long a version must have been published before a module may use it.
	MinAge      = 7 * 24 * time.Hour
	maxAttempts = 8
)

// native names packages that exist to build or load native code.
var native = []string{"node-gyp", "node-gyp-build", "node-pre-gyp", "@mapbox/node-pre-gyp", "prebuild-install", "bindings", "nan", "node-addon-api", "cmake-js"}

var installScripts = []string{"preinstall", "install", "postinstall"}

type pick struct {
	v Version
	m *Manifest
}

type resolver struct {
	reg    registry
	now    time.Time
	closes func(ctx context.Context, name, version string) bool
	docs   map[string]*Packument
	forced map[string]Version
}

type conflict struct {
	name   string
	ranges []Range
	texts  []string
}

// resolve picks one version of every package the pins need: each pin as written, each dependency the highest
// version its ranges allow that is at least MinAge old or closes a known hole. A package appears once; when two ranges disagree, the
// highest version both allow is tried before giving up.
func (r *resolver) resolve(ctx context.Context, pins Pins) (map[string]pick, error) {
	r.docs, r.forced = map[string]*Packument{}, map[string]Version{}
	for range maxAttempts {
		picks, c, err := r.once(ctx, pins)
		if err != nil || c == nil {
			return picks, err
		}
		if _, pinned := pins[c.name]; pinned {
			return nil, fmt.Errorf("%w: %s is pinned at %s but another package needs %s", ErrConflict, c.name, pins[c.name], strings.Join(c.texts, " and "))
		}
		v, ok := r.best(ctx, c.name, r.docs[c.name], c.ranges...)
		if prev, seen := r.forced[c.name]; !ok || seen && prev.Compare(v) == 0 {
			return nil, fmt.Errorf("%w: no version of %s that is a week old satisfies %s", ErrConflict, c.name, strings.Join(c.texts, " and "))
		}
		r.forced[c.name] = v
	}
	return nil, fmt.Errorf("%w: the versions of the packages do not settle", ErrConflict)
}

func (r *resolver) doc(ctx context.Context, name string) (*Packument, error) {
	if d, ok := r.docs[name]; ok {
		return d, nil
	}
	if len(r.docs) >= 2*MaxPackages {
		return nil, fmt.Errorf("%w: more than %d packages", ErrTooLarge, MaxPackages)
	}
	d, err := r.reg.packument(ctx, name)
	if err != nil {
		return nil, err
	}
	r.docs[name] = d
	return d, nil
}

// ripe says whether a version has been out long enough, or closes a known hole of one that is installed.
func (r *resolver) ripe(ctx context.Context, name string, d *Packument, v string) bool {
	t, ok := d.Time[v]
	return ok && (!t.After(r.now.Add(-MinAge)) || r.closes != nil && r.closes(ctx, name, v))
}

func (r *resolver) best(ctx context.Context, name string, d *Packument, ranges ...Range) (Version, bool) {
	var best Version
	found := false
	for text, m := range d.Versions {
		v, err := ParseVersion(text)
		if err != nil || m == nil {
			continue
		}
		ok := true
		for _, rg := range ranges {
			ok = ok && rg.Satisfies(v)
		}
		if ok && (!found || v.Compare(best) > 0) && r.ripe(ctx, name, d, text) {
			best, found = v, true
		}
	}
	return best, found
}

func (r *resolver) once(ctx context.Context, pins Pins) (map[string]pick, *conflict, error) {
	picks := map[string]pick{}
	wants := map[string]*conflict{}
	var order []string
	for _, name := range pins.Names() {
		d, err := r.doc(ctx, name)
		if err != nil {
			return nil, nil, err
		}
		m, ok := d.Versions[pins[name]]
		if !ok || m == nil {
			return nil, nil, fmt.Errorf("%w: %s has no version %s", ErrNotFound, name, pins[name])
		}
		if !r.ripe(ctx, name, d, pins[name]) {
			return nil, nil, fmt.Errorf("%w: %s@%s is younger than a week", ErrYoung, name, pins[name])
		}
		v, _ := ParseVersion(pins[name])
		picks[name] = pick{v: v, m: m}
		order = append(order, name)
	}
	for i := 0; i < len(order); i++ {
		from := order[i]
		deps := dependencies(picks[from].m)
		for _, name := range slices.Sorted(maps.Keys(deps)) {
			text := deps[name]
			if !ValidName(name) {
				return nil, nil, fmt.Errorf("%w: %s depends on %q, which is not a package of the registry", ErrRefused, from, clipText(name))
			}
			rg, err := ParseRange(text)
			if err != nil {
				return nil, nil, fmt.Errorf("%w: %s depends on %s %q, which is not a version range of the registry", ErrRefused, from, name, clipText(text))
			}
			w := wants[name]
			if w == nil {
				w = &conflict{name: name}
				wants[name] = w
			}
			w.ranges, w.texts = append(w.ranges, rg), append(w.texts, fmt.Sprintf("%q (%s)", clipText(text), from))
			if p, ok := picks[name]; ok {
				if !rg.Satisfies(p.v) {
					return nil, w, nil
				}
				continue
			}
			d, err := r.doc(ctx, name)
			if err != nil {
				return nil, nil, err
			}
			v, ok := r.forced[name]
			if !ok || !rg.Satisfies(v) {
				if v, ok = r.best(ctx, name, d, rg); !ok {
					return nil, nil, fmt.Errorf("%w: no version of %s that is a week old satisfies %q (%s)", ErrConflict, name, clipText(text), from)
				}
			}
			picks[name] = pick{v: v, m: d.Versions[v.String()]}
			order = append(order, name)
			if len(picks) > MaxPackages {
				return nil, nil, fmt.Errorf("%w: the packages need more than %d packages", ErrTooLarge, MaxPackages)
			}
		}
	}
	return picks, nil, nil
}

// dependencies are what a package needs installed: its dependencies and the peers it does not mark optional.
// Optional dependencies are left out, as npm does when they cannot be installed.
func dependencies(m *Manifest) map[string]string {
	out := map[string]string{}
	maps.Copy(out, m.Dependencies)
	for name, text := range m.PeerDependencies {
		var meta struct {
			Optional bool `json:"optional"`
		}
		_ = json.Unmarshal(m.PeerDependenciesMeta[name], &meta)
		if _, dep := out[name]; !dep && !meta.Optional {
			out[name] = text
		}
	}
	for name := range m.OptionalDependencies {
		delete(out, name)
	}
	return out
}

// vet checks what the registry says of one package before anything of it is downloaded.
func vet(reg registry, name string, p pick) (Entry, error) {
	m := p.m
	at := name + "@" + p.v.String()
	switch {
	case m.Name != "" && m.Name != name || m.Version != "" && m.Version != p.v.String():
		return Entry{}, fmt.Errorf("%w: the registry's %s calls itself %s@%s", ErrRefused, at, clipText(m.Name), clipText(m.Version))
	case m.HasInstallScript:
		return Entry{}, fmt.Errorf("%w: %s runs a script when it is installed", ErrScripts, at)
	case truthy(m.GypFile) || truthy(m.Binary):
		return Entry{}, fmt.Errorf("%w: %s builds native code", ErrNative, at)
	case truthy(m.BundleDependencies) || truthy(m.BundledDependencies):
		return Entry{}, fmt.Errorf("%w: %s bundles packages of its own", ErrNative, at)
	}
	for _, s := range installScripts {
		if _, ok := m.Scripts[s]; ok {
			return Entry{}, fmt.Errorf("%w: %s has a %s script", ErrScripts, at, s)
		}
	}
	for dep := range dependencies(m) {
		if slices.Contains(native, dep) {
			return Entry{}, fmt.Errorf("%w: %s depends on %s, which builds native code", ErrNative, at, dep)
		}
	}
	licence, ok := LicenceOK(m.License, m.Licenses)
	if !ok {
		return Entry{}, fmt.Errorf("%w: %s is licensed %q; allowed are %s", ErrLicence, at, clipText(licence), strings.Join(Licences, ", "))
	}
	if len(sha512Of(m.Dist.Integrity)) == 0 {
		return Entry{}, fmt.Errorf("%w: the registry gives %s no SHA-512 integrity", ErrIntegrity, at)
	}
	e := Entry{Name: name, Version: p.v.String(), Integrity: m.Dist.Integrity, Licence: licence, Dependencies: map[string]string{}}
	e.Resolved = reg.tarballURL(Entry{Name: name, Version: e.Version, Resolved: m.Dist.Tarball})
	return e, nil
}

// truthy says whether a JSON value is set to something: true, a non-empty list, object or text.
func truthy(raw json.RawMessage) bool {
	s := strings.TrimSpace(string(raw))
	switch s {
	case "", "null", "false", "[]", "{}", `""`, "0":
		return false
	}
	return true
}
