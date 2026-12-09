package skills

import (
	"errors"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/popcan-app/popcan/internal/scripthost"
)

const (
	draftRefPrefix = "refs/heads/drafts/"
	draftBase      = "\n\nbase "
	MaxDrafts      = 200
)

type DraftRef struct {
	Actor   string `json:"actor"`
	Slug    string `json:"slug"`
	Commit  string `json:"commit"`
	Tree    string `json:"treeHash"`
	Base    string `json:"base" doc:"Tree hash of the skill on main when the draft started; empty for a new skill"`
	Message string `json:"message"`
	Author  string `json:"author"`
	At      int64  `json:"at"`
}

func ValidActor(a string) bool {
	return a != "" && len(a) <= 48 && strings.Trim(a, "abcdefghijklmnopqrstuvwxyz0123456789-") == "" && a[0] != '-'
}

func draftRefName(actor, slug string) plumbing.ReferenceName {
	return plumbing.ReferenceName(draftRefPrefix + actor + "/" + slug)
}

func (r *Repo) writeObject(o interface {
	Encode(plumbing.EncodedObject) error
}, t plumbing.ObjectType,
) (plumbing.Hash, error) {
	obj := r.r.Storer.NewEncodedObject()
	obj.SetType(t)
	if err := o.Encode(obj); err != nil {
		return plumbing.ZeroHash, ErrStorage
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

func (r *Repo) writeTree(files map[string]string) (plumbing.Hash, error) {
	dirs := map[string]map[string]string{}
	var entries []object.TreeEntry
	for _, name := range slices.Sorted(maps.Keys(files)) {
		if dir, rest, ok := strings.Cut(name, "/"); ok {
			if dirs[dir] == nil {
				dirs[dir] = map[string]string{}
			}
			dirs[dir][rest] = files[name]
			continue
		}
		h, err := r.writeObject(rawBlob(files[name]), plumbing.BlobObject)
		if err != nil {
			return plumbing.ZeroHash, err
		}
		entries = append(entries, object.TreeEntry{Name: name, Mode: filemode.Regular, Hash: h})
	}
	for dir, sub := range dirs {
		h, err := r.writeTree(sub)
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
	return r.writeObject(&object.Tree{Entries: entries}, plumbing.TreeObject)
}

func (r *Repo) SaveDraft(actor, slug, base string, files scripthost.Files, msg, author string) (DraftRef, error) {
	if !ValidSlug(slug) || !ValidActor(actor) || base != "" && !validTreeHash(base) {
		return DraftRef{}, ErrInvalid
	}
	if err := CheckFiles(files); err != nil {
		return DraftRef{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	name := draftRefName(actor, slug)
	var parents []plumbing.Hash
	if ref, err := r.r.Storer.Reference(name); err == nil {
		parents = []plumbing.Hash{ref.Hash()}
	} else if n, _ := r.draftCount(); n >= MaxDrafts {
		return DraftRef{}, ErrInvalid
	}
	sub, err := r.writeTree(files)
	if err != nil {
		return DraftRef{}, err
	}
	root, err := r.writeObject(&object.Tree{Entries: []object.TreeEntry{{Name: slug, Mode: filemode.Dir, Hash: sub}}}, plumbing.TreeObject)
	if err != nil {
		return DraftRef{}, err
	}
	msg = strings.TrimSpace(msg)
	if msg == "" {
		msg = "Update"
	}
	msg = truncate(strings.ReplaceAll(msg, "\n", " "), 200)
	if author == "" {
		author = "Agent"
	}
	sig := object.Signature{Name: author, Email: "skills@popcan.invalid", When: r.now()}
	h, err := r.writeObject(&object.Commit{Author: sig, Committer: sig, Message: msg + draftBase + base, TreeHash: root, ParentHashes: parents}, plumbing.CommitObject)
	if err != nil {
		return DraftRef{}, err
	}
	if err := r.r.Storer.SetReference(plumbing.NewHashReference(name, h)); err != nil {
		return DraftRef{}, ErrStorage
	}
	return DraftRef{Actor: actor, Slug: slug, Commit: h.String(), Tree: sub.String(), Base: base, Message: msg, Author: author, At: sig.When.Unix()}, nil
}

func (r *Repo) draftCount() (int, error) {
	n := 0
	err := r.eachDraft(func(*plumbing.Reference, string, string) { n++ })
	return n, err
}

func (r *Repo) eachDraft(f func(ref *plumbing.Reference, actor, slug string)) error {
	it, err := r.r.Storer.IterReferences()
	if err != nil {
		return ErrStorage
	}
	defer it.Close()
	return it.ForEach(func(ref *plumbing.Reference) error {
		rest, ok := strings.CutPrefix(ref.Name().String(), draftRefPrefix)
		if !ok {
			return nil
		}
		actor, slug, ok := strings.Cut(rest, "/")
		if ok && ValidActor(actor) && ValidSlug(slug) {
			f(ref, actor, slug)
		}
		return nil
	})
}

func (r *Repo) draftOf(ref *plumbing.Reference, actor, slug string) (DraftRef, *object.Tree, error) {
	c, err := r.r.CommitObject(ref.Hash())
	if err != nil {
		return DraftRef{}, nil, ErrStorage
	}
	t, err := c.Tree()
	if err != nil {
		return DraftRef{}, nil, ErrStorage
	}
	e, err := t.FindEntry(slug)
	if err != nil {
		return DraftRef{}, nil, ErrStorage
	}
	st, err := r.r.TreeObject(e.Hash)
	if err != nil {
		return DraftRef{}, nil, ErrStorage
	}
	msg, base, _ := strings.Cut(c.Message, draftBase)
	if !validTreeHash(base) {
		base = ""
	}
	return DraftRef{Actor: actor, Slug: slug, Commit: c.Hash.String(), Tree: e.Hash.String(), Base: base, Message: msg, Author: c.Author.Name, At: c.Author.When.Unix()}, st, nil
}

func (r *Repo) Draft(actor, slug string) (DraftRef, scripthost.Files, error) {
	if !ValidSlug(slug) || !ValidActor(actor) {
		return DraftRef{}, nil, ErrNotFound
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	ref, err := r.r.Storer.Reference(draftRefName(actor, slug))
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		return DraftRef{}, nil, ErrNotFound
	}
	if err != nil {
		return DraftRef{}, nil, ErrStorage
	}
	d, st, err := r.draftOf(ref, actor, slug)
	if err != nil {
		return DraftRef{}, nil, err
	}
	files, err := filesOfTree(st)
	return d, files, err
}

func (r *Repo) DeleteDraft(actor, slug string) error {
	if !ValidSlug(slug) || !ValidActor(actor) {
		return ErrNotFound
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.r.Storer.RemoveReference(draftRefName(actor, slug)); err != nil && !errors.Is(err, plumbing.ErrReferenceNotFound) {
		return ErrStorage
	}
	return nil
}

func (r *Repo) Drafts(slug string) ([]DraftRef, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []DraftRef{}
	var failed error
	err := r.eachDraft(func(ref *plumbing.Reference, actor, s string) {
		if slug != "" && s != slug {
			return
		}
		d, _, err := r.draftOf(ref, actor, s)
		if err != nil {
			failed = err
			return
		}
		out = append(out, d)
	})
	if err != nil || failed != nil {
		return nil, ErrStorage
	}
	slices.SortFunc(out, func(a, b DraftRef) int {
		return strings.Compare(a.Slug+"/"+a.Actor, b.Slug+"/"+b.Actor)
	})
	return out, nil
}

// DiffTrees compares two trees of one skill; an empty from is a skill that did not exist.
func (r *Repo) DiffTrees(from, to string) ([]FileDiff, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	tree := func(h string) (*object.Tree, error) {
		if h == "" {
			return &object.Tree{}, nil
		}
		if !validTreeHash(h) {
			return nil, ErrNotFound
		}
		t, err := r.r.TreeObject(plumbing.NewHash(h))
		if err != nil {
			return nil, ErrNotFound
		}
		return t, nil
	}
	a, err := tree(from)
	if err != nil {
		return nil, err
	}
	b, err := tree(to)
	if err != nil {
		return nil, err
	}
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
		text := p.String()
		if len(text) > 256<<10 {
			text = text[:256<<10]
		}
		out = append(out, FileDiff{Path: name, Status: status, Patch: text})
	}
	slices.SortFunc(out, func(a, b FileDiff) int { return strings.Compare(a.Path, b.Path) })
	return out, nil
}
