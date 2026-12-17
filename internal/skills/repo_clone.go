package skills

import (
	"errors"
	"maps"
	"slices"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/popcan-app/popcan/internal/gitssh/gitpack"
	"github.com/popcan-app/popcan/internal/workspace"
)

// What a git client clones is main with the files Popcan writes for an editor. Those are never on main, so the clone
// has commits of its own: one for each of main's, and the ones that were pushed. cloneRef keeps the newest of them and
// the commit of main it stands for as the two parents of one commit, so both move at once.
const (
	cloneRef       = plumbing.ReferenceName("refs/popcan/clone")
	maxCloneCommit = 100
	popcanAuthor   = "Popcan"
)

type cloneState struct {
	served plumbing.Hash
	main   plumbing.Hash
}

func (r *Repo) cloneState() (cloneState, error) {
	ref, err := r.r.Storer.Reference(cloneRef)
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		return cloneState{}, nil
	}
	if err != nil {
		return cloneState{}, r.fail("clone", err)
	}
	c, err := r.r.CommitObject(ref.Hash())
	if err == nil && len(c.ParentHashes) == 2 {
		_, err = r.r.CommitObject(c.ParentHashes[0])
	}
	if errors.Is(err, plumbing.ErrObjectNotFound) {
		r.log.Warn("skills: the commits of the clone are gone, as after a power cut; it starts again from main")
		return cloneState{}, nil
	}
	if err != nil || len(c.ParentHashes) != 2 {
		return cloneState{}, ErrStorage
	}
	return cloneState{served: c.ParentHashes[0], main: c.ParentHashes[1]}, nil
}

func (r *Repo) setCloneState(st cloneState) error {
	c, err := r.r.CommitObject(st.served)
	if err != nil {
		return r.fail("clone", err)
	}
	h, err := r.cloneCommit(c.TreeHash, "Clone", r.popcan(), st.served, st.main)
	if err != nil {
		return err
	}
	if err := r.r.Storer.SetReference(plumbing.NewHashReference(cloneRef, h)); err != nil {
		return r.fail("clone", err)
	}
	return nil
}

func (r *Repo) popcan() object.Signature {
	return object.Signature{Name: popcanAuthor, Email: "skills@popcan.invalid", When: r.now()}
}

func (r *Repo) cloneCommit(tree plumbing.Hash, msg string, by object.Signature, parents ...plumbing.Hash) (plumbing.Hash, error) {
	return r.writeObject(&object.Commit{Author: by, Committer: by, Message: msg, TreeHash: tree, ParentHashes: parents}, plumbing.CommitObject)
}

// withWritten adds the files Popcan writes to a tree that does not have them.
func (r *Repo) withWritten(tree plumbing.Hash, written map[string]string) (plumbing.Hash, error) {
	t, err := r.tree(tree)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	t = maps.Clone(t)
	for p, src := range written {
		if _, kept := t[p]; kept {
			continue
		}
		if t[p], err = r.putBlob(src); err != nil {
			return plumbing.ZeroHash, err
		}
	}
	return r.writeTree(t)
}

// behind are the commits main got since known, oldest first. When known is too far back there is only main's newest.
func (r *Repo) behind(head *object.Commit, known plumbing.Hash) []*object.Commit {
	out := []*object.Commit{}
	for c := head; c.Hash != known; {
		out = append(out, c)
		if len(c.ParentHashes) == 0 || len(out) == maxCloneCommit {
			return []*object.Commit{head}
		}
		next, err := r.r.CommitObject(c.ParentHashes[0])
		if err != nil {
			return []*object.Commit{head}
		}
		c = next
	}
	slices.Reverse(out)
	return out
}

// syncClone brings the clone's branch up to main. It only ever moves forward.
func (r *Repo) syncClone(written map[string]string) (cloneState, error) {
	t, err := r.main()
	if err != nil {
		return cloneState{}, err
	}
	head, err := r.head()
	if err != nil {
		return cloneState{}, err
	}
	if head == nil {
		want, err := r.writeTree(t)
		if err != nil {
			return cloneState{}, err
		}
		if _, err := r.commitTree("clone", want, "Start the workspace", popcanAuthor); err != nil {
			return cloneState{}, err
		}
		if head, err = r.head(); err != nil || head == nil {
			return cloneState{}, ErrStorage
		}
	}
	st, err := r.cloneState()
	if err != nil {
		return cloneState{}, err
	}
	next := st
	var last plumbing.Hash
	if st.served.IsZero() {
		next = cloneState{served: head.Hash, main: head.Hash}
		last = head.TreeHash
	} else {
		c, err := r.r.CommitObject(st.served)
		if err != nil {
			return cloneState{}, r.fail("clone", err)
		}
		last = c.TreeHash
		for _, c := range r.behind(head, st.main) {
			want, err := r.withWritten(c.TreeHash, written)
			if err != nil {
				return cloneState{}, err
			}
			if want == last {
				continue
			}
			if next.served, err = r.cloneCommit(want, c.Message, c.Author, next.served); err != nil {
				return cloneState{}, err
			}
			last = want
		}
		next.main = head.Hash
	}
	want, err := r.withWritten(head.TreeHash, written)
	if err != nil {
		return cloneState{}, err
	}
	if want != last {
		if next.served, err = r.cloneCommit(want, "Update the files Popcan writes", r.popcan(), next.served); err != nil {
			return cloneState{}, err
		}
	}
	if next == st {
		return st, nil
	}
	return next, r.setCloneState(next)
}

// object reads any object of the repository.
func (r *Repo) object(h plumbing.Hash) (gitpack.Object, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	o, err := r.r.Storer.EncodedObject(plumbing.AnyObject, h)
	if err != nil {
		return gitpack.Object{}, ErrNotFound
	}
	if o.Size() > MaxRepoBytes {
		return gitpack.Object{}, ErrStorage
	}
	rd, err := o.Reader()
	if err != nil {
		return gitpack.Object{}, ErrStorage
	}
	data := make([]byte, o.Size())
	if _, err := readFull(rd, data); err != nil {
		return gitpack.Object{}, ErrStorage
	}
	return gitpack.Object{Type: o.Type(), Data: data}, nil
}

type rawObject []byte

func (b rawObject) Encode(o plumbing.EncodedObject) error { return rawBlob(b).Encode(o) }

// keepObjects stores objects that were pushed and checked.
func (r *Repo) keepObjects(objects map[plumbing.Hash]gitpack.Object) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for h, o := range objects {
		if got, err := r.writeObject(rawObject(o.Data), o.Type); err != nil || got != h {
			return r.fail("push", err)
		}
	}
	return nil
}

// pushLanding puts the tree of a pushed commit on main as it is at st, without the files Popcan writes.
func (r *Repo) pushLanding(st cloneState, pushed plumbing.Hash, next workspace.Tree) (Landing, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	head, err := r.head()
	if err != nil {
		return Landing{}, err
	}
	if head == nil || head.Hash != st.main {
		return Landing{}, ErrMoved
	}
	main, err := r.tree(head.TreeHash)
	if err != nil {
		return Landing{}, err
	}
	l, err := r.landing(main, next)
	l.pushed = pushed
	return l, err
}
