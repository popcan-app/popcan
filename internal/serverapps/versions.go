package serverapps

import (
	"context"
	"errors"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps/compose"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

type UpdateKind string

const (
	// UpdateSame is a new image under the same tag.
	UpdateSame UpdateKind = "same"
	// UpdateSmall and UpdateBig are another tag. The first number of a big one is another.
	UpdateSmall UpdateKind = "small"
	UpdateBig   UpdateKind = "big"
)

const (
	browseEvery   = 10 * time.Minute
	versionsEvery = 24 * time.Hour
	versionsAgain = time.Hour
	// An update that needs nobody happens within these hours of the owner's day.
	nightFrom, nightTo = 3, 5

	codeRefused = "refused"
	firstYear   = 1900
	// A maker may skip first numbers, but not more at once.
	maxStep = 5
	maxTag  = 128
)

// ServerAppVersion is what is newer than the image of a service. Without Kind nothing is, or Code says why it is not known.
type ServerAppVersion struct {
	Service string     `json:"service"`
	Image   string     `json:"image" doc:"The one that runs, as name:tag"`
	Tag     string     `json:"tag" doc:"The newer tag, the same for a new image under it; empty when there is nothing newer"`
	Digest  string     `json:"digest"`
	Kind    UpdateKind `json:"kind,omitempty" enum:"same,small,big"`
	Notes   string     `json:"notes,omitempty" doc:"Where its maker says what is new, an https address on another site"`
	Person  bool       `json:"person,omitempty" doc:"The version asks somebody to do something first, so it never comes by itself"`
	Code    string     `json:"code,omitempty" doc:"Why it is not known: away or refused is the registry"`
	Looked  int64      `json:"looked" doc:"0 when nobody looked since this version runs"`
}

type ServerAppVersions struct {
	Versions []ServerAppVersion `json:"versions"`
	// Plan is what an update goes to. It is no draft of the app until the update begins or the owner is asked.
	Plan  *ServerAppPlan `json:"plan,omitempty" doc:"The plan with everything that is newer; absent when nothing is"`
	Alone bool           `json:"alone" doc:"The app updates by itself at night, but for big versions"`
	// Misfit goes with an app of a pack.
	Misfit Misfit `json:"misfit,omitempty" enum:"changes,file,answers,parts" doc:"What the owner changed does not go with the newer file of the pack. changes: plan is the new file without them. file: both changed the same file. answers: the new file asks something. parts: something that is on needs one of others that are off, so the update comes with a choice. Without plan the owner has to edit the file"`
	// Include goes with a plan of a pack that has parts.
	Include []ServerAppInclude `json:"include" doc:"What can be switched on and off in the plan; empty for most apps"`
}

// UpdateService is the part of Service for new versions. The files update.go and versions.go have all of it.
type UpdateService interface {
	// Versions answers what the last look found and asks no registry.
	Versions(ctx context.Context, app string) (ServerAppVersions, error)
	LookForVersions(ctx context.Context, app string, by By) (ServerAppVersions, error)
	// UpdateAlone lets an app update by itself, or stops that. Only the owner does it.
	UpdateAlone(ctx context.Context, app string, alone bool, by By) (ServerAppVersions, error)
	Update(ctx context.Context, app string, in ServerAppUpdate, by By) (ServerJob, error)
	AskUpdate(ctx context.Context, app, plan string, by By) (ServerAppVersions, error)
}

// Tags lists the tags of an image. It fetches no image.
type Tags interface {
	Tags(ctx context.Context, i spec.Image) ([]string, error)
}

// Notes is what a Tags may do too: find the page where the maker of an image tells what is new, empty without one.
type Notes interface {
	Notes(ctx context.Context, i spec.Image) (string, error)
}

var digits = regexp.MustCompile(`[0-9]+`)

// version is a tag taken apart: only tags of one shape follow each other.
type version struct {
	shape string
	n     []int64
}

func versionOf(tag string) (version, bool) {
	v := version{shape: digits.ReplaceAllString(tag, "#")}
	for _, d := range digits.FindAllString(tag, -1) {
		n, err := strconv.ParseInt(d, 10, 64)
		if err != nil {
			return version{}, false
		}
		v.n = append(v.n, n)
	}
	return v, len(v.n) > 0
}

// nextTag is the newest tag with the first number of now, else the newest of all when big ones count. A first number
// far away is no next version: many images were counted another way once, by years or by those of the system inside. Dates
// and plain counts may go as far as they like.
func nextTag(tags []string, now string, big bool) string {
	is, ok := versionOf(now)
	if !ok {
		return ""
	}
	small, out := is, ""
	large := map[int64]string{}
	for _, t := range tags {
		v, ok := versionOf(t)
		if !ok || len(t) > maxTag || strings.Contains(t, "#") || v.shape != is.shape || is.n[0] < firstYear && v.n[0] >= firstYear {
			continue
		}
		if v.n[0] == is.n[0] && slices.Compare(v.n, small.n) > 0 {
			small, out = v, t
		}
		if before, _ := versionOf(large[v.n[0]]); v.n[0] > is.n[0] && slices.Compare(v.n, before.n) > 0 {
			large[v.n[0]] = t
		}
	}
	if out != "" || !big {
		return out
	}
	at := is.n[0]
	for _, n := range slices.Sorted(maps.Keys(large)) {
		if n-at > maxStep && len(is.n) > 1 && at < firstYear {
			break
		}
		at, out = n, large[n]
	}
	return out
}

func kindOf(now, next string) UpdateKind {
	if now == next {
		return UpdateSame
	}
	a, _ := versionOf(now)
	b, _ := versionOf(next)
	if len(a.n) > 0 && len(b.n) > 0 && a.n[0] == b.n[0] {
		return UpdateSmall
	}
	return UpdateBig
}

// isDatabase is a service whose data a version with another first number does not open.
func isDatabase(p spec.Plan, s spec.Service) bool {
	return spec.DatabaseKind(s.Image.Source) != "" || slices.ContainsFunc(p.Copies.Databases, func(d spec.Database) bool { return d.Service == s.Name })
}

// known is what was found for a service of the plan that runs. A switch to another plan forgets it.
func known(rows []db.ServerAppVersion, service string) *db.ServerAppVersion {
	i := slices.IndexFunc(rows, func(v db.ServerAppVersion) bool { return v.Service == service })
	if i < 0 {
		return nil
	}
	return &rows[i]
}

// newerPlan is the plan that runs with the images that were found, and which services got one.
func newerPlan(r record, rows []db.ServerAppVersion, big bool) (spec.Plan, map[string]spec.Image) {
	p, changed := r.runs.plan, map[string]spec.Image{}
	p.Services = slices.Clone(p.Services)
	for i, s := range p.Services {
		v := known(rows, s.Name)
		if v == nil || v.Tag == "" || !big && kindOf(s.Image.Tag, v.Tag) == UpdateBig {
			continue
		}
		p.Services[i].Image.Tag, p.Services[i].Image.Digest = v.Tag, v.Digest
		changed[s.Name] = p.Services[i].Image
	}
	return p, changed
}

// newer says whether the last look found something newer than what runs.
func (m *Manager) newer(ctx context.Context, r record) (bool, error) {
	if r.isNew() {
		return false, nil
	}
	if from := m.runsFromPack(ctx, r); from != nil {
		return from.next != nil && from.next.hash != r.Plan, nil
	}
	rows, err := m.o.Store.Q.ServerAppVersions(ctx, r.ID)
	if err != nil {
		return false, err
	}
	_, changed := newerPlan(r, rows, true)
	return len(changed) > 0, nil
}

func (m *Manager) Versions(ctx context.Context, app string) (ServerAppVersions, error) {
	r, err := m.find(ctx, app)
	if err != nil {
		return ServerAppVersions{}, err
	}
	if m.o.Tags == nil {
		return ServerAppVersions{}, ErrNotBuilt
	}
	out := ServerAppVersions{Versions: []ServerAppVersion{}, Include: []ServerAppInclude{}, Alone: r.UpdatesAlone == 1}
	if r.isNew() {
		return out, nil
	}
	rows, err := m.o.Store.Q.ServerAppVersions(ctx, app)
	if err != nil {
		return ServerAppVersions{}, err
	}
	from := m.runsFromPack(ctx, r)
	for _, s := range r.runs.plan.Services {
		x := ServerAppVersion{Service: s.Name, Image: s.Image.Source + ":" + s.Image.Tag}
		if s.Image.Tag == "" {
			x.Image = s.Image.Source
		}
		if from != nil {
			from.version(&x, s, m.o.Now())
		} else if v := known(rows, s.Name); v != nil {
			x.Tag, x.Digest, x.Notes, x.Code, x.Looked = v.Tag, v.Digest, v.Notes, v.Code, v.LookedAt
			if v.Tag != "" {
				x.Kind = kindOf(s.Image.Tag, v.Tag)
			}
		}
		out.Versions = append(out.Versions, x)
	}
	p, changed := newerPlan(r, rows, true)
	switch {
	case from != nil && (from.next == nil || from.next.hash == r.Plan):
		out.Misfit = from.misfit
		return out, nil
	case from != nil:
		p, out.Misfit = from.next.plan, from.misfit
		if f := from.next.files; len(p.Parts) > 0 {
			out.Include = includes(p, m.whole(ctx, app, f), f, from.pack.App, true)
		}
	case len(changed) == 0:
		return out, nil
	}
	hash, err := spec.Hash(p)
	if err != nil {
		return ServerAppVersions{}, ErrInvalid
	}
	row := db.ServerAppPlan{Hash: hash}
	if kept, err := some(m.o.Store.Q.ServerAppPlanGet(ctx, db.ServerAppPlanGetParams{App: app, Hash: hash})); err != nil {
		return ServerAppVersions{}, err
	} else if kept != nil {
		row = *kept
	}
	given, err := m.secretsOf(ctx, app, p)
	if err != nil {
		return ServerAppVersions{}, err
	}
	d := describe(r, p, row, given)
	out.Plan = &d
	return out, nil
}

func (m *Manager) LookForVersions(ctx context.Context, app string, by By) (ServerAppVersions, error) {
	r, err := m.find(ctx, app)
	if err != nil {
		return ServerAppVersions{}, err
	}
	if m.o.Tags == nil {
		return ServerAppVersions{}, ErrNotBuilt
	}
	if !by.Owner {
		m.drafting.Lock()
		err := m.often(&m.checked, MaxChecksAnHour)
		m.drafting.Unlock()
		if err != nil {
			return ServerAppVersions{}, err
		}
	}
	if !r.isNew() {
		if err := m.lookNewer(ctx, r); err != nil {
			return ServerAppVersions{}, err
		}
	}
	return m.Versions(ctx, app)
}

func (m *Manager) UpdateAlone(ctx context.Context, app string, alone bool, by By) (ServerAppVersions, error) {
	if !by.Owner {
		return ServerAppVersions{}, ErrYes
	}
	n := int64(0)
	if alone {
		n = 1
	}
	if _, err := m.o.Store.Q.ServerAppUpdatesAlone(ctx, db.ServerAppUpdatesAloneParams{UpdatesAlone: n, ID: app}); err != nil {
		return ServerAppVersions{}, err
	}
	m.ring()
	return m.Versions(ctx, app)
}

// lookNewer asks the registries about every image of the plan that runs and writes down what they say. A file of a pack
// is followed by the next one there, and what a registry has does not count.
func (m *Manager) lookNewer(ctx context.Context, r record) error {
	if m.runsFromPack(ctx, r) != nil {
		return nil
	}
	began := m.o.Now().Unix()
	asks, done := context.WithTimeout(ctx, digestsIn)
	defer done()
	type question struct {
		image    spec.Image
		database bool
	}
	found := map[question]db.ServerAppVersionPutParams{}
	rows := []db.ServerAppVersionPutParams{}
	for _, s := range r.runs.plan.Services {
		q := question{s.Image, isDatabase(r.runs.plan, s)}
		v, ok := found[q]
		if !ok {
			v = m.search(asks, q.image, !q.database)
			found[q] = v
		}
		v.App, v.Service, v.LookedAt = r.ID, s.Name, began
		rows = append(rows, v)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	err := m.o.Store.Tx(ctx, func(q *db.Queries) error {
		if row, err := some(q.ServerAppGet(ctx, r.ID)); err != nil || row == nil || row.Plan != r.Plan {
			return err
		}
		if _, err := q.ServerAppVersionsForget(ctx, r.ID); err != nil {
			return err
		}
		for _, v := range rows {
			if err := q.ServerAppVersionPut(ctx, v); err != nil {
				return err
			}
		}
		return nil
	})
	m.ring()
	return err
}

func (m *Manager) search(ctx context.Context, i spec.Image, big bool) (out db.ServerAppVersionPutParams) {
	if i.Tag == "" {
		return out
	}
	why := func(err error) string {
		if errors.Is(err, ErrNotFound) {
			return codeRefused
		}
		return CodeAway
	}
	next := i.Tag
	if _, ok := versionOf(i.Tag); ok {
		tags, err := m.o.Tags.Tags(ctx, i)
		if err != nil {
			out.Code = why(err)
		} else if t := nextTag(tags, i.Tag, big); t != "" {
			next = t
		}
	}
	d, err := m.o.Digests.Digest(ctx, spec.Image{Source: i.Source, Tag: next})
	switch {
	case err != nil:
		out.Code = why(err)
	case next != i.Tag || d != i.Digest:
		out.Tag, out.Digest, out.Code = next, d, ""
		if n, ok := m.o.Tags.(Notes); ok {
			if out.Notes, err = n.Notes(ctx, spec.Image{Source: i.Source, Tag: next, Digest: d}); err != nil {
				out.Notes = ""
			}
		}
	}
	return out
}

// withImages writes the images of a plan into its files, and reads them again to be sure that they say that now.
func (m *Manager) withImages(ctx context.Context, app string, f ServerAppFiles, changed map[string]spec.Image) (ServerAppFiles, error) {
	got, err := compose.SetImages(compose.Files{Compose: []byte(f.Compose), Override: []byte(f.Override)}, changed)
	if err != nil {
		return f, ErrInvalid
	}
	f.Compose, f.Override = string(got.Compose), string(got.Override)
	p, _ := m.parse(ctx, app, f)
	for name, i := range changed {
		s, ok := p.Service(name)
		if !ok || s.Image.Source != i.Source || s.Image.Tag != i.Tag || s.Image.Digest != "" && s.Image.Digest != i.Digest {
			return f, ErrInvalid
		}
	}
	return f, nil
}

// browse looks for new versions once a day for each app, sooner after one changed, and begins the updates that need
// nobody. It also closes the ways back that are over.
func (m *Manager) browse(ctx context.Context) {
	if ctx.Err() != nil || !m.o.On(ctx) {
		return
	}
	if err := m.expire(ctx); err != nil {
		m.warn(ctx, "the ways back of updates were not looked through", "", err)
	}
	if m.o.Tags == nil {
		return
	}
	apps, err := m.o.Store.Q.ServerAppList(ctx)
	if err != nil {
		m.warn(ctx, "the server apps were not read", "", err)
		return
	}
	for _, a := range apps {
		if ctx.Err() != nil || !m.o.On(ctx) {
			return
		}
		if err := m.browseApp(ctx, a); err != nil && !errors.Is(err, ErrBusy) && !errors.Is(err, ErrChanged) {
			m.warn(ctx, "new versions of a server app were not looked for", a.ID, err)
		}
	}
}

func (m *Manager) browseApp(ctx context.Context, a db.ServerApp) error {
	r, err := m.record(ctx, a)
	if err != nil || r.isNew() {
		return err
	}
	m.tellPacks(ctx, a.ID)
	rows, err := m.o.Store.Q.ServerAppVersions(ctx, a.ID)
	if err != nil {
		return err
	}
	now := m.o.Now()
	if slices.ContainsFunc(r.runs.plan.Services, func(s spec.Service) bool {
		v := known(rows, s.Name)
		if v == nil {
			return true
		}
		every := versionsEvery
		if v.Code == CodeAway {
			every = versionsAgain
		}
		return now.Sub(time.Unix(v.LookedAt, 0)) >= every
	}) {
		if err := m.lookNewer(ctx, r); err != nil {
			return err
		}
		if rows, err = m.o.Store.Q.ServerAppVersions(ctx, a.ID); err != nil {
			return err
		}
	}
	return m.updateByItself(ctx, r, rows)
}

// updateByItself takes no big version, none while a draft waits, and none that was tried before: the owner may have gone
// back from it. A plan it tried itself is no draft that waits.
func (m *Manager) updateByItself(ctx context.Context, r record, rows []db.ServerAppVersion) error {
	zone, err := time.LoadLocation(m.o.Zone(ctx))
	if err != nil {
		zone = time.UTC
	}
	hour := m.o.Now().In(zone).Hour()
	if r.UpdatesAlone != 1 || m.o.Copier == nil || State(r.State) != Running || r.newest.Hash != r.Plan && r.newest.ApprovedBy != byItself || hour < nightFrom || hour >= nightTo {
		return nil
	}
	p, changed := newerPlan(r, rows, false)
	from := m.runsFromPack(ctx, r)
	switch {
	case from != nil && (from.next == nil || from.next.hash == r.Plan || !m.comesAlone(r, from)):
		return nil
	case from != nil:
		p = from.next.plan
	case len(changed) == 0:
		return nil
	}
	if lacks, err := m.lacks(ctx, r.ID, p, nil); err != nil || lacks || needsYes(r, p) || spec.Switches(r.runs.plan, p) {
		return err
	}
	hash, err := spec.Hash(p)
	if err != nil {
		return ErrInvalid
	}
	kept, err := some(m.o.Store.Q.ServerAppPlanGet(ctx, db.ServerAppPlanGetParams{App: r.ID, Hash: hash}))
	if err != nil || kept != nil {
		return err
	}
	trees, err := m.o.Files.Newest(ctx)
	if err != nil || trees[r.ID] != r.newest.Tree {
		return err
	}
	_, err = m.Update(ctx, r.ID, ServerAppUpdate{Plan: hash}, By{Key: byItself, Owner: true})
	return err
}

// byItself is who began an update the owner lets happen alone.
const byItself = "popcan"

const ownersKey = "owner"
