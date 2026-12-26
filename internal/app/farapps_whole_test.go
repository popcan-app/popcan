package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/engine/restic"
	"github.com/popcan-app/popcan/internal/backup/enginetest"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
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
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/storetest"
)

// farCopies puts the one text a made up app has through real restic, on the way the machine gives it.
type farCopies struct {
	*apptest.Fake
	disk *machinetest.Disk
	eng  engine.Engine
}

func (f *farCopies) Through(dial func(ctx context.Context, address string) (net.Conn, error)) {
	f.eng = f.disk.Backups(dial)
}

func (f *farCopies) area(v run.Vault) engine.Area {
	return engine.Area{Name: "app", Key: engine.NewSecret(v.Password), Hint: v.Hint, Reach: engine.Reach{
		URL: "rest:http://" + netip.AddrPortFrom(wire.Main, wire.PortBackups).String() + "/" + v.Run + "/", Ends: []engine.End{{Host: wire.Main.String(), Port: wire.PortBackups}},
	}}
}

func (f *farCopies) file() string { return filepath.Join(f.disk.Data("notes"), "text") }

func (f *farCopies) Save(ctx context.Context, app string, _ int64, v run.Vault, _ func(devices.Fetched)) (run.Saved, error) {
	if err := os.WriteFile(f.file(), []byte(f.Text(app)), 0o600); err != nil {
		return run.Saved{}, err
	}
	defer func() { println("saved", time.Now().String()) }()
	s, err := f.eng.Backup(ctx, f.area(v), engine.Source{Volume: f.disk.DataVolume("notes"), At: v.At}, v.Tags, func(engine.Progress) {})
	return run.Saved{Snapshot: s.ID, Files: s.Files, Size: s.Size, Unread: s.Unread}, err
}

func (f *farCopies) Bring(ctx context.Context, app string, placement int64, job string, v run.Vault, said func(devices.Fetched)) error {
	defer func() { println("brought", time.Now().String()) }()
	if err := errors.Join(os.Remove(f.file()), f.eng.Restore(ctx, f.area(v), v.Snapshot, "", engine.Target{Volume: f.disk.DataVolume("notes")}, func(engine.Progress) {})); err != nil {
		return err
	}
	b, err := os.ReadFile(f.file())
	if err != nil {
		return err
	}
	now := f.Text(app)
	f.Write(app, string(b))
	s, err := f.Fake.Save(ctx, app, placement, v, said)
	f.Write(app, now)
	if err != nil {
		return err
	}
	return f.Fake.Bring(ctx, app, placement, job, run.Vault{Snapshot: s.Snapshot}, said)
}

// TestAServerAppOnAnotherMachine goes the whole way from a joined machine to its end. Only the engine of the apps, the
// registry and the phone are made up.
func TestAServerAppOnAnotherMachine(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	cfg := config.Config{DataDir: t.TempDir(), Listen: ":0"}
	db := storetest.In(t, cfg.DataDir)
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
	if a, err = Build(ctx, cfg, db, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelDebug})), WithBackupEngine(restic.New(enginetest.Local{Program: enginetest.Program(t, restic.Version), Cache: t.TempDir()})), func(a *App) {
		e := newAppsEngine(a)
		a.serverSide.ground = &serverAppGround{runtimes: e, digests: &serverappstest.Digests{}, room: e.room, dialer: e}
	}); err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if err := a.Surfaces.Own.EnsureKey(ctx); err != nil {
		t.Fatal(err)
	}
	(&door{t: t, a: a}).at(t, withAppsPort(ports("0.0.0.0:8080", "0.0.0.0:8081"), "0.0.0.0:8085"), "localhost:8080")
	owner := apitest.SetUp(t, a.Store)
	panel := httptest.NewServer(a.Handler())
	defer panel.Close()
	line := &cable{to: panel.Listener.Addr().String()}

	ask := func(method, path string, in any) (int, string) {
		t.Helper()
		b, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(method, "http://localhost:8080/api/v1"+path, strings.NewReader(string(b)))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set(api.CSRFHeader, "1")
		r.AddCookie(&http.Cookie{Name: api.SessionCookie, Value: owner})
		w := httptest.NewRecorder()
		a.Handler().ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	do := func(method, path string, in, out any) {
		t.Helper()
		code, body := ask(method, path, in)
		if code >= http.StatusBadRequest {
			t.Fatalf("%s %s: %d %s", method, path, code, body)
		}
		if out != nil {
			if err := json.Unmarshal([]byte(body), out); err != nil {
				t.Fatal(err)
			}
		}
	}
	until := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(90 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
			if ok() {
				return
			}
		}
		t.Fatalf("never: %s", what)
	}
	ended := func(j *serverapps.ServerJob) {
		t.Helper()
		until("the end of a job", func() bool {
			do(http.MethodGet, "/server-jobs/"+j.ID, nil, j)
			return j.Status != serverapps.JobRunning
		})
		if j.Status != serverapps.JobDone {
			t.Fatalf("%+v", j)
		}
	}

	var code machines.NewCode
	do(http.MethodPost, "/machine-codes", nil, &code)
	client := &http.Client{Transport: &http.Transport{DialContext: line.dial}}
	open := helper.Through(link.HelperOptions{HTTP: client, Bind: machinetest.NewNet(1).Bind(netip.MustParseAddrPort("198.51.100.2:20001"))})
	facts := func(context.Context) wire.Facts {
		return wire.Facts{Protocol: wire.Protocol, Version: Version, Arch: "arm64", Memory: 8 << 30, MemoryFree: 4 << 30, Disk: 100 << 30, DiskFree: 50 << 30}
	}
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "the app") }))
	defer page.Close()
	there := &farCopies{disk: machinetest.NewDisk(t), Fake: &apptest.Fake{Fake: runtest.NewFake(time.Now), Memory: 6 << 30, Disk: 50 << 30, Door: func(app, service string, port int) (net.Conn, error) {
		if app != "notes" || service != "web" || port != 80 {
			return nil, run.ErrNotFound
		}
		return net.Dial("tcp", page.Listener.Addr().String())
	}}}
	phone := fake.New(nil)
	defer func() { _ = phone.Close() }()
	dir, wishes := filepath.Join(t.TempDir(), "machine"), filepath.Join(t.TempDir(), "host")
	word := strings.Fields(code.Command)
	got, err := helper.Join(ctx, helper.Joining{Dir: dir, Wishes: wishes, Open: open, Facts: facts, HTTP: client, Phone: devices.Fill(phone)}, word[1], word[2])
	if err != nil {
		t.Fatal(err)
	}
	runs, stop := context.WithCancel(ctx)
	over := make(chan error, 1)
	go func() {
		over <- helper.Run(runs, helper.Options{Dir: dir, Wishes: wishes, Phone: devices.Fill(phone), Apps: there, Open: open, Facts: facts})
	}()
	defer func() { stop(); <-over }()
	until("the machine is told to have the engine", func() bool {
		b, _ := os.ReadFile(filepath.Join(wishes, "apps"))
		return string(b) == "on\n"
	})

	var c serverapps.ServerAppCheck
	until("the machine has room for the app", func() bool {
		do(http.MethodPut, "/server-apps/notes/draft", serverapps.ServerAppFiles{Compose: notesFile}, &c)
		return len(c.Places) == 2 && len(c.Places[1].Problems) == 0
	})
	if c.Places[1].Machine != got.Machine || len(c.Places[0].Problems) != 1 || c.Places[0].Problems[0].Code != machines.ProblemEngine {
		t.Fatalf("%+v", c.Places)
	}
	var done serverapps.ServerAppApplied
	do(http.MethodPost, "/server-apps/notes/apply", serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true, Machine: got.Machine}, &done)
	ended(done.Job)
	if list, err := there.State(ctx); err != nil || len(list) != 1 || list[0].App != "notes" || list[0].State != run.Healthy {
		t.Fatalf("%+v %v", list, err)
	}
	app := func() (d serverapps.ServerAppDetail) { do(http.MethodGet, "/server-apps/notes", nil, &d); return d }
	if d := app(); d.Machine != got.Machine || d.Server != got.Name || d.State != serverapps.Running {
		t.Fatalf("%+v", d.ServerApp)
	}
	there.Write("notes", "then")
	var copying serverapps.ServerJob
	do(http.MethodPost, "/server-apps/notes/copies", nil, &copying)
	ended(&copying)
	there.Write("notes", "now")
	var kept serverapps.ServerAppCopies
	do(http.MethodGet, "/server-apps/notes/copies", nil, &kept)
	if len(kept.Copies) != 1 || kept.Copies[0].Status != "done" || kept.Copies[0].Plan != c.Plan.Hash || len(kept.Copies[0].Places) != 1 || kept.Problem != "" {
		t.Fatalf("%+v", kept)
	}
	do(http.MethodPost, "/server-apps/notes/restore", serverapps.ServerAppRestore{Copy: kept.Copies[0].ID, Keep: true}, &copying)
	ended(&copying)
	do(http.MethodGet, "/server-apps/notes/copies", nil, &kept)
	if there.Text("notes") != "then" || len(there.Beside()) != 0 || len(kept.Copies) != 2 || kept.Copies[0].Trigger != serverapps.CopyBeforeRestore {
		t.Fatalf("%q %v %+v", there.Text("notes"), there.Beside(), kept)
	}

	const address = "http://notes.apps.localhost:8085"
	if d := app(); d.Address != address {
		t.Fatal(d.Address)
	}
	visit := func(path string, cookies ...*http.Cookie) *http.Response {
		r := httptest.NewRequest(http.MethodGet, address+path, nil)
		r.Header.Set("Sec-Fetch-Mode", "navigate")
		for _, c := range cookies {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		a.AppsHandler().ServeHTTP(w, r)
		return w.Result()
	}
	first := visit("/")
	nonce, ok := strings.CutPrefix(first.Header.Get("Location"), "http://localhost:8080/open/notes?n=")
	if !ok {
		t.Fatal(first.StatusCode, first.Header)
	}
	var to struct{ URL string }
	do(http.MethodPost, "/door/notes/enter", map[string]string{"nonce": nonce}, &to)
	in := visit(strings.TrimPrefix(to.URL, address), first.Cookies()...).Cookies()
	opens := func(status int, words string) bool {
		res := visit("/", in...)
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode == status && strings.Contains(string(b), words)
	}
	if !opens(http.StatusOK, "the app") {
		t.Fatal("the page does not open")
	}
	at := "/machines/" + got.Machine
	var uses []machines.Use
	do(http.MethodGet, at+"/uses", nil, &uses)
	if !slices.ContainsFunc(uses, func(u machines.Use) bool { return u.Kind == machines.UseApp && u.ID == "notes" }) {
		t.Errorf("%+v", uses)
	}
	if code, body := ask(http.MethodDelete, at, nil); code != http.StatusConflict || !strings.Contains(body, `"code":"used"`) {
		t.Fatal(code, body)
	}

	line.set(true)
	until("its page says that it is away", func() bool { return opens(http.StatusServiceUnavailable, "cannot be reached") })
	line.set(false)
	until("the page is back", func() bool { return opens(http.StatusOK, "the app") })

	do(http.MethodDelete, at+"?lost=true", nil, nil)
	if !opens(http.StatusServiceUnavailable, "") {
		t.Error("a machine that was removed is asked")
	}
	var j serverapps.ServerJob
	do(http.MethodDelete, "/server-apps/notes", nil, &j)
	ended(&j)
	if d := app(); d.State != serverapps.Removed {
		t.Errorf("%+v", d.ServerApp)
	}
}
