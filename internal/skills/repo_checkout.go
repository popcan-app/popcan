package skills

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/workspace"
)

// fileEdit is a file an agent changed in its checkout. A nil text is no file.
type fileEdit struct {
	path     string
	was, now *string
}

// Loose are the files a draft has in the folder of a skill that has no index.ts yet.
func (r *Repo) Loose(actor, slug string) (scripthost.Files, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	d, err := r.loadDraft(actor)
	if err != nil {
		return nil, err
	}
	out := scripthost.Files{}
	for _, dir := range d.merged.Folders(slug) {
		for p, b := range d.merged.Under(dir) {
			if out[p], err = r.blob(b); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

func (r *Repo) textBlob(t workspace.Tree, p string, src *string) (workspace.Blob, error) {
	if src == nil {
		return workspace.Blob{}, nil
	}
	return r.putEdit(t, p, *src)
}

func setBlob(t workspace.Tree, p string, b workspace.Blob) {
	if b == (workspace.Blob{}) {
		delete(t, p)
	} else {
		t[p] = b
	}
}

// Absorb puts an agent's edits of its checkout into the actor's draft in one commit, and answers why it left some out.
// A file the draft changed since the agent got it stays as the draft has it. One main changed becomes a conflict.
func (r *Repo) Absorb(actor, author string, edits []fileEdit) (map[string]string, error) {
	if !ValidActor(actor) {
		return nil, ErrInvalid
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	d, err := r.loadDraft(actor)
	if err != nil {
		return nil, err
	}
	refused := map[string]string{}
	base, merged := maps.Clone(d.base), maps.Clone(d.merged)
	folders := map[string][]string{}
	touched := map[string]bool{}
	for _, e := range edits {
		was, err := r.textBlob(d.merged, e.path, e.was)
		if err != nil {
			return nil, err
		}
		now, err := r.textBlob(d.merged, e.path, e.now)
		if err != nil {
			return nil, err
		}
		cur := d.merged[e.path]
		switch {
		case cur == now:
			continue
		case cur != was && d.base[e.path] != cur:
			refused[e.path] = "was changed by a tool at the same time, and that version stays"
			continue
		}
		if now != (workspace.Blob{}) && cur == (workspace.Blob{}) {
			if other, clash := workspace.Clash(d.merged, e.path); clash {
				refused[e.path] = "cannot stand beside " + other
				continue
			}
		}
		if cur != was {
			setBlob(d.base, e.path, was)
		}
		setBlob(d.merged, e.path, now)
		slug := ""
		if m, _, ok := workspace.Split(e.path); ok {
			slug = m.Slug
			folders[m.Dir()] = append(folders[m.Dir()], e.path)
		}
		touched[slug] = true
	}
	for dir, paths := range folders {
		n, size, err := r.weigh(d.merged.Under(dir))
		if err != nil {
			return nil, err
		}
		was, wasSize, err := r.weigh(merged.Under(dir))
		if err != nil {
			return nil, err
		}
		if (n <= MaxSkillFiles || n <= was) && (size <= MaxSkillBytes || size <= wasSize) {
			continue
		}
		for _, p := range paths {
			refused[p] = fmt.Sprintf("is too much: a skill has at most %d files and %d MiB", MaxSkillFiles, MaxSkillBytes>>20)
			setBlob(d.base, p, base[p])
			setBlob(d.merged, p, merged[p])
		}
	}
	if len(touched) == 0 {
		return refused, nil
	}
	r.noteEdits(d, touched, author)
	if err := r.storeDraft(d); errors.Is(err, ErrInvalid) {
		for _, e := range edits {
			if _, done := refused[e.path]; !done {
				refused[e.path] = strings.TrimPrefix(err.Error(), ErrInvalid.Error()+": ")
			}
		}
	} else if err != nil {
		return nil, err
	}
	return refused, nil
}

func (r *Repo) weigh(t workspace.Tree) (files int, bytes int64, err error) {
	for _, b := range t {
		n, err := r.size(b)
		if err != nil {
			return 0, 0, err
		}
		bytes += n
	}
	return len(t), bytes, nil
}

// noteEdits says who changed the touched skills, and forgets the parts of a draft that are as on main again.
func (r *Repo) noteEdits(d *draft, touched map[string]bool, author string) {
	changed := workspace.Changed(d.base, d.merged)
	for slug := range touched {
		in := d.in(slug)
		if slug == "" {
			in = func(p string) bool { _, _, ok := workspace.Split(p); return !ok }
		}
		if !slices.ContainsFunc(changed, in) {
			delete(d.notes, slug)
			continue
		}
		if slug != "" && !slices.ContainsFunc(d.merged.Modules(), func(m workspace.Module) bool { return m.Slug == slug }) {
			delete(d.notes, slug)
			slug = ""
		}
		d.notes[slug] = note("Edit files", author, r.now().Unix())
	}
}
