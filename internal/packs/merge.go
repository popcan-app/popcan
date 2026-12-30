package packs

import (
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/workspace"
)

const (
	mine   = "mine"
	theirs = "new"
	joined = "joined"
	join   = "join"

	whyBoth       = "both"
	whyMineGone   = "mine-deleted"
	whyNewGone    = "new-deleted"
	whyBothAdded  = "both-added"
	whyDropped    = "folder-dropped"
	whyMigrations = "migrations"
	whyFailing    = "failing"
)

// sides are the files of a pack by their path in the workspace: as installed, as the owner has them, as the source offers them.
type sides struct{ base, mine, next map[string]string }

type merged struct {
	files   map[string]string
	changes []Change
}

func (m merged) open() bool {
	return slices.ContainsFunc(m.changes, func(c Change) bool { return c.Conflict && c.Choice == "" })
}

// gone are the files of the owner that have to go for the merged state.
func (m merged) gone(have map[string]string) []string {
	var out []string
	for _, p := range slices.Sorted(maps.Keys(have)) {
		if _, stays := m.files[p]; !stays {
			out = append(out, p)
		}
	}
	return out
}

func sum(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

func tree(files map[string]string) workspace.Tree {
	t := make(workspace.Tree, len(files))
	for p, s := range files {
		t[p] = workspace.Blob{Hash: sum(s)}
	}
	return t
}

// folderOf is the folder of a module, a page for visitors or a server app: two levels deep in every case.
func folderOf(p string) string {
	parts := strings.SplitN(p, "/", 3)
	if len(parts) < 3 {
		return ""
	}
	return parts[0] + "/" + parts[1]
}

func folders(files ...map[string]string) []string {
	seen := map[string]bool{}
	for _, f := range files {
		for p := range f {
			if d := folderOf(p); d != "" {
				seen[d] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(seen))
}

// Folders are the folders of the workspace these files belong to, a module or a server app each.
func Folders(files map[string]string) []string { return folders(files) }

func ofServer(p string) bool { return strings.HasPrefix(p, workspace.Server+"/") }

func code(files map[string]string) map[string]string {
	out := map[string]string{}
	for p, s := range files {
		if !ofServer(p) {
			out[p] = s
		}
	}
	return out
}

func installed(p packfile.Pack) map[string]string {
	out := map[string]string{}
	for at, b := range p.Installed() {
		out[at] = string(b)
	}
	return out
}

func put(to map[string]string, p string, from map[string]string) {
	if s, ok := from[p]; ok {
		to[p] = s
	} else {
		delete(to, p)
	}
}

// merge puts the new version under the changes of the owner. choices answer conflicts by path, and texts are what an agent
// made of the files it joined; one that is missing there was deleted.
func merge(s sides, choices, texts map[string]string) merged {
	was, own, next := tree(s.base), tree(s.mine), tree(s.next)
	both, _, clashes := workspace.Merge(was, own, next, nil)
	out := merged{files: map[string]string{}}
	for p, b := range both {
		if b == next[p] {
			out.files[p] = s.next[p]
		} else {
			out.files[p] = s.mine[p]
		}
	}
	byMe, byThem := workspace.Changed(was, own), workspace.Changed(was, next)

	offered := folders(s.next)
	dropped := map[string]bool{}
	for _, dir := range folders(s.base, s.mine) {
		if slices.Contains(offered, dir) {
			continue
		}
		dropped[dir] = true
		kept := slices.ContainsFunc(byMe, func(p string) bool {
			_, there := s.mine[p]
			return there && folderOf(p) == dir
		})
		stays := kept && choices[dir] == mine
		for p := range s.mine {
			if folderOf(p) == dir {
				delete(out.files, p)
				if stays {
					out.files[p] = s.mine[p]
				}
			}
		}
		if kept {
			c := Change{Path: dir, Mine: true, New: true, Conflict: true, Why: whyDropped, Offers: []string{mine, theirs}}
			if x := choices[dir]; x == mine || x == theirs {
				c.Choice = x
			}
			out.changes = append(out.changes, c)
		}
	}

	all := append(slices.Clone(byMe), byThem...)
	slices.Sort(all)
	for _, p := range slices.Compact(all) {
		if dropped[folderOf(p)] {
			continue
		}
		c := Change{Path: p, Mine: slices.Contains(byMe, p), New: slices.Contains(byThem, p)}
		_, inBase := s.base[p]
		_, inMine := s.mine[p]
		_, inNext := s.next[p]
		if slices.Contains(clashes, p) && own[p] != next[p] {
			c.Conflict = true
			switch {
			case !inMine:
				c.Why = whyMineGone
			case !inNext:
				c.Why = whyNewGone
			case !inBase:
				c.Why = whyBothAdded
			default:
				c.Why = whyBoth
			}
			out.answer(&c, s, choices, texts)
		}
		out.changes = append(out.changes, c)
	}
	if slices.ContainsFunc(out.changes, func(c Change) bool { return c.Choice == joined }) {
		out.take(s, texts)
	}
	slices.SortFunc(out.changes, func(a, b Change) int { return strings.Compare(a.Path, b.Path) })
	return out
}

// take brings what an agent changed beside the files it was asked to join.
func (m *merged) take(s sides, texts map[string]string) {
	all := maps.Clone(code(m.files))
	maps.Copy(all, code(texts))
	for p := range all {
		i := slices.IndexFunc(m.changes, func(c Change) bool { return c.Path == p || c.Path == folderOf(p) })
		if i >= 0 && m.changes[i].Conflict {
			continue
		}
		was, had := m.files[p]
		now, has := texts[p]
		if had == has && was == now {
			continue
		}
		put(m.files, p, texts)
		if i < 0 {
			_, base := s.base[p]
			m.changes = append(m.changes, Change{Path: p, Mine: true, New: !base})
		} else {
			m.changes[i].Mine = true
		}
	}
}

// answer takes the choice for a conflict, when there is one it takes.
func (m *merged) answer(c *Change, s sides, choices, texts map[string]string) {
	if c.Offers == nil {
		c.Offers = []string{mine, theirs}
		if !ofServer(c.Path) {
			c.Offers = append(c.Offers, join)
		}
	}
	switch x := choices[c.Path]; {
	case x == mine && slices.Contains(c.Offers, mine):
		c.Choice = mine
		put(m.files, c.Path, s.mine)
	case x == theirs && slices.Contains(c.Offers, theirs):
		c.Choice = theirs
		put(m.files, c.Path, s.next)
	case x == joined && slices.Contains(c.Offers, join) && texts != nil:
		c.Choice = joined
		put(m.files, c.Path, texts)
	}
}

// refuse makes a conflict of a change, or another one of a conflict.
func (m *merged) refuse(p, why string, offers []string, s sides, choices, texts map[string]string) {
	i := slices.IndexFunc(m.changes, func(c Change) bool { return c.Path == p })
	if i < 0 {
		_, had := s.base[p]
		m.changes = append(m.changes, Change{Path: p, Mine: had, New: true})
		i = len(m.changes) - 1
	}
	c := &m.changes[i]
	c.Conflict, c.Why, c.Offers, c.Choice = true, why, offers, ""
	m.answer(c, s, choices, texts)
}

func digest(files map[string]string) string {
	var b strings.Builder
	for _, p := range slices.Sorted(maps.Keys(files)) {
		b.WriteString(sum(p) + sum(files[p]))
	}
	return sum(b.String())
}
