package skills

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/workspace"
)

const (
	draftRefPrefix = "refs/heads/draft/"
	draftNotes     = "\n\npopcan-draft "
	// Drafts had a branch per skill before the workspace.
	oldDraftPrefix = "refs/heads/drafts/"
	oldDraftBase   = "\n\nbase "

	MaxDrafts       = 600
	MaxDraftChanges = 1024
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

// ConflictError names the files a draft and main both changed since the draft started.
type ConflictError struct {
	Paths []string
}

func (e *ConflictError) Error() string {
	list := e.Paths
	more := ""
	if len(list) > 10 {
		list, more = list[:10], fmt.Sprintf(" and %d more", len(e.Paths)-10)
	}
	return ErrStale.Error() + "; changed in both: " + strings.Join(list, ", ") + more
}

func (e *ConflictError) Unwrap() error { return ErrStale }

func ValidActor(a string) bool {
	return a != "" && len(a) <= 48 && strings.Trim(a, "abcdefghijklmnopqrstuvwxyz0123456789-") == "" && a[0] != '-'
}

// draftNote is what the last save of a part of a draft said. The part is a skill's slug, or "" for
// files outside skills.
type draftNote struct {
	Message string `json:"message"`
	Author  string `json:"author"`
	At      int64  `json:"at"`
}

// draft is an actor's branch over the whole workspace. Its commit has the draft's tree, the commit's
// only parent the tree it started from. Loaded, it already stands on main as main is now: main holds
// merged's files the draft did not touch, and conflicts are the paths both sides changed.
type draft struct {
	actor     string
	commit    string
	notes     map[string]draftNote
	main      workspace.Tree
	base      workspace.Tree
	merged    workspace.Tree
	conflicts []string
}

func draftRefName(actor string) plumbing.ReferenceName {
	return plumbing.ReferenceName(draftRefPrefix + actor)
}

func parseDraftNotes(msg string) map[string]draftNote {
	out := map[string]draftNote{}
	_, raw, ok := strings.Cut(msg, draftNotes)
	if !ok || len(raw) > 1<<20 {
		return out
	}
	var in map[string]draftNote
	if json.Unmarshal([]byte(raw), &in) != nil {
		return out
	}
	for slug, n := range in {
		if slug == "" || ValidSlug(slug) {
			n.Message, n.Author = truncate(n.Message, 200), truncate(n.Author, 200)
			out[slug] = n
		}
	}
	return out
}

func (r *Repo) loadDraft(actor string) (*draft, error) {
	main, err := r.main()
	if err != nil {
		return nil, err
	}
	d := &draft{actor: actor, notes: map[string]draftNote{}, main: main, base: main, merged: main}
	ref, err := r.r.Storer.Reference(draftRefName(actor))
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		d.base, d.merged = maps.Clone(main), maps.Clone(main)
		return d, nil
	}
	if err != nil {
		return nil, ErrStorage
	}
	c, err := r.r.CommitObject(ref.Hash())
	if err != nil || c.NumParents() != 1 {
		return nil, ErrStorage
	}
	p, err := c.Parent(0)
	if err != nil {
		return nil, ErrStorage
	}
	base, err := r.tree(p.TreeHash)
	if err != nil {
		return nil, err
	}
	mine, err := r.tree(c.TreeHash)
	if err != nil {
		return nil, err
	}
	d.commit, d.notes = c.Hash.String(), parseDraftNotes(c.Message)
	d.merged, d.base, d.conflicts = workspace.Merge(base, main, mine, nil)
	return d, nil
}

func (r *Repo) storeDraft(d *draft) error {
	name := draftRefName(d.actor)
	changed := workspace.Changed(d.base, d.merged)
	if len(changed) == 0 && len(d.notes) == 0 {
		if err := r.r.Storer.RemoveReference(name); err != nil && !errors.Is(err, plumbing.ErrReferenceNotFound) {
			return ErrStorage
		}
		return nil
	}
	if len(changed) > MaxDraftChanges {
		return fmt.Errorf("%w: a draft changes at most %d files", ErrInvalid, MaxDraftChanges)
	}
	if d.commit == "" {
		if actors, err := r.draftActors(); err != nil {
			return err
		} else if len(actors) >= MaxDrafts {
			return fmt.Errorf("%w: too many drafts", ErrInvalid)
		}
	}
	if err := r.checkLimits(d.main, d.merged); err != nil {
		return err
	}
	commit := func(t workspace.Tree, msg string, parents ...plumbing.Hash) (plumbing.Hash, error) {
		h, err := r.writeTree(t)
		if err != nil {
			return h, err
		}
		sig := object.Signature{Name: d.actor, Email: "skills@popcan.invalid", When: r.now()}
		return r.writeObject(&object.Commit{Author: sig, Committer: sig, Message: msg, TreeHash: h, ParentHashes: parents}, plumbing.CommitObject)
	}
	from, err := commit(d.base, "Base of a draft")
	if err != nil {
		return err
	}
	notes, err := json.Marshal(d.notes)
	if err != nil {
		return ErrStorage
	}
	h, err := commit(d.merged, "Draft"+draftNotes+string(notes), from)
	if err != nil {
		return err
	}
	if err := r.r.Storer.SetReference(plumbing.NewHashReference(name, h)); err != nil {
		return ErrStorage
	}
	d.commit = h.String()
	return nil
}

func (r *Repo) draftActors() ([]string, error) {
	it, err := r.r.Storer.IterReferences()
	if err != nil {
		return nil, ErrStorage
	}
	defer it.Close()
	var out []string
	err = it.ForEach(func(ref *plumbing.Reference) error {
		if actor, ok := strings.CutPrefix(ref.Name().String(), draftRefPrefix); ok && ValidActor(actor) {
			out = append(out, actor)
		}
		return nil
	})
	if err != nil {
		return nil, ErrStorage
	}
	slices.Sort(out)
	return out, nil
}

// in picks the paths of a skill's folder on either side of a draft.
func (d *draft) in(slug string) func(p string) bool {
	dirs := slices.Concat(d.main.Folders(slug), d.base.Folders(slug), d.merged.Folders(slug))
	return func(p string) bool {
		return slices.ContainsFunc(dirs, func(dir string) bool { return strings.HasPrefix(p, dir+"/") })
	}
}

// reset takes the picked paths back to main.
func (d *draft) reset(pick func(p string) bool) {
	for _, p := range workspace.Changed(d.base, d.merged) {
		if !pick(p) {
			continue
		}
		for _, t := range []workspace.Tree{d.base, d.merged} {
			if b, ok := d.main[p]; ok {
				t[p] = b
			} else {
				delete(t, p)
			}
		}
	}
	d.conflicts = slices.DeleteFunc(d.conflicts, pick)
}

func (r *Repo) treeVersion(t workspace.Tree, slug string) (string, error) {
	h, err := r.writeTree(t)
	if err != nil {
		return "", err
	}
	v, err := r.version(h, slug)
	if errors.Is(err, ErrNotFound) {
		return "", nil
	}
	return v, err
}

func (r *Repo) draftRef(d *draft, slug string) (DraftRef, error) {
	n := d.notes[slug]
	out := DraftRef{Actor: d.actor, Slug: slug, Commit: d.commit, Message: n.Message, Author: n.Author, At: n.At}
	var err error
	if out.Base, err = r.treeVersion(d.base, slug); err != nil {
		return DraftRef{}, err
	}
	out.Tree, err = r.treeVersion(d.merged, slug)
	return out, err
}

func note(msg, author string, at int64) draftNote {
	msg = strings.TrimSpace(strings.ReplaceAll(msg, "\n", " "))
	if msg == "" {
		msg = "Update"
	}
	if author == "" {
		author = "Agent"
	}
	return draftNote{Message: truncate(msg, 200), Author: truncate(author, 200), At: at}
}

// SaveDraft makes files the skill's own files in the actor's draft. base is the version they started
// from: what main changes after it conflicts with them.
func (r *Repo) SaveDraft(actor, slug, base string, files scripthost.Files, msg, author string) (DraftRef, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.saveDraft(actor, slug, base, files, note(msg, author, r.now().Unix()))
}

func (r *Repo) saveDraft(actor, slug, base string, files scripthost.Files, n draftNote) (DraftRef, error) {
	if !ValidSlug(slug) || !ValidActor(actor) || base != "" && !validTreeHash(base) {
		return DraftRef{}, ErrInvalid
	}
	if err := ownFiles(files); err != nil {
		return DraftRef{}, err
	}
	d, err := r.loadDraft(actor)
	if err != nil {
		return DraftRef{}, err
	}
	now, err := r.treeVersion(d.main, slug)
	if err != nil {
		return DraftRef{}, err
	}
	was, err := r.treeVersion(d.base, slug)
	if err != nil {
		return DraftRef{}, err
	}
	again := base == now && slices.ContainsFunc(d.conflicts, d.in(slug))
	if base != was || again || d.notes[slug] == (draftNote{}) {
		d.reset(d.in(slug))
		if base != now {
			if err := r.startFrom(d, slug, base); err != nil {
				return DraftRef{}, err
			}
		}
	}
	if err := r.put(d.merged, slug, files); err != nil {
		return DraftRef{}, err
	}
	d.notes[slug] = n
	if err := r.storeDraft(d); err != nil {
		return DraftRef{}, err
	}
	if d, err = r.loadDraft(actor); err != nil {
		return DraftRef{}, err
	}
	return r.draftRef(d, slug)
}

// startFrom makes an older version of a skill the one a draft started from.
func (r *Repo) startFrom(d *draft, slug, version string) error {
	own, _, err := r.parts(version)
	if err != nil {
		return err
	}
	dir, ok := dirOf(d.main, slug)
	drop(d.base, slug)
	if version == "" {
		return nil
	}
	t, err := r.tree(own.Hash)
	if err != nil {
		return err
	}
	if !ok {
		files, err := filesOfTree(own)
		if err != nil {
			return err
		}
		dir = r.guessDir(d.main, slug, files)
	}
	for p, b := range t {
		d.base[dir+"/"+p] = b
	}
	return nil
}

// Draft is the actor's draft of a skill: saved by name, or changed through a file of shared/ the
// draft edits.
func (r *Repo) Draft(actor, slug string) (DraftRef, scripthost.Files, error) {
	if !ValidSlug(slug) || !ValidActor(actor) {
		return DraftRef{}, nil, ErrNotFound
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	d, err := r.loadDraft(actor)
	if err != nil {
		return DraftRef{}, nil, err
	}
	ref, err := r.draftRef(d, slug)
	if err != nil {
		return DraftRef{}, nil, err
	}
	if _, saved := d.notes[slug]; !saved {
		now, err := r.treeVersion(d.main, slug)
		if err != nil {
			return DraftRef{}, nil, err
		}
		if ref.Tree == now {
			return DraftRef{}, nil, ErrNotFound
		}
		n := d.notes[""]
		ref.Message, ref.Author, ref.At = n.Message, n.Author, n.At
	}
	if ref.Tree == "" {
		return DraftRef{}, nil, ErrNotFound
	}
	files, err := r.versionFiles(ref.Tree)
	return ref, files, err
}

// DeleteDraft drops what the actor's draft changed in a skill.
func (r *Repo) DeleteDraft(actor, slug string) error {
	if !ValidSlug(slug) || !ValidActor(actor) {
		return ErrNotFound
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	d, err := r.loadDraft(actor)
	if err != nil || d.commit == "" {
		return err
	}
	d.reset(d.in(slug))
	delete(d.notes, slug)
	return r.storeDraft(d)
}

// DropDraft forgets everything the actor drafted and answers the skills it had.
func (r *Repo) DropDraft(actor string) ([]string, error) {
	if !ValidActor(actor) {
		return nil, ErrNotFound
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	d, err := r.loadDraft(actor)
	if err != nil {
		r.log.Error("skills: a draft that cannot be read is dropped", "actor", actor, "err", err)
		if r.r.Storer.RemoveReference(draftRefName(actor)) != nil {
			return nil, ErrStorage
		}
		return nil, nil
	}
	if d.commit == "" {
		return nil, ErrNotFound
	}
	slugs := slices.DeleteFunc(slices.Sorted(maps.Keys(d.notes)), func(s string) bool { return s == "" })
	d.reset(func(string) bool { return true })
	clear(d.notes)
	return slugs, r.storeDraft(d)
}

func (r *Repo) Drafts(slug string) ([]DraftRef, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	actors, err := r.draftActors()
	if err != nil {
		return nil, err
	}
	out := []DraftRef{}
	for _, actor := range actors {
		d, err := r.loadDraft(actor)
		if err != nil {
			r.log.Error("skills: a draft cannot be read", "actor", actor, "err", err)
			continue
		}
		for s := range d.notes {
			if s == "" || slug != "" && s != slug {
				continue
			}
			ref, err := r.draftRef(d, s)
			if err != nil {
				return nil, err
			}
			out = append(out, ref)
		}
	}
	slices.SortFunc(out, func(a, b DraftRef) int {
		return strings.Compare(a.Slug+"/"+a.Actor, b.Slug+"/"+b.Actor)
	})
	return out, nil
}

// DiffTrees compares two versions of one skill, or two trees of the whole workspace.
func (r *Repo) DiffTrees(from, to string) ([]FileDiff, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.diffVersions(from, to)
}

// DraftFiles compares these files of an actor's draft with main.
func (r *Repo) DraftFiles(actor string, paths []string) ([]FileDiff, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	d, err := r.loadDraft(actor)
	if err != nil {
		return nil, err
	}
	sc := &scratch{EncodedObjectStorer: r.r.Storer, objs: map[plumbing.Hash]plumbing.EncodedObject{}}
	var trees [2]*object.Tree
	for i, t := range []workspace.Tree{d.main, d.merged} {
		picked := workspace.Tree{}
		for _, p := range paths {
			if b, ok := t[p]; ok {
				picked[p] = b
			}
		}
		if trees[i], err = r.memTree(sc, picked); err != nil {
			return nil, err
		}
	}
	return diffTrees(trees[0], trees[1], "")
}

// EditDraft changes files outside skills in the actor's draft. edit gets the draft's file and answers
// the new one; ok false deletes it. fresh first takes the named files back to main.
func (r *Repo) EditDraft(actor string, paths []string, fresh bool, msg, author string, edit func(p, src string, exists bool) (string, bool, error)) error {
	if !ValidActor(actor) {
		return ErrInvalid
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	d, err := r.loadDraft(actor)
	if err != nil {
		return err
	}
	if fresh {
		d.reset(func(p string) bool { return slices.Contains(paths, p) })
	}
	for _, p := range paths {
		b, exists := d.merged[p]
		src := ""
		if exists {
			if src, err = r.blob(b); err != nil {
				return err
			}
		}
		next, keep, err := edit(p, src, exists)
		if err != nil {
			return err
		}
		if !keep {
			delete(d.merged, p)
			continue
		}
		if len(next) > MaxFileBytes {
			return fmt.Errorf("%w: %s: file too large", ErrInvalid, p)
		}
		if d.merged[p], err = r.putBlob(next); err != nil {
			return err
		}
	}
	d.notes[""] = note(msg, author, r.now().Unix())
	return r.storeDraft(d)
}

// View is the workspace as an actor sees it: main with the actor's draft on it. An empty actor sees main.
type View struct {
	Files     workspace.Tree
	Modules   []workspace.Module
	Changed   []string
	Conflicts []string
}

func (r *Repo) View(actor string) (View, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if actor == "" {
		c, err := r.head()
		if err != nil || c == nil {
			return View{Files: workspace.Tree{}}, err
		}
		t, err := r.tree(c.TreeHash)
		if err != nil {
			return View{}, err
		}
		mods, err := r.modulesOf(t)
		return View{Files: t, Modules: mods}, err
	}
	d, err := r.loadDraft(actor)
	if err != nil {
		return View{}, err
	}
	return View{Files: d.merged, Modules: d.merged.Modules(), Changed: workspace.Changed(d.main, d.merged), Conflicts: d.conflicts}, nil
}

func (r *Repo) Blob(b workspace.Blob) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.blob(b)
}

func (r *Repo) BlobSize(b workspace.Blob) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.size(b)
}

// importDrafts moves drafts from the branches they had per skill into one draft per actor.
func (r *Repo) importDrafts() error {
	it, err := r.r.Storer.IterReferences()
	if err != nil {
		return ErrStorage
	}
	defer it.Close()
	var refs []*plumbing.Reference
	if err := it.ForEach(func(ref *plumbing.Reference) error {
		if strings.HasPrefix(ref.Name().String(), oldDraftPrefix) {
			refs = append(refs, ref)
		}
		return nil
	}); err != nil {
		return ErrStorage
	}
	for _, ref := range refs {
		if err := r.importDraft(ref); err != nil {
			r.log.Error("skills: a draft could not be moved to the workspace and stays on its old branch", "branch", ref.Name().String(), "err", err)
			continue
		}
		if err := r.r.Storer.RemoveReference(ref.Name()); err != nil {
			return ErrStorage
		}
	}
	return nil
}

func (r *Repo) importDraft(ref *plumbing.Reference) error {
	actor, slug, ok := strings.Cut(strings.TrimPrefix(ref.Name().String(), oldDraftPrefix), "/")
	if !ok || !ValidActor(actor) || !ValidSlug(slug) {
		return ErrInvalid
	}
	c, err := r.r.CommitObject(ref.Hash())
	if err != nil {
		return ErrStorage
	}
	t, err := c.Tree()
	if err != nil {
		return ErrStorage
	}
	h, ok := subtree(t, slug)
	if !ok {
		return ErrStorage
	}
	st, err := r.r.TreeObject(h)
	if err != nil {
		return ErrStorage
	}
	files, err := filesOfTree(st)
	if err != nil {
		return err
	}
	msg, base, _ := strings.Cut(c.Message, oldDraftBase)
	if !validTreeHash(base) {
		base = ""
	}
	_, err = r.saveDraft(actor, slug, base, files, note(msg, c.Author.Name, c.Author.When.Unix()))
	return err
}

// MoveDraft moves an actor's draft of old to new, keeping its files, message and base.
func (r *Repo) MoveDraft(actor, old, new string) error {
	d, files, err := r.Draft(actor, old)
	if err != nil {
		return err
	}
	own, _ := splitShared(files)
	if _, err := r.SaveDraft(actor, new, d.Base, own, d.Message, d.Author); err != nil {
		return err
	}
	return r.DeleteDraft(actor, old)
}
