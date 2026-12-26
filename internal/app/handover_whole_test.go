package app

import (
	"context"
	"encoding/json"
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
	t      *testing.T
	cfg    config.Config
	client *http.Client
	udp    netip.AddrPort
	phone  *fake.Provider
	apps   *apptest.Fake
	app    atomic.Pointer[App]
	// at is where others find this server when it says so itself.
	at string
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
			meet: func(ctx context.Context) error { return meets(ctx, s.cfg, store.NopLogger(), time.Minute) },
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
	})
	if err != nil {
		if ctx.Err() == nil {
			s.t.Error(err)
		}
		return
	}
	defer a.Close()
	l, err := (&net.ListenConfig{}).Listen(ctx, "tcp", s.cfg.Listen)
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

// TestPopcanMovesThereAndBackAndIsTakenOver has a phone and an app at home and an app on a third machine. Popcan moves to
// the attic and back, then home is lost and a server from its backup takes over, and at last home comes back.
func TestPopcanMovesThereAndBackAndIsTakenOver(t *testing.T) {
	t.Parallel()
	ctx, stop := context.WithCancel(t.Context())
	server := func(udp string) *wholeServer {
		l, err := (&net.ListenConfig{}).Listen(ctx, "tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = l.Close() }()
		s := &wholeServer{t: t, cfg: config.Config{DataDir: t.TempDir(), Listen: l.Addr().String()}, client: wholeNet(), udp: netip.MustParseAddrPort(udp), phone: fake.New(nil), apps: &apptest.Fake{Fake: runtest.NewFake(time.Now), Memory: 6 << 30, Disk: 50 << 30}}
		t.Cleanup(func() { _ = s.phone.Close() })
		return s
	}
	home, attic, shed, cellar := server("198.51.100.1:20001"), server("198.51.100.2:20001"), server("198.51.100.3:20001"), server("198.51.100.4:20001")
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
	for k, v := range map[string]string{"devices.provider": "fake", machines.Setting: "true", serverapps.Setting: "true", "server.origin": "http://" + home.cfg.Listen, "server.name": "Home"} {
		if err := a.Settings.Set(ctx, k, v); err != nil {
			t.Fatal(k, err)
		}
	}
	owner := apitest.SetUp(t, a.Store)
	a.Close()
	if err := os.WriteFile(filepath.Join(home.cfg.DataDir, "a-note"), []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}

	var all sync.WaitGroup
	defer func() { stop(); all.Wait() }()
	begin := func(work func(context.Context)) (end func()) {
		at, stop := context.WithCancel(ctx)
		over := make(chan struct{})
		all.Go(func() { defer close(over); work(at) })
		return func() { stop(); <-over }
	}
	homeEnds := begin(home.run)
	until := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(90 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
			if ok() {
				return
			}
		}
		t.Fatalf("never: %s; home is %q, attic is %q", what, home.state(), attic.state())
	}
	ask := func(s *wholeServer, method, path string, in, out any) int {
		t.Helper()
		b, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		a := s.app.Load()
		if a == nil {
			return 0
		}
		r := httptest.NewRequest(method, "http://"+s.cfg.Listen+"/api/v1"+path, strings.NewReader(string(b)))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set(api.CSRFHeader, "1")
		r.AddCookie(&http.Cookie{Name: api.SessionCookie, Value: owner})
		w := httptest.NewRecorder()
		a.Handler().ServeHTTP(w, r)
		if w.Code >= http.StatusBadRequest {
			t.Logf("%s %s: %d %s", method, path, w.Code, w.Body)
		} else if out != nil {
			if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
		return w.Code
	}
	until("the panel", func() bool { return home.app.Load() != nil })
	joins := func(s *wholeServer) string {
		t.Helper()
		var code machines.NewCode
		if got := ask(home, http.MethodPost, "/machine-codes", nil, &code); got != http.StatusOK && got != http.StatusCreated {
			t.Fatal(got)
		}
		word := strings.Fields(code.Command)
		got, err := helper.Join(ctx, helper.Joining{Dir: machineDir(s.cfg), Wishes: wishesDir(s.cfg), Open: s.open(), Facts: s.facts, HTTP: s.client, Phone: devices.Fill(s.phone)}, word[1], word[2])
		if err != nil {
			t.Fatal(err)
		}
		return got.Machine
	}
	inAttic, inShed := joins(attic), joins(shed)
	shedEnds := begin(func(ctx context.Context) { _ = shed.help(ctx) })
	atticEnds := begin(func(ctx context.Context) {
		// Until the first move it has the container of a helper.
		helps, turned := context.WithCancel(ctx)
		defer turned()
		all.Go(func() {
			for helps.Err() == nil && attic.state() == role.Main {
				time.Sleep(20 * time.Millisecond)
			}
			turned()
		})
		_ = attic.help(helps)
		attic.run(ctx)
	})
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
	if cellar.state() != role.Main || !shed.appRuns("feeds") || !home.apps.Data("notes") {
		t.Error("the new server or what it has is gone")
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
