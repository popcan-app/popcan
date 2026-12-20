package skills

import (
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"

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
	return movePlanned(t, planLoose(t))
}

// planLoose says where each loose path of widgets/ in t goes.
func planLoose(t workspace.Tree) map[string]string {
	taken := map[string]bool{}
	for _, m := range t.Modules() {
		taken[m.Slug] = true
	}
	used := map[string]bool{}
	for p := range t {
		used[p] = true
	}
	plan := map[string]string{}
	away := func(p, rest string) {
		to := workspace.Shared + "/" + workspace.Widgets + "/" + rest
		for n := 2; used[to]; n++ {
			to = workspace.Shared + "/" + workspace.Widgets + "/" + strconv.Itoa(n) + "-" + rest
		}
		used[to], plan[p] = true, to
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
			away(p, rest)
			continue
		}
		if stem, ok := strings.CutSuffix(rest, ".tsx"); ok && !strings.HasSuffix(stem, ".test") {
			slug := freeSlug(stem, taken)
			taken[slug] = true
			plan[p] = workspace.Widgets + "/" + slug + "/" + workspace.WidgetEntry
			continue
		}
		away(p, rest)
	}
	return plan
}

// movePlanned moves the paths of plan that t has.
func movePlanned(t workspace.Tree, plan map[string]string) (workspace.Tree, bool) {
	next := maps.Clone(t)
	moved := false
	for from, to := range plan {
		if b, ok := t[from]; ok {
			delete(next, from)
			next[to], moved = b, true
		}
	}
	return next, moved
}

// looseDrafts moves what lies loose in widgets/ in every draft the same way, on both of its sides, so that a draft
// begun before the move still stands on main. Paths both sides have go to the same place.
func (r *Repo) looseDrafts() error {
	actors, err := r.draftActors()
	if err != nil {
		return err
	}
	for _, actor := range actors {
		ref, err := r.r.Storer.Reference(draftRefName(actor))
		if err != nil {
			return ErrStorage
		}
		c, err := r.r.CommitObject(ref.Hash())
		if err != nil || c.NumParents() != 1 {
			continue
		}
		p, err := c.Parent(0)
		if err != nil {
			return ErrStorage
		}
		base, err := r.tree(p.TreeHash)
		if err != nil {
			return err
		}
		mine, err := r.tree(c.TreeHash)
		if err != nil {
			return err
		}
		both := maps.Clone(base)
		maps.Copy(both, mine)
		plan := planLoose(both)
		nextBase, a := movePlanned(base, plan)
		nextMine, b := movePlanned(mine, plan)
		if !a && !b {
			continue
		}
		from, err := r.rewrite(p, nextBase)
		if err != nil {
			return err
		}
		h, err := r.rewrite(c, nextMine, from)
		if err != nil {
			return err
		}
		if err := r.r.Storer.SetReference(plumbing.NewHashReference(ref.Name(), h)); err != nil {
			return ErrStorage
		}
	}
	return nil
}

// rewrite is c with tree t and parents, as its author wrote it.
func (r *Repo) rewrite(c *object.Commit, t workspace.Tree, parents ...plumbing.Hash) (plumbing.Hash, error) {
	h, err := r.writeTree(t)
	if err != nil {
		return h, err
	}
	return r.writeObject(&object.Commit{Author: c.Author, Committer: c.Committer, Message: c.Message, TreeHash: h, ParentHashes: parents}, plumbing.CommitObject)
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
