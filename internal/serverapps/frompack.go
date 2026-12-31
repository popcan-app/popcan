package serverapps

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	// maxPacked is how many files are remembered before all are read again.
	maxPacked = 200
	// settlesFor is how long this server has to know a version before it comes by itself.
	settlesFor = 3 * 24 * time.Hour
)

// packKey has all that the answer hangs on.
type packKey struct{ app, tree, zone, packs string }

// Misfit is why the newest file of a pack does not go with what the owner changed.
type Misfit string

const (
	// MisfitChanges: the changes beside the file. The plan that is offered is that without them.
	MisfitChanges Misfit = "changes"
	// MisfitFile: the owner and the pack both changed the file.
	MisfitFile Misfit = "file"
	// MisfitParts: something that is on needs something that is off. It can be chosen with the update.
	MisfitParts Misfit = "parts"
	// MisfitAnswers: the new file asks something the owner did not answer yet.
	MisfitAnswers Misfit = "answers"
)

// fromPack is the file of an app that came with a pack. next is what an update goes to, nil when the file is the newest one or
// nothing newer can be had now. edited is a file whose own text the owner changed.
type fromPack struct {
	pack    PackApp
	checked Checked
	edited  bool
	next    *packNext
	misfit  Misfit
}

type packNext struct {
	files ServerAppFiles
	plan  spec.Plan
	hash  string
}

// packApps are the server apps of all packs in the order of the purposes.
func (m *Manager) packApps(ctx context.Context) []PackApp {
	if m.o.Packs == nil {
		return nil
	}
	all := slices.Clone(m.o.Packs.Apps(ctx))
	slices.SortStableFunc(all, func(a, b PackApp) int {
		return slices.Index(shelf.Purposes, a.App.Purpose) - slices.Index(shelf.Purposes, b.App.Purpose)
	})
	return all
}

func (f PackFiles) sum() string {
	texts := []string{f.Compose}
	for _, name := range slices.Sorted(maps.Keys(f.Own)) {
		texts = append(texts, name, packfile.OwnFile(f.Own[name]).Sum)
	}
	return shelf.Sum(strings.Join(texts, "\x00"))
}

func (m *Manager) packOf(ctx context.Context, app string) (PackApp, bool) {
	if m.o.Packs == nil {
		return PackApp{}, false
	}
	all := m.o.Packs.Apps(ctx)
	i := slices.IndexFunc(all, func(p PackApp) bool { return p.App.Name == app })
	if i < 0 {
		return PackApp{}, false
	}
	return all[i], true
}

// ships says whether a file is one the shop offers, by its bytes alone.
func (m *Manager) ships(ctx context.Context, file string) bool {
	return m.o.Shelf.Ships(file) || slices.ContainsFunc(m.packApps(ctx), func(p PackApp) bool { return p.App.Compose == file })
}

func (m *Manager) factsOf(ctx context.Context, app string) shelf.Facts {
	if p, ok := m.packOf(ctx, app); ok {
		return shelf.Facts{Pictures: p.App.Pictures}
	}
	return m.o.Shelf.Facts(app)
}

// says is the mark people see. Nobody checked a pack that is not trusted.
func (p PackApp) says(c Checked) Checked {
	if !p.Trusted {
		return ""
	}
	return c
}

// packState changes with everything a pack says about an app.
func (m *Manager) packState(ctx context.Context, p PackApp, runs bool) string {
	base, has := m.o.Packs.Base(ctx, p.App.Name)
	merged, ok := PackFiles{}, false
	if runs {
		merged, ok = m.o.Packs.Merged(ctx, p.App.Name)
	}
	parts := []string{p.Source, strconv.Itoa(p.Version), p.files().sum(), base.sum(), merged.sum()}
	for _, is := range []bool{has, ok, runs, p.Trusted, p.More, p.App.Person, p.App.Broken} {
		parts = append(parts, strconv.FormatBool(is))
	}
	return shelf.Sum(strings.Join(append(parts, strconv.FormatInt(p.SeenAt, 10)), "\x00"))
}

// fileOfPack is nil for a version of an app's file that did not come with a pack. It says nothing about what is newer.
func (m *Manager) fileOfPack(ctx context.Context, app, tree string) *fromPack {
	return m.readPacked(ctx, app, tree, nil)
}

func (m *Manager) runsFromPack(ctx context.Context, r record) *fromPack {
	if r.runs == nil {
		return nil
	}
	return m.readPacked(ctx, r.ID, r.runs.Tree, &r.runs.plan)
}

// readPacked reads each tree once for each state of its pack, since a tree never changes. runs is the plan of an app that is
// installed, for what is newer.
func (m *Manager) readPacked(ctx context.Context, app, tree string, runs *spec.Plan) *fromPack {
	p, ok := m.packOf(ctx, app)
	if !ok || tree == "" {
		return nil
	}
	k := packKey{app, tree, m.o.Zone(ctx), m.packState(ctx, p, runs != nil)}
	m.mu.Lock()
	from, ok := m.packed[k]
	m.mu.Unlock()
	if ok {
		return from
	}
	f, err := m.o.Files.Get(ctx, app, tree)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		// Until it can be read it counts as one of the pack, so that nothing else is offered for it.
		m.warn(ctx, "a file of a server app was not read", app, err)
		return &fromPack{}
	}
	if mark, edited := m.mark(ctx, p, f); mark != "" {
		from = &fromPack{pack: p, checked: p.says(mark), edited: edited}
		if base, has := m.o.Packs.Base(ctx, app); runs != nil && !p.App.Broken && !p.files().is(f) && (!has || p.files().sum() != base.sum()) {
			m.nextOfPack(ctx, from, f, runs)
		}
	}
	m.mu.Lock()
	if len(m.packed) >= maxPacked {
		clear(m.packed)
	}
	m.packed[k] = from
	m.mu.Unlock()
	return from
}

func (m *Manager) nextOfPack(ctx context.Context, from *fromPack, f ServerAppFiles, runs *spec.Plan) {
	merged, ok := m.o.Packs.Merged(ctx, from.pack.App.Name)
	if !ok {
		from.misfit = MisfitFile
		return
	}
	if merged.is(f) {
		return
	}
	f.Compose, f.Own = merged.Compose, OwnOf(merged.Own, f.Own)
	f.Override = Carried(f, runs)
	next, why := m.readNext(ctx, from.pack.App.Name, f)
	if parts := PartsAlone(f.Override); next == nil && f.Override != parts {
		f.Override = parts
		if next, _ = m.readNext(ctx, from.pack.App.Name, f); next != nil {
			why = MisfitChanges
		}
	}
	if from.next, from.misfit = next, why; why != "" {
		m.o.Log.Warn("the newest file of a pack does not go with what the owner changed", "app", from.pack.App.Name, "why", why)
	}
}

func (m *Manager) readNext(ctx context.Context, app string, f ServerAppFiles) (*packNext, Misfit) {
	p, lines := m.parse(ctx, app, f)
	if p.Title == "" {
		p.Title = p.App
	}
	hash, err := spec.Hash(p)
	switch {
	case len(spec.Unanswered(lines)) > 0:
		return nil, MisfitAnswers
	case p.App == "" || spec.Blocked(lines) || err != nil || slices.ContainsFunc(p.Services, func(s spec.Service) bool { return s.Image.Digest == "" }):
		return nil, MisfitFile
	}
	why := Misfit("")
	if len(spec.PartsLacking(p)) > 0 {
		why = MisfitParts
	}
	return &packNext{files: f, plan: p, hash: hash}, why
}

// comesAlone says whether the next version may come at night. Everything a person should look at first keeps it from that.
func (m *Manager) comesAlone(r record, from *fromPack) bool {
	p := from.pack
	known := map[string]bool{}
	for _, s := range r.runs.plan.Services {
		known[s.Image.Source] = true
	}
	elsewhere := slices.ContainsFunc(from.next.plan.Services, func(s spec.Service) bool { return !known[s.Image.Source] })
	settled := p.SeenAt == 0 || m.o.Now().Sub(time.Unix(p.SeenAt, 0)) >= settlesFor
	return p.Trusted && !p.More && !p.App.Person && !p.App.Broken && !from.edited && from.misfit == "" && !elsewhere && settled
}

// mark is empty for a file that is not of this pack. What the owner says about memory, the name of the page and the
// parts changes nothing. edited says that they changed the file itself or one the pack has beside it.
func (m *Manager) mark(ctx context.Context, p PackApp, f ServerAppFiles) (is Checked, edited bool) {
	from := p.files()
	if !from.is(f) {
		base, ok := m.o.Packs.Base(ctx, p.App.Name)
		switch {
		case ok && base.is(f):
			from = base
		case ok, f.Compose == from.Compose:
			return CheckedChanged, true
		default:
			return "", false
		}
	}
	if f.Override == "" && len(f.Own) == len(from.Own) {
		return CheckedAsIs, false
	}
	with, _ := m.parse(ctx, p.App.Name, f)
	f.Override, f.Own = PartsAlone(f.Override), OwnOf(from.Own, f.Own)
	without, _ := m.parse(ctx, p.App.Name, f)
	a, _ := json.Marshal(besideTheOwner(with))
	b, _ := json.Marshal(besideTheOwner(without))
	if with.App == "" || !bytes.Equal(a, b) {
		return CheckedChanged, false
	}
	return CheckedAsIs, false
}

// checkedFile is the mark of a file that is looked at. Without the name of an app its bytes say whose it is.
func (m *Manager) checkedFile(ctx context.Context, app string, f ServerAppFiles) Checked {
	for _, p := range m.packApps(ctx) {
		if p.App.Name == app || app == "" && p.App.Compose == f.Compose {
			mark, _ := m.mark(ctx, p, f)
			return p.says(mark)
		}
	}
	return ""
}

// versionOf is the version of the pack a file is of: that of an earlier plan with the same files, else that of what runs, since
// the owner changed something in it then.
func (m *Manager) versionOf(ctx context.Context, app, tree string, f ServerAppFiles, runs *kept) int64 {
	p, ok := m.packOf(ctx, app)
	if ok && p.files().is(f) {
		return int64(p.Version)
	}
	if n, err := m.o.Store.Q.ServerAppPackVersionAt(ctx, db.ServerAppPackVersionAtParams{App: app, Tree: tree}); err == nil {
		return n
	}
	if runs != nil {
		return runs.PackVersion
	}
	if ok && p.App.Compose == f.Compose {
		return int64(p.Version)
	}
	return 0
}

// tellPacks says which version runs now. It is said again with each look for versions, since the server may have ended before.
func (m *Manager) tellPacks(ctx context.Context, app string) {
	if m.o.Packs == nil {
		return
	}
	ctx = context.WithoutCancel(ctx)
	row, err := some(m.o.Store.Q.ServerAppGet(ctx, app))
	version := 0
	if err == nil && row != nil {
		var r record
		if r, err = m.record(ctx, *row); err == nil && r.runs == nil {
			return
		} else if err == nil {
			version = int(r.runs.PackVersion)
		}
	}
	if err == nil {
		err = m.o.Packs.Updated(ctx, app, version)
	}
	if err != nil {
		m.warn(ctx, "the version of a server app was not told to its pack", app, err)
	}
}

func besideTheOwner(p spec.Plan) spec.Plan {
	p.Services = slices.Clone(p.Services)
	for i := range p.Services {
		l := &p.Services[i].Limits
		l.Memory, l.MemoryAndSwap, l.MemoryFrom, l.Reserved = 0, 0, "", 0
	}
	if p.Web != nil {
		w := *p.Web
		w.Name = ""
		p.Web = &w
	}
	return p
}

// version writes what the next file has for a service.
func (f *fromPack) version(x *ServerAppVersion, now spec.Service, at time.Time) {
	x.Looked = at.Unix()
	if f.next == nil {
		return
	}
	next, ok := f.next.plan.Service(now.Name)
	if !ok || next.Image == now.Image {
		return
	}
	x.Tag, x.Digest, x.Person, x.Kind = next.Image.Tag, next.Image.Digest, f.pack.App.Person, UpdateBig
	if next.Image.Source == now.Image.Source {
		x.Kind = kindOf(now.Image.Tag, next.Image.Tag)
	}
}

// allowed refuses what is known not to work. An app whose data waits here may come back, whatever its last test said.
func (m *Manager) allowed(ctx context.Context, r record, p spec.Plan, kind JobKind, again bool) error {
	needed := !r.isNew() && r.runs.plan.Web != nil && r.runs.plan.Web.Secure
	if p.Web != nil && p.Web.Secure && !needed && !m.o.Secure(ctx) {
		return ErrSecure
	}
	if kind != Change && !again {
		if from := m.fileOfPack(ctx, r.ID, r.newest.Tree); from != nil && from.pack.App.Broken {
			return ErrBroken
		}
	}
	return nil
}
