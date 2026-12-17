package skills

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/go-git/go-git/v5/plumbing/filemode"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/workspace"
)

const maxRefusedShown = 20

// Checkout is the caller's draft as files an agent edits with its own tools. The draft stays the truth: Take puts
// what the agent changed into it and says what has to change in the files to match it again.
type Checkout struct {
	s     *Service
	c     Caller
	label string

	mu    sync.Mutex
	seen  map[string]checkoutFile
	next  map[string]checkoutFile
	blobs map[string]string
}

// checkoutFile is a file as the checkout has it. One that is not kept is written by Popcan or stands for no file.
type checkoutFile struct {
	text string
	// was is the draft's text it was made from: another one than text only after a refusal.
	was  string
	kept bool
}

func (s *Service) Checkout(c Caller, label string) *Checkout {
	return &Checkout{s: s, c: c, label: label, seen: map[string]checkoutFile{}, blobs: map[string]string{}}
}

// wanted are the files of the checkout as the draft is now.
func (k *Checkout) wanted(ctx context.Context) (map[string]checkoutFile, map[string]bool, error) {
	v, gen, err := k.s.view(ctx, k.c, false)
	if err != nil {
		return nil, nil, err
	}
	out := make(map[string]checkoutFile, len(v.Files)+len(gen))
	blobs := make(map[string]string, len(v.Files))
	for p, b := range v.Files {
		if b.Mode != uint32(filemode.Regular) || workspace.CheckPath(p) != nil {
			continue
		}
		text, ok := k.blobs[b.Hash]
		if !ok {
			if n, err := k.s.repo.BlobSize(b); err != nil {
				return nil, nil, err
			} else if n > MaxFileBytes {
				continue
			}
			if text, err = k.s.repo.Blob(b); err != nil {
				return nil, nil, err
			}
		}
		blobs[b.Hash] = text
		out[p] = checkoutFile{text: text, was: text, kept: true}
	}
	k.blobs = blobs
	for _, p := range workspace.Placeholders {
		if _, ok := out[p]; !ok {
			out[p] = checkoutFile{}
		}
	}
	virtual := make(map[string]bool, len(gen))
	for p, text := range gen {
		out[p], virtual[p] = checkoutFile{text: text()}, true
	}
	return out, virtual, nil
}

func put(files map[string]checkoutFile, virtual map[string]bool, only func(p string) bool) []workspace.File {
	out := []workspace.File{}
	for _, p := range slices.Sorted(maps.Keys(files)) {
		if only == nil || only(p) {
			out = append(out, workspace.File{Path: p, Text: files[p].text, ReadOnly: virtual[p]})
		}
	}
	return out
}

// Open answers every file of a new checkout.
func (k *Checkout) Open(ctx context.Context) ([]workspace.File, error) {
	if err := k.s.notRenaming(); err != nil {
		return nil, err
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	want, virtual, err := k.wanted(ctx)
	if err != nil {
		return nil, err
	}
	k.seen, k.next = want, want
	return put(want, virtual, nil), nil
}

// Pushed says that the checkout got the changes of the last Take.
func (k *Checkout) Pushed() {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.seen = k.next
}

// edits are the files that differ from what the checkout had, without those skip names: they are being written.
func (k *Checkout) edits(got workspace.Listing, skip func(p string) bool, refused map[string]string) []fileEdit {
	var out []fileEdit
	for p, text := range got.Files {
		old, had := k.seen[p]
		if had && old.text == text || skip(p) {
			continue
		}
		if why := unfit(p, text); why != "" {
			refused[p] = why
			continue
		}
		e := fileEdit{path: p, now: &text}
		if old.kept {
			e.was = &old.was
		}
		out = append(out, e)
	}
	for p, old := range k.seen {
		_, there := got.Files[p]
		_, odd := got.Refused[p]
		if old.kept && !there && !odd && !skip(p) {
			out = append(out, fileEdit{path: p, was: &old.was})
		}
	}
	for p, why := range got.Refused {
		if !skip(p) {
			refused[p] = why
		}
	}
	slices.SortFunc(out, func(a, b fileEdit) int { return strings.Compare(a.path, b.path) })
	return out
}

// unfit says why a file an agent wrote cannot be one of the workspace, and "" when it can.
func unfit(p, text string) string {
	if err := workspace.CheckPath(p); err != nil {
		return strings.TrimPrefix(err.Error(), workspace.ErrPath.Error()+": ")
	}
	switch {
	case len(text) > MaxFileBytes:
		return "is over " + strconv.Itoa(MaxFileBytes>>10) + " KiB"
	case !utf8.ValidString(text) || strings.ContainsRune(text, 0):
		return "is not text"
	}
	if h, ok := errors.AsType[*HiddenError](hiddenIn(scripthost.Files{p: text})); ok {
		pr := h.Problems[0]
		return "line " + strconv.Itoa(pr.Line) + ": " + pr.Message
	}
	return ""
}

// hold takes the lease of every skill the edits change; the edits of one that somebody else holds are refused.
func (k *Checkout) hold(ctx context.Context, edits []fileEdit, refused map[string]string) []fileEdit {
	errs := map[string]error{}
	return slices.DeleteFunc(edits, func(e fileEdit) bool {
		m, _, ok := workspace.Split(e.path)
		if !ok {
			return false
		}
		err, done := errs[m.Slug]
		if !done {
			err = k.s.Hold(ctx, k.c, k.label, m.Slug)
			errs[m.Slug] = err
		}
		if err != nil {
			refused[e.path] = strings.TrimPrefix(err.Error(), "workspace: ")
		}
		return err != nil
	})
}

// Take puts the agent's edits into the draft. What it refuses goes back to the draft's version in the files, and
// Refused says why. Files skip names are left alone on both sides.
func (k *Checkout) Take(ctx context.Context, got workspace.Listing, skip func(p string) bool) (workspace.Changes, error) {
	if err := k.s.notRenaming(); err != nil {
		return workspace.Changes{}, err
	}
	if skip == nil {
		skip = func(string) bool { return false }
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if _, ok := got.Files[workspace.Guide]; !ok {
		return workspace.Changes{}, workspace.ErrArchive
	}
	refused := map[string]string{}
	edits := k.hold(ctx, k.edits(got, skip, refused), refused)
	if len(edits) > 0 {
		left, err := k.s.repo.Absorb(ActorOf(k.c), k.label, edits)
		if err != nil {
			return workspace.Changes{}, err
		}
		maps.Copy(refused, left)
	}
	want, virtual, err := k.wanted(ctx)
	if err != nil {
		return workspace.Changes{}, err
	}
	now := make(map[string]checkoutFile, len(got.Files))
	for p, text := range got.Files {
		was := text
		if _, no := refused[p]; no {
			was = k.seen[p].was
		}
		now[p] = checkoutFile{text: text, was: was, kept: want[p].kept}
	}
	k.keep(now, skip)
	out := workspace.Changes{Refused: reasons(refused)}
	out.Put = put(want, virtual, func(p string) bool {
		text, there := got.Files[p]
		return !skip(p) && (!there || text != want[p].text)
	})
	for _, p := range slices.Sorted(maps.Keys(got.Files)) {
		if _, ok := want[p]; !ok && !skip(p) {
			out.Remove = append(out.Remove, p)
		}
	}
	for _, p := range slices.Sorted(maps.Keys(got.Refused)) {
		if _, ok := want[p]; !ok && !skip(p) {
			out.Remove = append(out.Remove, p)
		}
	}
	next := maps.Clone(want)
	k.keep(next, skip)
	k.seen, k.next = now, next
	return out, nil
}

// keep leaves the files skip names in next as they were seen last.
func (k *Checkout) keep(next map[string]checkoutFile, skip func(p string) bool) {
	maps.DeleteFunc(next, func(p string, _ checkoutFile) bool { return skip(p) })
	for p, old := range k.seen {
		if skip(p) {
			next[p] = old
		}
	}
}

func reasons(refused map[string]string) []string {
	var out []string
	for _, p := range slices.Sorted(maps.Keys(refused)) {
		if len(out) == maxRefusedShown {
			return append(out, "and "+strconv.Itoa(len(refused)-maxRefusedShown)+" more")
		}
		why := refused[p]
		if name := strconv.QuoteToASCII(p); !strings.HasPrefix(why, name) {
			why = truncate(name, 200) + " " + why
		}
		out = append(out, truncate(why, 400))
	}
	return out
}
