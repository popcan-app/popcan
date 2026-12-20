package workspace

import (
	"cmp"
	"maps"
	"slices"
	"strings"
)

// Blob is a file as git keeps it.
type Blob struct {
	Hash string
	Mode uint32
}

// Tree is every file of a version of the workspace by its path.
type Tree map[string]Blob

// Changed lists the paths whose file differs between two trees, sorted.
func Changed(from, to Tree) []string {
	var out []string
	for p, b := range to {
		if from[p] != b {
			out = append(out, p)
		}
	}
	for p := range from {
		if _, ok := to[p]; !ok {
			out = append(out, p)
		}
	}
	slices.Sort(out)
	return out
}

func set(t Tree, p string, from Tree) {
	if b, ok := from[p]; ok {
		t[p] = b
	} else {
		delete(t, p)
	}
}

// Merge puts what draft changed since base on main. A path main changed too, to something else, is a
// conflict: the merged tree keeps the draft's file there. only, when given, picks the paths to take.
// rebased is the base that makes merged a draft of main: main, but for the conflicts' old files.
func Merge(base, main, draft Tree, only func(p string) bool) (merged, rebased Tree, conflicts []string) {
	merged, rebased = clone(main), clone(main)
	var taken []string
	for _, p := range Changed(base, draft) {
		if only != nil && !only(p) {
			continue
		}
		if main[p] == draft[p] {
			continue
		}
		set(merged, p, draft)
		set(rebased, p, base)
		taken = append(taken, p)
		if main[p] != base[p] {
			conflicts = append(conflicts, p)
		}
	}
	conflicts = append(append(conflicts, clashes(merged)...), misplaced(merged, taken)...)
	slices.Sort(conflicts)
	return merged, rebased, slices.Compact(conflicts)
}

// misplaced lists the files among paths that are in a module main deleted or keeps in another folder.
func misplaced(t Tree, paths []string) []string {
	var out []string
	var modules []Module
	for i, p := range paths {
		if i == 0 {
			modules = t.Modules()
		}
		m, _, ok := Split(p)
		if _, kept := t[p]; !ok || !kept {
			continue
		}
		if !slices.Contains(modules, m) || slices.ContainsFunc(modules, func(o Module) bool { return o.Slug == m.Slug && o != m }) {
			out = append(out, p)
		}
	}
	return out
}

func clone(t Tree) Tree {
	out := make(Tree, len(t))
	maps.Copy(out, t)
	return out
}

// clashes lists the files that stand where other files need a folder.
func clashes(t Tree) []string {
	var out []string
	for p := range t {
		for i, c := range p {
			if c != '/' {
				continue
			}
			if _, file := t[p[:i]]; file {
				out = append(out, p[:i])
			}
		}
	}
	slices.SortFunc(out, cmp.Compare[string])
	return slices.Compact(out)
}

// Under is the part of t below dir, with paths from dir.
func (t Tree) Under(dir string) Tree {
	out := Tree{}
	for p, b := range t {
		if rest, ok := strings.CutPrefix(p, dir+"/"); ok {
			out[rest] = b
		}
	}
	return out
}

// Modules lists the modules of t: folders under apps/, browser/ and workflows/ with an index.ts.
func (t Tree) Modules() []Module {
	var out []Module
	for p := range t {
		if m, rest, ok := Split(p); ok && rest == m.EntryFile() {
			out = append(out, m)
		}
	}
	slices.SortFunc(out, func(a, b Module) int {
		return cmp.Or(strings.Compare(a.Slug, b.Slug), strings.Compare(a.Dir(), b.Dir()))
	})
	return out
}

// Folders are the folders with files of the module slug, also without an entry.
func (t Tree) Folders(slug string) []string {
	seen := map[string]bool{}
	var out []string
	for p := range t {
		top, rest, _ := strings.Cut(p, "/")
		name, _, ok := strings.Cut(rest, "/")
		dir := top + "/" + name
		if !ok || seen[dir] {
			continue
		}
		seen[dir] = true
		if m, ok := ModuleAt(dir); ok && m.Slug == slug {
			out = append(out, dir)
		}
	}
	slices.Sort(out)
	return out
}
