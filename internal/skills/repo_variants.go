package skills

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/workspace"
)

const (
	// Variants are scratch commits outside refs/heads, so no clone, push or draft ever sees them.
	variantRefPrefix = "refs/popcan/variants/"
	variantChosen    = "chosen"

	MaxVariants    = 3
	maxVariantSets = 100
	variantsKept   = 7 * 24 * time.Hour
)

// maxDrawnBytes is the most a variant's drawing takes where it is kept; one larger is no choice.
var maxDrawnBytes = 384 << 10

// variantNote is what a variant's commit says besides its files.
type variantNote struct {
	Note string `json:"note"`
	Base string `json:"base"`
	N    int    `json:"n"`
	// Work is the actor's module as it was when the variants were proposed; a choice is refused once it moved on.
	Work  string          `json:"work"`
	Drawn json.RawMessage `json:"drawn,omitempty"`
}

// StoredVariant is one variant as it is kept: its files are a tree of the module's own files.
type StoredVariant struct {
	N      int    `json:"n"`
	Note   string `json:"note"`
	Base   string `json:"base"`
	Commit string `json:"commit"`
	At     int64  `json:"at"`
	work   string
	// Drawn is what the variant looked like when it was proposed, a Variant.
	Drawn json.RawMessage `json:"-"`
}

func variantRef(actor, slug, name string) plumbing.ReferenceName {
	return plumbing.ReferenceName(variantRefPrefix + actor + "/" + slug + "/" + name)
}

func variantName(n int) string { return "v" + strconv.Itoa(n) }

// WorkingTree names the module's files as the actor has them now: its draft, else main.
func (r *Repo) WorkingTree(actor, slug string) (string, error) {
	if !ValidActor(actor) || !ValidSlug(slug) {
		return "", ErrInvalid
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.workingTree(actor, slug)
}

func (r *Repo) workingTree(actor, slug string) (string, error) {
	d, err := r.loadDraft(actor)
	if err != nil {
		return "", err
	}
	ref, err := r.draftRef(d, slug)
	return ref.Tree, err
}

func (r *Repo) fresh(at int64) bool { return !time.Unix(at, 0).Before(r.now().Add(-variantsKept)) }

// PutVariants replaces the actor's variants of a module with these and keeps the record of the last choice. base is
// the version of the module they started from and work names the actor's files then: when those moved on meanwhile,
// the variants are refused.
func (r *Repo) PutVariants(actor, slug, base, work string, notes []string, files []scripthost.Files, drawn []json.RawMessage) ([]StoredVariant, error) {
	if !ValidActor(actor) || !ValidSlug(slug) || len(files) == 0 || len(files) > MaxVariants || len(notes) != len(files) || len(drawn) != len(files) || base != "" && !validTreeHash(base) || work != "" && !validTreeHash(work) {
		return nil, ErrInvalid
	}
	for i, f := range files {
		if err := ownFiles(f); err != nil {
			return nil, err
		}
		if len(drawn[i]) > maxDrawnBytes {
			return nil, fmt.Errorf("%w: a drawing is at most %d KiB", ErrInvalid, maxDrawnBytes>>10)
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if now, err := r.workingTree(actor, slug); err != nil {
		return nil, err
	} else if now != work {
		return nil, fmt.Errorf("%w: your draft of the module changed while the variants were drawn; propose them again", ErrVariantChanged)
	}
	sets, err := r.variantSets()
	if err != nil {
		return nil, err
	}
	for key, at := range sets {
		if !r.fresh(at) {
			a, s, _ := strings.Cut(key, "/")
			if err := r.dropVariants(a, s, true); err != nil {
				return nil, err
			}
			delete(sets, key)
		}
	}
	if _, mine := sets[actor+"/"+slug]; !mine && len(sets) >= maxVariantSets {
		return nil, fmt.Errorf("%w: too many sets of variants wait for the owner", ErrInvalid)
	}
	if err := r.dropVariants(actor, slug, false); err != nil {
		return nil, err
	}
	out := make([]StoredVariant, 0, len(files))
	for i, f := range files {
		t := workspace.Tree{}
		for p, src := range f {
			b, err := r.putBlob(src)
			if err != nil {
				return nil, err
			}
			t[p] = b
		}
		h, err := r.writeTree(t)
		if err != nil {
			return nil, err
		}
		v := variantNote{Note: truncate(notes[i], 200), Base: base, N: i + 1, Work: work, Drawn: drawn[i]}
		msg, err := json.Marshal(v)
		if err != nil {
			return nil, ErrStorage
		}
		sig := object.Signature{Name: actor, Email: "skills@popcan.invalid", When: r.now()}
		c, err := r.writeObject(&object.Commit{Author: sig, Committer: sig, Message: string(msg), TreeHash: h}, plumbing.CommitObject)
		if err != nil {
			return nil, err
		}
		if err := r.r.Storer.SetReference(plumbing.NewHashReference(variantRef(actor, slug, variantName(v.N)), c)); err != nil {
			return nil, ErrStorage
		}
		out = append(out, StoredVariant{N: v.N, Note: v.Note, Base: base, Commit: c.String(), At: r.now().Unix(), work: work, Drawn: v.Drawn})
	}
	return out, nil
}

// variantSets are the actor/slug pairs that have variants or a record of a choice, with when they were made.
func (r *Repo) variantSets() (map[string]int64, error) {
	it, err := r.r.Storer.IterReferences()
	if err != nil {
		return nil, ErrStorage
	}
	defer it.Close()
	out := map[string]int64{}
	err = it.ForEach(func(ref *plumbing.Reference) error {
		rest, ok := strings.CutPrefix(ref.Name().String(), variantRefPrefix)
		if !ok {
			return nil
		}
		parts := strings.Split(rest, "/")
		if len(parts) != 3 || !ValidActor(parts[0]) || !ValidSlug(parts[1]) {
			return nil
		}
		at := int64(0)
		if c, err := r.r.CommitObject(ref.Hash()); err == nil {
			at = c.Committer.When.Unix()
		}
		key := parts[0] + "/" + parts[1]
		if was, ok := out[key]; !ok || at > was {
			out[key] = at
		}
		return nil
	})
	if err != nil {
		return nil, ErrStorage
	}
	return out, nil
}

func (r *Repo) dropVariants(actor, slug string, chosen bool) error {
	names := []string{}
	for n := 1; n <= MaxVariants; n++ {
		names = append(names, variantName(n))
	}
	if chosen {
		names = append(names, variantChosen)
	}
	for _, name := range names {
		if err := r.r.Storer.RemoveReference(variantRef(actor, slug, name)); err != nil && !errors.Is(err, plumbing.ErrReferenceNotFound) {
			return ErrStorage
		}
	}
	return nil
}

func (r *Repo) readVariant(actor, slug, name string) (StoredVariant, *object.Commit, error) {
	ref, err := r.r.Storer.Reference(variantRef(actor, slug, name))
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		return StoredVariant{}, nil, ErrNotFound
	}
	if err != nil {
		return StoredVariant{}, nil, ErrStorage
	}
	c, err := r.r.CommitObject(ref.Hash())
	if err != nil {
		return StoredVariant{}, nil, ErrStorage
	}
	var v variantNote
	if json.Unmarshal([]byte(c.Message), &v) != nil || v.Base != "" && !validTreeHash(v.Base) {
		return StoredVariant{}, nil, ErrStorage
	}
	return StoredVariant{N: v.N, Note: v.Note, Base: v.Base, Commit: c.Hash.String(), At: c.Committer.When.Unix(), work: v.Work, Drawn: v.Drawn}, c, nil
}

// Variants lists the actor's variants of a module that wait, and the one the owner chose last, if any. Variants older
// than a week wait no more.
func (r *Repo) Variants(actor, slug string) (waiting []StoredVariant, chosen *StoredVariant, err error) {
	if !ValidActor(actor) || !ValidSlug(slug) {
		return nil, nil, ErrNotFound
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for n := 1; n <= MaxVariants; n++ {
		v, _, err := r.readVariant(actor, slug, variantName(n))
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		if r.fresh(v.At) {
			waiting = append(waiting, v)
		}
	}
	if v, _, err := r.readVariant(actor, slug, variantChosen); err == nil {
		chosen = &v
	} else if !errors.Is(err, ErrNotFound) {
		return nil, nil, err
	}
	return waiting, chosen, nil
}

// VariantFiles are the files of a variant that waits.
func (r *Repo) VariantFiles(actor, slug string, n int) (StoredVariant, scripthost.Files, error) {
	if !ValidActor(actor) || !ValidSlug(slug) || n < 1 || n > MaxVariants {
		return StoredVariant{}, nil, ErrNotFound
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	v, c, err := r.readVariant(actor, slug, variantName(n))
	if err != nil {
		return StoredVariant{}, nil, err
	}
	if !r.fresh(v.At) {
		return StoredVariant{}, nil, ErrNotFound
	}
	t, err := r.r.TreeObject(c.TreeHash)
	if err != nil {
		return StoredVariant{}, nil, ErrStorage
	}
	files, err := filesOfTree(t)
	return v, files, err
}

// ChooseVariant makes variant n the actor's draft of the module, from the version the variants started from, then
// drops every variant and records the choice. commit is the variant the owner saw: a choice of one that was proposed
// again since, or made after the actor's draft moved on, is refused rather than drop that work.
func (r *Repo) ChooseVariant(actor, slug string, n int, commit, author string) (DraftRef, error) {
	if !ValidActor(actor) || !ValidSlug(slug) || n < 1 || n > MaxVariants {
		return DraftRef{}, ErrNotFound
	}
	if !validTreeHash(commit) {
		return DraftRef{}, fmt.Errorf("%w: name the variant shown by its commit", ErrInvalid)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	v, c, err := r.readVariant(actor, slug, variantName(n))
	if err != nil {
		return DraftRef{}, err
	}
	if !r.fresh(v.At) {
		return DraftRef{}, ErrNotFound
	}
	if v.Commit != commit {
		return DraftRef{}, fmt.Errorf("%w: the agent proposed other variants since; look at them again", ErrVariantChanged)
	}
	if now, err := r.workingTree(actor, slug); err != nil {
		return DraftRef{}, err
	} else if now != v.work {
		return DraftRef{}, fmt.Errorf("%w: the agent changed its draft of the module since it proposed them; ask it to propose them again", ErrVariantChanged)
	}
	t, err := r.r.TreeObject(c.TreeHash)
	if err != nil {
		return DraftRef{}, ErrStorage
	}
	files, err := filesOfTree(t)
	if err != nil {
		return DraftRef{}, err
	}
	msg := "Variant " + strconv.Itoa(n) + " the owner chose"
	if v.Note != "" {
		msg += ": " + v.Note
	}
	d, err := r.saveDraft(actor, slug, v.Base, files, note(msg, author, r.now().Unix()))
	if err != nil {
		return DraftRef{}, err
	}
	if err := r.dropVariants(actor, slug, true); err != nil {
		return DraftRef{}, err
	}
	if err := r.r.Storer.SetReference(plumbing.NewHashReference(variantRef(actor, slug, variantChosen), c.Hash)); err != nil {
		return DraftRef{}, ErrStorage
	}
	return d, nil
}

// DropVariants forgets the actor's variants of a module and the record of a choice.
func (r *Repo) DropVariants(actor, slug string) error {
	if !ValidActor(actor) || !ValidSlug(slug) {
		return ErrNotFound
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.dropVariants(actor, slug, true)
}

// VariantActors are the actors whose variants of a module wait, sorted.
func (r *Repo) VariantActors(slug string) ([]string, error) {
	if !ValidSlug(slug) {
		return nil, ErrNotFound
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	sets, err := r.variantSets()
	if err != nil {
		return nil, err
	}
	var out []string
	for key, at := range sets {
		if a, s, _ := strings.Cut(key, "/"); s == slug && r.fresh(at) {
			out = append(out, a)
		}
	}
	slices.Sort(out)
	return out, nil
}
