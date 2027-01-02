package app

import (
	"context"
	"crypto/x509"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/popcan-app/popcan/internal/admin"
	"github.com/popcan-app/popcan/internal/apppolicy"
	"github.com/popcan-app/popcan/internal/backup"
	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/holes"

	"github.com/popcan-app/popcan/internal/agenttools/fetch"
	"github.com/popcan-app/popcan/internal/agreements"
	"github.com/popcan-app/popcan/internal/aliases"
	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/api/filesapi"
	"github.com/popcan-app/popcan/internal/api/session"
	"github.com/popcan-app/popcan/internal/api/settingsapi"
	"github.com/popcan-app/popcan/internal/apphistory"
	"github.com/popcan-app/popcan/internal/appinstall"
	"github.com/popcan-app/popcan/internal/appposts/desk"
	"github.com/popcan-app/popcan/internal/apps"
	"github.com/popcan-app/popcan/internal/appstore"
	"github.com/popcan-app/popcan/internal/appupdates"
	"github.com/popcan-app/popcan/internal/assets"
	"github.com/popcan-app/popcan/internal/audit"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/browsersessions"
	"github.com/popcan-app/popcan/internal/capacity"
	"github.com/popcan-app/popcan/internal/catalogue/play"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/disks"
	"github.com/popcan-app/popcan/internal/fixes"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/gitssh"
	"github.com/popcan-app/popcan/internal/googleaccounts"
	"github.com/popcan-app/popcan/internal/hooks"
	"github.com/popcan-app/popcan/internal/housekeeping"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/mcpclient"
	"github.com/popcan-app/popcan/internal/netapply"
	"github.com/popcan-app/popcan/internal/network"
	"github.com/popcan-app/popcan/internal/notify"
	"github.com/popcan-app/popcan/internal/opened"
	"github.com/popcan-app/popcan/internal/osupdates"
	"github.com/popcan-app/popcan/internal/packs"
	packsources "github.com/popcan-app/popcan/internal/packs/sources"
	"github.com/popcan-app/popcan/internal/permpolicy"
	"github.com/popcan-app/popcan/internal/publish"
	"github.com/popcan-app/popcan/internal/push"
	"github.com/popcan-app/popcan/internal/reach"
	"github.com/popcan-app/popcan/internal/savedfiles"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/serverlog"
	"github.com/popcan-app/popcan/internal/settings"
	"github.com/popcan-app/popcan/internal/shell"
	"github.com/popcan-app/popcan/internal/signals"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/slots"
	"github.com/popcan-app/popcan/internal/speech"
	"github.com/popcan-app/popcan/internal/speech/local"
	"github.com/popcan-app/popcan/internal/stats"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/telephony"
	"github.com/popcan-app/popcan/internal/trace"
	"github.com/popcan-app/popcan/internal/tunnel"
	"github.com/popcan-app/popcan/internal/upkeep"
	"github.com/popcan-app/popcan/internal/webui"
	"github.com/popcan-app/popcan/internal/work"
)

type App struct {
	Config   config.Config
	Store    *store.Store
	Auth     *auth.Service
	Settings *settings.Store
	API      *api.Server
	Log      *slog.Logger
	Shell    *shell.Registry
	Network  *network.Service
	Surfaces Surfaces
	Agents   Agents
	Fleet    *fleet.Manager
	Files    *filesapi.Handler
	Saved    *savedfiles.Store
	newFiles chan struct{}
	Slots    *slots.Manager
	// frozenRead says that the apps the phone had frozen when the server started are known.
	frozenRead atomic.Bool
	Opened     *opened.Service
	openedNow  func() time.Time
	// chainsKnown says that whoever knows what an automation still waits for is there. Until then none is over.
	chainsKnown atomic.Bool
	// pile are the apps that were frozen at the start, until they are looked through.
	pile     []string
	pileMu   sync.Mutex
	tidyApps chan struct{}
	drives   drives
	starts   appStarts
	Works    *work.Service
	// Sessions are the separate sessions of the phone's browser.
	Sessions *browsersessions.Service
	Traces   *trace.Store
	// Stats counts what goes to popcan.app. It is nil when its file cannot be used; then nothing is counted.
	Stats   *stats.Service
	Signals *signals.Service
	Holes   *holes.Service
	// holesFrom points the check at the database of a test.
	holesFrom holes.Options
	Apps      *apppolicy.Service
	// Agreements is the owner's word about the services in the phone's image, Services keeps the phone to it.
	Agreements     *agreements.Service
	Services       *agreements.Keeper
	GoogleAccounts *googleaccounts.Service
	Play           *play.Source
	PlayUpdates    *play.Updates
	AppStore       *appstore.Service
	// Workspaces, Installs and History are the Apps section.
	Workspaces *apps.Service
	Installs   *appinstall.Service
	History    *apphistory.Service

	GitAccess *gitssh.Access

	Audit        *audit.Log
	fakePhone    *fake.Provider
	images       imageKeeper
	find         func(ctx context.Context, ref string) (string, error)
	own          devices.OwnReader
	browserAsks  atomic.Int32
	coolDown     func(ctx context.Context, id string, more func() bool) (string, error)
	Notify       *notify.Router
	Push         *push.Service
	pushClient   *http.Client
	Housekeeping *housekeeping.Service
	// Upkeep is service time: the owner's window for heavy work.
	Upkeep *upkeep.Service
	// System is the updates of Alpine on the machines, systemFile what root says of this one in tests.
	System     *osupdates.Service
	systemFile string
	Disks      *disks.Service
	// disksKnow is set once the disks can ask for the machines.
	disksKnow atomic.Bool
	// diskFiles reads what root says of the disks, in tests from elsewhere.
	diskFiles func(path string) ([]byte, error)
	// Capacity is how many jobs run at once.
	Capacity *capacity.Service

	appUpdates        *appupdates.Service
	assets            *assets.Service
	refreshBlocklists func(ctx context.Context) (int, error)
	// Zero means the usual time; tests wait less.
	upkeepPoll time.Duration
	netScan    time.Duration
	storePoll  time.Duration
	settle     settleTimes

	backupEngine engine.Engine
	serverSide   serverSide
	posts        *desk.Desk
	packSources  *packsources.Service
	packs        atomic.Pointer[packs.Service]
	sharer       atomic.Pointer[packs.Sharer]
	packHost     *x509.CertPool
	language     knownLanguage
	objects      objectsSide
	stopArrival  func(context.Context) error
	machines     machineSide

	a11y *a11ySync

	zoneMu sync.Mutex

	watchNotifications func(context.Context, fleet.Device)
	hooks              *hooks.Hub
	gate               hookGate
	presence           atomic.Pointer[presence]
	alerts             *alerts
	speech             *speech.Service
	localSpeech        *local.Manager
	declared           atomic.Pointer[inForce]
	declaredMu         sync.Mutex
	netApply           atomic.Pointer[netapply.Applier]
	phoneOf            atomic.Pointer[fleet.Manager]
	perms              *permpolicy.Applier
	otherProfiles      chan struct{}
	copiesTold         atomic.Bool
	closers            []func() error
	fixes              *fixes.Service
	reach              *reach.Service
	tunnel             *tunnel.Service
	aliases            *aliases.Service
	// addresses makes finding an address for a site and saving a new one a single step.
	addresses sync.Mutex
	published *publish.Service

	// telephony are providers that take the place of the built-in ones of their kind.
	telephony []telephony.Provider
	scripts   scripthost.Engine
	// skillFetch replaces the network of skills and pages in tests.
	skillFetch      func(ctx context.Context, req fetch.Request) (fetch.Response, error)
	scriptContainer bool
	scriptZone      string
	restored        bool
	madeAt          int64
	// moved says that the database came from a backup of another server.
	moved bool
	watch statsWatch
	// batches takes what is sent in tests, nil for popcan.app.
	batches      stats.Link
	stop         context.CancelFunc
	serverLog    *serverlog.Log
	halfway      stopped
	noteOnce     sync.Once
	earlier      earlier
	here         pagesHere
	sweepScripts func(context.Context) error
	// skillsRead closes once every skill is read. It is nil without an engine.
	skillsRead <-chan struct{}
	// skillsAnew has one value after the workspace began anew.
	skillsAnew chan struct{}
}

func Build(ctx context.Context, cfg config.Config, dbPath string, log *slog.Logger, opts ...Option) (*App, error) {
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		return nil, err
	}
	if err := errors.Join(backup.KeepPhone(ctx, st, cfg.DataDir), backup.KeepApps(ctx, st, cfg.DataDir, func(before, now string) {
		if err := skills.KeepServerFiles(before, now, time.Now); err != nil {
			log.Warn("the files of the server apps are those of the backup", "err", err)
		}
	})); err != nil {
		_ = st.Close()
		return nil, err
	}
	now := time.Now
	a := &App{Config: cfg, Store: st, Log: log, hooks: hooks.NewHub(time.Now), otherProfiles: make(chan struct{}, 1), newFiles: make(chan struct{}, 1), tidyApps: make(chan struct{}, 1), openedNow: now}
	for _, o := range opts {
		o(a)
	}
	a.closers = append(a.closers, st.Close)
	a.halfway = a.readStopped(ctx)
	noteVersion(ctx, st.Q, now(), partServer, Version)
	a.Auth = auth.New(st.Q, now)
	a.Settings = settings.New(st.Q, now, settings.Builtin)
	a.API = api.New(a.Auth)
	a.API.SetLogger(log)
	a.wireRelease(ctx)
	a.Auth.OnEnd(func(ctx context.Context) {
		a.API.Recheck(ctx)
		if d := a.theDoor(); d != nil {
			d.Recheck()
		}
		if a.Push != nil {
			a.Push.SignedOut(context.WithoutCancel(ctx))
		}
		a.endAsks(context.WithoutCancel(ctx))
	})
	a.background(ctx, func(ctx context.Context) { a.API.Watch(ctx, sessionLook) })
	session.Register(a.API, a.Auth, a.setUpAt, a.serverFit, a.membersComeIn)
	settingsapi.Register(a.API, a.Settings, a.recentOwner)
	a.wireStats(ctx, dbPath)
	a.wireEarlier(ctx)
	a.wireReach()
	a.Shell = shell.New(cfg.DataDir, Version, func(ctx context.Context) string { return a.Settings.Get(ctx, "server.name") })
	shell.Register(a.API, a.Shell)
	if err := a.wireNetwork(ctx); err != nil {
		_ = a.Close()
		return nil, err
	}
	a.makeDisks()
	if err := a.wire(ctx); err != nil {
		_ = a.Close()
		return nil, err
	}
	a.wireAliases()
	if err := a.wireTunnel(ctx); err != nil {
		_ = a.Close()
		return nil, err
	}
	if a.serverLog != nil {
		a.serverLog.SetHide(a.hideText)
	}
	serverlog.Register(a.API, a.serverLog)
	a.wireServerSide(ctx)
	a.wireAppPosts(ctx)
	a.wirePacks()
	a.startServerApps(ctx, a.serverSide.manager)
	a.wireNetApply(ctx)
	a.startMachines(ctx)
	if a.restored {
		a.background(ctx, a.tellRestored)
	}
	a.wireDisks(ctx)
	a.wireSystem(ctx)
	a.startUpkeep(ctx)
	if err := a.Surfaces.Admin.FinishReset(ctx); err != nil {
		log.Error("a reset that was cut off is tried again at the next start", "err", err)
	}
	return a, nil
}

// sessionLook is how often open connections are checked for a session or token that ran out.
const sessionLook = 30 * time.Second

func (a *App) recentOwner(ctx context.Context) error {
	return api.RecentOwner(ctx, a.Auth, time.Duration(a.Settings.Int(ctx, "stash.revealMinutes"))*time.Minute, time.Now())
}

func (a *App) Close() error {
	var errs []error
	for _, c := range slices.Backward(a.closers) {
		errs = append(errs, c())
	}
	return errors.Join(errs...)
}

func (a *App) Handler() http.Handler {
	ui := webui.Handler(a.appSources)
	guard := api.Guard{Own: a.ownName, Pages: a.pagesName, Machine: machinePath}
	return a.tunnel.HTTPS(a.byAddress(a.reach.Door(reach.Panel, a.API.Guard(guard, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, assets.Path) || r.URL.Path == mcpclient.DocumentPath || r.URL.Path == "/mcp" || strings.HasPrefix(r.URL.Path, "/mcp/") {
			a.API.Mux.ServeHTTP(w, r)
			return
		}
		if r.URL.Path == wire.LinkPath {
			a.machines.service.ServeLink(w, r)
			return
		}
		if r.URL.Path == wire.RemovedPath {
			a.machines.service.ServeRemoved(w, r)
			return
		}
		if r.URL.Path == wire.NewerPath {
			a.machines.service.ServeNewer(w, r)
			return
		}
		ui.ServeHTTP(w, r)
	})))))
}

func (a *App) EnsureSetupLink(ctx context.Context, out io.Writer) error {
	st, err := a.Auth.State(ctx)
	if err != nil || st.HasOwner {
		return err
	}
	// A backup the next owner brings would be erased with the rest at the start after this one.
	if left, err := admin.ResetUnfinished(ctx, a.Store.Q, a.Config.DataDir); err != nil {
		return err
	} else if left {
		return errEraseLeft
	}
	return a.PrintLink(ctx, out, auth.PurposeSetup)
}

const (
	// requestsFinish is how long open requests go on after the server stopped to take new ones, and requestsEnd how long
	// it waits for them at all. Work that goes on without the page that asked is stored and taken up by the next server.
	requestsFinish = time.Second
	requestsEnd    = 3 * time.Second
)

func (a *App) Serve(ctx context.Context) error {
	requests, endRequests := context.WithCancel(context.Background())
	defer endRequests()
	srv := &http.Server{Addr: a.Config.Listen, Handler: a.Handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 120 * time.Second, BaseContext: func(net.Listener) context.Context { return requests }}
	srv.RegisterOnShutdown(a.Agents.Widgets.CloseStreams)
	srv.RegisterOnShutdown(a.Surfaces.Wallet.CloseStreams)
	srv.RegisterOnShutdown(a.Agents.CloseStreams)
	srv.RegisterOnShutdown(a.Agents.Agent.CloseStreams)
	srv.RegisterOnShutdown(a.Workspaces.CloseStreams)
	srv.RegisterOnShutdown(a.serverSide.closeStreams)
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", a.Config.Listen)
	if err != nil {
		return err
	}
	a.Log.Info("listening", "addr", ln.Addr().String())
	if err := a.Surfaces.Own.EnsureKey(ctx); err != nil {
		a.Log.Error("the backup key could not be made", "err", err)
	}
	a.background(ctx, func(ctx context.Context) { a.Surfaces.Own.Run(ctx, time.Minute) })
	a.background(ctx, a.tidyStash)
	a.keepCold(ctx)
	a.background(ctx, a.servePages)
	a.serveServerSide(ctx)
	a.servePacks(ctx)
	a.background(ctx, a.tunnel.Run)
	a.background(ctx, a.tunnel.RunNames)
	a.background(ctx, func(ctx context.Context) { a.Surfaces.Link.Run(ctx, 6*time.Hour) })
	a.background(ctx, a.Surfaces.Tickets.Run)
	a.background(ctx, a.runStats)
	a.background(ctx, a.Holes.Run)
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	select {
	case <-ctx.Done():
		a.noteStopped()
		sctx, cancel := context.WithTimeout(context.Background(), requestsEnd)
		defer cancel()
		defer time.AfterFunc(requestsFinish, endRequests).Stop()
		err := srv.Shutdown(sctx)
		if errors.Is(err, context.DeadlineExceeded) {
			a.Log.Info("requests that did not end were cut off")
			return srv.Close()
		}
		return err
	case err := <-errc:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

func EnsureDataDir(cfg config.Config) error {
	return os.MkdirAll(cfg.DataDir, 0o700)
}
