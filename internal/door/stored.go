package door

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"math"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	maxRead = 256
	// maxLabel is what a part of a host name may have.
	maxLabel = 63
)

// Stored answers Names, Apps and Rights from the database. Zone is the address below which every app has a name, scheme
// and host, or nothing. Taken are the host names in it that belong to something else, such as the panel.
type Stored struct {
	Q     *db.Queries
	Zone  func(ctx context.Context) string
	Taken func(ctx context.Context, host string) bool
	// Leads says whether a name already leads here. Without it all do.
	Leads func(ctx context.Context, host string) bool
	// Home is where apps have ports while there is no zone. Without it they have none.
	Home func(ctx context.Context) Home
	Now  func() time.Time
	// Frames says which apps the panel may show in a frame. Without it none.
	Frames func(ctx context.Context, app string) bool

	mu   sync.Mutex
	read map[string]pageOf
}

type pageOf struct {
	title string
	plan  spec.Plan
	known bool
}

// titleOf names a further page together with its app.
func (p pageOf) titleOf(web *spec.Web, service string) string {
	if service == "" {
		return p.title
	}
	return cmp.Or(web.Title, service) + " in " + p.title
}

// pageOf reads a plan once: what is behind a hash never changes.
func (s *Stored) pageOf(ctx context.Context, app, hash string) (pageOf, error) {
	key := app + "\n" + hash
	s.mu.Lock()
	p, ok := s.read[key]
	s.mu.Unlock()
	if ok {
		return p, nil
	}
	row, err := s.Q.ServerAppPlanGet(ctx, db.ServerAppPlanGetParams{App: app, Hash: hash})
	if err != nil {
		return pageOf{}, err
	}
	plan, err := spec.Decode([]byte(row.Plan))
	if err != nil {
		return pageOf{}, err
	}
	p = pageOf{title: cmp.Or(plan.Title, app), plan: plan, known: shelf.KnownOf(plan) != nil}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.read == nil || len(s.read) >= maxRead {
		s.read = map[string]pageOf{}
	}
	s.read[key] = p
	return p, nil
}

func runs(a db.ServerApp) bool {
	return a.Plan != "" && a.State != string(serverapps.Draft) && a.State != string(serverapps.Removed)
}

// Labels answers the label of each page and its key, whether it leads here yet or not. An app whose page cannot be read is an
// error, since whoever keeps the names would take its name for one of nobody.
func (s *Stored) Labels(ctx context.Context) (map[string]string, error) {
	_, zone, _ := s.zone(ctx)
	if zone == "" {
		return nil, nil
	}
	return s.labelsOf(ctx, zone, true, "", nil)
}

// HasPage says whether an app runs a plan with a page.
func (s *Stored) HasPage(ctx context.Context, a db.ServerApp) (bool, error) {
	if !runs(a) {
		return false, nil
	}
	p, err := s.pageOf(ctx, a.ID, a.Plan)
	return err == nil && p.plan.Web != nil, err
}

func (s *Stored) labels(ctx context.Context, zone string) (map[string]string, error) {
	return s.labelsOf(ctx, zone, false, "", nil)
}

// labelsOf gives each page one label. The name of an app always wins over a label another one asks for, then
// the older app wins; who loses is reached by its own name. Further pages come after all main ones: app-service, or
// app-service-page where that is somebody's. The app next is taken for one that runs with the page web.
func (s *Stored) labelsOf(ctx context.Context, zone string, strict bool, next string, web *spec.Web) (map[string]string, error) {
	list, err := s.Q.ServerAppList(ctx)
	if err != nil {
		return nil, err
	}
	if next != "" && !slices.ContainsFunc(list, func(a db.ServerApp) bool { return a.ID == next }) {
		list = append(list, db.ServerApp{ID: next, CreatedAt: math.MaxInt64})
	}
	slices.SortFunc(list, func(a, b db.ServerApp) int {
		return cmp.Or(cmp.Compare(a.CreatedAt, b.CreatedAt), strings.Compare(a.ID, b.ID))
	})
	used := map[string]bool{}
	for _, a := range list {
		used[a.ID] = runs(a) || a.ID == next
	}
	free := func(label string) bool { return s.Taken == nil || !s.Taken(ctx, label+"."+zone) }
	out, further := map[string]string{}, []string{}
	for _, a := range list {
		p := pageOf{plan: spec.Plan{Web: web}}
		if a.ID != next {
			if !runs(a) {
				continue
			}
			p, err = s.pageOf(ctx, a.ID, a.Plan)
		}
		if err != nil && strict {
			return nil, err
		}
		if err != nil || p.plan.Web == nil {
			continue
		}
		label := p.plan.Web.Name
		if label == "" || used[label] || !free(label) {
			label = a.ID
		}
		if free(label) {
			used[label], out[label] = true, a.ID
		}
		for _, x := range p.plan.Pages {
			further = append(further, spec.PageKey(a.ID, x.Service))
		}
	}
	for _, key := range further {
		app, service, _ := spec.PageOf(key)
		label := app + "-" + service
		for _, l := range []string{label, label + "-page"} {
			if len(l) <= maxLabel && !used[l] && free(l) {
				used[l], out[l] = true, key
				break
			}
		}
	}
	return out, nil
}

func (s *Stored) zone(ctx context.Context) (scheme, host, port string) {
	u, err := url.Parse(s.Zone(ctx))
	if err != nil || u.Host == "" {
		return "", "", ""
	}
	port = u.Port()
	if port == "443" && u.Scheme == "https" || port == "80" && u.Scheme == "http" {
		port = ""
	}
	return u.Scheme, api.HostName(u.Host), port
}

func (s *Stored) App(ctx context.Context, host string) (string, bool) {
	_, zone, _ := s.zone(ctx)
	label, ok := strings.CutSuffix(host, "."+zone)
	if zone == "" || !ok || label == "" || strings.Contains(label, ".") {
		return "", false
	}
	labels, err := s.labels(ctx, zone)
	if err != nil {
		return "", false
	}
	key, ok := labels[label]
	return key, ok
}

// Opens is where the page of an app opens once a plan with this page runs, or nothing.
func (s *Stored) Opens(ctx context.Context, app string, web spec.Web) string {
	scheme, zone, port := s.zone(ctx)
	if zone == "" {
		a, err := s.Q.ServerAppGet(ctx, app)
		if err != nil {
			return ""
		}
		return s.atPort(ctx, a.Port)
	}
	labels, err := s.labelsOf(ctx, zone, false, app, &web)
	if err != nil {
		return ""
	}
	for label, id := range labels {
		if id == app {
			return named(scheme, label+"."+zone, port)
		}
	}
	return ""
}

func (s *Stored) atPort(ctx context.Context, port int64) string {
	if s.Home == nil || port == 0 {
		return ""
	}
	h := s.Home(ctx)
	if !h.On || h.Host == "" {
		return ""
	}
	return portAddress(h.Host, int(port))
}

// portOf is the port of a page of the plan that runs, or 0.
func (s *Stored) portOf(ctx context.Context, key string) (int64, error) {
	app, service, ok := spec.PageOf(key)
	if !ok {
		return 0, nil
	}
	a, err := s.Q.ServerAppGet(ctx, app)
	if err != nil {
		return 0, err
	}
	if !runs(a) {
		return 0, nil
	}
	p, err := s.pageOf(ctx, a.ID, a.Plan)
	if err != nil || p.plan.WebAt(service) == nil {
		return 0, err
	}
	if p.plan.WebAt(service) == p.plan.Web {
		return a.Port, nil
	}
	pages, err := s.Q.PagePorts(ctx)
	if err != nil {
		return 0, err
	}
	for _, x := range pages {
		if x.App == app && x.Service == service {
			return x.Port, nil
		}
	}
	return 0, nil
}

// pageAt is the key of the page that has this port, or nothing. A page that is off keeps its port and opens nothing there.
func (s *Stored) pageAt(ctx context.Context, port int64) (string, error) {
	list, err := s.Q.ServerAppList(ctx)
	if err != nil {
		return "", err
	}
	if at := slices.IndexFunc(list, func(a db.ServerApp) bool { return a.Port == port && runs(a) }); at >= 0 {
		return list[at].ID, nil
	}
	pages, err := s.Q.PagePorts(ctx)
	if err != nil {
		return "", err
	}
	for _, x := range pages {
		if x.Port != port {
			continue
		}
		key := spec.PageKey(x.App, x.Service)
		if has, err := s.portOf(ctx, key); err != nil || has != port {
			return "", err
		}
		return key, nil
	}
	return "", nil
}

func (s *Stored) AtPort(ctx context.Context, port int) (key, named string, err error) {
	if key, err = s.pageAt(ctx, int64(port)); err != nil {
		return "", "", err
	}
	if key == "" {
		return "", "", ErrNoApp
	}
	if _, zone, _ := s.zone(ctx); zone == "" {
		if s.Home != nil {
			if h := s.Home(ctx); h.On && !h.Public {
				return key, "", nil
			}
		}
		return key, "", ErrNoAddress
	}
	named, ok := s.Address(ctx, key)
	if !ok {
		return key, "", ErrNoAddress
	}
	return key, named, nil
}

func named(scheme, host, port string) string {
	if port != "" {
		host += ":" + port
	}
	return scheme + "://" + host
}

func (s *Stored) Address(ctx context.Context, key string) (string, bool) {
	scheme, zone, port := s.zone(ctx)
	if zone == "" {
		port, err := s.portOf(ctx, key)
		if err != nil {
			return "", false
		}
		at := s.atPort(ctx, port)
		return at, at != ""
	}
	labels, err := s.labels(ctx, zone)
	if err != nil {
		return "", false
	}
	for label, id := range labels {
		if id == key {
			if s.Leads != nil && !s.Leads(ctx, label+"."+zone) {
				return "", false
			}
			return named(scheme, label+"."+zone, port), true
		}
	}
	return "", false
}

// busy is what a running job means for a visitor. Until a change stops the old plan, the app works on.
func busy(j db.ServerJob) (State, bool) {
	if j.Status != string(serverapps.JobRunning) {
		return "", false
	}
	step, kind := serverapps.Step(j.Step), serverapps.JobKind(j.Kind)
	between := func(first, last serverapps.Step) bool {
		steps := serverapps.Steps[kind]
		at := slices.Index(steps, step)
		return at >= slices.Index(steps, first) && at <= slices.Index(steps, last)
	}
	switch kind {
	case serverapps.Change, serverapps.Update, serverapps.Downgrade, serverapps.Restore:
		return Updating, serverapps.Still(j)
	case serverapps.Move:
		return Moving, serverapps.Still(j)
	case serverapps.Reclaim:
		return Moving, between(serverapps.StepCheck, serverapps.StepSwitch)
	case serverapps.Install:
		return Starting, step != serverapps.StepSweep
	case serverapps.Start, serverapps.Restart:
		return Starting, true
	case serverapps.Stop, serverapps.Remove:
		return Stopped, true
	}
	return "", false
}

func (s *Stored) Page(ctx context.Context, key string) (Page, error) {
	app, service, ok := spec.PageOf(key)
	if !ok {
		return Page{}, ErrNoApp
	}
	a, err := s.Q.ServerAppGet(ctx, app)
	if errors.Is(err, sql.ErrNoRows) || err == nil && !runs(a) {
		return Page{}, ErrNoApp
	}
	if err != nil {
		return Page{}, err
	}
	p, err := s.pageOf(ctx, a.ID, a.Plan)
	if err != nil {
		return Page{}, err
	}
	web := p.plan.WebAt(service)
	if web == nil {
		return Page{}, ErrNoApp
	}
	out := Page{App: app, State: Failing, Frame: s.Frames != nil && s.Frames(ctx, app)}
	if web == p.plan.Web {
		out.Inner = a.InnerHost
		if p.known && a.KnownChangedAt == 0 {
			web = serverapps.BehindDoor(web)
		}
	} else {
		out.Service = service
	}
	out.Title, out.Web = p.titleOf(web, out.Service), *web
	j, err := s.Q.ServerJobLast(ctx, "app:"+app)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Page{}, err
	}
	if st, ok := busy(j); ok {
		out.State = st
		return out, nil
	}
	switch serverapps.State(a.State) {
	case serverapps.Running:
		out.State = Open
	case serverapps.Starting:
		out.State, out.Young = Open, true
	case serverapps.Installing:
		out.State = Starting
	case serverapps.Stopped:
		out.State = Stopped
	case serverapps.Failing:
		// One of several pages is ill, and each says for itself whether it answers.
		if len(p.plan.Pages) > 0 {
			out.State = Open
		}
	}
	return out, nil
}

func (s *Stored) May(ctx context.Context, v Visitor, app string) error {
	now := s.Now().Unix()
	if v.Person == "" {
		may, err := s.Q.DoorOwnerMay(ctx, db.DoorOwnerMayParams{App: app, Session: v.Session, Now: now})
		if err != nil || may != 0 {
			return err
		}
		if _, err := s.Q.ServerAppGet(ctx, app); errors.Is(err, sql.ErrNoRows) {
			return ErrNoApp
		}
		return ErrSignedOut
	}
	may, err := s.Q.DoorMemberMay(ctx, db.DoorMemberMayParams{App: app, Session: v.Session, Now: now})
	if err != nil || may != 0 {
		return err
	}
	switch _, err := s.Q.PersonSessionGet(ctx, db.PersonSessionGetParams{TokenHash: v.Session, Now: now}); {
	case errors.Is(err, sql.ErrNoRows):
		return ErrSignedOut
	case err != nil:
		return err
	}
	return ErrClosed
}
