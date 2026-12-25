package skills

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/storer"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/workspace"
)

// The version of a skill is the hash of its folder's tree. One that loads files of shared/ has the
// hash of a tree with two entries instead: module, its folder, and shared, exactly those files. A
// folder always has an index.ts and that tree never does, so neither can pass for the other.
const (
	partModule = "module"
	partShared = "shared"

	maxTrees    = 16
	maxVersions = 8192
)

// splitShared parts a skill's own files from the files of shared/ it loads, whose names start with ../../shared/.
func splitShared(files scripthost.Files) (own, shared scripthost.Files) {
	own, shared = scripthost.Files{}, scripthost.Files{}
	for p, src := range files {
		if strings.HasPrefix(p, workspace.SharedUp) {
			shared[p] = src
		} else {
			own[p] = src
		}
	}
	return own, shared
}

func (r *Repo) writeObject(o encoder, t plumbing.ObjectType) (plumbing.Hash, error) {
	obj := r.r.Storer.NewEncodedObject()
	obj.SetType(t)
	if err := o.Encode(obj); err != nil {
		return plumbing.ZeroHash, ErrStorage
	}
	if h := obj.Hash(); r.r.Storer.HasEncodedObject(h) == nil {
		return h, nil
	}
	h, err := r.r.Storer.SetEncodedObject(obj)
	if err != nil {
		return plumbing.ZeroHash, ErrStorage
	}
	return h, nil
}

type rawBlob string

func (b rawBlob) Encode(o plumbing.EncodedObject) error {
	w, err := o.Writer()
	if err != nil {
		return err
	}
	if _, err := io.WriteString(w, string(b)); err != nil {
		return err
	}
	return w.Close()
}

func (r *Repo) putBlob(src string) (workspace.Blob, error) {
	h, err := r.writeObject(rawBlob(src), plumbing.BlobObject)
	return workspace.Blob{Hash: h.String(), Mode: uint32(filemode.Regular)}, err
}

func (r *Repo) blob(b workspace.Blob) (string, error) {
	o, err := r.r.BlobObject(plumbing.NewHash(b.Hash))
	if err != nil || o.Size > MaxFileBytes {
		return "", ErrStorage
	}
	rd, err := o.Reader()
	if err != nil {
		return "", ErrStorage
	}
	src, err := io.ReadAll(rd)
	if cerr := rd.Close(); err != nil || cerr != nil {
		return "", ErrStorage
	}
	return string(src), nil
}

func (r *Repo) size(b workspace.Blob) (int64, error) {
	if n, ok := r.sizes[b.Hash]; ok {
		return n, nil
	}
	n, err := r.r.Storer.EncodedObjectSize(plumbing.NewHash(b.Hash))
	if err != nil {
		return 0, ErrStorage
	}
	if len(r.sizes) >= 4*MaxRepoFiles {
		clear(r.sizes)
	}
	r.sizes[b.Hash] = n
	return n, nil
}

// tree lists the files of a tree object. The result is shared: callers never change it.
func (r *Repo) tree(h plumbing.Hash) (workspace.Tree, error) {
	if t, ok := r.trees[h]; ok {
		return t, nil
	}
	out := workspace.Tree{}
	var add func(prefix string, h plumbing.Hash, depth int) error
	add = func(prefix string, h plumbing.Hash, depth int) error {
		o, err := r.r.TreeObject(h)
		if err != nil || depth > 64 {
			return ErrStorage
		}
		for _, e := range o.Entries {
			if e.Mode == filemode.Dir {
				if err := add(prefix+e.Name+"/", e.Hash, depth+1); err != nil {
					return err
				}
				continue
			}
			out[prefix+e.Name] = workspace.Blob{Hash: e.Hash.String(), Mode: uint32(e.Mode)}
		}
		return nil
	}
	if err := add("", h, 0); err != nil {
		return nil, err
	}
	if len(r.trees) >= maxTrees {
		clear(r.trees)
	}
	r.trees[h] = out
	return out, nil
}

type encoder interface {
	Encode(plumbing.EncodedObject) error
}

func (r *Repo) writeTree(t workspace.Tree) (plumbing.Hash, error) {
	return r.putTree(t, r.writeObject)
}

// scratch keeps trees built only to be compared in memory, and reads every other object from the repository.
type scratch struct {
	storer.EncodedObjectStorer
	objs map[plumbing.Hash]plumbing.EncodedObject
}

func (s *scratch) put(o encoder, t plumbing.ObjectType) (plumbing.Hash, error) {
	obj := &plumbing.MemoryObject{}
	obj.SetType(t)
	if err := o.Encode(obj); err != nil {
		return plumbing.ZeroHash, ErrStorage
	}
	s.objs[obj.Hash()] = obj
	return obj.Hash(), nil
}

func (s *scratch) EncodedObject(t plumbing.ObjectType, h plumbing.Hash) (plumbing.EncodedObject, error) {
	if o, ok := s.objs[h]; ok && (t == plumbing.AnyObject || t == o.Type()) {
		return o, nil
	}
	return s.EncodedObjectStorer.EncodedObject(t, h)
}

// memTree builds t as a tree that is never written to the repository.
func (r *Repo) memTree(sc *scratch, t workspace.Tree) (*object.Tree, error) {
	h, err := r.putTree(t, sc.put)
	if err != nil {
		return nil, err
	}
	tr, err := object.GetTree(sc, h)
	if err != nil {
		return nil, ErrStorage
	}
	return tr, nil
}

func (r *Repo) putTree(t workspace.Tree, write func(encoder, plumbing.ObjectType) (plumbing.Hash, error)) (plumbing.Hash, error) {
	dirs := map[string]workspace.Tree{}
	entries := make([]object.TreeEntry, 0, len(t))
	for p, b := range t {
		dir, rest, ok := strings.Cut(p, "/")
		if dir == "" || dir == "." || dir == ".." || strings.EqualFold(dir, ".git") {
			return plumbing.ZeroHash, fmt.Errorf("%w: file name", ErrInvalid)
		}
		if ok {
			if dirs[dir] == nil {
				dirs[dir] = workspace.Tree{}
			}
			dirs[dir][rest] = b
			continue
		}
		entries = append(entries, object.TreeEntry{Name: p, Mode: filemode.FileMode(b.Mode), Hash: plumbing.NewHash(b.Hash)})
	}
	for dir, sub := range dirs {
		if _, file := t[dir]; file {
			return plumbing.ZeroHash, fmt.Errorf("%w: %s is both a file and a folder", ErrInvalid, dir)
		}
		h, err := r.putTree(sub, write)
		if err != nil {
			return plumbing.ZeroHash, err
		}
		entries = append(entries, object.TreeEntry{Name: dir, Mode: filemode.Dir, Hash: h})
	}
	key := func(e object.TreeEntry) string {
		if e.Mode == filemode.Dir {
			return e.Name + "/"
		}
		return e.Name
	}
	slices.SortFunc(entries, func(a, b object.TreeEntry) int { return strings.Compare(key(a), key(b)) })
	return write(&object.Tree{Entries: entries}, plumbing.TreeObject)
}

// marked says whether the .gitignore with this hash is the one Popcan lays a workspace out with.
func (r *Repo) marked(h string) (bool, error) {
	if ok, known := r.marks[h]; known {
		return ok, nil
	}
	src, err := r.blob(workspace.Blob{Hash: h})
	if err != nil {
		return false, err
	}
	r.marks[h] = workspace.Marked(src)
	return r.marks[h], nil
}

func (r *Repo) modulesOf(t workspace.Tree) ([]workspace.Module, error) {
	if b, ok := t[workspace.Ignore]; ok {
		if laid, err := r.marked(b.Hash); err != nil || laid {
			return t.Modules(), err
		}
	}
	return oldModules(t), nil
}

// oldModules are the skills of a repository from before the workspace: folders at its root.
func oldModules(t workspace.Tree) []workspace.Module {
	var out []workspace.Module
	for p := range t {
		if slug, rest, _ := strings.Cut(p, "/"); rest == workspace.Entry && ValidSlug(slug) {
			out = append(out, workspace.Module{Name: slug, Slug: slug})
		}
	}
	slices.SortFunc(out, func(a, b workspace.Module) int { return strings.Compare(a.Slug, b.Slug) })
	return out
}

func dirOf(t workspace.Tree, slug string) (string, bool) {
	for _, m := range t.Modules() {
		if m.Slug == slug {
			return m.Dir(), true
		}
	}
	return "", false
}

func subtree(t *object.Tree, name string) (plumbing.Hash, bool) {
	i := slices.IndexFunc(t.Entries, func(e object.TreeEntry) bool { return e.Name == name && e.Mode == filemode.Dir })
	if i < 0 {
		return plumbing.ZeroHash, false
	}
	return t.Entries[i].Hash, true
}

// laidOut says whether a root tree is a workspace's.
func (r *Repo) laidOut(t *object.Tree) (bool, error) {
	i := slices.IndexFunc(t.Entries, func(e object.TreeEntry) bool { return e.Name == workspace.Ignore && e.Mode.IsFile() })
	if i < 0 {
		return false, nil
	}
	return r.marked(t.Entries[i].Hash.String())
}

// folder finds the tree of a skill's folder and of shared/ in a root tree, without reading the rest.
func (r *Repo) folder(root plumbing.Hash, slug string) (dir, shared plumbing.Hash, ok bool, err error) {
	t, err := r.r.TreeObject(root)
	if err != nil {
		return dir, shared, false, ErrStorage
	}
	if laid, err := r.laidOut(t); err != nil {
		return dir, shared, false, err
	} else if !laid {
		dir, ok = subtree(t, slug)
		return dir, plumbing.ZeroHash, ok, nil
	}
	shared, _ = subtree(t, workspace.Shared)
	for _, top := range []string{workspace.Apps, workspace.Sites, workspace.Workflows, workspace.Widgets, workspace.Services} {
		h, found := subtree(t, top)
		if !found {
			continue
		}
		sub, err := r.r.TreeObject(h)
		if err != nil {
			return dir, shared, false, ErrStorage
		}
		for _, e := range sub.Entries {
			if m, valid := workspace.ModuleAt(top + "/" + e.Name); valid && m.Slug == slug && e.Mode == filemode.Dir {
				return e.Hash, shared, true, nil
			}
		}
	}
	return dir, shared, false, nil
}

// sharedBy are the files of shared/ that files of a module can load.
func (r *Repo) sharedBy(files scripthost.Files, shared workspace.Tree) (map[string]string, error) {
	var failed error
	used := workspace.Closure(files, func(p string) (string, bool) {
		b, ok := shared[p]
		if !ok {
			return "", false
		}
		src, err := r.blob(b)
		if err != nil {
			failed = err
		}
		return src, err == nil
	})
	return used, failed
}

// version is what a skill runs at a root tree, ErrNotFound when it is not there.
func (r *Repo) version(root plumbing.Hash, slug string) (string, error) {
	dir, shared, ok, err := r.folder(root, slug)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", ErrNotFound
	}
	if shared.IsZero() {
		return dir.String(), nil
	}
	key := [2]plumbing.Hash{dir, shared}
	if v, ok := r.versions[key]; ok {
		return v, nil
	}
	dt, err := r.r.TreeObject(dir)
	if err != nil {
		return "", ErrStorage
	}
	files, err := filesOfTree(dt)
	if err != nil {
		return "", err
	}
	all, err := r.tree(shared)
	if err != nil {
		return "", err
	}
	used, err := r.sharedBy(files, all)
	if err != nil {
		return "", err
	}
	v := dir.String()
	if len(used) > 0 {
		t := workspace.Tree{}
		for p := range used {
			t[p] = all[p]
		}
		sh, err := r.writeTree(t)
		if err != nil {
			return "", err
		}
		h, err := r.writeObject(&object.Tree{Entries: []object.TreeEntry{
			{Name: partModule, Mode: filemode.Dir, Hash: dir}, {Name: partShared, Mode: filemode.Dir, Hash: sh},
		}}, plumbing.TreeObject)
		if err != nil {
			return "", err
		}
		v = h.String()
	}
	if len(r.versions) >= maxVersions {
		clear(r.versions)
	}
	r.versions[key] = v
	return v, nil
}

// versionOf is the version of the first of names the tree has, or "".
func (r *Repo) versionOf(root plumbing.Hash, names []string) (string, error) {
	for _, n := range names {
		v, err := r.version(root, n)
		if err == nil || !errors.Is(err, ErrNotFound) {
			return v, err
		}
	}
	return "", nil
}

// parts are the trees of a version: the skill's folder and, when it loads any, its files of shared/.
func (r *Repo) parts(version string) (own, shared *object.Tree, err error) {
	if version == "" {
		return &object.Tree{}, &object.Tree{}, nil
	}
	if !validTreeHash(version) {
		return nil, nil, ErrNotFound
	}
	t, err := r.r.TreeObject(plumbing.NewHash(version))
	if err != nil {
		return nil, nil, ErrNotFound
	}
	m, okModule := subtree(t, partModule)
	s, okShared := subtree(t, partShared)
	if len(t.Entries) != 2 || !okModule || !okShared {
		return t, &object.Tree{}, nil
	}
	if own, err = r.r.TreeObject(m); err != nil {
		return nil, nil, ErrNotFound
	}
	if shared, err = r.r.TreeObject(s); err != nil {
		return nil, nil, ErrNotFound
	}
	return own, shared, nil
}

func (r *Repo) versionFiles(version string) (scripthost.Files, error) {
	own, shared, err := r.parts(version)
	if err != nil {
		return nil, err
	}
	files, err := filesOfTree(own)
	if err != nil || len(shared.Entries) == 0 {
		return files, err
	}
	t, err := r.tree(shared.Hash)
	if err != nil {
		return nil, err
	}
	for p, b := range t {
		src, err := r.blob(b)
		if err != nil {
			return nil, err
		}
		files[workspace.SharedUp+p] = src
	}
	return files, nil
}

// diffVersions compares two versions of a skill; an empty from is a skill that did not exist.
func (r *Repo) diffVersions(from, to string) ([]FileDiff, error) {
	a, as, err := r.parts(from)
	if err != nil {
		return nil, err
	}
	b, bs, err := r.parts(to)
	if err != nil {
		return nil, err
	}
	out, err := diffTrees(a, b, "")
	if err != nil {
		return nil, err
	}
	shared, err := diffTrees(as, bs, workspace.SharedUp)
	if err != nil {
		return nil, err
	}
	out = append(out, shared...)
	slices.SortFunc(out, func(a, b FileDiff) int { return strings.Compare(a.Path, b.Path) })
	return out, nil
}

func diffTrees(a, b *object.Tree, prefix string) ([]FileDiff, error) {
	changes, err := object.DiffTree(a, b)
	if err != nil {
		return nil, ErrStorage
	}
	out := []FileDiff{}
	for _, ch := range changes {
		p, err := ch.Patch()
		if err != nil {
			return nil, ErrStorage
		}
		status, name := "modified", ch.To.Name
		switch {
		case ch.From.Name == "":
			status = "added"
		case ch.To.Name == "":
			status, name = "deleted", ch.From.Name
		}
		out = append(out, FileDiff{Path: prefix + name, Status: status, Patch: truncate(p.String(), 256<<10)})
	}
	return out, nil
}

// checkLimits holds shared/ and the whole workspace to their limits. Something that is over already
// may still shrink.
func (r *Repo) checkLimits(old, next workspace.Tree) error {
	sum := func(t workspace.Tree) (int, int64, error) {
		var total int64
		for _, b := range t {
			n, err := r.size(b)
			if err != nil {
				return 0, 0, err
			}
			total += n
		}
		return len(t), total, nil
	}
	check := func(what string, a, b workspace.Tree, files int, bytes int64) error {
		n, size, err := sum(b)
		if err != nil || n <= files && size <= bytes {
			return err
		}
		was, wasSize, err := sum(a)
		if err != nil || n <= was && size <= wasSize {
			return err
		}
		return fmt.Errorf("%w: %s may hold at most %d files and %d MiB", ErrInvalid, what, files, bytes>>20)
	}
	if err := check("shared/", old.Under(workspace.Shared), next.Under(workspace.Shared), MaxSharedFiles, MaxSharedBytes); err != nil {
		return err
	}
	return check("the workspace", old, next, MaxRepoFiles, MaxRepoBytes)
}

func (r *Repo) legacy(c *object.Commit) (bool, error) {
	t, err := r.r.TreeObject(c.TreeHash)
	if err != nil {
		return false, ErrStorage
	}
	laid, err := r.laidOut(t)
	return len(t.Entries) > 0 && !laid, err
}

// layout moves the folders of a repository from before the workspace into apps/, browser/ and
// workflows/ in one commit. Folder trees stay as they are, so every version and approval does too.
func (r *Repo) layout(c *object.Commit) error {
	old, err := r.tree(c.TreeHash)
	if err != nil {
		return err
	}
	next := workspace.Tree{}
	dirs := map[string]string{}
	for _, m := range oldModules(old) {
		files := scripthost.Files{}
		for p, b := range old.Under(m.Slug) {
			if !isCode(p) {
				continue
			}
			if files[p], err = r.blob(b); err != nil {
				return err
			}
		}
		dirs[m.Slug] = r.guessDir(workspace.Tree{}, m.Slug, files)
	}
	for p, b := range old {
		slug, rest, _ := strings.Cut(p, "/")
		if dir, ok := dirs[slug]; ok && rest != "" {
			p = dir + "/" + rest
		}
		next[p] = b
	}
	ignore := workspace.IgnoreText
	if b, ok := old[workspace.Ignore]; ok {
		theirs, err := r.blob(b)
		if err != nil {
			return err
		}
		ignore = strings.TrimRight(theirs, "\n") + "\n" + ignore
	}
	if next[workspace.Ignore], err = r.putBlob(ignore); err != nil {
		return err
	}
	want, err := r.writeTree(next)
	if err != nil {
		return err
	}
	_, err = r.commitTree("layout", want, "Move the skills into the workspace's folders", "Popcan")
	return err
}

// Layout brings a repository from before the workspace to its folders and its one draft per actor,
// and what lies loose in widgets/ into widget modules, on main and in every draft.
// apps names the app of each skill that has one. It does nothing the second time, and goes on where
// a run cut short stopped.
func (r *Repo) Layout(apps map[string]string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	maps.Copy(r.apps, apps)
	c, err := r.head()
	if err != nil {
		return err
	}
	if c != nil {
		old, err := r.legacy(c)
		if err != nil {
			return err
		}
		if old {
			if err := r.layout(c); err != nil {
				return err
			}
		}
		if err := r.looseWidgets(); err != nil {
			return err
		}
	}
	if err := r.importDrafts(); err != nil {
		return err
	}
	return r.looseDrafts()
}
