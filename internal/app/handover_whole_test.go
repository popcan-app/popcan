package app

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/apptest"
	"github.com/popcan-app/popcan/internal/machines/handover"
	"github.com/popcan-app/popcan/internal/machines/helper"
	"github.com/popcan-app/popcan/internal/machines/link"
	"github.com/popcan-app/popcan/internal/machines/machinetest"
	"github.com/popcan-app/popcan/internal/machines/role"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/runtest"
	"github.com/popcan-app/popcan/internal/serverapps/serverappstest"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/storetest"
)

// wholeServer is a container with Popcan on a machine of its own, which begins anew when it ends.
type wholeServer struct {
	meets  time.Duration
	t      *testing.T
	cfg    config.Config
	client *http.Client
	udp    netip.AddrPort
	phone  *fake.Provider
	apps   *apptest.Fake
	app    atomic.Pointer[App]
	// asked is held while the test asks app, which the server that listens would wait for before it ends.
	asked sync.RWMutex
	// at is where others find this server when it says so itself.
	at string
	// restored says that its first start is that after a restore.
	restored atomic.Bool
}

// lasting is a phone that goes on when the server ends.
type lasting struct{ *fake.Provider }

func (lasting) Close() error { return nil }

// appsBeside are the server apps of this machine, made up, and those of the others through the tunnel.
type appsBeside struct {
	*appsEngine
	here *apptest.Fake
}

func (e appsBeside) Apps(ctx context.Context, machine string) (run.Runtime, error) {
	if machine == "" {
		return e.here, nil
	}
	return e.appsEngine.Apps(ctx, machine)
}

func (e appsBeside) roomAt(ctx context.Context, machine string) serverapps.ServerAppRoom {
	if machine == "" {
		return serverapps.ServerAppRoom{Memory: e.here.Memory, Disk: e.here.Disk}
	}
	return e.room(ctx, machine)
}

func (s *wholeServer) phoneRuns() bool {
	d, err := s.phone.Get(s.t.Context(), fleet.PhoneID)
	return err == nil && d.State == devices.Running
}

func (s *wholeServer) appRuns(app string) bool {
	all, err := s.apps.State(s.t.Context())
	return err == nil && slices.ContainsFunc(all, func(a run.AppState) bool { return a.App == app && a.State == run.Healthy })
}

func (s *wholeServer) digest(context.Context) (string, error) {
	return "sha256:" + strings.Repeat("0a", 32), nil
}

func (s *wholeServer) facts(context.Context) wire.Facts {
	return wire.Facts{Protocol: wire.Protocol, Version: Version, Arch: runtime.GOARCH, CPUs: 4, Binder: "binder", Memory: 8 << 30, MemoryFree: 4 << 30, Disk: 100 << 30, DiskFree: 50 << 30}
}

func (s *wholeServer) open() helper.Open {
	return helper.Through(link.HelperOptions{HTTP: s.client, Bind: machinetest.NewNet(1).Bind(s.udp)})
}

func (s *wholeServer) help(ctx context.Context) error {
	return helper.Run(ctx, helper.Options{
		Dir: machineDir(s.cfg), Wishes: wishesDir(s.cfg), Phone: devices.Fill(s.phone), Apps: s.apps, Open: s.open(), Facts: s.facts, HTTP: s.client,
		Main: &handover.Successor{Data: s.cfg.DataDir, Dir: machineDir(s.cfg), Wishes: wishesDir(s.cfg), Digest: s.digest, Server: true, Look: looks, Addresses: func() wire.Addresses {
			return wire.Addresses{Panel: "http://" + s.cfg.Listen, UDP: []string{}}
		}},
		Heard: func(t wire.Term) error { return handover.Heard(machineDir(s.cfg), t, time.Now()) },
	})
}

func (s *wholeServer) run(ctx context.Context) {
	for ctx.Err() == nil {
		x := &aside{
			cfg: s.cfg, log: store.NopLogger(), old: &handover.Old{Data: s.cfg.DataDir, Dir: machineDir(s.cfg)}, look: 20 * time.Millisecond, rest: 50 * time.Millisecond, help: s.help, still: func(ctx context.Context) error { return phoneOff(ctx, s.phone) },
			meet: func(ctx context.Context) error {
				return meets(ctx, s.cfg, store.NopLogger(), cmp.Or(s.meets, time.Minute))
			},
		}
		if aside, err := x.run(ctx); err != nil {
			s.t.Error(err)
			return
		} else if aside {
			continue
		}
		s.serve(ctx)
	}
}

func (s *wholeServer) serve(ctx context.Context) {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	a, err := Build(ctx, s.cfg, s.cfg.DatabasePath(), store.NopLogger(), WithStop(stop), func(a *App) {
		a.machines.digest, a.machines.home, a.machines.client = s.digest, s.at, s.client
		a.machines.around = func(*fake.Provider) devices.Provider { return lasting{s.phone} }
		e := appsBeside{newAppsEngine(a), s.apps}
		a.serverSide.ground = &serverAppGround{runtimes: e, digests: &serverappstest.Digests{}, room: e.roomAt, dialer: e}
		if s.restored.Swap(false) {
			WithRestored(time.Now().Unix())(a)
		}
	})
	if err != nil {
		if ctx.Err() == nil {
			s.t.Error(err)
		}
		return
	}
	defer func() {
		s.asked.Lock()
		defer s.asked.Unlock()
		_ = a.Close()
	}()
	l, err := (&net.ListenConfig{}).Listen(ctx, "tcp", s.cfg.Listen)
	for try := 0; errors.Is(err, syscall.EADDRINUSE) && try < 100 && ctx.Err() == nil; try++ {
		time.Sleep(200 * time.Millisecond)
		l, err = (&net.ListenConfig{}).Listen(ctx, "tcp", s.cfg.Listen)
	}
	if err != nil {
		s.t.Error(err)
		return
	}
	srv := &http.Server{Handler: a.Handler(), ReadHeaderTimeout: time.Minute}
	served := make(chan struct{})
	go func() {
		defer close(served)
		_ = srv.Serve(l)
	}()
	s.app.Store(a)
	<-ctx.Done()
	s.app.Store(nil)
	_ = srv.Close()
	<-served
}

// wholeNet has every server of this test at its made-up address too.
func wholeNet() *http.Client {
	return &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, network, to string) (net.Conn, error) {
		_, port, err := net.SplitHostPort(to)
		if err != nil {
			return nil, err
		}
		return (&net.Dialer{}).DialContext(ctx, network, net.JoinHostPort("127.0.0.1", port))
	}}}
}

func (s *wholeServer) state() role.State {
	r, _ := role.Read(machineDir(s.cfg))
	return r.State
}

// wholes are the servers of a test on one made-up network, and the owner of the Popcan that all of them get.
type wholes struct {
	t     *testing.T
	ctx   context.Context
	stop  context.CancelFunc
	all   sync.WaitGroup
	owner string
	each  []*wholeServer
}

func (w *wholes) end() {
	w.stop()
	w.all.Wait()
}

// keptPort is below the ports a system gives away by itself, so nobody gets it while its server begins anew. The socket
// over UDP tells other tests that it is taken before its server listens.
func keptPort(t *testing.T) string {
	t.Helper()
	for range 200 {
		at := fmt.Sprintf("127.0.0.1:%d", 15000+rand.IntN(17000))
		mark, err := (&net.ListenConfig{}).ListenPacket(t.Context(), "udp", at)
		if err != nil {
			continue
		}
		l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", at)
		if err != nil {
			_ = mark.Close()
			continue
		}
		_ = l.Close()
		t.Cleanup(func() { _ = mark.Close() })
		return at
	}
	t.Fatal("no port is free")
	return ""
}

func (w *wholes) server() *wholeServer {
	w.t.Helper()
	udp := netip.AddrPortFrom(netip.AddrFrom4([4]byte{198, 51, 100, byte(len(w.each) + 1)}), 20001)
	s := &wholeServer{t: w.t, cfg: config.Config{DataDir: w.t.TempDir(), Listen: keptPort(w.t)}, client: wholeNet(), udp: udp, phone: fake.New(nil), apps: &apptest.Fake{Fake: runtest.NewFake(time.Now), Memory: 6 << 30, Disk: 50 << 30}}
	w.t.Cleanup(func() { _ = s.phone.Close() })
	w.each = append(w.each, s)
	return s
}

func (w *wholes) begin(work func(context.Context)) (end func()) {
	at, stop := context.WithCancel(w.ctx)
	over := make(chan struct{})
	w.all.Go(func() { defer close(over); work(at) })
	return func() { stop(); <-over }
}

func (w *wholes) until(what string, ok func() bool) {
	w.t.Helper()
	for end := time.Now().Add(3 * time.Minute); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if ok() {
			return
		}
	}
	states := make([]role.State, len(w.each))
	for i, s := range w.each {
		states[i] = s.state()
	}
	w.t.Fatalf("never: %s; the servers are %q", what, states)
}

func (w *wholes) ask(s *wholeServer, method, path string, in, out any) int {
	w.t.Helper()
	b, err := json.Marshal(in)
	if err != nil {
		w.t.Fatal(err)
	}
	s.asked.RLock()
	defer s.asked.RUnlock()
	a := s.app.Load()
	if a == nil {
		return 0
	}
	r := httptest.NewRequest(method, "http://"+s.cfg.Listen+"/api/v1"+path, strings.NewReader(string(b)))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set(api.CSRFHeader, "1")
	r.AddCookie(&http.Cookie{Name: api.SessionCookie, Value: w.owner})
	got := httptest.NewRecorder()
	a.Handler().ServeHTTP(got, r)
	if got.Code >= http.StatusBadRequest {
		w.t.Logf("%s %s: %d %s", method, path, got.Code, got.Body)
	} else if out != nil {
		if err := json.Unmarshal(got.Body.Bytes(), out); err != nil {
			w.t.Fatal(err)
		}
	}
	return got.Code
}

func (w *wholes) joins(home, s *wholeServer) string {
	w.t.Helper()
	var code machines.NewCode
	if got := w.ask(home, http.MethodPost, "/machine-codes", nil, &code); got != http.StatusOK && got != http.StatusCreated {
		w.t.Fatal(got)
	}
	word := strings.Fields(code.Command)
	got, err := helper.Join(w.ctx, helper.Joining{Dir: machineDir(s.cfg), Wishes: wishesDir(s.cfg), Open: s.open(), Facts: s.facts, HTTP: s.client, Phone: devices.Fill(s.phone)}, word[1], word[2])
	if err != nil {
		w.t.Fatal(err)
	}
	return got.Machine
}

// helpsFirst has the container of a helper until Popcan comes to it.
func (w *wholes) helpsFirst(s *wholeServer) func(context.Context) {
	return func(ctx context.Context) {
		helps, turned := context.WithCancel(ctx)
		defer turned()
		w.all.Go(func() {
			for helps.Err() == nil && s.state() == role.Main {
				time.Sleep(20 * time.Millisecond)
			}
			turned()
		})
		_ = s.help(helps)
		s.run(ctx)
	}
}

// newWholes has the main server with an owner, which is not on yet.
func newWholes(t *testing.T) (*wholes, *wholeServer) {
	t.Helper()
	ctx, stop := context.WithCancel(t.Context())
	w := &wholes{t: t, ctx: ctx, stop: stop}
	home := w.server()
	db := storetest.In(t, home.cfg.DataDir)
	if db != home.cfg.DatabasePath() {
		if err := os.Rename(db, home.cfg.DatabasePath()); err != nil {
			t.Fatal(err)
		}
	}
	a, err := Build(ctx, home.cfg, home.cfg.DatabasePath(), store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	for k, v := range map[string]string{"devices.provider": "fake", machines.Setting: "true", serverapps.Setting: "true", "server.origin": "http://" + home.cfg.Listen, "server.name": "Home"} {
		if err := a.Settings.Set(ctx, k, v); err != nil {
			t.Fatal(k, err)
		}
	}
	w.owner = apitest.SetUp(t, a.Store)
	return w, home
}

// TestPopcanMovesThereAndBackAndIsTakenOver has a phone and an app at home and an app on a third machine. Popcan moves to
// the attic and back, then home is lost and a server from its backup takes over, and at last home comes back.
func TestPopcanMovesThereAndBackAndIsTakenOver(t *testing.T) {
	t.Parallel()
	w, home := newWholes(t)
	defer w.end()
	attic, shed, cellar := w.server(), w.server(), w.server()
	// On a busy machine home would begin alone before the others had time to tell it of the new server.
	home.meets = 5 * time.Minute
	ctx, begin, until, ask := w.ctx, w.begin, w.until, w.ask
	if err := os.WriteFile(filepath.Join(home.cfg.DataDir, "a-note"), []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	homeEnds := begin(home.run)
	until("the panel", func() bool { return home.app.Load() != nil })
	inAttic, inShed := w.joins(home, attic), w.joins(home, shed)
	shedEnds := begin(func(ctx context.Context) { _ = shed.help(ctx) })
	atticEnds := begin(w.helpsFirst(attic))
	install := func(name, machine string) {
		t.Helper()
		var c serverapps.ServerAppCheck
		until("room for "+name, func() bool {
			ask(home, http.MethodPut, "/server-apps/"+name+"/draft", serverapps.ServerAppFiles{Compose: strings.Replace(notesFile, "name: notes", "name: "+name, 1)}, &c)
			return c.Plan != nil && slices.ContainsFunc(c.Places, func(p serverapps.ServerAppPlace) bool {
				return (p.Machine == machine || machine == "" && p.Main) && len(p.Problems) == 0
			})
		})
		if got := ask(home, http.MethodPost, "/server-apps/"+name+"/apply", serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true, Machine: machine}, nil); got != http.StatusOK {
			t.Fatal(got)
		}
	}
	install("notes", "")
	install("feeds", inShed)
	if got := ask(home, http.MethodPost, "/device/start", nil, nil); got >= http.StatusBadRequest {
		t.Fatal(got)
	}
	works := func() bool { return home.phoneRuns() && home.appRuns("notes") && shed.appRuns("feeds") }
	until("the phone and the apps run", works)
	until("the jobs are over", func() bool {
		jobs, err := home.app.Load().Store.Q.ServerJobsRunning(ctx)
		d, err2 := home.app.Load().Store.Q.GetDevice(ctx, fleet.PhoneID)
		return err == nil && err2 == nil && len(jobs) == 0 && d.DataID != ""
	})
	var broke atomic.Pointer[string]
	watched := begin(func(ctx context.Context) {
		for ; ctx.Err() == nil; time.Sleep(5 * time.Millisecond) {
			what := ""
			switch {
			case !works() && ctx.Err() == nil:
				what = "the phone or an app stopped"
			case attic.phoneRuns() || attic.appRuns("notes") || attic.appRuns("feeds") || home.appRuns("feeds"):
				what = "something runs twice"
			case home.state() == role.Main && attic.app.Load() != nil:
				what = "two servers are the main one"
			}
			if what != "" {
				broke.CompareAndSwap(nil, &what)
			}
		}
	})
	moves := func(from, to *wholeServer, machine string) {
		t.Helper()
		until("a target that fits", func() bool {
			var s machines.MainMoveState
			ask(from, http.MethodGet, "/main-server/move", nil, &s)
			return slices.ContainsFunc(s.Targets, func(x machines.MainTarget) bool { return x.Machine == machine && len(x.Problems) == 0 })
		})
		until("nothing else goes on", func() bool {
			jobs, err := from.app.Load().Store.Q.ServerJobsRunning(ctx)
			return err == nil && len(jobs) == 0 && from.app.Load().mainQuiet(ctx) == nil
		})
		if got := ask(from, http.MethodPost, "/main-server/move", map[string]any{"machine": machine, "keep": true}, nil); got != http.StatusOK {
			t.Fatal(got)
		}
		var s machines.MainMoveState
		until("the end of the move", func() bool {
			for _, x := range []*wholeServer{from, to} {
				if s = (machines.MainMoveState{}); ask(x, http.MethodGet, "/main-server/move", nil, &s) == http.StatusOK && s.Job != nil && s.Job.Status != "running" && s.Job.To == machine {
					return true
				}
			}
			return false
		})
		if s.Job.Status != "done" || s.Before == nil || !s.Before.Heard || to.app.Load() == nil || from.state() != role.Helps {
			t.Fatalf("%+v %+v, the old one is %q", s.Job, s.Before, from.state())
		}
		if b, err := os.ReadFile(filepath.Join(to.cfg.DataDir, "a-note")); err != nil || string(b) != "mine" {
			t.Error(string(b), err)
		}
		if o := to.app.Load().origin(ctx); o != "http://"+to.cfg.Listen {
			t.Error("the panel says it is at", o)
		}
		res, err := http.Get("http://" + from.cfg.Listen + machines.AsidePath)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		var said machines.MainAside
		if err := json.NewDecoder(res.Body).Decode(&said); err != nil || said.State != "helps" || said.Panel != "http://"+to.cfg.Listen {
			t.Errorf("%+v %v", said, err)
		}
	}
	var list []machines.Server
	ask(home, http.MethodGet, "/machines", nil, &list)
	self := ""
	for _, m := range list {
		if m.ID != inAttic && m.ID != inShed {
			self = m.ID
		}
	}
	at := func(s *wholeServer, app string) (d serverapps.ServerAppDetail) {
		ask(s, http.MethodGet, "/server-apps/"+app, nil, &d)
		return d
	}
	moves(home, attic, inAttic)
	until("the apps are known in the attic", func() bool {
		notes, feeds := at(attic, "notes"), at(attic, "feeds")
		return notes.State == serverapps.Running && notes.Machine == self && feeds.State == serverapps.Running && feeds.Machine == inShed
	})
	moves(attic, home, self)
	until("the apps are known at home", func() bool {
		notes, feeds := at(home, "notes"), at(home, "feeds")
		return notes.State == serverapps.Running && notes.Machine == "" && feeds.State == serverapps.Running
	})
	watched()
	if what := broke.Load(); what != nil {
		t.Fatal("while Popcan moved: ", *what)
	}

	backUp(t, home.app.Load(), cellar.cfg.DataDir)
	homeEnds()
	shedEnds()
	atticEnds()
	_, port, err := net.SplitHostPort(cellar.cfg.Listen)
	if err != nil {
		t.Fatal(err)
	}
	cellar.at = "http://192.0.2.4:" + port
	for _, s := range []*wholeServer{shed, attic} {
		if err := helper.Address(machineDir(s.cfg), cellar.at, 20001); err != nil {
			t.Fatal(err)
		}
	}
	begin(cellar.run)
	until("the new server", func() bool { return cellar.app.Load() != nil })
	begin(func(ctx context.Context) { _ = shed.help(ctx) })
	begin(attic.run)
	var taking machines.MainTaking
	until("the machines answer the new server", func() bool {
		ask(cellar, http.MethodGet, "/main-server/taking", nil, &taking)
		return taking.State == "asks" && len(taking.Machines) == 2 && !slices.ContainsFunc(taking.Machines, func(m machines.MainFound) bool { return m.State != "here" })
	})
	if taking.Command != "sudo popcan-address "+cellar.at {
		t.Error("the command before the owner's word:", taking.Command)
	}
	if got := ask(cellar, http.MethodPost, "/main-server/taking", map[string]bool{"off": true}, nil); got != http.StatusOK {
		t.Fatal(got)
	}
	until("the machines obey", func() bool {
		ask(cellar, http.MethodGet, "/main-server/taking", nil, &taking)
		return taking.State == "taken" && at(cellar, "feeds").State == serverapps.Running
	})
	if !shed.appRuns("feeds") {
		t.Error("the app in the shed stopped")
	}
	if o := cellar.app.Load().origin(ctx); o != cellar.at {
		t.Error("the new panel says it is at", o)
	}

	// Its power went off with it.
	if err := home.phone.Stop(ctx, fleet.PhoneID); err != nil {
		t.Fatal(err)
	}
	notes, err := home.apps.State(ctx)
	if err != nil || len(notes) == 0 {
		t.Fatal(notes, err)
	}
	for _, a := range notes {
		if err := home.apps.Stop(ctx, a.App, a.Placement); err != nil {
			t.Fatal(err)
		}
	}
	begin(home.run)
	until("home heard of the new one and says so", func() bool {
		if home.app.Load() != nil || home.phoneRuns() || home.appRuns("notes") {
			t.Fatal("home began beside the new server")
		}
		ask(cellar, http.MethodGet, "/main-server/taking", nil, &taking)
		return home.state() == role.Replaced && taking.Heard
	})
	if r, err := role.Read(machineDir(home.cfg)); err != nil || r.Panel != cellar.at {
		t.Errorf("%+v %v", r, err)
	}
	from := time.Now()
	was := cellar.app.Load()
	was.restart()
	until("the new server is there after a restart", func() bool { a := cellar.app.Load(); return a != nil && a != was })
	if d := time.Since(from); d > 40*time.Second {
		t.Error("a restart took", d)
	}
	if cellar.state() != role.Main || !shed.appRuns("feeds") || !home.apps.HasData("notes") {
		t.Error("the new server or what it has is gone")
	}
}

// TestTheOtherServerComesToLifeAfterTheRoleWasTakenBack has Popcan go to the attic, which dies as soon as it began. The
// owner takes the role back at home, and only then the attic comes on again.
func TestTheOtherServerComesToLifeAfterTheRoleWasTakenBack(t *testing.T) {
	t.Parallel()
	w, home := newWholes(t)
	defer w.end()
	attic, shed := w.server(), w.server()
	w.begin(home.run)
	w.until("the panel", func() bool { return home.app.Load() != nil })
	inAttic := w.joins(home, attic)
	w.joins(home, shed)
	w.begin(func(ctx context.Context) { _ = shed.help(ctx) })
	atticEnds := w.begin(w.helpsFirst(attic))
	w.until("the attic can take Popcan", func() bool {
		var s machines.MainMoveState
		w.ask(home, http.MethodGet, "/main-server/move", nil, &s)
		return slices.ContainsFunc(s.Targets, func(x machines.MainTarget) bool { return x.Machine == inAttic && len(x.Problems) == 0 })
	})
	if got := w.ask(home, http.MethodPost, "/main-server/move", map[string]any{"machine": inAttic, "keep": true}, nil); got != http.StatusOK {
		t.Fatal(got)
	}
	w.until("the attic is the main one", func() bool { return attic.app.Load() != nil && home.state() == role.Helps })
	term := func(s *wholeServer) wire.Term {
		t.Helper()
		var kept struct {
			wire.Term
			Joined wire.Joined `json:"joined"`
		}
		name := map[*wholeServer]string{home: "term.json", attic: "role.json", shed: "main.json"}[s]
		b, err := os.ReadFile(filepath.Join(machineDir(s.cfg), name))
		if err := errors.Join(err, json.Unmarshal(b, &kept)); err != nil {
			t.Fatal(err)
		}
		if s == attic {
			r, err := role.Read(machineDir(s.cfg))
			if err != nil {
				t.Fatal(err)
			}
			return r.Term
		}
		if s == shed {
			return kept.Joined.Term
		}
		return kept.Term
	}
	w.until("the shed obeys the attic", func() bool { return term(shed).Machine() == inAttic })
	atticEnds()
	if err := TakeBack(home.cfg, io.Discard); err != nil {
		t.Fatal(err)
	}
	w.until("home is the main one again", func() bool { return home.app.Load() != nil })
	w.until("the shed obeys home", func() bool { return term(shed) == term(home) })
	w.begin(attic.run)
	w.until("the attic heard of it and stands aside", func() bool {
		_, tells := handover.TellOther(machineDir(home.cfg), time.Now())
		return attic.state() == role.Replaced && attic.app.Load() == nil && !tells
	})
	if now := term(home); term(attic) != now || term(shed) != now {
		t.Errorf("home has %+v, the attic %+v and the shed %+v", now, term(attic), term(shed))
	}
	if home.state() != role.Main || home.app.Load() == nil {
		t.Error("home is not the main one any more")
	}
}

// TestTheServerWithTheOnlyPhoneJoinsAsItself has Popcan go to the attic while the phone and an app stay at home. Home takes
// the role back while the attic is off, and then the attic does while home is off.
func TestTheServerWithTheOnlyPhoneJoinsAsItself(t *testing.T) {
	t.Parallel()
	w, home := newWholes(t)
	defer w.end()
	attic := w.server()
	home.meets, attic.meets = 5*time.Second, 5*time.Second
	homeEnds := w.begin(home.run)
	w.until("the panel", func() bool { return home.app.Load() != nil })
	inAttic := w.joins(home, attic)
	atticEnds := w.begin(w.helpsFirst(attic))
	var c serverapps.ServerAppCheck
	w.until("room for the app", func() bool {
		w.ask(home, http.MethodPut, "/server-apps/notes/draft", serverapps.ServerAppFiles{Compose: notesFile}, &c)
		return c.Plan != nil && slices.ContainsFunc(c.Places, func(p serverapps.ServerAppPlace) bool { return p.Main && len(p.Problems) == 0 })
	})
	if got := w.ask(home, http.MethodPost, "/server-apps/notes/apply", serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true}, nil); got != http.StatusOK {
		t.Fatal(got)
	}
	if got := w.ask(home, http.MethodPost, "/device/start", nil, nil); got >= http.StatusBadRequest {
		t.Fatal(got)
	}
	w.until("the phone and the app run", func() bool {
		d, err := home.app.Load().Store.Q.GetDevice(w.ctx, fleet.PhoneID)
		return err == nil && d.DataID != "" && home.phoneRuns() && home.appRuns("notes")
	})
	w.until("the attic can take Popcan", func() bool {
		var s machines.MainMoveState
		w.ask(home, http.MethodGet, "/main-server/move", nil, &s)
		return home.app.Load().mainQuiet(w.ctx) == nil && slices.ContainsFunc(s.Targets, func(x machines.MainTarget) bool { return x.Machine == inAttic && len(x.Problems) == 0 })
	})
	if got := w.ask(home, http.MethodPost, "/main-server/move", map[string]any{"machine": inAttic, "keep": true}, nil); got != http.StatusOK {
		t.Fatal(got)
	}
	w.until("the attic has the app at home", func() bool {
		var d serverapps.ServerAppDetail
		w.ask(attic, http.MethodGet, "/server-apps/notes", nil, &d)
		return home.state() == role.Helps && d.State == serverapps.Running && d.Machine != ""
	})
	w.until("the move is over", func() bool {
		var s machines.MainMoveState
		return w.ask(attic, http.MethodGet, "/main-server/move", nil, &s) == http.StatusOK && s.Job != nil && s.Job.Status == "done"
	})
	self := handover.Self(machineDir(home.cfg))
	atticEnds()
	if err := TakeBack(home.cfg, io.Discard); err != nil {
		t.Fatal(err)
	}
	w.until("home is the main one again", func() bool { return home.app.Load() != nil })
	w.begin(attic.run)
	w.until("the attic heard of it", func() bool { return attic.state() == role.Replaced })
	homeEnds()
	if err := TakeBack(attic.cfg, io.Discard); err != nil {
		t.Fatal(err)
	}
	w.until("the attic is the main one again", func() bool { return attic.app.Load() != nil })
	homeEnds = w.begin(home.run)
	w.until("home heard of it", func() bool { return home.state() == role.Replaced && !home.phoneRuns() })
	homeEnds()

	if got := w.joins(attic, home); got != self {
		t.Errorf("home came in as %s and was %s", got, self)
	}
	if err := handover.Retire(home.cfg.DataDir, machineDir(home.cfg), wishesDir(home.cfg), time.Now()); err != nil {
		t.Fatal(err)
	}
	w.begin(func(ctx context.Context) { _ = home.help(ctx) })
	w.until("the phone and the app run at home for the attic", func() bool {
		var d serverapps.ServerAppDetail
		w.ask(attic, http.MethodGet, "/server-apps/notes", nil, &d)
		return home.phoneRuns() && home.appRuns("notes") && d.State == serverapps.Running && d.Machine == self
	})
	if attic.phoneRuns() || attic.appRuns("notes") {
		t.Error("something runs twice")
	}
}

// backUp is what a restore of a backup leaves in the folder of another server.
func backUp(t *testing.T, a *App, dir string) {
	t.Helper()
	ctx := t.Context()
	if err := a.Store.Flush(); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "popcan.db")
	if _, err := a.Store.DB.ExecContext(ctx, "VACUUM INTO ?", file); err != nil {
		t.Fatal(err)
	}
	key, err := os.ReadFile(filepath.Join(a.Config.DataDir, "stash.key"))
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, "stash.key"), key, 0o600)
	}
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(ctx, file)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		"DELETE FROM settings WHERE key = '" + serverapps.Setting + "'", "UPDATE devices SET state = 'stopped'", "UPDATE server_apps SET wanted = 0, state = 'stopped'",
	} {
		if _, err := st.DB.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
}
