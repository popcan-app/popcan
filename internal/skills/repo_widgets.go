package skills

import (
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/workspace"
)

// LooseWidgets is the title of the one commit that moves what lies loose in widgets/ into widget modules.
const LooseWidgets = "Move loose widgets into widget modules"

// looseWidgets moves what lies loose in widgets/ in one commit by Popcan: widgets/<name>.tsx becomes
// widgets/<slug>/index.tsx, a widget module of its own, and anything else there (other files, folders
// without an index.tsx) goes to shared/widgets/, so nothing is lost. It does nothing the second time.
func (r *Repo) looseWidgets() error {
	c, err := r.head()
	if err != nil || c == nil {
		return err
	}
	if old, err := r.legacy(c); err != nil || old {
		return err
	}
	t, err := r.tree(c.TreeHash)
	if err != nil {
		return err
	}
	next, moved := moveLoose(t)
	if !moved {
		return nil
	}
	want, err := r.writeTree(next)
	if err != nil {
		return err
	}
	_, err = r.commitTree("widgets", want, LooseWidgets, "Popcan")
	return err
}

// moveLoose is the tree with widgets/ holding only widget modules.
func moveLoose(t workspace.Tree) (workspace.Tree, bool) {
	taken := map[string]bool{}
	for _, m := range t.Modules() {
		taken[m.Slug] = true
	}
	next := maps.Clone(t)
	moved := false
	away := func(p, rest string) {
		to := workspace.Shared + "/" + workspace.Widgets + "/" + rest
		for n := 2; next[to] != (workspace.Blob{}); n++ {
			to = workspace.Shared + "/" + workspace.Widgets + "/" + strconv.Itoa(n) + "-" + rest
		}
		next[to] = t[p]
	}
	for _, p := range slices.Sorted(maps.Keys(t)) {
		rest, ok := strings.CutPrefix(p, workspace.Widgets+"/")
		if !ok {
			continue
		}
		dir, _, nested := strings.Cut(rest, "/")
		if nested {
			if m, ok := workspace.ModuleAt(workspace.Widgets + "/" + dir); ok {
				if _, whole := t[m.Dir()+"/"+m.EntryFile()]; whole {
					continue
				}
			}
			delete(next, p)
			away(p, rest)
			moved = true
			continue
		}
		delete(next, p)
		moved = true
		if stem, ok := strings.CutSuffix(rest, ".tsx"); ok && !strings.HasSuffix(stem, ".test") {
			slug := freeSlug(stem, taken)
			taken[slug] = true
			next[workspace.Widgets+"/"+slug+"/"+workspace.WidgetEntry] = t[p]
			continue
		}
		away(p, rest)
	}
	return next, moved
}

// freeSlug is a slug for a loose widget named name that no module has yet.
func freeSlug(name string, taken map[string]bool) string {
	var b strings.Builder
	for _, r := range strings.ToLower(path.Base(name)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			b.WriteByte('-')
		}
	}
	base := strings.TrimLeft(strings.Trim(b.String(), "-"), "0123456789-")
	if len(base) > workspace.MaxSlug-4 {
		base = strings.TrimRight(base[:workspace.MaxSlug-4], "-")
	}
	if !ValidSlug(base) {
		base = "widget"
	}
	slug := base
	for n := 2; taken[slug]; n++ {
		slug = base + "-" + strconv.Itoa(n)
	}
	return slug
}
