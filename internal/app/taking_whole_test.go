package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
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
	"github.com/popcan-app/popcan/internal/machines/helper"
	"github.com/popcan-app/popcan/internal/machines/link"
	"github.com/popcan-app/popcan/internal/machines/machinetest"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/runtest"
	"github.com/popcan-app/popcan/internal/serverapps/serverappstest"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/storetest"
)

// oneServer is a whole Popcan with a panel somebody can call.
type oneServer struct {
	t     *testing.T
	a     *App
	owner string
	panel *httptest.Server
	ended atomic.Bool
}

func serverIn(t *testing.T, dir, owner string) *oneServer {
	t.Helper()
	ctx := t.Context()
	cfg := config.Config{DataDir: dir, Listen: ":0"}
	db := filepath.Join(dir, "popcan.db")
	s := &oneServer{t: t, owner: owner}
	if owner == "" {
		db = storetest.In(t, dir)
		a, err := Build(ctx, cfg, db, store.NopLogger())
		if err != nil {
			t.Fatal(err)
		}
		for k, v := range map[string]string{"devices.provider": "fake", machines.Setting: "true", serverapps.Setting: "true", "server.origin": "http://localhost:8080"} {
			if err := a.Settings.Set(ctx, k, v); err != nil {
				t.Fatal(err)
			}
		}
		a.Close()
	}
	a, err := Build(ctx, cfg, db, store.NopLogger(), WithStop(func() { s.ended.Store(true) }), func(a *App) {
		e := newAppsEngine(a)
		a.serverSide.ground = &serverAppGround{runtimes: e, digests: &serverappstest.Digests{}, room: e.room, dialer: e}
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	s.a = a
	if owner == "" {
		s.owner = apitest.SetUp(t, a.Store)
	}
	(&door{t: t, a: a}).at(t, withAppsPort(ports("0.0.0.0:8080", "0.0.0.0:8081"), "0.0.0.0:8085"), "localhost:8080")
	s.panel = httptest.NewServer(a.Handler())
	t.Cleanup(s.panel.Close)
	return s
}

func (s *oneServer) ask(method, path string, in, out any) (int, string) {
	s.t.Helper()
	b, err := json.Marshal(in)
	if err != nil {
		s.t.Fatal(err)
	}
	r := httptest.NewRequest(method, "http://localhost:8080/api/v1"+path, strings.NewReader(string(b)))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set(api.CSRFHeader, "1")
	r.AddCookie(&http.Cookie{Name: api.SessionCookie, Value: s.owner})
	w := httptest.NewRecorder()
	s.a.Handler().ServeHTTP(w, r)
	if out != nil && w.Code < http.StatusBadRequest {
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
			s.t.Fatal(err)
		}
	}
	return w.Code, w.Body.String()
}

func (s *oneServer) do(method, path string, in, out any) {
	s.t.Helper()
	if code, body := s.ask(method, path, in, out); code >= http.StatusBadRequest {
		s.t.Fatalf("%s %s: %d %s", method, path, code, body)
	}
}

func (s *oneServer) until(what string, ok func() bool) {
	s.t.Helper()
	for end := time.Now().Add(90 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if ok() {
			return
		}
	}
	s.t.Fatalf("never: %s", what)
}

func (s *oneServer) done(j *serverapps.ServerJob) {
	s.t.Helper()
	s.until("the end of a job", func() bool {
		s.do(http.MethodGet, "/server-jobs/"+j.ID, nil, j)
		return j.Status != serverapps.JobRunning
	})
	if j.Status != serverapps.JobDone {
		s.t.Fatalf("%+v", j)
	}
}

func (s *oneServer) install(name, machine string) {
	s.t.Helper()
	var c serverapps.ServerAppCheck
	s.until("room for the app", func() bool {
		s.do(http.MethodPut, "/server-apps/"+name+"/draft", serverapps.ServerAppFiles{Compose: strings.Replace(notesFile, "name: notes", "name: "+name, 1)}, &c)
		return c.Plan != nil && len(c.Places) == 2 && len(c.Places[1].Problems) == 0
	})
	var got serverapps.ServerAppApplied
	s.do(http.MethodPost, "/server-apps/"+name+"/apply", serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true, Machine: machine}, &got)
	s.done(got.Job)
}

// TestANewServerFromABackupTakesOver goes the whole way: a server with a helper that has the phone and an app, a backup,
// another app after it, and a new server in another folder. Only the engines and the phone are made up.
func TestANewServerFromABackupTakesOver(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	old := serverIn(t, t.TempDir(), "")

	var code machines.NewCode
	old.do(http.MethodPost, "/machine-codes", nil, &code)
	through := func(s *oneServer) (*http.Client, helper.Open) {
		client := &http.Client{Transport: &http.Transport{DialContext: (&cable{to: s.panel.Listener.Addr().String()}).dial}}
		return client, helper.Through(link.HelperOptions{HTTP: client, Bind: machinetest.NewNet(1).Bind(netip.MustParseAddrPort("198.51.100.2:20001"))})
	}
	facts := func(context.Context) wire.Facts {
		return wire.Facts{Protocol: wire.Protocol, Version: Version, Arch: "arm64", Binder: "binder", Memory: 8 << 30, MemoryFree: 6 << 30, Disk: 100 << 30, DiskFree: 50 << 30}
	}
	apps := &apptest.Fake{Fake: runtest.NewFake(time.Now), Memory: 6 << 30, Disk: 50 << 30}
	phone := fake.New(nil)
	defer func() { _ = phone.Close() }()
	dir, wishes := filepath.Join(t.TempDir(), "machine"), filepath.Join(t.TempDir(), "host")
	word := strings.Fields(code.Command)
	client, open := through(old)
	got, err := helper.Join(ctx, helper.Joining{Dir: dir, Wishes: wishes, Open: open, Facts: facts, HTTP: client, Phone: devices.Fill(phone)}, word[1], word[2])
	if err != nil {
		t.Fatal(err)
	}
	runs := func(open helper.Open) (stop func()) {
		on, cancel := context.WithCancel(ctx)
		over := make(chan error, 1)
		go func() {
			over <- helper.Run(on, helper.Options{Dir: dir, Wishes: wishes, Phone: devices.Fill(phone), Apps: apps, Open: open, Facts: facts})
		}()
		return func() { cancel(); <-over }
	}
	stop := runs(open)
	old.until("the machine is told to have the engine", func() bool {
		b, _ := os.ReadFile(filepath.Join(wishes, "apps"))
		return string(b) == "on\n"
	})
	old.install("notes", got.Machine)
	old.do(http.MethodPut, "/device/place", map[string]string{"machine": got.Machine}, nil)
	old.do(http.MethodPost, "/device/start", nil, nil)
	phoneRuns := func() bool {
		d, err := phone.Get(ctx, fleet.PhoneID)
		return err == nil && d.State == devices.Running
	}
	old.until("the phone runs there", phoneRuns)
	old.until("its data is known", func() bool {
		d, err := old.a.Store.Q.GetDevice(ctx, fleet.PhoneID)
		return err == nil && d.DataID != ""
	})

	if err := old.a.Store.Flush(); err != nil {
		t.Fatal(err)
	}
	fresh := t.TempDir()
	if _, err := old.a.Store.DB.ExecContext(ctx, "VACUUM INTO ?", filepath.Join(fresh, "popcan.db")); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(old.a.Config.DataDir, "stash.key"))
	if err == nil {
		err = os.WriteFile(filepath.Join(fresh, "stash.key"), b, 0o600)
	}
	if err != nil {
		t.Fatal(err)
	}
	old.install("later", got.Machine)
	stop()

	// What a restore on another server leaves of the rows.
	st, err := store.Open(ctx, filepath.Join(fresh, "popcan.db"))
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

	next := serverIn(t, fresh, old.owner)
	if err := helper.Address(dir, "http://localhost:8080", 20001); err != nil {
		t.Fatal(err)
	}
	_, open = through(next)
	stop = runs(open)
	defer func() { stop() }()
	var s machines.MainTaking
	fates := func() map[string]string {
		next.do(http.MethodGet, "/main-server/taking", nil, &s)
		out := map[string]string{}
		for _, f := range s.Things {
			out[f.Kind+" "+f.ID] = f.Fate
		}
		return out
	}
	next.until("what the machine has is shown", func() bool { return fates()["app later"] == "unknown" })
	if f := fates(); s.State != "asks" || f["app notes"] != "known" || f["phone "+fleet.PhoneID] != "known" || len(s.Machines) != 1 || s.Machines[0].State != "here" {
		t.Fatalf("%+v", s)
	}
	if code, body := next.ask(http.MethodPost, "/main-server/taking", map[string]bool{"off": false}, nil); code != http.StatusUnprocessableEntity || !strings.Contains(body, `"code":"word"`) {
		t.Fatal(code, body)
	}
	healthy := func(app string) bool {
		all, err := apps.State(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range all {
			if a.App == app {
				return a.State == run.Healthy
			}
		}
		return false
	}
	still := func(when string) {
		t.Helper()
		if !phoneRuns() || !healthy("notes") || !healthy("later") {
			t.Fatalf("something was turned off %s", when)
		}
	}
	still("before the owner said anything")
	next.do(http.MethodPost, "/main-server/taking", map[string]bool{"off": true}, &s)
	next.until("the machine obeys", func() bool { fates(); return s.State == "taken" })
	still("by the first orders")
	app := func(name string) (d serverapps.ServerAppDetail) {
		next.do(http.MethodGet, "/server-apps/"+name, nil, &d)
		return d
	}
	next.until("the app of the backup runs", func() bool { return app("notes").State == serverapps.Running })
	next.until("the phone is the one that runs", func() bool {
		var d struct{ State string }
		next.do(http.MethodGet, "/device", nil, &d)
		return d.State == "running"
	})
	next.do(http.MethodPost, "/main-server/taking/things", map[string]any{"machine": got.Machine, "kind": "app", "id": "later", "take": true}, &s)
	next.until("the app made since runs", func() bool { d := app("later"); return d.State == serverapps.Running && d.Machine == got.Machine })
	still("by the answer")
	var j serverapps.ServerJob
	next.do(http.MethodPost, "/server-apps/later/stop", nil, &j)
	next.done(&j)
	if healthy("later") || !healthy("notes") || !phoneRuns() {
		t.Error("the app that was taken does not obey")
	}
	if old.ended.Load() || next.ended.Load() {
		t.Error("a server ended")
	}
}

func TestAServerThatWasReplacedTurnsOffWhatRunsHere(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := serverIn(t, t.TempDir(), "")
	box := runtest.NewFake(time.Now)
	s.a.serverSide.ground.runtimes = serverappstest.Runtimes{"": box}
	image := spec.Image{Source: "docker.io/example/web", Tag: "1", Digest: "sha256:0000000000000000000000000000000000000000000000000000000000000000"}
	p := runtest.Bench{Image: image}.Plan("notes", "1")
	for _, err := range []error{
		box.Pull(ctx, []spec.Image{image}, nil), box.Prepare(ctx, run.Slot{Plan: p, Placement: 1}), box.Start(ctx, "notes", 1, 0),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.a.Store.DB.ExecContext(ctx,
		"INSERT INTO server_apps (id, title, machine, placement, wanted, state, since, created_at) VALUES ('notes', 'Notes', '', 1, 1, 'running', 1, 1), ('gone', 'Gone', '', 3, 1, 'running', 1, 1)"); err != nil {
		t.Fatal(err)
	}
	s.do(http.MethodPost, "/device/start", nil, nil)
	s.a.replaced(ctx)
	all, err := box.State(ctx)
	if err != nil || len(all) != 1 || all[0].State != run.Stopped {
		t.Errorf("%+v %v", all, err)
	}
	if d, err := s.a.Store.Q.GetDevice(ctx, fleet.PhoneID); err != nil || d.State != "stopped" {
		t.Errorf("%+v %v", d, err)
	}
	if !box.Data("notes") || !s.ended.Load() {
		t.Error("its data is gone, or it goes on")
	}
}
