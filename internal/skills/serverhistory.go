package skills

import (
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/popcan-app/popcan/internal/serverapps/compose"
	"github.com/popcan-app/popcan/internal/workspace"
)

const (
	// A comparison of two long texts takes long, and nobody reads one of that size.
	maxDiffText  = 256 << 10
	maxDiffLines = 10000
	maxDiffAll   = 2 << 20
	maxPatch     = 256 << 10
)

// ServerVersion is a commit on main that changed what the plan of an app is made from.
type ServerVersion struct {
	Commit
	Tree  string
	Files []string
}

// ServerDiff is how one file differs. Patch is empty for one that is not text, and with Cut for one that is too long.
type ServerDiff struct {
	FileDiff
	Cut, Text      bool
	Old, New       int64
	OldRun, NewRun bool
}

// ServerHistory lists the versions of an app, the newest first, below the commit before. more is the before of the next page.
func (s *Service) ServerHistory(app, before string, most int) (out []ServerVersion, more string, err error) {
	if !compose.ValidName(app) || before != "" && !validTreeHash(before) {
		return nil, "", ErrNotFound
	}
	r := s.repo
	r.mu.Lock()
	defer r.mu.Unlock()
	c, err := r.head()
	if err != nil {
		return nil, "", err
	}
	skip := before != ""
	for c != nil {
		up, err := r.above(c)
		if err != nil {
			return nil, "", err
		}
		if skip {
			skip = c.Hash.String() != before
			c = up
			continue
		}
		v, ok, err := r.serverVersion(app, c, up)
		if err != nil {
			return nil, "", err
		}
		if ok {
			if len(out) == most {
				return out, out[most-1].Hash, nil
			}
			out = append(out, v)
		}
		c = up
	}
	if skip {
		return nil, "", ErrNotFound
	}
	return out, "", nil
}

func (r *Repo) above(c *object.Commit) (*object.Commit, error) {
	if len(c.ParentHashes) == 0 {
		return nil, nil
	}
	up, err := r.r.CommitObject(c.ParentHashes[0])
	if err != nil {
		return nil, ErrStorage
	}
	return up, nil
}

// serverFolder is the folder of an app in a commit, zero when it is not there.
func (r *Repo) serverFolder(app string, c *object.Commit) (plumbing.Hash, error) {
	if c == nil {
		return plumbing.ZeroHash, nil
	}
	t, err := object.GetTree(r.r.Storer, c.TreeHash)
	if err != nil {
		return plumbing.ZeroHash, ErrStorage
	}
	e, err := t.FindEntry(workspace.Server + "/" + app)
	if errors.Is(err, object.ErrEntryNotFound) || errors.Is(err, object.ErrDirectoryNotFound) || err == nil && e.Mode != filemode.Dir {
		return plumbing.ZeroHash, nil
	}
	if err != nil {
		return plumbing.ZeroHash, ErrStorage
	}
	return e.Hash, nil
}

// planOf has the plan files of an app as they are in a folder of a commit.
func (r *Repo) planOf(app string, folder plumbing.Hash) (workspace.Tree, error) {
	if folder.IsZero() {
		return workspace.Tree{}, nil
	}
	shared, err := r.tree(folder)
	if err != nil {
		return nil, err
	}
	t := maps.Clone(shared)
	maps.DeleteFunc(t, func(p string, _ workspace.Blob) bool {
		_, plan, _ := workspace.ServerFile(workspace.Server + "/" + app + "/" + p)
		return !plan
	})
	return t, nil
}

func (r *Repo) serverVersion(app string, c, up *object.Commit) (v ServerVersion, ok bool, err error) {
	now, err := r.serverFolder(app, c)
	if err != nil {
		return v, false, err
	}
	was, err := r.serverFolder(app, up)
	if err != nil || now == was || now.IsZero() {
		return v, false, err
	}
	next, err := r.planOf(app, now)
	if err != nil || next[workspace.ComposeFile] == (workspace.Blob{}) {
		return v, false, err
	}
	old, err := r.planOf(app, was)
	if err != nil {
		return v, false, err
	}
	changed := workspace.Changed(old, next)
	if len(changed) == 0 {
		return v, false, nil
	}
	sc := &scratch{EncodedObjectStorer: r.r.Storer, objs: map[plumbing.Hash]plumbing.EncodedObject{}}
	h, err := r.putTree(next, sc.put)
	return ServerVersion{Commit: commitView(c), Tree: h.String(), Files: changed}, true, err
}

// onMain finds a commit among those main came from.
func (r *Repo) onMain(hash plumbing.Hash) (*object.Commit, error) {
	c, err := r.head()
	for err == nil && c != nil && c.Hash != hash {
		c, err = r.above(c)
	}
	if err == nil && c == nil {
		err = ErrNotFound
	}
	return c, err
}

// versionTree has the plan files of a version, which is a tree PutServerFiles answered, a commit of ServerHistory, or empty for the newest.
func (r *Repo) versionTree(app, version string) (workspace.Tree, error) {
	if !compose.ValidName(app) || version != "" && !validTreeHash(version) {
		return nil, ErrNotFound
	}
	var t workspace.Tree
	h := plumbing.NewHash(version)
	if version == "" {
		main, err := r.main()
		if err != nil {
			return nil, err
		}
		t = planTree(main, app)
	} else if _, err := r.r.CommitObject(h); err == nil {
		c, err := r.onMain(h)
		if err != nil {
			return nil, err
		}
		folder, err := r.serverFolder(app, c)
		if err != nil {
			return nil, err
		}
		if t, err = r.planOf(app, folder); err != nil {
			return nil, err
		}
	} else if _, err := r.r.TreeObject(h); err == nil {
		if t, err = r.planOf(app, h); err != nil {
			return nil, err
		}
	}
	if len(t) == 0 {
		return nil, ErrNotFound
	}
	return t, nil
}

// ServerDifferences compares two versions. An empty to is the newest, an empty from the version before to,
// and the from nothing an app without files.
func (s *Service) ServerDifferences(app, from, to string) ([]ServerDiff, error) {
	r := s.repo
	r.mu.Lock()
	defer r.mu.Unlock()
	next, err := r.versionTree(app, to)
	if err != nil {
		return nil, err
	}
	var was workspace.Tree
	if from == "nothing" {
		was = workspace.Tree{}
	} else if from != "" {
		was, err = r.versionTree(app, from)
	} else {
		was, err = r.versionBefore(app, to, next)
	}
	if err != nil {
		return nil, err
	}
	return r.serverDiff(was, next)
}

// versionBefore is what the app was before its version to, nothing when that was the first one.
func (r *Repo) versionBefore(app, to string, next workspace.Tree) (workspace.Tree, error) {
	c, err := r.head()
	for err == nil && c != nil {
		up, bad := r.above(c)
		if bad != nil {
			return nil, bad
		}
		v, ok, bad := r.serverVersion(app, c, up)
		if bad != nil {
			return nil, bad
		}
		if ok && (to == "" || v.Hash == to || v.Tree == to) {
			folder, bad := r.serverFolder(app, up)
			if bad != nil {
				return nil, bad
			}
			return r.planOf(app, folder)
		}
		c = up
	}
	if err == nil && len(next) > 0 {
		err = ErrNotFound
	}
	return nil, err
}

func (r *Repo) serverDiff(was, next workspace.Tree) ([]ServerDiff, error) {
	out := []ServerDiff{}
	var pick [2]workspace.Tree
	pick[0], pick[1] = workspace.Tree{}, workspace.Tree{}
	all := 0
	for _, p := range workspace.Changed(was, next) {
		d := ServerDiff{Path: p, Status: "modified", Text: true}
		long := false
		size := 0
		for i, t := range []workspace.Tree{was, next} {
			b, ok := t[p]
			if !ok {
				d.Status = []string{"added", "deleted"}[i]
				continue
			}
			src, err := r.blob(b)
			if err != nil {
				return nil, err
			}
			run := b.Mode == uint32(filemode.Executable)
			if i == 0 {
				d.Old, d.OldRun = int64(len(src)), run
			} else {
				d.New, d.NewRun = int64(len(src)), run
			}
			d.Text = d.Text && isText(src)
			size += len(src)
			long = long || len(src) > maxDiffText || strings.Count(src, "\n") > maxDiffLines
		}
		if d.Text {
			if d.Cut = long || all+size > maxDiffAll; !d.Cut {
				all += size
				for i, t := range []workspace.Tree{was, next} {
					if b, ok := t[p]; ok {
						pick[i][p] = b
					}
				}
			}
		}
		out = append(out, d)
	}
	sc := &scratch{EncodedObjectStorer: r.r.Storer, objs: map[plumbing.Hash]plumbing.EncodedObject{}}
	a, err := r.memTree(sc, pick[0])
	if err != nil {
		return nil, err
	}
	b, err := r.memTree(sc, pick[1])
	if err != nil {
		return nil, err
	}
	changes, err := object.DiffTree(a, b)
	if err != nil {
		return nil, ErrStorage
	}
	for _, ch := range changes {
		name := ch.To.Name
		if name == "" {
			name = ch.From.Name
		}
		i := slices.IndexFunc(out, func(d ServerDiff) bool { return d.Path == name })
		patch, err := ch.Patch()
		if err != nil || i < 0 {
			return nil, errors.Join(ErrStorage, err)
		}
		text := patch.String()
		out[i].Patch, out[i].Cut = truncate(text, maxPatch), len(text) > maxPatch
	}
	return out, nil
}

// ServerGuide is what stands in the GUIDE.md of an app, empty without one.
func (s *Service) ServerGuide(app string) (string, error) {
	if !compose.ValidName(app) {
		return "", ErrNotFound
	}
	s.repo.mu.Lock()
	defer s.repo.mu.Unlock()
	main, err := s.repo.main()
	if err != nil {
		return "", err
	}
	b, ok := main[workspace.Server+"/"+app+"/"+workspace.ServerGuide]
	if !ok {
		return "", nil
	}
	return s.repo.blob(b)
}
