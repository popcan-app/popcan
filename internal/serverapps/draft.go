package serverapps

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/serverapps/compose"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	appUser = "1000"
	// digestsIn is how long all registries of a file may take together.
	digestsIn = 2 * time.Minute
)

// read answers no plan while a line is refused or a variable has no value.
func (m *Manager) read(ctx context.Context, app string, f ServerAppFiles) (*spec.Plan, []spec.Line, error) {
	if len(f.Compose) > MaxText || len(f.Override) > MaxText || len(f.Answers) > MaxAnswers {
		return nil, nil, ErrInvalid
	}
	p, lines := m.parse(ctx, app, f)
	if p.App == "" {
		return nil, lines, nil
	}
	if p.Title == "" {
		p.Title = p.App
	}
	for _, c := range p.Connect {
		ok, err := m.hasService(ctx, c)
		if err != nil {
			return nil, nil, err
		}
		if !ok {
			lines = append(lines, spec.Line{Answer: spec.Said, Code: spec.NotThere, File: compose.File, Line: 1, Column: 1, Service: c.From, Detail: c.String()})
		}
	}
	fixed := map[spec.Image]string{}
	asks, done := context.WithTimeout(ctx, digestsIn)
	defer done()
	for i, s := range p.Services {
		if s.Image.Digest != "" {
			continue
		}
		d, ok := fixed[s.Image]
		if !ok {
			var err error
			d, err = m.o.Digests.Digest(asks, s.Image)
			if errors.Is(err, ErrNotFound) {
				lines = append(lines, spec.Line{Answer: spec.Refused, Code: spec.NoImage, File: compose.File, Line: 1, Column: 1, Service: s.Name, Detail: s.Image.String()})
				continue
			}
			if err != nil && asks.Err() != nil && ctx.Err() == nil {
				err = run.ErrRegistry
			}
			if err != nil {
				m.warn(ctx, "a registry did not say what an image is: "+s.Image.String(), p.App, err)
				return nil, nil, err
			}
			fixed[s.Image] = d
		}
		p.Services[i].Image.Digest = d
	}
	if spec.Blocked(lines) {
		return nil, lines, nil
	}
	return &p, append(lines, m.keeps(asks, p)...), nil
}

// keeps names the places that get a folder without a word of the file. A registry that does not answer stops nothing: the
// machine looks into the images itself.
func (m *Manager) keeps(ctx context.Context, p spec.Plan) []spec.Line {
	v, ok := m.o.Digests.(Volumes)
	if !ok {
		return nil
	}
	var out []spec.Line
	for _, s := range p.Services {
		declared, err := v.Volumes(ctx, s.Image)
		if err != nil {
			m.warn(ctx, "a registry did not say where an image keeps data: "+s.Image.String(), p.App, err)
			continue
		}
		for _, at := range s.Keeps(declared) {
			out = append(out, spec.Line{Answer: spec.Said, Code: spec.PlaceKept, File: compose.File, Line: 1, Column: 1, Service: s.Name, Detail: at})
		}
	}
	return out
}

// parse asks nobody: its images have the digests the file names.
func (m *Manager) parse(ctx context.Context, app string, f ServerAppFiles) (spec.Plan, []spec.Line) {
	zone := m.o.Zone(ctx)
	if zone == "" {
		zone = "UTC"
	}
	own := make(map[string]compose.Own, len(f.Own))
	for name, x := range f.Own {
		own[name] = x.Own
	}
	return compose.Read(
		compose.Files{Compose: []byte(f.Compose), Override: []byte(f.Override), Own: own},
		compose.Vars{App: app, TZ: zone, PUID: appUser, PGID: appUser, Answers: f.Answers},
	)
}

// chosenParts is wished for a file that may not say whose it is.
func (m *Manager) chosenParts(ctx context.Context, r record, f ServerAppFiles) (ServerAppFiles, error) {
	isNew := r.isNew()
	if r.ID == "" && len(compose.Defaults([]byte(f.Compose))) > 0 {
		p, _ := m.parse(ctx, "", f)
		runs, _, err := m.here(ctx, p.App)
		if err != nil {
			return f, err
		}
		isNew = !runs
	}
	return wished(f, isNew)
}

// hasService says whether a connection leads somewhere. Whether both apps are on one machine is for elsewhere.
func (m *Manager) hasService(ctx context.Context, c spec.Connection) (bool, error) {
	row, err := some(m.o.Store.Q.ServerAppGet(ctx, c.App))
	if err != nil || row == nil || State(row.State) == Removed || row.Plan == "" {
		return false, err
	}
	other, err := m.record(ctx, *row)
	if err != nil || other.runs == nil {
		return false, err
	}
	return slices.ContainsFunc(other.runs.plan.Services, func(s spec.Service) bool { return s.Name == c.Service }), nil
}

func (m *Manager) check(ctx context.Context, r record, f ServerAppFiles) (ServerAppCheck, *spec.Plan, error) {
	f, err := m.withOwn(ctx, r.ID, f)
	if err != nil {
		return ServerAppCheck{}, nil, err
	}
	p, lines, err := m.read(ctx, r.ID, f)
	if err != nil {
		return ServerAppCheck{}, nil, err
	}
	out := ServerAppCheck{App: r.ID, Lines: lines, Says: compose.Tips([]byte(f.Compose)), Checked: m.checkedFile(ctx, r.ID, f), Unanswered: spec.Unanswered(lines), Secrets: []ServerAppSecret{}, Parts: []ServerAppPart{}, Include: []ServerAppInclude{}, Places: []ServerAppPlace{}}
	if p == nil {
		out.Room = m.room(ctx, r.ID, r.Machine)
		return out, nil, nil
	}
	if r.ID == "" {
		row, err := some(m.o.Store.Q.ServerAppGet(ctx, p.App))
		if err != nil {
			return out, nil, err
		}
		if row != nil {
			if r, err = m.record(ctx, *row); err != nil {
				return out, nil, err
			}
		}
	}
	if State(r.State) == Removed {
		return out, nil, ErrTaken
	}
	if !r.isNew() {
		far, err := m.elsewhere(ctx, m.o.Store.Q, *p, r.Machine)
		if err != nil {
			return out, nil, err
		}
		if len(far) > 0 {
			for _, x := range far {
				code := spec.Elsewhere
				if x.Code == machines.ProblemStorage {
					code = spec.StorageElsewhere
				}
				out.Lines = append(out.Lines, spec.Line{Answer: spec.Refused, Code: code, File: compose.File, Line: 1, Column: 1, Detail: x.Subject})
			}
			out.Room = m.room(ctx, p.App, r.Machine)
			return out, nil, nil
		}
	}
	k := knownOf(r.ServerApp, *p)
	if out.Known = knownFor(k); k != nil && opensToAll(p.Web) {
		out.Lines, out.Room = append(out.Lines, knownLine(*p.Web)), m.room(ctx, p.App, r.Machine)
		return out, nil, nil
	}
	if out.Places, err = m.places(ctx, r, *p); err != nil {
		return out, nil, err
	}
	if out.Seats, err = m.seats(ctx, r); err != nil {
		return out, nil, err
	}
	out.App, out.Title, out.Web, out.Room = p.App, p.Title, p.Web, m.room(ctx, p.App, r.Machine)
	for _, s := range p.Services {
		out.Parts = append(out.Parts, ServerAppPart{Name: s.Name, Image: s.Image.String(), Memory: s.Limits.Memory, MemoryFrom: s.Limits.MemoryFrom, Ports: append([]spec.Port{}, s.Ports...)})
	}
	if len(p.Parts) > 0 {
		out.Include = includes(*p, m.whole(ctx, p.App, f), f, m.packOfFile(ctx, p.App, f), !r.isNew())
	}
	if out.Secrets, err = m.secretsOf(ctx, p.App, *p); err != nil {
		return out, nil, err
	}
	hash, err := spec.Hash(*p)
	if err != nil {
		return out, nil, ErrInvalid
	}
	d := describe(r, *p, db.ServerAppPlan{Hash: hash}, out.Secrets)
	out.Plan = &d
	out.Storage = m.asksStorage(ctx, r, *p)
	return out, p, nil
}

func (m *Manager) Check(ctx context.Context, app string, f ServerAppFiles, by By) (ServerAppCheck, error) {
	if !by.Owner {
		m.drafting.Lock()
		err := m.often(&m.checked, MaxChecksAnHour)
		m.drafting.Unlock()
		if err != nil {
			return ServerAppCheck{}, err
		}
	}
	r := record{ID: app}
	if app != "" {
		row, err := some(m.o.Store.Q.ServerAppGet(ctx, app))
		if err != nil {
			return ServerAppCheck{}, err
		}
		if row != nil {
			if r, err = m.record(ctx, *row); err != nil {
				return ServerAppCheck{}, err
			}
		}
	}
	f, err := m.chosenParts(ctx, r, f)
	if err != nil {
		return ServerAppCheck{}, err
	}
	if err := m.mayTake(ctx, r, f); err != nil {
		return ServerAppCheck{}, err
	}
	f, err = m.withOwn(ctx, app, f)
	if err != nil {
		return ServerAppCheck{}, err
	}
	out, _, err := m.examine(ctx, r, f, by)
	return out, err
}

func (m *Manager) PutDraft(ctx context.Context, app string, f ServerAppFiles, by By) (ServerAppCheck, error) {
	return m.putDraft(ctx, app, f, by, "")
}

// noVersion is the only of an app that must not have files yet.
const noVersion = "none"

// putDraft is ErrChanged when only is a tree and no longer the newest one.
func (m *Manager) putDraft(ctx context.Context, app string, f ServerAppFiles, by By, only string) (ServerAppCheck, error) {
	if !compose.ValidName(app) {
		return ServerAppCheck{}, ErrInvalid
	}
	r := record{ID: app}
	row, err := takesDraft(ctx, m.o.Store.Q, app)
	if err != nil {
		return ServerAppCheck{}, err
	}
	if row != nil {
		if r, err = m.record(ctx, *row); err != nil {
			return ServerAppCheck{}, err
		}
	}
	f, err = m.chosenParts(ctx, r, f)
	if err != nil {
		return ServerAppCheck{}, err
	}
	if err := m.mayTake(ctx, r, f); err != nil {
		return ServerAppCheck{}, err
	}
	if k, ok := m.packOf(ctx, app); ok && k.Beside && r.isNew() && f.Compose == k.App.Compose {
		return ServerAppCheck{}, ErrPack
	}
	if !by.Owner {
		m.drafting.Lock()
		err := m.fits(ctx, app)
		if err == nil {
			err = m.often(&m.drafted, MaxDraftsAnHour)
		}
		m.drafting.Unlock()
		if err != nil {
			return ServerAppCheck{}, err
		}
	}
	stay := f.Own == nil
	f, err = m.withOwn(ctx, app, f)
	if err != nil {
		return ServerAppCheck{}, err
	}
	out, p, err := m.examine(ctx, r, f, by)
	if err != nil {
		return ServerAppCheck{}, err
	}
	if unseen(out.Lines) {
		return out, nil
	}
	// What an agent sent and nobody can run leaves the file that is there.
	if !by.Owner && spec.Blocked(out.Lines) {
		return out, nil
	}
	if !by.Owner {
		if err := m.brings(ctx, app, f.Own); err != nil {
			return ServerAppCheck{}, err
		}
	}
	m.drafting.Lock()
	defer m.drafting.Unlock()
	if _, err := takesDraft(ctx, m.o.Store.Q, app); err != nil {
		return ServerAppCheck{}, err
	}
	if !by.Owner {
		if err := m.fits(ctx, app); err != nil {
			return ServerAppCheck{}, err
		}
	}
	if only != "" {
		if trees, err := m.o.Files.Newest(ctx); err != nil || cmp.Or(trees[app], noVersion) != only {
			return ServerAppCheck{}, firstOf(err, ErrChanged)
		}
	}
	if stay {
		now, err := m.withOwn(ctx, app, ServerAppFiles{Compose: f.Compose})
		if err != nil || !maps.EqualFunc(now.Own, f.Own, func(a, b OwnFile) bool { return a.Own == b.Own }) {
			return ServerAppCheck{}, firstOf(err, ErrChanged)
		}
	}
	tree, err := m.o.Files.Put(ctx, app, f, by)
	if err != nil {
		return ServerAppCheck{}, err
	}
	now, version := m.o.Now().Unix(), m.versionOf(ctx, app, tree, f, r.runs)
	var put db.ServerAppPlan
	err = m.o.Store.Tx(ctx, func(q *db.Queries) error {
		row, err := takesDraft(ctx, q, app)
		if err != nil {
			return err
		}
		title := app
		if p != nil {
			title = p.Title
		}
		if row == nil {
			if err := q.ServerAppCreate(ctx, db.ServerAppCreateParams{ID: app, Title: title, State: string(Draft), Now: now}); err != nil {
				return err
			}
		}
		if p == nil {
			return nil
		}
		b, err := spec.Encode(*p)
		if err != nil {
			return ErrInvalid
		}
		newest, err := some(q.ServerAppPlanNewest(ctx, app))
		if err != nil {
			return err
		}
		at := now
		if newest != nil && newest.Hash != out.Plan.Hash {
			at = max(at, newest.CreatedAt+1)
		}
		if err := q.ServerAppPlanPut(ctx, db.ServerAppPlanPutParams{App: app, Hash: out.Plan.Hash, Plan: string(b), Tree: tree, PackVersion: version, CreatedAt: at}); err != nil {
			return err
		}
		if _, err := q.ServerAppPlanReplaced(ctx, db.ServerAppPlanReplacedParams{App: app, Newest: out.Plan.Hash}); err != nil {
			return err
		}
		put, err = q.ServerAppPlanGet(ctx, db.ServerAppPlanGetParams{App: app, Hash: out.Plan.Hash})
		return err
	})
	if err != nil {
		return ServerAppCheck{}, err
	}
	if p != nil {
		d := describe(r, *p, put, out.Secrets)
		out.Plan = &d
	}
	m.ring()
	return out, nil
}

// fits holds everybody but the owner to MaxDrafts apps that never ran.
func (m *Manager) fits(ctx context.Context, app string) error {
	rows, err := m.o.Store.Q.ServerAppList(ctx)
	if err != nil {
		return err
	}
	known, waiting := false, 0
	for _, r := range rows {
		known = known || r.ID == app
		if State(r.State) == Draft {
			waiting++
		}
	}
	if !known && waiting >= MaxDrafts {
		return ErrFull
	}
	return nil
}

// often counts what was asked of registries within the last hour.
func (m *Manager) often(times *[]time.Time, most int) error {
	now := m.o.Now()
	*times = slices.DeleteFunc(*times, func(at time.Time) bool { return now.Sub(at) >= time.Hour })
	if len(*times) >= most {
		return ErrOften
	}
	*times = append(*times, now)
	return nil
}

// RefuseDraft keeps the history of the files: the ones of the plan that runs are written as the newest.
func (m *Manager) RefuseDraft(ctx context.Context, app string, by By) (ServerAppDetail, error) {
	if !by.Owner {
		return ServerAppDetail{}, ErrYes
	}
	m.drafting.Lock()
	defer m.drafting.Unlock()
	r, err := m.find(ctx, app)
	if err != nil {
		return ServerAppDetail{}, err
	}
	resting := func(q *db.Queries) error {
		now, err := found(q.ServerAppGet(ctx, app))
		if err != nil {
			return err
		}
		if r.runs == nil || State(now.State) == Removed {
			return ErrState
		}
		last, err := some(q.ServerJobLast(ctx, thingPrefix+app))
		switch {
		case err != nil:
			return err
		case last != nil && last.Status == string(JobRunning):
			return ErrBusy
		case now.Plan != r.Plan:
			return ErrChanged
		}
		return nil
	}
	if err := resting(m.o.Store.Q); err != nil {
		return ServerAppDetail{}, err
	}
	f, err := m.o.Files.Get(ctx, app, r.runs.Tree)
	if err != nil {
		return ServerAppDetail{}, err
	}
	if f.Own == nil {
		f.Own = map[string]OwnFile{}
	}
	tree, err := m.o.Files.Put(ctx, app, f, by)
	if err != nil {
		return ServerAppDetail{}, err
	}
	err = m.o.Store.Tx(ctx, func(q *db.Queries) error {
		if err := resting(q); err != nil {
			return err
		}
		newest, err := q.ServerAppPlanNewest(ctx, app)
		if err != nil {
			return err
		}
		at := newest.CreatedAt
		if newest.Hash != r.Plan {
			at = max(m.o.Now().Unix(), at+1)
		}
		if err := q.ServerAppPlanPut(ctx, db.ServerAppPlanPutParams{App: app, Hash: r.Plan, Plan: r.runs.Plan, Tree: tree, PackVersion: r.runs.PackVersion, CreatedAt: at}); err != nil {
			return err
		}
		_, err = q.ServerAppPlanReplaced(ctx, db.ServerAppPlanReplacedParams{App: app, Newest: r.Plan})
		return err
	})
	if err != nil {
		return ServerAppDetail{}, err
	}
	m.o.Decided(ctx, app)
	m.setupRefused(ctx, app)
	m.ring()
	return m.Get(ctx, app)
}

// takesDraft is the row of the app, nil for a new one, and an error when no draft may be kept for it.
func takesDraft(ctx context.Context, q *db.Queries, app string) (*db.ServerApp, error) {
	if err := leaving(ctx, q, app); err != nil {
		return nil, err
	}
	row, err := some(q.ServerAppGet(ctx, app))
	if err == nil && row != nil && State(row.State) == Removed {
		err = ErrTaken
	}
	return row, err
}

// leaving is ErrBusy while the app is removed: its last step would take a new draft with it.
func leaving(ctx context.Context, q *db.Queries, app string) error {
	j, err := some(q.ServerJobLast(ctx, thingPrefix+app))
	if err == nil && j != nil && j.Status == string(JobRunning) && (j.Kind == string(Remove) || j.Kind == string(PutAway)) {
		err = ErrBusy
	}
	return err
}

func describe(r record, p spec.Plan, row db.ServerAppPlan, given []ServerAppSecret) ServerAppPlan {
	out := ServerAppPlan{
		Hash: row.Hash, Created: row.CreatedAt, Approved: row.ApprovedAt, Asked: row.AskedAt, By: row.AskedBy,
		Wishes: []spec.Wish{}, Changes: []spec.Change{}, Memory: p.Memory(),
	}
	if r.isNew() {
		out.Wishes = p.Wishes()
	} else {
		out.Changes = spec.Diff(r.runs.plan, p)
	}
	for _, name := range held(r, given) {
		if r.isNew() {
			out.Wishes = append(out.Wishes, spec.Wish{Code: spec.HeldSecret, Subject: name})
		} else {
			out.Changes = append(out.Changes, spec.Change{What: spec.SecretChanged, Weight: spec.More, Subject: name, New: "given"})
		}
	}
	out.NeedsMe = needsYes(r, p) || !r.isNew() && spec.Switches(r.runs.plan, p) || len(held(r, given)) > 0 || slices.ContainsFunc(given, func(s ServerAppSecret) bool { return !s.Given && s.Ask != "" })
	return out
}

func (r record) isNew() bool { return r.runs == nil || State(r.State) == Removed }

// held are the passwords a plan takes that the app has from earlier and does not run with now. Nobody but the owner
// starts such a plan: what gets them may be another program than the one they were given to.
func held(r record, given []ServerAppSecret) []string {
	out := []string{}
	for _, s := range given {
		if s.Given && (r.runs == nil || !slices.ContainsFunc(r.runs.plan.Secrets, func(was spec.Secret) bool { return was.Name == s.Name })) {
			out = append(out, s.Name)
		}
	}
	return out
}

// needsYes is worked out against what runs now. A yes given earlier for the same plan does not count.
func needsYes(r record, p spec.Plan) bool {
	if r.isNew() {
		return len(p.Wishes()) > 0
	}
	return spec.NeedsOwner(spec.Diff(r.runs.plan, p))
}

// taken is the memory of the other apps of a machine that should run, or that a job makes room for.
func (m *Manager) taken(ctx context.Context, app, machine string) (int64, error) {
	rows, err := m.o.Store.Q.ServerAppList(ctx)
	if err != nil {
		return 0, err
	}
	// Before the machine is asked: a job that ends meanwhile would count nowhere.
	claims, err := m.claims(ctx, machine)
	if err != nil {
		return 0, err
	}
	asked, stop := context.WithTimeout(ctx, logsIn)
	defer stop()
	var all []run.AppState
	rt, err := m.o.Runtimes.Apps(asked, machine)
	if err == nil {
		all, err = rt.State(asked)
	}
	known := err == nil
	var sum int64
	for _, row := range rows {
		if row.ID == app {
			continue
		}
		if claimed := claims[row.ID]; claimed > 0 {
			if st := pick(all, row.ID); st != nil {
				claimed = max(claimed, st.Memory)
			}
			sum += claimed
			continue
		}
		if row.Machine != machine || row.Wanted == 0 || row.Plan == "" && State(row.State) != Failing {
			continue
		}
		if st := pick(all, row.ID); st != nil && st.Memory > 0 {
			sum += st.Memory
			continue
		}
		// The machine counts what it runs. An app that is stopped for a moment by a job wants its room back.
		last, err := some(m.o.Store.Q.ServerJobLast(ctx, thingPrefix+row.ID))
		if err != nil {
			return 0, err
		}
		if known && (last == nil || last.Status != string(JobRunning)) {
			continue
		}
		r, err := m.record(ctx, row)
		if err != nil {
			return 0, err
		}
		sum += r.shown().Memory()
	}
	for _, st := range all {
		if spec.PopcansOwn(st.App) && slices.Contains([]run.State{run.Starting, run.Healthy, run.Failing}, st.State) {
			sum += st.Memory
		}
	}
	return sum, nil
}

func (m *Manager) room(ctx context.Context, app, machine string) ServerAppRoom {
	room := m.o.Room(ctx, machine)
	if room.Memory <= 0 {
		return room
	}
	sum, err := m.taken(ctx, app, machine)
	if err != nil {
		m.warn(ctx, "the memory of the server apps is not known", app, err)
		return ServerAppRoom{Disk: room.Disk}
	}
	room.Memory = max(room.Memory-sum, 1)
	return room
}

// short is how much memory is missing for a plan, 0 when it fits or nobody knows.
func (m *Manager) short(ctx context.Context, app, machine string, p spec.Plan) int64 {
	room := m.room(ctx, app, machine)
	if room.Memory <= 0 {
		return 0
	}
	if room.Memory == 1 {
		return p.Memory()
	}
	return max(p.Memory()-room.Memory, 0)
}

// OtherImages leaves out what is only switched on or off: that touches no data, so no copy is made first.
func OtherImages(old, new spec.Plan) bool {
	both := func(p, other spec.Plan) []spec.Image {
		p.Services = slices.DeleteFunc(slices.Clone(p.Services), func(s spec.Service) bool { return other.SwitchedOff(s.Name) })
		return images(p)
	}
	return !slices.Equal(both(old, new), both(new, old))
}

func images(p spec.Plan) []spec.Image {
	all := map[string]spec.Image{}
	for _, s := range p.Services {
		all[s.Image.String()] = s.Image
	}
	return slices.SortedFunc(maps.Values(all), func(a, b spec.Image) int { return strings.Compare(a.String(), b.String()) })
}
