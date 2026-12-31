package packs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/image/webp"

	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/packs/sources"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	fitsPopcan    = "popcan"
	fitsApp       = "app"
	fitsSigner    = "signer"
	fitsProcessor = "processor"
	fitsBroken    = "broken"
	fitsWithdrawn = "withdrawn"
	fitsRefused   = "refused"

	maxIcon = 1024
)

func markOf(source string, h packfile.Header) string {
	switch {
	case source != sources.Community:
		return "source"
	case h.Kind() == packfile.Server:
		return "checked"
	}
	return "community"
}

// fits says why a version cannot be used here, empty when it can.
func (s *Service) fits(ctx context.Context, source string, h packfile.Header, taken []packfile.Withdrawal) (string, AppHere) {
	var here AppHere
	if h.App != nil && s.o.Phone != nil {
		here, _ = s.o.Phone.App(ctx, h.App.Package)
	}
	_, back := packfile.Withdrawn(taken, h.ID, h.Version)
	switch {
	case back:
		return fitsWithdrawn, here
	case h.Broken != nil:
		return fitsBroken, here
	case !packfile.Fits(h, s.o.Version):
		return fitsPopcan, here
	case h.Server != nil && s.o.Processor != "" && !slices.Contains(h.Server.Processors, s.o.Processor):
		return fitsProcessor, here
	case !here.There:
		return "", here
	case !signedBy(here, h):
		return fitsSigner, here
	case here.Code < h.App.From:
		return fitsApp, here
	}
	return "", here
}

func signedBy(here AppHere, h packfile.Header) bool {
	return len(here.Signers) == 0 || slices.ContainsFunc(here.Signers, func(x string) bool {
		return slices.ContainsFunc(h.App.Signers, func(y string) bool { return strings.EqualFold(x, y) })
	})
}

type withdrawals struct {
	s  *Service
	by map[string][]packfile.Withdrawal
}

func (w *withdrawals) of(ctx context.Context, source string) []packfile.Withdrawal {
	if list, ok := w.by[source]; ok {
		return list
	}
	list, err := w.s.o.From.Withdrawn(ctx, source)
	if err != nil && !errors.Is(err, sources.ErrNotFound) {
		w.s.o.Log.Warn("what a source of packs took back cannot be read", "source", source, "error", err)
	}
	w.by[source] = list
	return list
}

func (q Query) wants(h packfile.Header) bool {
	if q.Kind != "" && string(h.Kind()) != q.Kind {
		return false
	}
	if q.App != "" && (h.App == nil || h.App.Package != q.App) && h.ID != q.App {
		return false
	}
	text := []string{h.ID, h.Name, h.Text}
	if h.App != nil {
		text = append(text, h.App.Package)
	}
	if h.Server != nil {
		text = append(append(append(text, h.Server.Words...), h.Server.Replaces...), h.Server.Purpose)
	}
	all := strings.ToLower(strings.Join(text, "\n"))
	for word := range strings.FieldsSeq(strings.ToLower(q.Query)) {
		if !strings.Contains(all, word) {
			return false
		}
	}
	return true
}

func (s *Service) List(ctx context.Context, q Query) ([]Row, error) {
	have, err := s.o.Store.Q.PackList(ctx)
	if err != nil {
		return nil, err
	}
	listed, err := s.o.From.Packs(ctx)
	if err != nil {
		return nil, err
	}
	places, err := s.o.From.List(ctx)
	if err != nil {
		return nil, err
	}
	called := map[string]string{}
	for _, p := range places {
		called[p.ID] = p.Name
	}
	taken := &withdrawals{s: s, by: map[string][]packfile.Withdrawal{}}
	out, seen := []Row{}, map[string]bool{}
	for _, l := range listed {
		i := slices.IndexFunc(have, func(r db.Pack) bool { return r.ID == l.Header.ID && r.Source == l.Source })
		// Whether it fits asks about the phone, and the pages of server apps ask for this list all the time.
		if i < 0 && !q.wants(l.Header) {
			continue
		}
		row := Row{Source: l.Source, SourceName: called[l.Source], Header: l.Header, Mark: markOf(l.Source, l.Header), State: Free}
		if len(l.Problems) > 0 {
			row.Fits = fitsRefused
		} else {
			row.Fits, _ = s.fits(ctx, l.Source, l.Header, taken.of(ctx, l.Source))
		}
		if i >= 0 {
			seen[l.Header.ID] = true
			if row, err = s.rowOf(ctx, have[i], &l, row, taken); err != nil {
				return nil, err
			}
		}
		if q.wants(row.Header) {
			out = append(out, row)
		}
	}
	for _, r := range have {
		if seen[r.ID] {
			continue
		}
		row, err := s.rowOf(ctx, r, nil, Row{}, taken)
		if err != nil {
			return nil, err
		}
		if q.wants(row.Header) {
			out = append(out, row)
		}
	}
	slices.SortFunc(out, func(a, b Row) int {
		if c := strings.Compare(strings.ToLower(a.Header.Name), strings.ToLower(b.Header.Name)); c != 0 {
			return c
		}
		return strings.Compare(a.Source, b.Source)
	})
	return out, nil
}

// rowOf is a pack that is here. offered is what its source has, and free how that would be shown to somebody without it.
func (s *Service) rowOf(ctx context.Context, r db.Pack, offered *sources.Listed, free Row, taken *withdrawals) (Row, error) {
	h := headerOf(r)
	row := Row{Source: r.Source, SourceName: r.SourceName, Header: h, Mark: markOf(r.Source, h), State: State(r.State)}
	if offered != nil && len(offered.Problems) == 0 && offered.Header.Version > h.Version && free.Fits != fitsWithdrawn {
		row.Header, row.Mark, row.Waiting, row.Fits = offered.Header, free.Mark, offered.Header.Version, free.Fits
		return row, nil
	}
	if _, back := packfile.Withdrawn(taken.of(ctx, r.Source), r.ID, h.Version); back && r.RunAnyway == 0 {
		row.Fits = fitsWithdrawn
	}
	return row, nil
}

type seen struct {
	view    View
	row     *db.Pack
	offered *packfile.Pack
	offer   offer
	card    *card
	job     *job
	away    bool
}

// look is everything known of one pack. Its card is of the version that waits, else of what is here.
func (s *Service) look(ctx context.Context, source, id string, choices map[string]string) (*seen, error) {
	row, err := s.row(ctx, id)
	if err != nil {
		return nil, err
	}
	other := row != nil && row.Source != source
	out := &seen{}
	if !other {
		out.row = row
	}
	if out.row != nil {
		if out.job, err = s.work(ctx, id); err != nil {
			return nil, err
		}
	}
	v := &out.view
	v.Files, v.Can = []string{}, skills.Can{Lines: []skills.CanLine{}, Functions: []string{}}
	pack, err := s.o.From.Pack(ctx, source, id)
	switch {
	case err == nil:
		out.offered = &pack
	case errors.Is(err, sources.ErrRefused):
		if err := s.refused(ctx, source, id, v); err != nil {
			return nil, err
		}
	case errors.Is(err, sources.ErrNotFound):
		if out.row == nil {
			return nil, ErrNotFound
		}
		v.Gone = true
	default:
		return nil, err
	}
	v.Source = source
	if v.SourceName, err = s.called(ctx, source); err != nil {
		return nil, err
	}
	switch {
	case out.job != nil:
		return out, s.onItsWay(ctx, out)
	case out.row == nil && out.offered == nil:
		return out, nil
	case out.row == nil:
		return out, s.free(ctx, out, other)
	}
	return out, s.here(ctx, out, choices)
}

func (s *Service) called(ctx context.Context, source string) (string, error) {
	list, err := s.o.From.List(ctx)
	if err != nil {
		return "", err
	}
	for _, x := range list {
		if x.ID == source {
			return x.Name, nil
		}
	}
	return "", nil
}

func (s *Service) refused(ctx context.Context, source, id string, v *View) error {
	list, err := s.o.From.Packs(ctx)
	if err != nil {
		return err
	}
	for _, l := range list {
		if l.Source == source && l.Header.ID == id {
			v.Header, v.Digest, v.Mark, v.State, v.Fits, v.Problems = l.Header, l.Digest, markOf(source, l.Header), Free, fitsRefused, l.Problems
		}
	}
	return nil
}

func (s *Service) withdrawal(ctx context.Context, source, id string, version int) *packfile.Withdrawal {
	list, err := s.o.From.Withdrawn(ctx, source)
	if err != nil {
		return nil
	}
	if w, ok := packfile.Withdrawn(list, id, version); ok {
		return &w
	}
	return nil
}

func (s *Service) about(ctx context.Context, v *View, h packfile.Header) {
	list, _ := s.o.From.Withdrawn(ctx, v.Source)
	var here AppHere
	v.Fits, here = s.fits(ctx, v.Source, h, list)
	v.AppHere = here.Version
	if h.App == nil || !here.There || len(h.App.Tried) == 0 {
		return
	}
	newest := h.App.Tried[0]
	if here.Code > newest.Code {
		v.Notes = append(v.Notes, Note{Code: "tried-newer", What: here.Version, Was: newest.Version})
	}
	if here.Language != "" && !slices.ContainsFunc(h.App.Tried, func(t packfile.Tried) bool { return speaks(t.Language, here.Language) }) {
		v.Notes = append(v.Notes, Note{Code: "language", What: here.Language, Was: newest.Language})
	}
}

func speaks(a, b string) bool {
	a, _, _ = strings.Cut(a, "-")
	b, _, _ = strings.Cut(b, "-")
	return strings.EqualFold(a, b)
}

// free is the card of a pack that is not here.
func (s *Service) free(ctx context.Context, x *seen, other bool) error {
	v, p := &x.view, x.offered
	v.Header, v.Digest, v.State, v.Mark = p.Header, p.Digest, Free, markOf(v.Source, p.Header)
	s.about(ctx, v, p.Header)
	next := installed(*p)
	dirs := folders(next)
	if other {
		base, err := s.base(ctx, p.ID)
		if err != nil {
			return err
		}
		dirs = folders(next, filesOf(p.ID, base))
	}
	have, err := s.mine(ctx, dirs)
	if err != nil {
		return err
	}
	v.OwnSkill = other || len(have) > 0
	if p.Server != nil && !v.OwnSkill && s.o.Server != nil {
		if v.OwnSkill, err = s.o.Server.Has(ctx, p.ID); err != nil {
			return err
		}
	}
	x.offer = offer{id: p.ID, fresh: true, sides: sides{mine: have, next: next}, takes: texts(p.Takes())}
	if x.card, err = s.card(ctx, x.offer); err != nil {
		return err
	}
	v.Files = slices.Sorted(maps.Keys(p.Files))
	x.show()
	return nil
}

func (s *Service) base(ctx context.Context, id string) (map[string]string, error) {
	base, err := s.o.Code.PackBase(ctx, id)
	if errors.Is(err, skills.ErrNotFound) {
		return map[string]string{}, nil
	}
	return base, err
}

// here is the card of a pack that is here, with the version that waits when there is one.
func (s *Service) here(ctx context.Context, x *seen, choices map[string]string) error {
	v, r := &x.view, x.row
	h := headerOf(*r)
	v.Header, v.Digest, v.State, v.Mark, v.Installed, v.Anyway = h, r.Digest, State(r.State), markOf(r.Source, h), h.Version, r.RunAnyway != 0
	if v.SourceName == "" {
		v.SourceName = r.SourceName
	}
	base, err := s.base(ctx, r.ID)
	if err != nil {
		return err
	}
	o := offer{id: r.ID, was: takesOf(base), takes: takesOf(base), sides: sides{base: filesOf(r.ID, base), next: filesOf(r.ID, base)}}
	away, err := s.away(ctx, r.ID, o.sides.base)
	if err != nil {
		return err
	}
	files := base
	if p := x.offered; p != nil && p.Version > h.Version {
		if s.withdrawal(ctx, v.Source, p.ID, p.Version) == nil {
			v.Waiting, v.Header, v.Digest, v.Mark = p.Version, p.Header, p.Digest, markOf(r.Source, p.Header)
			o.sides.next, o.takes, o.choices = installed(*p), texts(p.Takes()), choices
			files = texts(p.Files)
			v.Notes = append(v.Notes, authors(h, p.Header)...)
		}
	}
	s.about(ctx, v, v.Header)
	if v.Withdrawn = s.withdrawal(ctx, v.Source, r.ID, h.Version); v.Withdrawn != nil && v.Waiting == 0 && v.Anyway {
		v.Fits = ""
	}
	if o.sides.mine, err = s.mine(ctx, folders(o.sides.base, o.sides.next)); err != nil {
		return err
	}
	if away {
		x.away = true
		o.sides = sides{base: code(o.sides.base), mine: code(o.sides.mine), next: code(o.sides.next)}
	}
	if slices.Contains(slices.Collect(maps.Values(choices)), joined) {
		if o.texts, err = s.joinedTexts(ctx, r.ID, v.Digest, o.sides); err != nil {
			return err
		}
	}
	x.offer = o
	if away && v.Waiting != 0 {
		v.Notes = append(v.Notes, Note{Code: "away", What: r.ID})
	}
	if x.card, err = s.card(ctx, o); err != nil {
		return err
	}
	v.Files = slices.Sorted(maps.Keys(files))
	if b, err := s.earlier(ctx, r.ID); err != nil {
		return err
	} else if b != nil {
		v.Back = int(b.Row.Version)
		if v.BackLoses, err = s.backLoses(ctx, b); err != nil {
			return err
		}
	}
	x.show()
	if v.Waiting == 0 {
		v.CardHash = ""
	}
	return nil
}

// away says that the server app of an installed pack is not here any more, while its code is.
func (s *Service) away(ctx context.Context, id string, base map[string]string) (bool, error) {
	if n := len(code(base)); s.o.Server == nil || n == 0 || n == len(base) {
		return false, nil
	}
	has, err := s.o.Server.Has(ctx, id)
	return !has, err
}

func (s *Service) backLoses(ctx context.Context, b *before) ([]string, error) {
	if b.Landed == nil {
		return nil, nil
	}
	have, err := s.mine(ctx, folders(b.Landed, b.mine))
	if err != nil {
		return nil, err
	}
	var out []string
	for _, p := range slices.Sorted(maps.Keys(have)) {
		was, stays := b.mine[p]
		if sum(have[p]) != b.Landed[p] && (!stays || was != have[p]) {
			out = append(out, p)
		}
	}
	return out, nil
}

func (s *Service) joinedTexts(ctx context.Context, id, next string, x sides) (map[string]string, error) {
	j, err := s.joining(ctx, id)
	if err != nil {
		return nil, err
	}
	if j == nil || s.o.Chats == nil || j.Digest != next || j.Mine != digest(x.mine) {
		return nil, ErrChanged
	}
	return s.o.Chats.Draft(ctx, j.Chat, folders(x.base, x.next))
}

func (x *seen) show() {
	v, c := &x.view, x.card
	v.Can, v.Wishes, v.Changes, v.Failing, v.Settings = c.can, c.wishes, c.changes, c.failing, allSettings(c.settings)
	v.Notes = append(v.Notes, c.notes...)
	v.CardHash = x.hash()
}

// hash is over all the owner is shown before the yes, and over the files that would land.
func (x *seen) hash() string {
	v := x.view
	needs := []string{}
	for _, y := range v.Settings {
		if y.Needed {
			needs = append(needs, y.Name)
		}
	}
	b, _ := json.Marshal([]any{v.Digest, v.Can, v.Wishes, v.Changes, v.Failing, v.OwnSkill, v.Installed, v.Notes, needs, digest(x.card.files)})
	return sum(string(b))
}

func (s *Service) onItsWay(ctx context.Context, x *seen) error {
	v, j, r := &x.view, x.job, x.row
	v.Header, v.Digest, v.State, v.Mark = j.Header, j.Digest, State(r.State), markOf(r.Source, j.Header)
	if v.SourceName == "" {
		v.SourceName = r.SourceName
	}
	if j.Do != doAdd || j.Settled {
		v.Installed = int(r.Version)
	}
	v.Steps = shown(*r, j)
	v.Files = slices.Sorted(maps.Keys(j.pack))
	can, _, err := s.can(ctx, code(j.land))
	if err != nil && ctx.Err() != nil {
		return err
	}
	v.Can = can
	by, err := s.settings(ctx, code(j.land))
	if err != nil {
		return err
	}
	v.Settings = allSettings(by)
	if b, err := s.earlier(ctx, r.ID); err != nil {
		return err
	} else if b != nil && !j.Settled {
		v.Back = int(b.Row.Version)
	}
	s.about(ctx, v, j.Header)
	return nil
}

func (s *Service) Get(ctx context.Context, source, pack string, choices map[string]string) (View, error) {
	x, err := s.look(ctx, source, pack, choices)
	if err != nil {
		return View{}, err
	}
	return x.view, nil
}

// File is a file as it stands in the pack or, below server/, as it is installed.
func (s *Service) File(ctx context.Context, source, pack, path, of string) ([]byte, error) {
	r, err := s.row(ctx, pack)
	if err != nil {
		return nil, err
	}
	in := func(files map[string]string) ([]byte, bool) {
		if ofServer(path) {
			files = filesOf(pack, files)
		}
		t, ok := files[path]
		return []byte(t), ok
	}
	var b []byte
	var ok bool
	switch of {
	case "", theirs:
		p, err := s.o.From.Pack(ctx, source, pack)
		if errors.Is(err, sources.ErrNotFound) && r != nil && r.Source == source {
			return s.File(ctx, source, pack, path, "base")
		}
		if err != nil {
			return nil, err
		}
		b, ok = in(texts(p.Files))
	case "base":
		if r == nil || r.Source != source {
			return nil, ErrNotFound
		}
		base, err := s.base(ctx, pack)
		if err != nil {
			return nil, err
		}
		b, ok = in(base)
	case mine:
		if r == nil || r.Source != source || folderOf(path) == "" {
			return nil, ErrNotFound
		}
		base, err := s.base(ctx, pack)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(folders(filesOf(pack, base)), folderOf(path)) {
			return nil, ErrNotFound
		}
		have, err := s.mine(ctx, []string{folderOf(path)})
		if err != nil {
			return nil, err
		}
		var t string
		t, ok = have[path]
		b = []byte(t)
	}
	if !ok {
		return nil, ErrNotFound
	}
	if !utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0 {
		return nil, fmt.Errorf("%w: this file is no text", ErrInvalid)
	}
	return b, nil
}

// Icon decodes the icon and writes it anew, so that nothing of the file itself reaches a browser.
func (s *Service) Icon(ctx context.Context, source, pack string) ([]byte, error) {
	var raw []byte
	p, err := s.o.From.Pack(ctx, source, pack)
	switch {
	case err == nil:
		raw = p.Files[packfile.IconFile]
	case errors.Is(err, sources.ErrNotFound):
		r, err := s.row(ctx, pack)
		if err != nil {
			return nil, err
		}
		if r == nil || r.Source != source {
			return nil, ErrNotFound
		}
		base, err := s.base(ctx, pack)
		if err != nil {
			return nil, err
		}
		raw = []byte(base[packfile.IconFile])
	default:
		return nil, err
	}
	if len(raw) == 0 {
		return nil, ErrNotFound
	}
	size, err := webp.DecodeConfig(bytes.NewReader(raw))
	if err != nil || size.Width > maxIcon || size.Height > maxIcon {
		return nil, ErrNotFound
	}
	img, err := webp.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, ErrNotFound
	}
	return pngOf(img)
}

func pngOf(img image.Image) ([]byte, error) {
	var b bytes.Buffer
	err := png.Encode(&b, img)
	return b.Bytes(), err
}
