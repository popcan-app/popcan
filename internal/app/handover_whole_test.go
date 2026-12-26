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
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/handover"
	"github.com/popcan-app/popcan/internal/machines/helper"
	"github.com/popcan-app/popcan/internal/machines/link"
	"github.com/popcan-app/popcan/internal/machines/machinetest"
	"github.com/popcan-app/popcan/internal/machines/role"
	"github.com/popcan-app/popcan/internal/machines/wire"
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
	app    atomic.Pointer[App]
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
		Dir: machineDir(s.cfg), Wishes: wishesDir(s.cfg), Phone: devices.Fill(s.phone), Open: s.open(), Facts: s.facts, HTTP: s.client,
		Main: &handover.Successor{Data: s.cfg.DataDir, Dir: machineDir(s.cfg), Wishes: wishesDir(s.cfg), Digest: s.digest, Server: true, Look: looks, Addresses: func() wire.Addresses {
			return wire.Addresses{Panel: "http://" + s.cfg.Listen, UDP: []string{}}
		}},
		Heard: func(t wire.Term) error { return handover.Heard(machineDir(s.cfg), t, time.Now()) },
	})
}

func (s *wholeServer) run(ctx context.Context) {
	for ctx.Err() == nil {
		x := &aside{cfg: s.cfg, log: store.NopLogger(), old: &handover.Old{Data: s.cfg.DataDir, Dir: machineDir(s.cfg)}, look: 20 * time.Millisecond, rest: 50 * time.Millisecond, help: s.help}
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
	a, err := Build(ctx, s.cfg, s.cfg.DatabasePath(), store.NopLogger(), WithStop(stop), func(a *App) { a.machines.digest = s.digest })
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

func (s *wholeServer) state() role.State {
	r, _ := role.Read(machineDir(s.cfg))
	return r.State
}

func TestPopcanMovesToAnotherServerAndBack(t *testing.T) {
	t.Parallel()
	ctx, stop := context.WithCancel(t.Context())
	server := func(udp string) *wholeServer {
		l, err := (&net.ListenConfig{}).Listen(ctx, "tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = l.Close() }()
		s := &wholeServer{t: t, cfg: config.Config{DataDir: t.TempDir(), Listen: l.Addr().String()}, client: helperHTTP(), udp: netip.MustParseAddrPort(udp), phone: fake.New(nil)}
		t.Cleanup(func() { _ = s.phone.Close() })
		return s
	}
	home, attic := server("198.51.100.1:20001"), server("198.51.100.2:20001")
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
	for k, v := range map[string]string{"devices.provider": "fake", machines.Setting: "true", "server.origin": "http://" + home.cfg.Listen, "server.name": "Home"} {
		if err := a.Settings.Set(ctx, k, v); err != nil {
			t.Fatal(k, err)
		}
	}
	owner := apitest.SetUp(t, a.Store)
	a.Close()
	if err := os.WriteFile(filepath.Join(home.cfg.DataDir, "a-note"), []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}

	ended := []chan struct{}{make(chan struct{}), make(chan struct{})}
	defer func() {
		stop()
		<-ended[0]
		<-ended[1]
	}()
	go func() { defer close(ended[0]); home.run(ctx) }()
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
	var code machines.NewCode
	if got := ask(home, http.MethodPost, "/machine-codes", nil, &code); got != http.StatusOK && got != http.StatusCreated {
		t.Fatal(got)
	}
	word := strings.Fields(code.Command)
	got, err := helper.Join(ctx, helper.Joining{Dir: machineDir(attic.cfg), Wishes: wishesDir(attic.cfg), Open: attic.open(), Facts: attic.facts, HTTP: attic.client, Phone: devices.Fill(attic.phone)}, word[1], word[2])
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		defer close(ended[1])
		// Until the first move it has the container of a helper.
		helps, turned := context.WithCancel(ctx)
		go func() {
			for helps.Err() == nil && attic.state() == role.Main {
				time.Sleep(20 * time.Millisecond)
			}
			turned()
		}()
		_ = attic.help(helps)
		turned()
		if ctx.Err() == nil {
			attic.run(ctx)
		}
	}()
	moves := func(from, to *wholeServer, machine string) {
		t.Helper()
		until("a target that fits", func() bool {
			var s machines.MainMoveState
			ask(from, http.MethodGet, "/main-server/move", nil, &s)
			return len(s.Targets) == 1 && s.Targets[0].Machine == machine && len(s.Targets[0].Problems) == 0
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
	var all []machines.Server
	ask(home, http.MethodGet, "/machines", nil, &all)
	self := ""
	for _, m := range all {
		if m.ID != got.Machine {
			self = m.ID
		}
	}
	moves(home, attic, got.Machine)
	moves(attic, home, self)
}
