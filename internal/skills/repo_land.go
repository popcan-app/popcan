package skills

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/workspace"
)

// Landing is a change of main made ready on one version of it: the whole tree from before and after.
type Landing struct {
	head plumbing.Hash
	From string
	To   string
	// Paths are the files that differ, Key what becomes of them, whatever else main has.
	Paths []string
	Key   string
	// Message and Author are what the draft it came from says.
	Message string
	Author  string
	// pushed is the commit of a git client the landing came from: the clone's branch goes on from it.
	pushed plumbing.Hash
}

// ModuleChange is a skill whose version a landing changes. From is empty for a new one, To for one that goes.
type ModuleChange struct {
	Slug string
	Dir  string
	From string
	To   string
}

func (r *Repo) landing(from, to workspace.Tree) (Landing, error) {
	l := Landing{Paths: workspace.Changed(from, to)}
	c, err := r.head()
	if err != nil {
		return l, err
	}
	if c != nil {
		l.head = c.Hash
	}
	if err := r.checkLimits(from, to); err != nil {
		return l, err
	}
	if err := oneFolderEach(from, to); err != nil {
		return l, err
	}
	a, err := r.writeTree(from)
	if err != nil {
		return l, err
	}
	b, err := r.writeTree(to)
	l.From, l.To = a.String(), b.String()
	sum := sha256.New()
	for _, p := range l.Paths {
		_, _ = fmt.Fprintf(sum, "%q %s\n", p, to[p].Hash)
	}
	l.Key = hex.EncodeToString(sum.Sum(nil))[:40]
	return l, err
}

// oneFolderEach refuses a second folder for a skill: locks, checks and runs could each mean another one.
func oneFolderEach(from, to workspace.Tree) error {
	before := map[string]int{}
	for _, m := range from.Modules() {
		before[m.Slug]++
	}
	dirs := map[string][]string{}
	for _, m := range to.Modules() {
		if dirs[m.Slug] = append(dirs[m.Slug], m.Dir()); len(dirs[m.Slug]) > max(1, before[m.Slug]) {
			return fmt.Errorf("%w: the skill %s would have several folders: %s; keep one", ErrInvalid, m.Slug, strings.Join(dirs[m.Slug], " and "))
		}
	}
	return nil
}

// DraftLanding puts the actor's draft on main as it is now: of one skill, with the files of shared/
// it loads, or everything when slug is empty. Files both sides changed make a ConflictError.
func (r *Repo) DraftLanding(actor, slug string) (Landing, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	d, err := r.loadDraft(actor)
	if err != nil {
		return Landing{}, err
	}
	pick, err := r.picked(d, slug)
	if err != nil {
		return Landing{}, err
	}
	merged, _, conflicts := workspace.Merge(d.base, d.main, d.merged, pick)
	for _, p := range d.conflicts {
		if pick(p) && !slices.Contains(conflicts, p) {
			conflicts = append(conflicts, p)
		}
	}
	if len(conflicts) > 0 {
		slices.Sort(conflicts)
		return Landing{}, &ConflictError{Paths: conflicts}
	}
	l, err := r.landing(d.main, merged)
	n := d.notes[slug]
	if slug == "" {
		for _, other := range d.notes {
			if other.At > n.At {
				n = other
			}
		}
	}
	l.Message, l.Author = n.Message, n.Author
	return l, err
}

func (r *Repo) picked(d *draft, slug string) (func(p string) bool, error) {
	if slug == "" {
		return func(string) bool { return true }, nil
	}
	v, err := r.treeVersion(d.merged, slug)
	if err != nil {
		return nil, err
	}
	files, err := r.versionFiles(v)
	if err != nil {
		return nil, err
	}
	was, err := r.treeVersion(d.main, slug)
	if err != nil {
		return nil, err
	}
	before, err := r.versionFiles(was)
	if err != nil {
		return nil, err
	}
	shared := map[string]bool{}
	for _, m := range []scripthost.Files{files, before} {
		for p := range m {
			if rest, ok := strings.CutPrefix(p, workspace.SharedUp); ok {
				shared[workspace.Shared+"/"+rest] = true
			}
		}
	}
	in := d.in(slug)
	return func(p string) bool { return shared[p] || in(p) }, nil
}

// LandedDraft forgets what a landing took from the actor's draft.
func (r *Repo) LandedDraft(actor, slug string, paths []string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	d, err := r.loadDraft(actor)
	if err != nil || d.commit == "" {
		return err
	}
	in := d.in(slug)
	d.reset(func(p string) bool { return slug == "" || in(p) || slices.Contains(paths, p) })
	if slug == "" {
		clear(d.notes)
	} else {
		delete(d.notes, slug)
	}
	return r.storeDraft(d)
}

// MergeLanding puts on main what changed from one whole tree to another, when main has not changed
// the same files since.
func (r *Repo) MergeLanding(from, to string) (Landing, error) {
	if !validTreeHash(from) || !validTreeHash(to) {
		return Landing{}, ErrNotFound
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	main, err := r.main()
	if err != nil {
		return Landing{}, err
	}
	a, err := r.tree(plumbing.NewHash(from))
	if err != nil {
		return Landing{}, err
	}
	b, err := r.tree(plumbing.NewHash(to))
	if err != nil {
		return Landing{}, err
	}
	merged, _, conflicts := workspace.Merge(a, main, b, nil)
	if len(conflicts) > 0 {
		return Landing{}, &ConflictError{Paths: conflicts}
	}
	return r.landing(main, merged)
}

// RestoreLanding puts a version of a skill back on main, the files of shared/ it loads too. A file
// of shared/ the version did not have, but would load now, goes.
func (r *Repo) RestoreLanding(slug string, files scripthost.Files) (Landing, error) {
	if err := CheckFiles(files); err != nil {
		return Landing{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	main, err := r.main()
	if err != nil {
		return Landing{}, err
	}
	next := maps.Clone(main)
	own, shared := splitShared(files)
	if err := r.put(next, slug, own); err != nil {
		return Landing{}, err
	}
	for p, src := range shared {
		b, err := r.putBlob(src)
		if err != nil {
			return Landing{}, err
		}
		next[workspace.Shared+"/"+strings.TrimPrefix(p, workspace.SharedUp)] = b
	}
	loaded, err := r.sharedBy(own, next.Under(workspace.Shared))
	if err != nil {
		return Landing{}, err
	}
	for p := range loaded {
		if _, was := shared[workspace.SharedUp+p]; !was {
			delete(next, workspace.Shared+"/"+p)
		}
	}
	return r.landing(main, next)
}

// SharedUnits are the code files of shared/ in a whole tree, each with the files it loads.
func (r *Repo) SharedUnits(tree string) (map[string]scripthost.Files, error) {
	if !validTreeHash(tree) {
		return nil, ErrNotFound
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	t, err := r.tree(plumbing.NewHash(tree))
	if err != nil {
		return nil, err
	}
	shared := t.Under(workspace.Shared)
	out := map[string]scripthost.Files{}
	for p := range shared {
		if !isCode(p) {
			continue
		}
		if out[p], err = r.sharedBy(scripthost.Files{workspace.Entry: `"` + workspace.SharedUp + p + `"`}, shared); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Affected lists the skills whose version a landing changes, through shared/ too, and always.
func (r *Repo) Affected(l Landing, always ...string) ([]ModuleChange, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	from, err := r.tree(plumbing.NewHash(l.From))
	if err != nil {
		return nil, err
	}
	to, err := r.tree(plumbing.NewHash(l.To))
	if err != nil {
		return nil, err
	}
	dirs := map[string]string{}
	for _, t := range []workspace.Tree{from, to} {
		for _, m := range t.Modules() {
			dirs[m.Slug] = m.Dir()
		}
	}
	var out []ModuleChange
	for _, slug := range slices.Sorted(maps.Keys(dirs)) {
		ch := ModuleChange{Slug: slug, Dir: dirs[slug]}
		if ch.From, err = r.version(plumbing.NewHash(l.From), slug); err != nil && !errors.Is(err, ErrNotFound) {
			return nil, err
		}
		if ch.To, err = r.version(plumbing.NewHash(l.To), slug); err != nil && !errors.Is(err, ErrNotFound) {
			return nil, err
		}
		if ch.From != ch.To || slices.Contains(always, slug) {
			out = append(out, ch)
		}
	}
	return out, nil
}

// Relocate moves a skill of a landing to the folder of its app, now that the app is known.
func (r *Repo) Relocate(l Landing, slug string) (Landing, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	from, err := r.tree(plumbing.NewHash(l.From))
	if err != nil {
		return l, err
	}
	to, err := r.tree(plumbing.NewHash(l.To))
	if err != nil {
		return l, err
	}
	dir, ok := dirOf(to, slug)
	want := r.guessDir(to, slug, nil)
	if !ok || want == dir {
		return l, nil
	}
	next := workspace.Tree{}
	for p, b := range to {
		if rest, in := strings.CutPrefix(p, dir+"/"); in {
			p = want + "/" + rest
		}
		next[p] = b
	}
	moved, err := r.landing(from, next)
	moved.head, moved.Key, moved.Message, moved.Author, moved.pushed = l.head, l.Key, l.Message, l.Author, l.pushed
	return moved, err
}

// TreeText reads one file of a whole tree.
func (r *Repo) TreeText(tree, p string) (string, bool, error) {
	if !validTreeHash(tree) {
		return "", false, ErrNotFound
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	t, err := r.tree(plumbing.NewHash(tree))
	if err != nil {
		return "", false, err
	}
	b, ok := t[p]
	if !ok {
		return "", false, nil
	}
	src, err := r.blob(b)
	return src, err == nil, err
}

// Land commits a landing, or answers ErrMoved when main is not what it was made on.
func (r *Repo) Land(l Landing, msg, author string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	c, err := r.head()
	if err != nil {
		return "", err
	}
	if c == nil && !l.head.IsZero() || c != nil && c.Hash != l.head {
		return "", ErrMoved
	}
	commit, err := r.commitTree("land", plumbing.NewHash(l.To), msg, author)
	if err != nil || l.pushed.IsZero() {
		return commit, err
	}
	if err := r.setCloneState(cloneState{served: l.pushed, main: plumbing.NewHash(commit)}); err != nil {
		r.log.Error("skills: the clone does not follow a push; the next fetch brings its changes as new commits")
	}
	return commit, nil
}
