package serverapps

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/appposts"
	"github.com/popcan-app/popcan/internal/bell"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/disks/rooms"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/oidc"
	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/serverapps/carry"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	thingPrefix = "app:"
	reader      = "server-apps"

	lookEvery   = 30 * time.Second
	lookSoon    = 3 * time.Second
	settleEvery = time.Minute
	sweepEvery  = 24 * time.Hour
	pollEvery   = 2 * time.Second
	retryEvery  = 10 * time.Second
	patience    = 15 * time.Minute
	refusedFor  = time.Minute
	healthyIn   = 5 * time.Minute
	awayShown   = 30 * time.Second
	tellAfter   = 10 * time.Minute
	keepRecords = 30 * 24 * time.Hour
	heavyJobs   = 2
	// starvedFor is how long an app may take to get well after it reached its memory limit.
	starvedFor = time.Minute
)

// Options is what a Manager stands on. Shown, Zone, Room, Memory, Address, Opens, Secure, Dial, Packs, Shelf, Hide and Tell may be left out, and Copier, Tags, Carry
// and LineSpeed too: what needs them is ErrNotBuilt then.
type Options struct {
	Store    *store.Store
	Runtimes Runtimes
	Secrets  secrets.Store
	// Shown is the Stash for a password that a person looks at.
	Shown   secrets.Store
	Digests Digests
	Files   Files
	On      func(ctx context.Context) bool
	Zone    func(ctx context.Context) string
	// Room is the memory all apps of a machine may take together, and the free disk.
	Room func(ctx context.Context, machine string) ServerAppRoom
	// Memory is all the memory of the machine of the server, 0 when it is not known.
	Memory func(ctx context.Context) int64
	// Machines are all an app can be on, that of the server too. None is a Popcan of one machine.
	Machines func(ctx context.Context) ([]machines.AppMachine, error)
	// Seats are the disks of all servers, see rooms.Offer. Without it there is only the one each server starts from.
	Seats func(ctx context.Context) ([]rooms.DiskRoom, error)
	// Ready waits for a machine that still makes its engine ready.
	Ready   func(ctx context.Context, machine string) error
	Address func(ctx context.Context, app string) string
	// Opens is where a page of the app will open once a plan with it runs. It also answers for an app that is only being
	// installed. Without a request behind ctx the address of the panel in the home network counts.
	Opens func(ctx context.Context, app string, web spec.Web) string
	// Secure says whether an app installed now opens over https or at localhost.
	Secure func(ctx context.Context) bool
	// Dial opens a connection to a port of an app, wherever it runs. Without it no sign-in is tried.
	Dial func(ctx context.Context, app, service string, port int) (net.Conn, error)
	// Packs have the server apps people share, Shelf the public list.
	Packs Packs
	Shelf *shelf.Shelf
	// Agreed says whether the owner agreed to the notice about packs. Without it nobody has to.
	Agreed func(ctx context.Context) bool
	// Picture gets the file with this SHA-256 from its address, or from the disk once it was got.
	Picture func(ctx context.Context, address, sum string) ([]byte, string, error)
	// Hide takes other known secrets out of a line of a log.
	Hide func(text string) string
	Tell func(ctx context.Context, n Notice)
	// Decided hears that the owner chose what becomes of an app, so that nobody has to ask them about it any more.
	Decided func(ctx context.Context, app string)
	// Held says that nobody knows yet which of several of this name is the app. No job begins for it, and nothing of it goes.
	Held func(ctx context.Context, app string) bool
	// Waits says that the data of an app of another server is still to be brought from a copy, Empty hears that the owner
	// starts it without.
	Waits func(ctx context.Context, app string) bool
	Empty func(ctx context.Context, app string)
	// Returns orders one app without its data back from its newest copy, after the shared folders it uses.
	Returns func(ctx context.Context, app string) error
	Now     func() time.Time
	Log     *slog.Logger
	// Chats are where agents set apps up. Without it no setup begins.
	Chats SetupChats

	Copier Copier
	// Keeper copies the buckets of apps and brings them back. Without it only the folders of an app are kept.
	Keeper BucketKeeper
	// Storage makes buckets for apps. Without it none gets one.
	Storage objects.ForApps
	// OneSignIn is what apps ask who somebody is. Without it nobody is signed in that way.
	OneSignIn oidc.Service
	// Ways is how far the messages and the mail of each app are. Without it no app gets a way for them.
	Ways appposts.Ways
	// Lasting is the login a person keeps for good, for somebody the table has none of yet.
	Lasting func(ctx context.Context, person string) (string, error)
	// Offers and Buckets are read for the owner alone. copies is what the file of the app says about its
	// backups, buckets how many kinds of files it has.
	Offers  func(ctx context.Context, app string, copies spec.Copies, buckets int) ([]objects.StorageOffer, error)
	Buckets objects.BucketService
	Tags    Tags
	Carry   carry.Opener
	// LineSpeed is what the line between two machines was measured with, in bits a second, 0 when it never was.
	LineSpeed func(ctx context.Context, from, to string) int64
	// EngineAgain orders a restart of the engine of a machine and does not wait for it.
	EngineAgain func(ctx context.Context, machine string) error
}

// Notice is something the owner should hear about.
type Notice struct {
	App   string
	Title string
	// Kind is one of the Notices. NoticeAway, NoticeHere and NoticeEngine are about a machine and have no app, nor has
	// NoticeMoved.
	Kind string
	// Machine goes with away, here and engine, empty for that of the server.
	Machine string
	// Code goes with trouble and job.
	Code string
	Job  JobKind
	// Refused goes with ready: the app does not take the sign-in Popcan made for it.
	Refused bool
	// Apps are the titles of all apps that share the trouble, when one notice tells of several.
	Apps []string
	// Pages are the titles of the pages that do not answer, of an app with several.
	Pages []string
	// Log goes with an app that ended: its last lines, hidden like every log. nil is not known, empty wrote nothing.
	Log  []string
	Back bool
	By   string
	// Until goes with away-ends.
	Until int64
}

const (
	NoticeAsks    = "asks"
	NoticeTrouble = "trouble"
	NoticeJob     = "job"
	NoticeAway    = "away"
	NoticeHere    = "here"
	// NoticeEngine is a machine whose engine runs nothing, NoticeMoved apps whose own address changed: Apps are their titles.
	NoticeEngine = "engine"
	NoticeMoved  = "moved"
	// NoticeReady is an app whose installation is done.
	NoticeReady = "ready"
	// NoticeShared is a copy or a restore of shared folders that failed.
	NoticeShared = "shared"
	// NoticeAwayEnds is an app that was put away and is deleted for good at Until.
	NoticeAwayEnds = "away-ends"
	// NoticeSignIn is an app whose sign-in with Popcan does not work, so its members do not get in.
	NoticeSignIn = "signin"
)

// Manager is the Service. Nothing it wrote down is done before Run.
type Manager struct {
	o    Options
	bell bell.Bell
	wake chan struct{}
	// asked wakes the look when somebody wants to know how the apps are before the first one.
	asked chan struct{}
	wait  func(ctx context.Context, d time.Duration) error
	hook  func(step Step, when string)

	drafting sync.Mutex
	claiming sync.Mutex
	drafted  []time.Time
	checked  []time.Time
	// brought are the bytes of new files everybody but the owner kept, sent those on their way.
	brought, sent []portion
	uploads       map[string]*upload

	mu       sync.Mutex
	working  map[string]bool
	stops    map[string]context.CancelFunc
	fetched  map[string]devices.Fetched
	heavy    map[string]chan struct{}
	away     map[string]*absence
	troubled map[string]time.Time
	sizes    map[string]size
	up       map[string][]string
	// shared is what all shared folders of a machine take.
	shared map[string]int64
	// looked says that the machines were asked since began, the start of the server or the last look while the part was off.
	looked bool
	began  time.Time
	swept  map[string]time.Time
	// trials are the copies that are put back now to see whether they work, by app.
	trials map[string]*trial
	// returned are the machines that came back and whose apps nobody started yet.
	returned map[string]bool
	// cleared are the jobs that have nothing beside the folders of their app any more.
	cleared map[string]bool

	// engines are the machines whose engine refuses to run anything, moves the new addresses of apps, packed what is known
	// of files of packs.
	engines map[string]*refusal
	moves   addresses
	packed  map[packKey]*fromPack
	// listed are the apps of the public list the reader takes, read once.
	listed func() ([]listedApp, error)

	// locks hold what is done one at a time for an app outside its jobs. tries and reads are what was asked of its login.
	locks locks
	tries map[string][]time.Time
	reads map[string][]time.Time
	// setups wakes followSetups, trialled the jobs whose copy is still tried.
	setups   chan struct{}
	trialled map[string]bool
	// following are the setups looked at now, true when something happened since.
	following map[string]bool

	// openings are how the owner's last opening of each app ended.
	openings map[opening]openingEnd

	// booking is held while a job looks for room and takes it.
	booking sync.Mutex

	left leftSides

	arranger arranger
	follow   func(ctx context.Context)
	// arranged are the tries of the arrangements that are due, by app. Manager.mu guards it.
	arranged map[string]*arrangeTry
}

// size is what an app takes on the disk of its machine, as measured last.
type size struct{ own, shared, images int64 }

// wellAtLook says which services of an app were well when its machine was asked last, otherwise when it never was.
func (m *Manager) wellAtLook(app string, otherwise bool) func(string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	up, known := m.up[app]
	return func(service string) bool { return known && slices.Contains(up, service) || !known && otherwise }
}

type absence struct {
	since time.Time
	told  bool
	// known is a machine that is away, and not only a call to it that failed.
	known bool
}

var _ Service = (*Manager)(nil)

func New(o Options) *Manager {
	if o.Shown == nil {
		o.Shown = o.Secrets
	}
	if o.Zone == nil {
		o.Zone = func(context.Context) string { return "" }
	}
	if o.Room == nil {
		o.Room = func(context.Context, string) ServerAppRoom { return ServerAppRoom{} }
	}
	if o.Memory == nil {
		o.Memory = func(context.Context) int64 { return 0 }
	}
	if o.Ready == nil {
		o.Ready = func(context.Context, string) error { return nil }
	}
	if o.Machines == nil {
		o.Machines = func(context.Context) ([]machines.AppMachine, error) { return nil, nil }
	}
	if o.Address == nil {
		o.Address = func(context.Context, string) string { return "" }
	}
	if o.Opens == nil {
		o.Opens = func(ctx context.Context, app string, _ spec.Web) string { return o.Address(ctx, app) }
	}
	if o.Secure == nil {
		o.Secure = func(context.Context) bool { return false }
	}
	if o.Shelf == nil {
		o.Shelf = &shelf.Shelf{}
	}
	if o.Hide == nil {
		o.Hide = func(s string) string { return s }
	}
	if o.Tell == nil {
		o.Tell = func(context.Context, Notice) {}
	}
	tell := o.Tell
	o.Tell = func(ctx context.Context, n Notice) {
		// An arrangement is tried again by itself, and NoticeSignIn tells of one that does not work for good.
		if n.Kind != NoticeJob || n.Job != Arrange {
			tell(ctx, n)
		}
	}
	if o.Decided == nil {
		o.Decided = func(context.Context, string) {}
	}
	if o.Waits == nil {
		o.Waits = func(context.Context, string) bool { return false }
	}
	if o.Empty == nil {
		o.Empty = func(context.Context, string) {}
	}
	listed := sync.OnceValues(func() ([]listedApp, error) {
		taken, refused, err := readList(o.Shelf)
		for _, r := range refused {
			o.Log.Warn("a file of the public list is not offered", "app", r.App)
		}
		return taken, err
	})
	m := &Manager{
		o: o, listed: listed, began: o.Now(), wake: make(chan struct{}, 1), asked: make(chan struct{}, 1), wait: pause, hook: func(Step, string) {},
		working: map[string]bool{}, stops: map[string]context.CancelFunc{}, fetched: map[string]devices.Fetched{}, shared: map[string]int64{},
		heavy: map[string]chan struct{}{}, away: map[string]*absence{}, troubled: map[string]time.Time{}, sizes: map[string]size{}, up: map[string][]string{}, swept: map[string]time.Time{}, returned: map[string]bool{},
		trials: map[string]*trial{}, cleared: map[string]bool{}, openings: map[opening]openingEnd{},
		engines: map[string]*refusal{}, moves: addresses{seen: map[string]string{}, tried: map[string]string{}}, packed: map[packKey]*fromPack{},
		tries: map[string][]time.Time{}, reads: map[string][]time.Time{}, setups: make(chan struct{}, 1), trialled: map[string]bool{}, following: map[string]bool{},
		left:     leftSides{wake: make(chan struct{}, 1), tried: map[string]time.Time{}},
		arranged: map[string]*arrangeTry{},
	}
	m.arranger, m.follow = newArranger(m), m.followArrangements
	return m
}

func pause(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// Run does the jobs and looks after the apps until ctx ends. While the part is off it does neither.
func (m *Manager) Run(ctx context.Context) {
	var wg sync.WaitGroup
	defer wg.Wait()
	wg.Go(func() {
		for {
			next := lookEvery
			if m.look(ctx) {
				next = lookSoon
			}
			m.followAddresses(ctx, false)
			m.follow(ctx)
			t := time.NewTimer(next)
			select {
			case <-ctx.Done():
				t.Stop()
				return
			case <-m.asked:
				t.Stop()
			case <-t.C:
			}
		}
	})
	wg.Go(func() { m.keepClean(ctx) })
	wg.Go(func() { m.keepSetups(ctx) })
	wg.Go(func() {
		for !m.settle(ctx) {
			if err := pause(ctx, settleEvery); err != nil {
				return
			}
		}
	})
	wg.Go(func() {
		for {
			m.browse(ctx)
			if err := pause(ctx, browseEvery); err != nil {
				return
			}
		}
	})
	t := time.NewTicker(lookEvery)
	defer t.Stop()
	for {
		m.begin(ctx, &wg)
		select {
		case <-ctx.Done():
			return
		case <-m.wake:
		case <-t.C:
		}
	}
}

func (m *Manager) CloseStreams() { m.bell.Close() }

func (m *Manager) Events(w http.ResponseWriter, r *http.Request) { m.bell.Serve(w, r, "", bell.Life) }

func (m *Manager) ring() { m.bell.Ring("") }

func (m *Manager) kick() {
	m.ring()
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

func (m *Manager) warn(ctx context.Context, words, app string, err error) {
	if ctx.Err() == nil {
		m.o.Log.Warn(words, "app", app, "err", err)
	}
}

func found[T any](v T, err error) (T, error) {
	if errors.Is(err, sql.ErrNoRows) {
		return v, ErrNotFound
	}
	return v, err
}

// some is nil for a row that is not there.
func some[T any](v T, err error) (*T, error) {
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return nil, nil
	case err != nil:
		return nil, err
	}
	return &v, nil
}

type kept struct {
	db.ServerAppPlan
	plan spec.Plan
}

// opened is nil for a plan that is not there or cannot be read.
func opened(r *db.ServerAppPlan) *kept {
	if r == nil {
		return nil
	}
	p, err := spec.Decode([]byte(r.Plan))
	if err != nil {
		return nil
	}
	return &kept{*r, p}
}

// record is an app with the plan that runs and the newest one, nil where there is none.
type record struct {
	db.ServerApp
	runs, newest *kept
	// unread says that the plan the app has cannot be read. The app can be stopped and removed, and its file sent again.
	unread bool
}

// told is how an app is when its plan may not be readable.
func (r record) told(state State, code string) (State, string) {
	switch {
	case !r.unread || state == Installing:
		return state, code
	case state == Running || state == Starting:
		state = Failing
	}
	return state, CodeUnreadable
}

func (m *Manager) record(ctx context.Context, app db.ServerApp) (record, error) {
	return recordOf(ctx, m.o.Store.Q, app)
}

func recordOf(ctx context.Context, q *db.Queries, app db.ServerApp) (record, error) {
	r := record{ServerApp: app}
	newest, err := some(q.ServerAppPlanNewest(ctx, app.ID))
	if err != nil {
		return r, err
	}
	r.newest = opened(newest)
	switch {
	case app.Plan == "":
		r.unread = newest != nil && r.newest == nil
	case newest != nil && newest.Hash == app.Plan:
		r.runs = r.newest
	default:
		runs, err := some(q.ServerAppPlanGet(ctx, db.ServerAppPlanGetParams{App: app.ID, Hash: app.Plan}))
		if err != nil {
			return r, err
		}
		r.runs = opened(runs)
	}
	r.unread = r.unread || app.Plan != "" && r.runs == nil
	if State(app.State) == Removed && r.runs != nil {
		r.newest = r.runs
	}
	return r, nil
}

func (m *Manager) find(ctx context.Context, app string) (record, error) {
	row, err := found(m.o.Store.Q.ServerAppGet(ctx, app))
	if err != nil {
		return record{}, err
	}
	return m.record(ctx, row)
}

// shown is the plan that says how the app looks.
func (r record) shown() spec.Plan {
	if k := r.shownRow(); k != nil {
		return k.plan
	}
	return spec.Plan{}
}

func (r record) shownRow() *kept {
	if r.runs != nil {
		return r.runs
	}
	return r.newest
}

func (r record) asks() bool {
	return r.newest != nil && r.newest.AskedAt > 0 && r.newest.ApprovedAt == 0 && r.newest.Hash != r.Plan
}

func (m *Manager) isAway(machine string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.shownAway(m.away[machine])
}

// shownAway has a while after a start of the server for the machines to come. The caller holds the lock.
func (m *Manager) shownAway(a *absence) bool {
	now := m.o.Now()
	return a != nil && (now.Sub(a.since) >= awayShown || a.known && now.Sub(m.began) >= awayShown)
}

// now is the state of an app with what is not written down yet: after a start of the server or of the machine nobody
// knows whether its pages answer.
func (m *Manager) now(r record) (state State, disk int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	state, disk = State(r.State), m.sizes[r.ID].own
	if !m.looked {
		select {
		case m.asked <- struct{}{}:
		default:
		}
	}
	if a := m.away[r.Machine]; state == Running && (!m.looked && r.Since < m.began.Unix() || a != nil && !m.shownAway(a)) {
		state = Starting
	}
	return state, disk
}

func (m *Manager) app(ctx context.Context, r record) (ServerApp, error) {
	p := r.shown()
	state, disk := m.now(r)
	out := ServerApp{
		ID: r.ID, Title: r.Title, Icon: p.Icon, IconPath: m.iconPath(ctx, r.ID), Machine: r.Machine, State: state, Code: r.Code, Since: r.Since,
		Page: p.Web != nil, Asks: r.asks(), Disk: disk, Pages: []ServerAppPage{},
		NoAccounts: p.First == spec.FirstNone, AllShared: slices.Contains(sharedOf(p), "."),
	}
	if state != Draft {
		out.Seat = r.Seat
	}
	accounts, err := m.accountsOf(ctx, r)
	if err != nil {
		return out, err
	}
	out.OwnAccounts = accounts.On
	var pack shelf.App
	if r.runs == nil && r.newest != nil {
		out.Title = p.Title
	}
	out.State, out.Code = r.told(out.State, out.Code)
	if out.State == Removed {
		gone, err := m.goneWithData(ctx, r)
		if err != nil {
			return out, err
		}
		switch err := seatAway(ctx, m.o.Store.Q, r.Seat); {
		case gone || m.o.Waits(ctx, r.ID):
			out.Code = CodeNoData
		case errors.Is(err, run.ErrAway):
			out.Code = CodeDiskAway
		case err != nil:
			return out, err
		}
	}
	if out.State != Draft && out.State != Removed && m.isAway(r.Machine) {
		out.Code = CodeAway
	}
	if out.Page && r.runs != nil && out.State != Removed {
		if out.Address = m.o.Address(ctx, r.ID); out.Address != "" {
			out.Opens = out.Address + p.Web.Path
		}
	}
	if k := r.shownRow(); k != nil {
		if from := m.fileOfPack(ctx, r.ID, k.Tree); from != nil {
			out.Checked, pack = from.checked, from.pack.App
		}
	}
	if out.Newer, err = m.newer(ctx, r); err != nil {
		return out, err
	}
	last, err := m.lastJob(ctx, r.ID)
	if err != nil {
		return out, err
	}
	if last != nil {
		j := m.job(*last)
		out.Job = &j
		if slices.Contains([]State{Running, Starting, Failing}, out.State) && Still(*last) {
			if out.State = Updating; out.Code != CodeAway {
				out.Code = ""
			}
		}
	}
	if out.Code == CodeDiskAway {
		if out.Code, err = m.diskCode(ctx, r.Seat); err != nil {
			return out, err
		}
	}
	up := func(string) bool { return false }
	if (out.State == Running || out.State == Failing) && out.Code != CodeAway {
		up = m.wellAtLook(r.ID, out.State == Running && out.Code == "")
	}
	out.Pages = pagesOf(r.ID, p, pack, up)
	return out, nil
}

// lastJob is what the owner sees of the jobs of an app. An arrangement that went well is no news.
func (m *Manager) lastJob(ctx context.Context, app string) (*db.ServerJob, error) {
	last, err := some(m.o.Store.Q.ServerJobLast(ctx, thingPrefix+app))
	if err != nil || last == nil || last.Kind != string(Arrange) || last.Status != string(JobDone) {
		return last, err
	}
	all, err := m.o.Store.Q.ServerJobsOf(ctx, thingPrefix+app)
	for _, j := range all {
		if j.Kind != string(Arrange) {
			return &j, err
		}
	}
	return nil, err
}

func (m *Manager) List(ctx context.Context) ([]ServerApp, error) {
	rows, err := m.o.Store.Q.ServerAppList(ctx)
	if err != nil {
		return nil, err
	}
	names, seats := m.names(ctx, rows...), m.seatNames(ctx, rows...)
	out := []ServerApp{}
	for _, row := range rows {
		r, err := m.record(ctx, row)
		if err != nil {
			return nil, err
		}
		a, err := m.app(ctx, r)
		if err != nil {
			return nil, err
		}
		a.Server, a.SeatName = names[row.Machine], seats[a.Seat]
		if a.State == Running && a.Opens != "" && row.CardSeenAt == 0 {
			card, err := m.cardOfRunning(ctx, r)
			if err != nil {
				m.warn(ctx, "a file of a server app was not read", row.ID, err)
			}
			a.First = card != nil
		}
		out = append(out, a)
	}
	return out, nil
}

// names are the owner's words for the machines by their key, none while every app is on that of the server.
func (m *Manager) names(ctx context.Context, rows ...db.ServerApp) map[string]string {
	out := map[string]string{}
	if !slices.ContainsFunc(rows, func(r db.ServerApp) bool { return r.Machine != "" }) {
		return out
	}
	for _, x := range m.machines(ctx) {
		out[key(x)] = x.Name
	}
	return out
}

func (m *Manager) Get(ctx context.Context, app string) (ServerAppDetail, error) {
	r, err := m.find(ctx, app)
	if err != nil {
		return ServerAppDetail{}, err
	}
	a, err := m.app(ctx, r)
	if err != nil {
		return ServerAppDetail{}, err
	}
	a.Server, a.SeatName = m.names(ctx, r.ServerApp)[r.Machine], m.seatNames(ctx, r.ServerApp)[a.Seat]
	p := r.shown()
	out := ServerAppDetail{ServerApp: a, Created: r.CreatedAt, Plan: r.Plan, Services: m.services(ctx, r), Web: p.Web, Places: []ServerAppPlace{}, Shared: sharedOf(p), Include: []ServerAppInclude{}, Steps: []string{}, StepsSeen: r.StepsSeenAt > 0, Know: []string{}, GoesWith: []ServerAppGoesWith{}}
	if err := m.packSays(ctx, r, &out); err != nil {
		return ServerAppDetail{}, err
	}
	m.mu.Lock()
	out.SharedDisk = m.sizes[app].shared
	m.mu.Unlock()
	if out.Back, err = m.backOf(ctx, app); err != nil {
		return ServerAppDetail{}, err
	}
	if out.Back != nil {
		out.Back.Switches = m.switchesOf(ctx, r, ServerAppCopy{Plan: out.Back.plan})
	}
	if p.Admin != nil {
		out.Login = p.Admin.Login
	}
	asked := p
	if r.newest != nil {
		asked = r.newest.plan
	}
	if out.Secrets, err = m.secretsOf(ctx, app, asked); err != nil {
		return ServerAppDetail{}, err
	}
	tree := ""
	if a.State == Removed && r.newest != nil {
		tree = r.newest.Tree
	}
	if out.Files, err = m.o.Files.Get(ctx, app, tree); err != nil && !errors.Is(err, ErrNotFound) {
		return ServerAppDetail{}, err
	}
	if r.runs == nil {
		out.Card = cardOf(p, out.Files, r.ServerApp)
	} else if out.Card, err = m.cardOfRunning(ctx, r); err != nil {
		return ServerAppDetail{}, err
	}
	out.First = out.Card != nil && out.Card.Seen == 0
	out.Buckets = m.bucketsOf(ctx, app, p)
	if out.OneSignIn, err = m.arranger.state(ctx, app); err != nil {
		return ServerAppDetail{}, err
	}
	out.Known = knownFor(knownOf(r.ServerApp, p))
	out.QR = qrOf(out.Opens)
	if r.newest != nil && (r.newest.Hash != r.Plan || a.State == Removed) {
		d := describe(r, r.newest.plan, r.newest.ServerAppPlan, out.Secrets)
		out.Draft = &d
		if out.Places, err = m.places(ctx, r, r.newest.plan); err != nil {
			return ServerAppDetail{}, err
		}
		if out.Seats, err = m.seats(ctx, r); err != nil {
			return ServerAppDetail{}, err
		}
	}
	return out, nil
}

// packSays fills in what the page of an app has from its parts and its pack.
func (m *Manager) packSays(ctx context.Context, r record, d *ServerAppDetail) error {
	k := r.shownRow()
	if k == nil {
		return nil
	}
	var pack shelf.App
	if from := m.fileOfPack(ctx, r.ID, k.Tree); from != nil {
		pack = from.pack.App
		d.Steps, d.Know = append(d.Steps, pack.Steps...), append(d.Know, pack.Know...)
	}
	d.Pages = pagesOf(r.ID, k.plan, pack, wellIn(d.Services))
	if len(k.plan.Parts) > 0 {
		f, err := m.o.Files.Get(ctx, r.ID, k.Tree)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
		d.Include = includes(k.plan, m.whole(ctx, r.ID, f), f, pack, r.runs != nil)
	}
	var err error
	d.GoesWith, err = m.goesWith(ctx, pack)
	return err
}

// PageOf is what somebody who opens the page of an app has to know. It asks no machine.
type PageOf struct {
	App  ServerApp
	Web  *spec.Web
	Away bool
}

// Page answers the page of the plan that runs, without one when the app has none.
func (m *Manager) Page(ctx context.Context, app string) (PageOf, error) {
	r, err := m.find(ctx, app)
	if err != nil {
		return PageOf{}, err
	}
	if r.runs == nil || State(r.State) == Removed {
		return PageOf{}, ErrNotFound
	}
	a, err := m.app(ctx, r)
	web := r.runs.plan.Web
	if knownOf(r.ServerApp, r.runs.plan) != nil {
		web = BehindDoor(web)
	}
	return PageOf{App: a, Web: web, Away: m.isAway(r.Machine)}, err
}

func (m *Manager) services(ctx context.Context, r record) []ServerAppService {
	p, out := r.shown(), []ServerAppService{}
	state := State(r.State)
	st, err := m.stateOf(ctx, r.Machine, r.ID)
	for _, s := range p.Services {
		x := ServerAppService{Name: s.Name, Image: s.Image.String(), State: "stopped", Memory: s.Limits.Memory, MemoryFrom: s.Limits.MemoryFrom}
		if err != nil && state != Draft && state != Removed {
			x.State = "unknown"
		}
		if st != nil {
			for _, now := range st.Services {
				if now.Service == s.Name {
					x.State, x.Exit, x.OutOfMemory = now.State, now.Exit, now.Memory
					if !now.Since.IsZero() {
						x.Since = now.Since.Unix()
					}
				}
			}
		}
		out = append(out, x)
	}
	return out
}

func (m *Manager) Job(ctx context.Context, id string) (ServerJob, error) {
	j, err := found(m.o.Store.Q.ServerJobGet(ctx, id))
	if err == nil && !strings.HasPrefix(j.Thing, thingPrefix) {
		err = ErrNotFound
	}
	if err != nil {
		return ServerJob{}, err
	}
	return m.job(j), nil
}

func (m *Manager) job(j db.ServerJob) ServerJob {
	d := decodeJob(j.Data)
	out := ServerJob{
		ID: j.ID, App: strings.TrimPrefix(j.Thing, thingPrefix), Kind: JobKind(j.Kind), Step: Step(j.Step), Steps: Steps[JobKind(j.Kind)],
		Status: JobStatus(j.Status), Code: j.Code, Missing: d.Missing, Stopping: j.Stopping == 1, By: j.Actor, Started: j.StartedAt, Ended: j.EndedAt,
	}
	if out.Steps == nil {
		out.Steps = []Step{}
	}
	if out.Status == JobRunning {
		out.Code, out.WaitsSince = d.Waits, d.WaitsSince
		if out.Code == "" {
			out.Code = d.Back
		}
		m.mu.Lock()
		f := m.fetched[j.ID]
		m.mu.Unlock()
		out.Bytes, out.Total = f.Bytes, f.Total
	}
	if out.Status != JobRunning {
		out.Bytes, out.Total = d.Bytes, d.Total
	}
	if d.Move != nil {
		out.From, out.To = &d.Move.From.Machine, &d.Move.To.Machine
	}
	return out
}

func newJobID() string { return ids.New("sjob_") }

func newCopyID() string { return ids.New("bk_") }
