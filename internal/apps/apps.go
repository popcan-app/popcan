package apps

import (
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/apphistory"
	"github.com/popcan-app/popcan/internal/appinstall"
	"github.com/popcan-app/popcan/internal/apppolicy"
	"github.com/popcan-app/popcan/internal/appupdates"
	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/bell"
	"github.com/popcan-app/popcan/internal/catalogue"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/slots"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
	"github.com/popcan-app/popcan/internal/work"
)

var ErrNotFound = errors.New("apps: no such app")

type Phone interface {
	Running() bool
	Off(ctx context.Context) bool
	Glance(ctx context.Context) (fleet.Device, error)
	Do(ctx context.Context, f func(*deviceapi.Client) error) error
}

type Options struct {
	Phone   Phone
	Queries *db.Queries
	Now     func() time.Time
	Works   func() []work.View
	Slots   func() slots.Snapshot
	History *apphistory.Service
	Jobs    *appinstall.Service
	Updates func() []appupdates.Update
	Sources func(ctx context.Context) ([]appupdates.Source, error)
	// Store says how the last look into Google Play went, false while the owner has it off or nothing came from it.
	Store  func(ctx context.Context) (StoreCheck, bool)
	News   func(ctx context.Context, source, pkg string, code int64) []catalogue.Block
	Policy *apppolicy.Service
	Rules  func(ctx context.Context, app string) ([]asks.AppRule, error)
	// Colour is the main colour of an icon.
	Colour func(png []byte) string
	// Auto says whether updates install by themselves.
	Auto func(ctx context.Context) bool
	// Approvals is the asker of the Inbox items in which an agent asks before a step of its chat.
	Approvals string
	// Profiles is told the Android profiles of the phone, the main one included, whenever it named them.
	Profiles func(ctx context.Context, users []int)
}

type Service struct {
	o Options
	// reading lets one look at the phone's apps run at a time.
	reading sync.Mutex
	// shelving is held while the list is written, came counts what was put on or taken off it without a look at the phone.
	shelving sync.Mutex
	came     int
	bell     bell.Bell

	mu        sync.Mutex
	storage   *deviceapi.Storage
	refreshed time.Time
	front     string
	frontOK   bool
	frontAt   time.Time
	tried     time.Time
	seen      map[string]seen
	closed    map[string]AppClosed
}

// seen is who a work belongs to and the app it acted in last.
type seen struct {
	who apphistory.Who
	app string
}

func New(o Options) *Service {
	return &Service{o: o, seen: map[string]seen{}, closed: map[string]AppClosed{}}
}

const (
	StateAsk        = "ask"
	StateYou        = "you"
	StateAgent      = "agent"
	StateInstalling = "installing"
	StateNext       = "next"
	StateOff        = "off"
	StateReady      = "ready"
)

type AppUse struct {
	Kind      string `json:"kind" enum:"owner,agent,skill,client"`
	Label     string `json:"label,omitempty" doc:"The name of the agent, skill or client"`
	Title     string `json:"title,omitempty" doc:"What the work is called: the chat, task or run"`
	Work      string `json:"work,omitempty"`
	Chat      string `json:"chat,omitempty"`
	Task      string `json:"task,omitempty" doc:"The scheduled task, as an id"`
	Run       string `json:"run,omitempty"`
	StartedBy string `json:"startedBy,omitempty" enum:"owner,agent,client,task,hook,widget,page,wallet" doc:"What began the run or the chat, when it is known"`
	Display   int    `json:"display"`
	Since     int64  `json:"since,omitempty"`
	Paused    bool   `json:"paused,omitempty"`
	Position  int    `json:"position,omitempty" doc:"Place in the queue, for next"`
}

type AppAsk struct {
	Kind  string `json:"kind" enum:"ask,sign-in"`
	ID    string `json:"id"`
	Item  string `json:"item,omitempty" doc:"The Inbox item to answer"`
	About string `json:"about,omitempty" doc:"What an ask is about, such as a payment"`
	Title string `json:"title,omitempty"`
	Who   string `json:"who,omitempty"`
	At    int64  `json:"at"`
}

type AppNewer struct {
	Source      string `json:"source"`
	VersionCode int64  `json:"versionCode"`
	VersionName string `json:"versionName,omitempty"`
	Size        int64  `json:"size"`
}

type AppLast struct {
	At    int64  `json:"at"`
	Kind  string `json:"kind" enum:"owner,agent,skill,client,popcan"`
	Label string `json:"label,omitempty"`
}

type AppRow struct {
	App         string             `json:"app" doc:"The package, with @user for a copy in an Android profile"`
	Package     string             `json:"package"`
	User        int                `json:"user"`
	Label       string             `json:"label"`
	System      bool               `json:"system"`
	Enabled     bool               `json:"enabled"`
	State       string             `json:"state" enum:"ask,you,agent,installing,next,off,ready" doc:"The most urgent of what holds now; the fields below have all of it"`
	Asks        []AppAsk           `json:"asks" doc:"What waits for the owner, only for a session or token that may read Inbox"`
	Use         *AppUse            `json:"use,omitempty"`
	Next        *AppUse            `json:"next,omitempty"`
	Job         *appinstall.AppJob `json:"job,omitempty"`
	Update      *AppNewer          `json:"update,omitempty"`
	Unread      int                `json:"unread" doc:"Unread notifications of this app or copy. Those of copies count for the main app on images that do not tell them apart"`
	Colour      string             `json:"colour,omitempty"`
	VersionCode int64              `json:"versionCode"`
	VersionName string             `json:"versionName,omitempty"`
	LastUse     *AppLast           `json:"lastUse,omitempty"`
	Closed      *AppClosed         `json:"closed,omitempty" doc:"The last start, when the app ended right after it"`
}

type AppPhone struct {
	State     string `json:"state" enum:"stopped,starting,running,failed,missing"`
	Connected bool   `json:"connected"`
	Off       bool   `json:"off" doc:"The owner turned it off, and only the owner turns it on"`
	UsedBytes int64  `json:"usedBytes,omitempty"`
	AllBytes  int64  `json:"allBytes,omitempty"`
}

type AppOverview struct {
	Phone    AppPhone            `json:"phone"`
	Apps     []AppRow            `json:"apps" doc:"By name; copies after their app"`
	Incoming []appinstall.AppJob `json:"incoming" doc:"Installs of apps the phone does not have yet"`
	Updates  int                 `json:"updates" doc:"How many apps have an update"`
	Auto     bool                `json:"auto" doc:"Updates install by themselves"`
	Asks     int                 `json:"asks" doc:"How many apps wait for the owner"`
	At       int64               `json:"at"`
}

// Seen remembers who a work belongs to, and records the use. there says that the app is known to be on the phone, so that a
// launch that fails makes up no copy.
func (s *Service) Seen(ctx context.Context, app string, who apphistory.Who, there bool) {
	s.mu.Lock()
	if who.Work != "" {
		if len(s.seen) >= maxSeen {
			clear(s.seen)
		}
		s.seen[who.Work] = seen{who, app}
	}
	s.mu.Unlock()
	if pkg, user, ok := deviceapi.ParseAppTarget(app); ok && user > 0 && there {
		s.Copied(ctx, pkg, user)
	}
	_ = s.o.History.Use(ctx, app, who)
}

// Begun names a work before it did anything in an app: a run holds its apps, or waits for them, from its start.
func (s *Service) Begun(who apphistory.Who) {
	if who.Work == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.seen) >= maxSeen {
		clear(s.seen)
	}
	s.seen[who.Work] = seen{who: who}
}

const maxSeen = 1000

var workKinds = map[work.Kind]string{work.KindChat: apphistory.KindAgent, work.KindTask: apphistory.KindAgent, work.KindRun: apphistory.KindSkill, work.KindMCP: apphistory.KindClient}

func (s *Service) use(w work.View, display int, since int64) AppUse {
	u := AppUse{Kind: workKinds[w.Kind], Title: textcap.Line(w.Label, 100), Work: w.ID, Display: display, Since: since}
	s.mu.Lock()
	last, ok := s.seen[w.ID]
	s.mu.Unlock()
	if who := last.who; ok {
		u.Kind, u.Label, u.Chat, u.Task, u.Run, u.StartedBy = who.Kind, who.Label, who.Chat, who.Task, who.Run, who.StartedBy
		if u.Title == u.Run {
			u.Title = ""
		}
	}
	return u
}

// Held is the app a work acted in last, while it holds it.
func (s *Service) Held(id string) string {
	s.mu.Lock()
	app := s.seen[id].app
	s.mu.Unlock()
	for _, w := range s.o.Works() {
		if w.ID == id && slices.ContainsFunc(w.Leases, func(l work.LeaseView) bool { return slices.Contains(l.Apps, app) }) {
			return app
		}
	}
	return ""
}

// Front is the app the owner has in front of them on the main screen, empty when they are not there.
func (s *Service) Front(ctx context.Context) string {
	app, _ := s.inFront(ctx)
	return app
}

// inFront says also whether the phone answered.
func (s *Service) inFront(ctx context.Context) (app string, known bool) {
	sn := s.o.Slots()
	if !sn.OwnerPresent && !sn.OwnerPinned || !s.o.Phone.Running() {
		return "", true
	}
	s.mu.Lock()
	if s.o.Now().Sub(s.frontAt) < frontFor {
		defer s.mu.Unlock()
		return s.front, s.frontOK
	}
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, frontLimit)
	defer cancel()
	front, main := "", slots.MainDisplay
	err := s.o.Phone.Do(ctx, func(c *deviceapi.Client) error {
		tasks, err := c.Tasks(ctx, &main)
		if t, ok := deviceapi.Foreground(tasks, main); err == nil && ok && deviceapi.ValidPackage(t.Package) {
			front = deviceapi.FormatAppTarget(t.Package, t.User)
		}
		return err
	})
	s.mu.Lock()
	s.front, s.frontOK, s.frontAt = front, err == nil, s.o.Now()
	s.mu.Unlock()
	return front, err == nil
}

const (
	frontFor   = 5 * time.Second
	frontLimit = 3 * time.Second
)

func packageOf(target string) string {
	p, _, _ := strings.Cut(target, "@")
	return p
}

// Busy says who uses a package or one of its copies now. An owner whose app the phone does not tell counts as busy.
func (s *Service) Busy(ctx context.Context, pkg string) string {
	for _, w := range s.o.Works() {
		for _, l := range w.Leases {
			if slices.ContainsFunc(l.Apps, func(a string) bool { return packageOf(a) == pkg }) {
				return appinstall.Agent
			}
		}
	}
	if app, known := s.inFront(ctx); !known || packageOf(app) == pkg {
		return appinstall.Owner
	}
	return ""
}

// Anyone says who uses the phone at all.
func (s *Service) Anyone() string {
	if slices.ContainsFunc(s.o.Works(), func(w work.View) bool { return len(w.Leases) > 0 }) {
		return appinstall.Agent
	}
	if sn := s.o.Slots(); sn.OwnerPresent || sn.OwnerPinned {
		return appinstall.Owner
	}
	return ""
}

// live is what changes by the minute, by app.
type live struct {
	use, next map[string]AppUse
	asks      map[string][]AppAsk
	unread    map[string]int
	jobs      map[string]appinstall.AppJob
	updates   map[string]AppNewer
}

func (s *Service) live(ctx context.Context, inbox bool) (live, error) {
	l := live{use: map[string]AppUse{}, next: map[string]AppUse{}, asks: map[string][]AppAsk{}, unread: map[string]int{}, jobs: map[string]appinstall.AppJob{}, updates: map[string]AppNewer{}}
	for _, w := range s.o.Works() {
		for _, x := range w.Leases {
			for _, a := range x.Apps {
				if _, taken := l.use[a]; taken {
					continue
				}
				u := s.use(w, x.Display, x.Acquired)
				u.Paused = x.Paused
				l.use[a] = u
			}
		}
		if w.Waiting == nil {
			continue
		}
		for _, x := range w.Waiting.Need {
			for _, a := range x.Apps {
				if have, ok := l.next[a]; ok && have.Position <= w.Waiting.Position {
					continue
				}
				u := s.use(w, x.Display, w.Waiting.Since)
				u.Position = w.Waiting.Position
				l.next[a] = u
			}
		}
	}
	if f := s.Front(ctx); f != "" {
		if _, taken := l.use[f]; !taken {
			l.use[f] = AppUse{Kind: apphistory.KindOwner, Display: slots.MainDisplay}
		}
	}
	for _, u := range s.o.Updates() {
		l.updates[u.Package] = AppNewer{u.Source, u.Version.VersionCode, u.Version.VersionName, u.Version.Size}
	}
	active, _, err := s.o.Jobs.Jobs(ctx)
	if err != nil {
		return l, err
	}
	for _, j := range active {
		l.jobs[j.App] = j
	}
	if !inbox {
		return l, nil
	}
	now := s.o.Now().Unix()
	pending, err := s.o.Queries.AskPendingApps(ctx, now)
	if err != nil {
		return l, err
	}
	for _, p := range pending {
		l.asks[p.App] = append(l.asks[p.App], AppAsk{Kind: "ask", ID: p.ID, Item: p.Item, About: p.Kind, Title: p.Title, Who: p.Who, At: p.CreatedAt})
	}
	approvals, err := s.o.Queries.AppApprovalsPending(ctx, db.AppApprovalsPendingParams{Asker: s.o.Approvals, ExpiresAt: now})
	if err != nil {
		return l, err
	}
	for _, p := range approvals {
		if app := s.inChat(l.use, p.Chat); app != "" {
			l.asks[app] = append(l.asks[app], AppAsk{Kind: "ask", ID: p.ID, Item: p.ID, About: "confirm", Title: p.Title, Who: p.Sender, At: p.CreatedAt})
		}
	}
	logins, err := s.o.Queries.AppSignInsPending(ctx, now)
	if err != nil {
		return l, err
	}
	for _, p := range logins {
		l.asks[p.App] = append(l.asks[p.App], AppAsk{Kind: "sign-in", ID: p.ID, Item: p.Item, Title: p.Label, Who: p.Who, At: p.CreatedAt})
	}
	unread, err := s.o.Queries.AppUnread(ctx)
	for _, u := range unread {
		l.unread[strings.TrimPrefix(u.SenderKey, "app:")] = int(u.N)
	}
	return l, err
}

// inChat is the app a chat is in now: where it acted last, else the first one it holds.
func (s *Service) inChat(use map[string]AppUse, chat string) string {
	for _, app := range slices.Sorted(maps.Keys(use)) {
		if u := use[app]; u.Chat == chat {
			return cmp.Or(s.Held(u.Work), app)
		}
	}
	return ""
}

func (l live) row(f db.AppFace, base db.AppFace) AppRow {
	if f.App != base.App {
		f.Label, f.VersionCode, f.VersionName, f.System, f.Colour = base.Label, base.VersionCode, base.VersionName, base.System, base.Colour
		f.Enabled = base.Enabled
	}
	r := AppRow{
		App: f.App, Package: f.Package, User: int(f.User), Label: cmp.Or(f.Label, f.Package), System: f.System != 0, Enabled: f.Enabled != 0, State: StateReady, Asks: l.asks[f.App],
		Colour: f.Colour, VersionCode: f.VersionCode, VersionName: f.VersionName,
	}
	if r.Asks == nil {
		r.Asks = []AppAsk{}
	}
	if u, ok := l.use[f.App]; ok {
		r.Use = &u
	}
	if u, ok := l.next[f.App]; ok {
		r.Next = &u
	}
	if j, ok := l.jobs[f.Package]; ok {
		r.Job = &j
	}
	r.Unread = l.unread[f.App]
	if f.App == base.App {
		if f.App != f.Package {
			r.Unread += l.unread[f.Package]
		}
		if u, ok := l.updates[f.Package]; ok && u.VersionCode > f.VersionCode {
			r.Update = &u
		}
	}
	switch {
	case len(r.Asks) > 0:
		r.State = StateAsk
	case r.Use != nil && r.Use.Kind == apphistory.KindOwner:
		r.State = StateYou
	case r.Use != nil:
		r.State = StateAgent
	case r.Job != nil:
		r.State = StateInstalling
	case r.Next != nil:
		r.State = StateNext
	case !r.Enabled:
		r.State = StateOff
	}
	return r
}

func (s *Service) faces(ctx context.Context) ([]db.AppFace, map[string]db.AppFace, error) {
	rows, err := s.o.Queries.AppFaceList(ctx)
	if err != nil {
		return nil, nil, err
	}
	base := map[string]db.AppFace{}
	// An app only an Android profile has stands for itself.
	for _, r := range rows {
		if b, ok := base[r.Package]; (r.User == 0 || r.VersionCode > 0) && (!ok || r.User < b.User) {
			base[r.Package] = r
		}
	}
	rows = slices.DeleteFunc(rows, func(r db.AppFace) bool { _, ok := base[r.Package]; return !ok })
	return rows, base, nil
}

// Overview is everything the list of apps shows. inbox says whether the caller may know what waits in Inbox.
func (s *Service) Overview(ctx context.Context, inbox bool) (AppOverview, error) {
	s.mu.Lock()
	stale := s.o.Now().Sub(s.refreshed) > staleAfter
	storage := s.storage
	s.mu.Unlock()
	if stale && s.o.Phone.Running() && s.mayTry() {
		go s.refreshStale(context.WithoutCancel(ctx))
	}
	rows, base, err := s.faces(ctx)
	if err != nil {
		return AppOverview{}, err
	}
	l, err := s.live(ctx, inbox)
	if err != nil {
		return AppOverview{}, err
	}
	last, err := s.o.History.LastUses(ctx)
	if err != nil {
		return AppOverview{}, err
	}
	d, err := s.o.Phone.Glance(ctx)
	if err != nil {
		return AppOverview{}, err
	}
	out := AppOverview{Phone: AppPhone{State: string(d.State), Connected: d.Connected, Off: s.o.Phone.Off(ctx)}, Apps: make([]AppRow, 0, len(rows)), Incoming: []appinstall.AppJob{}, Auto: s.o.Auto(ctx), At: s.o.Now().Unix()}
	if storage != nil {
		out.Phone.UsedBytes, out.Phone.AllBytes = storage.DataBytes, storage.DataTotal
	}
	for _, f := range rows {
		r := l.row(f, base[f.Package])
		r.Closed = s.closedOf(r.App, r.VersionCode, base[f.Package].UpdatedAt)
		if u, ok := last[f.App]; ok {
			r.LastUse = &AppLast{u.At, u.Kind, u.Label}
		}
		if len(r.Asks) > 0 {
			out.Asks++
		}
		out.Apps = append(out.Apps, r)
	}
	for pkg, u := range l.updates {
		if u.VersionCode > base[pkg].VersionCode {
			out.Updates++
		}
	}
	slices.SortFunc(out.Apps, func(a, b AppRow) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.Label), strings.ToLower(b.Label)), strings.Compare(a.Package, b.Package), cmp.Compare(a.User, b.User))
	})
	for _, a := range slices.Sorted(maps.Keys(l.jobs)) {
		if _, there := base[a]; !there {
			out.Incoming = append(out.Incoming, l.jobs[a])
		}
	}
	return out, nil
}

// print is a short sum of what the overview shows, without what only counts time.
func (s *Service) print(ctx context.Context) ([32]byte, error) {
	o, err := s.Overview(ctx, true)
	if err != nil {
		return [32]byte{}, err
	}
	o.At = 0
	for i := range o.Apps {
		o.Apps[i].LastUse = nil
	}
	b, err := json.Marshal(o)
	return sha256.Sum256(b), err
}

type AppOrigin struct {
	Kind   string `json:"kind" enum:"install,update,file"`
	Source string `json:"source,omitempty" doc:"The catalogue or update source; empty for a file"`
	At     int64  `json:"at"`
}

type AppDetail struct {
	AppRow
	Installer   string     `json:"installer,omitempty" doc:"The package that installed it, as Android says"`
	Signers     []string   `json:"signers"`
	InstalledAt int64      `json:"installedAt" doc:"Milliseconds since the epoch"`
	UpdatedAt   int64      `json:"updatedAt"`
	Origin      *AppOrigin `json:"origin,omitempty" doc:"How Popcan brought the version it installed last; missing when something else did"`
	Copies      []string   `json:"copies" doc:"Every profile's copy Popcan knows of, this one included"`
}

func (s *Service) Get(ctx context.Context, app string, inbox bool) (AppDetail, error) {
	rows, base, err := s.faces(ctx)
	if err != nil {
		return AppDetail{}, err
	}
	i := slices.IndexFunc(rows, func(r db.AppFace) bool { return r.App == app })
	if i < 0 {
		return AppDetail{}, ErrNotFound
	}
	l, err := s.live(ctx, inbox)
	if err != nil {
		return AppDetail{}, err
	}
	b := base[rows[i].Package]
	out := AppDetail{AppRow: l.row(rows[i], b), Installer: b.Installer, Signers: signersOf(b.Signers), InstalledAt: rows[i].InstalledAt, UpdatedAt: b.UpdatedAt, Copies: []string{}}
	out.Closed = s.closedOf(out.App, out.VersionCode, b.UpdatedAt)
	for _, r := range rows {
		if r.Package == b.Package {
			out.Copies = append(out.Copies, r.App)
		}
	}
	last, err := s.o.Queries.AppEventLastUse(ctx, app)
	if err == nil {
		out.LastUse = &AppLast{last.Until, last.Kind, last.Label}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return AppDetail{}, err
	}
	job, err := s.o.Queries.AppJobLastDone(ctx, b.Package)
	if err == nil && job.VersionCode == b.VersionCode {
		out.Origin = &AppOrigin{job.Kind, job.Source, job.FinishedAt}
	} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return AppDetail{}, err
	}
	return out, nil
}

type AppUpdateView struct {
	Package       string             `json:"package"`
	Label         string             `json:"label"`
	Colour        string             `json:"colour,omitempty"`
	InstalledCode int64              `json:"installedCode"`
	InstalledName string             `json:"installedName,omitempty"`
	VersionCode   int64              `json:"versionCode"`
	VersionName   string             `json:"versionName,omitempty"`
	Size          int64              `json:"size"`
	Source        string             `json:"source"`
	SourceName    string             `json:"sourceName"`
	WhatsNew      []catalogue.Block  `json:"whatsNew" doc:"Empty when the source does not say, or its list is still being read"`
	Job           *appinstall.AppJob `json:"job,omitempty" doc:"The install of it under way"`
	Failed        *appinstall.AppJob `json:"failed,omitempty" doc:"The last try of this version, when it failed"`
}

type AppUpdates struct {
	Auto      bool            `json:"auto" doc:"The setting apps.updates: they install by themselves at night, or the owner is told"`
	CheckedAt int64           `json:"checkedAt,omitempty"`
	Sources   int             `json:"sources" doc:"How many sources are looked at; none means no updates can be found"`
	Store     *StoreCheck     `json:"store,omitempty" doc:"Google Play, which is asked in service time and after Check now, only about the apps that came from it"`
	Items     []AppUpdateView `json:"items"`
	Files     []AppFromFile   `json:"files" doc:"Apps whose version came from a file and that no source has a newer one for, so the owner brings their updates"`
}

// StoreCheck is the last look for updates in Google Play.
type StoreCheck struct {
	At     int64            `json:"at,omitempty"`
	Reason catalogue.Reason `json:"reason,omitempty" enum:"loading,unreachable,broken,phone-off,off,unsupported,signed-out,refused,rate-limited" doc:"Why the last look did not work"`
	Apps   int              `json:"apps" doc:"How many apps on the phone came from it"`
}

type AppFromFile struct {
	Package     string `json:"package"`
	Label       string `json:"label"`
	Colour      string `json:"colour,omitempty"`
	VersionCode int64  `json:"versionCode"`
	VersionName string `json:"versionName,omitempty"`
}

const (
	storeSource = "play"
	storeName   = "Google Play"
)

func (s *Service) UpdateList(ctx context.Context) (AppUpdates, error) {
	_, base, err := s.faces(ctx)
	if err != nil {
		return AppUpdates{}, err
	}
	sources, err := s.o.Sources(ctx)
	if err != nil {
		return AppUpdates{}, err
	}
	active, last, err := s.o.Jobs.Jobs(ctx)
	if err != nil {
		return AppUpdates{}, err
	}
	out := AppUpdates{Auto: s.o.Auto(ctx), Sources: len(sources), Items: []AppUpdateView{}, Files: []AppFromFile{}}
	names := map[string]string{}
	for _, x := range sources {
		names[x.ID] = x.Name
		out.CheckedAt = max(out.CheckedAt, x.CheckedAt)
	}
	if s.o.Store != nil {
		if c, ok := s.o.Store(ctx); ok {
			out.Store, names[storeSource] = &c, storeName
			out.Sources++
			out.CheckedAt = max(out.CheckedAt, c.At)
		}
	}
	for _, u := range s.o.Updates() {
		f := base[u.Package]
		if f.VersionCode >= u.Version.VersionCode {
			continue
		}
		v := AppUpdateView{
			Package: u.Package, Label: cmp.Or(f.Label, u.Package), Colour: f.Colour, InstalledCode: cmp.Or(f.VersionCode, u.InstalledCode), InstalledName: f.VersionName,
			VersionCode: u.Version.VersionCode, VersionName: u.Version.VersionName, Size: u.Version.Size, Source: u.Source, SourceName: names[u.Source], WhatsNew: s.o.News(ctx, u.Source, u.Package, u.Version.VersionCode),
		}
		if i := slices.IndexFunc(active, func(j appinstall.AppJob) bool { return j.App == u.Package }); i >= 0 {
			v.Job = &active[i]
		}
		if i := slices.IndexFunc(last, func(j appinstall.AppJob) bool { return j.App == u.Package && j.VersionCode == v.VersionCode }); i >= 0 && last[i].Status == appinstall.Failed {
			v.Failed = &last[i]
		}
		out.Items = append(out.Items, v)
	}
	slices.SortFunc(out.Items, func(a, b AppUpdateView) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.Label), strings.ToLower(b.Label)), strings.Compare(a.Package, b.Package))
	})
	files, err := s.o.Queries.AppJobsFromFiles(ctx)
	if err != nil {
		return AppUpdates{}, err
	}
	for _, x := range files {
		f, ok := base[x.App]
		if !ok || f.VersionCode != x.VersionCode || slices.ContainsFunc(out.Items, func(u AppUpdateView) bool { return u.Package == x.App }) {
			continue
		}
		out.Files = append(out.Files, AppFromFile{Package: x.App, Label: cmp.Or(f.Label, x.App), Colour: f.Colour, VersionCode: f.VersionCode, VersionName: f.VersionName})
	}
	return out, nil
}

func (s *Service) seeOwner(ctx context.Context) {
	if f := s.Front(ctx); f != "" {
		_ = s.o.History.Use(ctx, f, apphistory.Who{Kind: apphistory.KindOwner, Actor: apphistory.KindOwner})
		s.stays(f)
	}
}

// Run records what the owner has in front of them and keeps the list fresh.
func (s *Service) Run(ctx context.Context) {
	use, prune := time.NewTicker(ownerEvery), time.NewTicker(pruneEvery)
	defer use.Stop()
	defer prune.Stop()
	_ = s.Refresh(ctx)
	_ = s.o.History.Prune(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-use.C:
			s.seeOwner(ctx)
		case <-prune.C:
			_ = s.Refresh(ctx)
			_ = s.o.History.Prune(ctx)
		}
	}
}

const (
	ownerEvery = 30 * time.Second
	pruneEvery = 6 * time.Hour
)
