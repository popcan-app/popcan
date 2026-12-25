package app

import (
	"context"
	"fmt"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/admin"
	"github.com/popcan-app/popcan/internal/backup"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/reach"
	"github.com/popcan-app/popcan/internal/store"
)

type ownOf struct {
	own devices.Own
	err error
}

func (o ownOf) Own(context.Context) (devices.Own, error) { return o.own, o.err }

func TestWhatARestartStopsIsToldAfterIt(t *testing.T) {
	t.Parallel()
	cfg := config.Config{DataDir: t.TempDir(), Listen: ":0"}
	path := filepath.Join(cfg.DataDir, "popcan.db")
	build := func(opts ...Option) *App {
		a, err := Build(t.Context(), cfg, path, store.NopLogger(), opts...)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	stops := 0
	a := build(WithStop(func() { stops++ }))
	for _, q := range []string{
		"INSERT INTO agent_chats (id, title, source, status, created_at, updated_at) VALUES ('chat_1', 'Find a flat', 'panel', 'running', 1, 1), ('chat_2', 'Over', 'panel', 'idle', 1, 1)",
		"INSERT INTO runs (id, ref, skill, function, caller, caller_kind, status, queued_at) VALUES ('run_1', 'weather#today', 'weather', 'today', 'You', 'owner', 'running', 1), ('run_2', 'weather#week', 'weather', 'week', 'You', 'owner', 'done', 1), ('run_3', 'weather#now', 'weather', 'now', 'You', 'owner', 'running', 2)",
	} {
		if _, err := a.Store.DB.ExecContext(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
	a.own = ownOf{own: devices.Own{Restarts: true}}
	if err := a.Surfaces.Admin.Restart(t.Context()); err != nil || stops != 1 {
		t.Fatalf("%v, %d", err, stops)
	}
	if _, err := a.Store.DB.ExecContext(t.Context(), "UPDATE runs SET status = 'done' WHERE id = 'run_3'"); err != nil {
		t.Fatal(err)
	}
	_ = a.Close()
	a = build()
	got := a.Surfaces.Admin.RestartState(t.Context())
	want := []admin.AdminStopped{{Kind: "chat", ID: "chat_1", Title: "Find a flat"}, {Kind: "run", ID: "run_1", Title: "weather#today", Skill: "weather"}}
	if got.Possible || !slices.Equal(got.Stopped, want) {
		t.Fatalf("%+v", got)
	}
	if about := a.Surfaces.Admin.About(t.Context()); len(about.Versions) == 0 || about.Versions[0].Since == 0 {
		t.Fatalf("%+v", about.Versions)
	}
	if _, err := os.Stat(filepath.Join(cfg.DataDir, stoppedFile)); err == nil {
		t.Fatal("the note stays for the next start")
	}
	_ = a.Close()
	a = build()
	defer a.Close()
	if s := a.Surfaces.Admin.RestartState(t.Context()).Stopped; len(s) != 0 {
		t.Fatalf("told twice: %+v", s)
	}
}

func TestAHostThatDoesNotStartItAgainRefusesARestart(t *testing.T) {
	t.Parallel()
	d := openDoor(t)
	d.a.stop = func() { t.Error("it ended") }
	for name, o := range map[string]devices.OwnReader{"no container": ownOf{err: devices.ErrNotFound}, "no policy": ownOf{}, "no engine": nil} {
		d.a.own = o
		if d.a.restartable(t.Context()) {
			t.Error(name)
		}
	}
	const at = "http://192.0.2.10:8080"
	c := d.setUp(at, nil).Cookies()[0]
	if code := d.ask(http.MethodPost, at+"/api/v1/system/restart", "", map[string]string{"X-Popcan": "1"}, c).StatusCode; code != http.StatusConflict {
		t.Fatal(code)
	}
}

func TestWhereTheServerListens(t *testing.T) {
	t.Parallel()
	ports := func(at ...string) devices.Own {
		o := devices.Own{Ports: map[int][]netip.AddrPort{}}
		for _, x := range at {
			o.Ports[8080] = append(o.Ports[8080], netip.MustParseAddrPort(x))
		}
		return o
	}
	unknown := reach.Place{Listens: reach.ListensUnknown}
	for _, c := range []struct {
		name, listen string
		own          ownOf
		want         reach.Place
	}{
		{"the loopback of the host", ":8080", ownOf{own: ports("127.0.0.1:9000", "[::1]:9000")}, reach.Place{Listens: reach.ListensServer, Host: "127.0.0.1", Port: 9000}},
		{"every address of the host", ":8080", ownOf{own: ports("127.0.0.1:9000", "0.0.0.0:80")}, reach.Place{Listens: reach.ListensNetwork, Port: 80}},
		{"one address of the host", ":8080", ownOf{own: ports("192.0.2.7:80")}, reach.Place{Listens: reach.ListensNetwork, Host: "192.0.2.7", Port: 80}},
		{"no port is open", ":8080", ownOf{own: ports()}, unknown},
		{"the host's network", "127.0.0.1:8080", ownOf{own: devices.Own{HostNetwork: true}}, reach.Place{Listens: reach.ListensServer, Host: "127.0.0.1", Port: 8080}},
		{"the host's network, by name", "localhost:8080", ownOf{own: devices.Own{HostNetwork: true}}, reach.Place{Listens: reach.ListensServer, Host: "127.0.0.1", Port: 8080}},
		{"the host's network, everywhere", ":8080", ownOf{own: devices.Own{HostNetwork: true}}, reach.Place{Listens: reach.ListensNetwork, Port: 8080}},
		{"the engine does not answer", ":8080", ownOf{err: context.DeadlineExceeded}, unknown},
	} {
		a := &App{Config: config.Config{Listen: c.listen}, own: c.own}
		if got := a.place(t.Context()); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestCopiesOfThePhoneAreOneList(t *testing.T) {
	t.Parallel()
	e, _ := copyEnv(t)
	if err := e.a.Fleet.Paused(t.Context(), fleet.WorkCopy, func() error {
		_, err := e.a.Fleet.CreateSnapshot(t.Context(), "Before the trip")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	e.until("the phone is ready", e.a.Fleet.Ready)
	l, err := e.a.Surfaces.Backups.List(t.Context(), backup.OfPhone, "", 10)
	if err != nil || len(l.Items) != 1 || l.Items[0].Devices[0].Name != "Before the trip" {
		t.Fatalf("%+v %v", l.Items, err)
	}
}

func TestACopyThatIsBeingMadeIsNotListedYet(t *testing.T) {
	t.Parallel()
	f := &snapFleet{dev: &fleet.Device{ID: fleet.PhoneID, Work: &fleet.PhoneWork{Kind: fleet.WorkCopy}}, list: []devices.Snapshot{{ID: "s-1", Name: "Before the trip"}}}
	s := snapshots{m: f}
	if l, err := s.Copies(t.Context()); err != nil || len(l) != 0 {
		t.Fatalf("%+v %v", l, err)
	}
	f.dev.Work = nil
	if l, err := s.Copies(t.Context()); err != nil || len(l) != 1 {
		t.Fatalf("%+v %v", l, err)
	}
}

func TestTheCopyOfASystemUpdateStandsAmongTheBackups(t *testing.T) {
	t.Parallel()
	e, _ := copyEnv(t)
	ctx := t.Context()
	f := &snapFleet{dev: &fleet.Device{ID: fleet.PhoneID}, list: []devices.Snapshot{{ID: "s-1", Name: "Before image update", Size: 5}, {ID: "s-2", Name: "Mine"}}}
	if l, err := (snapshots{m: f}).Copies(ctx); err != nil || len(l) != 2 || !l[0].Update || l[0].Size != 5 || l[1].Update {
		t.Fatalf("%+v %v", l, err)
	}
	e.a.Surfaces.Backups.SetDevices(snapshots{m: f, log: e.a.Log})
	e.a.phoneUpdated(ctx)
	l, err := e.a.Surfaces.Backups.List(ctx, backup.OfAll, "", 10)
	if err != nil || len(l.Items) != 2 {
		t.Fatalf("%+v %v", l.Items, err)
	}
	for _, it := range l.Items {
		if it.Devices[0].Ref != "s-1" {
			continue
		}
		if it.Trigger != "before-update" || it.Label != "image" {
			t.Fatalf("%+v", it)
		}
		if _, err := e.a.Surfaces.Backups.Pin(ctx, it.ID, true); err != nil || !e.a.keepsCopy(ctx, "s-1") || e.a.keepsCopy(ctx, "s-2") {
			t.Fatal("the update does not know what the owner keeps:", err)
		}
	}
}

func TestTheNextServerTellsHowARestoreOfThePhoneEnded(t *testing.T) {
	t.Parallel()
	e, _ := copyEnv(t)
	ctx := t.Context()
	it, err := e.a.Surfaces.Backups.CreatePhone(ctx, "image")
	if err != nil {
		t.Fatal(err)
	}
	last := func(a *App) *backup.BackupRestore {
		return a.Surfaces.Backups.Status(ctx, "off", backup.Keep{Server: 3, Phone: 3}).LastRestore
	}
	if _, err := e.a.Surfaces.Backups.StartRestore(ctx, it.ID, backup.RestoreRequest{}); err != nil {
		t.Fatal(err)
	}
	e.until("the copy is back", func() bool { return last(e.a) != nil })
	e.a.Surfaces.Backups.Wait()
	if r := last(e.a); r.Error != "" || !e.a.Fleet.Ready() {
		t.Fatalf("%+v", r)
	}
	if err := e.a.Close(); err != nil {
		t.Fatal(err)
	}
	order := fmt.Sprintf(`{"id":%q,"phoneOnly":true,"open":true,"ref":"gone"}`, it.ID)
	if err := os.WriteFile(filepath.Join(e.dir, "restore.last"), []byte(order), 0o600); err != nil {
		t.Fatal(err)
	}
	next, err := Build(ctx, config.Config{DataDir: e.dir, Listen: ":0"}, filepath.Join(e.dir, "popcan.db"), store.NopLogger(), withQuickPhone)
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	e.until("the next server says how it ended", func() bool { return last(next) != nil })
	if r := last(next); r.ID != it.ID || r.Error != "failed" || r.Finished == 0 {
		t.Fatalf("%+v", r)
	}
}
