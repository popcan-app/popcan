package skills

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/popcan-app/popcan/internal/workspace"
)

const packRefPrefix = "refs/popcan/packs/"

func packRef(pack string) plumbing.ReferenceName { return plumbing.ReferenceName(packRefPrefix + pack) }

// PackBase is the pack as it was installed, by path in its folder.
func (r *Repo) PackBase(pack string) (map[string]string, error) {
	if !ValidSlug(pack) {
		return nil, ErrInvalid
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	ref, err := r.r.Storer.Reference(packRef(pack))
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, ErrStorage
	}
	c, err := r.r.CommitObject(ref.Hash())
	if err != nil {
		return nil, ErrStorage
	}
	t, err := r.tree(c.TreeHash)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(t))
	for p, b := range t {
		if out[p], err = r.blob(b); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// SetPackBase keeps files as the installed pack; none forgets it.
func (r *Repo) SetPackBase(pack string, files map[string]string) error {
	if !ValidSlug(pack) {
		return ErrInvalid
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(files) == 0 {
		if err := r.r.Storer.RemoveReference(packRef(pack)); err != nil && !errors.Is(err, plumbing.ErrReferenceNotFound) {
			return ErrStorage
		}
		return nil
	}
	t := workspace.Tree{}
	for p, src := range files {
		b, err := r.putBlob(src)
		if err != nil {
			return err
		}
		t[p] = b
	}
	h, err := r.writeTree(t)
	if err != nil {
		return err
	}
	sig := object.Signature{Name: "Popcan", Email: "skills@popcan.invalid", When: r.now()}
	c, err := r.writeObject(&object.Commit{Author: sig, Committer: sig, Message: pack, TreeHash: h}, plumbing.CommitObject)
	if err != nil {
		return err
	}
	if err := r.r.Storer.SetReference(plumbing.NewHashReference(packRef(pack), c)); err != nil {
		return ErrStorage
	}
	return nil
}

// packPath says whether a pack may put a file at p: into a skill or a page for visitors, never what steers agents.
func packPath(p string) error {
	if err := workspace.CheckPath(p); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	_, _, in := workspace.Split(p)
	_, page := workspace.ProgramAt(p)
	if !in && !page || workspace.Steers(p) {
		return fmt.Errorf("%w: a pack does not write %s", ErrInvalid, p)
	}
	return nil
}

// PackLanding puts whole skills in the place of those on main and takes the deleted files away. A skill without its
// entry afterwards goes with all of its folder.
func (r *Repo) PackLanding(files map[string]string, gone []string) (Landing, error) {
	for _, p := range slices.Concat(slices.Sorted(maps.Keys(files)), gone) {
		if err := packPath(p); err != nil {
			return Landing{}, err
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	main, err := r.main()
	if err != nil {
		return Landing{}, err
	}
	next := maps.Clone(main)
	left, whole := map[string]bool{}, map[string]bool{}
	for _, p := range gone {
		delete(next, p)
		if m, _, ok := workspace.Split(p); ok {
			left[m.Slug] = true
		}
	}
	for p := range files {
		if m, _, ok := workspace.Split(p); ok && !whole[m.Slug] {
			whole[m.Slug] = true
			drop(next, m.Slug)
		}
	}
	for p, src := range files {
		b, err := r.putBlob(src)
		if err != nil {
			return Landing{}, err
		}
		next[p] = b
	}
	for slug := range left {
		if _, ok := dirOf(next, slug); !ok {
			drop(next, slug)
		}
	}
	return r.landing(main, next)
}

func (r *Repo) MainCommit() (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	c, err := r.commit("")
	if err != nil {
		return "", err
	}
	return c.Hash.String(), nil
}
