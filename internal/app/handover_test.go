package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/admin"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/engine"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/handover"
	"github.com/popcan-app/popcan/internal/machines/machinetest"
	"github.com/popcan-app/popcan/internal/machines/role"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/store"
)

func asideAt(t *testing.T, r role.Role) config.Config {
	t.Helper()
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{DataDir: t.TempDir(), Listen: l.Addr().String()}
	_ = l.Close()
	dir := machineDir(cfg)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	becomes(t, cfg, r)
	return cfg
}

// becomes writes a role as a move would have, whatever was there before.
func becomes(t *testing.T, cfg config.Config, r role.Role) {
	t.Helper()
	b, err := json.Marshal(r)
	if err == nil {
		err = os.WriteFile(filepath.Join(machineDir(cfg), role.File), b, 0o600)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func TestAServerThatNeverMovedBeginsAtOnce(t *testing.T) {
	t.Parallel()
	cfg := config.Config{DataDir: t.TempDir()}
	if aside, err := Aside(t.Context(), cfg, store.NopLogger()); aside || err != nil {
		t.Fatal(aside, err)
	}
	if left, err := os.ReadDir(cfg.DataDir); err != nil || len(left) != 0 {
		t.Fatal(left, err)
	}
	if err := os.MkdirAll(machineDir(cfg), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(machineDir(cfg), role.File), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if aside, err := Aside(t.Context(), cfg, store.NopLogger()); !aside || !errors.Is(err, role.ErrBroken) {
		t.Fatal(aside, err)
	}
	if err := RunHelper(t.Context(), cfg, store.NopLogger()); !errors.Is(err, role.ErrBroken) {
		t.Fatal(err)
	}
}

func TestAServerStandsAsideUntilItIsTheMainOne(t *testing.T) {
	t.Parallel()
	term := machinetest.NewKey(t).Prove(7, "m_atticatticattica")
	cfg := asideAt(t, role.Role{State: role.Helps, Term: term, Name: "<Attic>", Panel: "https://new.example.com", Since: 5})
	var helped atomic.Int32
	s := &aside{cfg: cfg, log: store.NopLogger(), old: &handover.Old{Data: cfg.DataDir, Dir: machineDir(cfg)}, look: 5 * time.Millisecond, rest: 5 * time.Millisecond, help: func(ctx context.Context) error {
		if helped.Add(1) == 1 {
			return errors.New("the engine is not there yet")
		}
		<-ctx.Done()
		return nil
	}, still: func(context.Context) error { return errors.New("this server was not replaced") }}
	type end struct {
		aside bool
		err   error
	}
	over := make(chan end, 1)
	go func() {
		aside, err := s.run(t.Context())
		over <- end{aside, err}
	}()
	get := func(path string) (int, string, http.Header) {
		t.Helper()
		for range 400 {
			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+cfg.Listen+path, nil)
			if err != nil {
				t.Fatal(err)
			}
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				time.Sleep(10 * time.Millisecond)
				continue
			}
			b, err := io.ReadAll(res.Body)
			_ = res.Body.Close()
			if err != nil {
				t.Fatal(err)
			}
			return res.StatusCode, string(b), res.Header
		}
		t.Fatal("no answer")
		return 0, "", nil
	}
	code, text, h := get("/phone")
	if code != http.StatusServiceUnavailable || !strings.Contains(text, `<a href="https://new.example.com">`) || !strings.Contains(text, "&lt;Attic&gt;") || !strings.Contains(text, "take-back") || !strings.Contains(h.Get("Content-Security-Policy"), "default-src 'none'") {
		t.Errorf("%d %s %v", code, text, h)
	}
	var said machines.MainAside
	if code, text, _ = get(machines.AsidePath); code != http.StatusOK || json.Unmarshal([]byte(text), &said) != nil || said.State != "helps" || said.Panel != "https://new.example.com" {
		t.Errorf("%d %s", code, text)
	}
	if code, _, _ = get(wire.LinkPath); code != http.StatusNotFound {
		t.Error("the tunnel is open at a server that gives nothing:", code)
	}
	for range 400 {
		if helped.Load() >= 2 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err := role.Change(machineDir(cfg), role.Role{}, true, time.Now()); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-over:
		if got.aside || got.err != nil || helped.Load() != 2 {
			t.Errorf("%+v after %d", got, helped.Load())
		}
	case <-time.After(20 * time.Second):
		t.Fatal("it never became the main one")
	}
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", cfg.Listen)
	if err != nil {
		t.Fatal("the panel cannot have its port:", err)
	}
	_ = l.Close()
}

func TestAReplacedServerStopsItsPhoneAndApps(t *testing.T) {
	t.Parallel()
	cfg := asideAt(t, role.Role{State: role.Replaced, Term: machinetest.NewKey(t).Prove(7, "m_atticatticattica")})
	var tried atomic.Int32
	ctx, stop := context.WithCancel(t.Context())
	s := &aside{cfg: cfg, log: store.NopLogger(), old: &handover.Old{}, look: 5 * time.Millisecond, rest: time.Millisecond, help: func(context.Context) error {
		t.Error("it helps")
		return nil
	}, still: func(context.Context) error {
		if tried.Add(1) < 3 {
			return errors.New("the engine is not there yet")
		}
		time.AfterFunc(30*time.Millisecond, stop)
		return nil
	}}
	if aside, err := s.run(ctx); !aside || err != nil || tried.Load() != 3 {
		t.Error(aside, err, tried.Load())
	}
}

func TestOnlyTheMainServerMakesLinks(t *testing.T) {
	t.Parallel()
	cfg := asideAt(t, role.Role{State: role.Waits, Job: "sjob_aaaaaaaaaaaaaaaa"})
	for _, purpose := range []string{auth.PurposeSetup, auth.PurposeRecover} {
		if err := PrintLink(t.Context(), cfg, io.Discard, purpose); !errors.Is(err, machines.ErrState) {
			t.Error(purpose, err)
		}
	}
	if _, err := os.Stat(cfg.DatabasePath()); !os.IsNotExist(err) {
		t.Error("a server that is not the main one made a database", err)
	}
	if err := TakeBack(cfg, io.Discard); !errors.Is(err, handover.ErrNothing) {
		t.Error(err)
	}
	becomes(t, cfg, role.Role{State: role.Begun, Term: machinetest.NewKey(t).Prove(7, "m_atticatticattica")})
	if err := RunHelper(t.Context(), cfg, store.NopLogger()); !errors.Is(err, role.ErrNext) {
		t.Error("a helper runs on a server that begins:", err)
	}
}

func TestAServerThatWasCutWhileItBeganAsksTheOthersFirst(t *testing.T) {
	t.Parallel()
	for ago, want := range map[time.Duration]int32{time.Second: 0, time.Hour: 1} {
		cfg := asideAt(t, role.Role{State: role.Waits, Job: "sjob_aaaaaaaaaaaaaaaa"})
		dir, key := machineDir(cfg), machinetest.NewKey(t)
		term := key.Prove(7, "m_atticatticattica")
		begins, err := json.Marshal(wire.MainBegins{Job: "sjob_aaaaaaaaaaaaaaaa", Sum: strings.Repeat("0a", 32), Term: term, Was: "m_homehomehomehome", Key: key.Public(), Address: netip.MustParseAddr("10.77.0.2")})
		if err := errors.Join(
			err, os.WriteFile(cfg.DatabasePath(), nil, 0o600), os.WriteFile(filepath.Join(dir, "begin.json"), begins, 0o600), os.WriteFile(filepath.Join(dir, "swap.json"), []byte("{}"), 0o600),
			role.Change(dir, role.Role{State: role.Begun, Job: "sjob_aaaaaaaaaaaaaaaa", Term: term}, false, time.Now().Add(-ago)),
		); err != nil {
			t.Fatal(err)
		}
		var asked atomic.Int32
		s := &aside{cfg: cfg, log: store.NopLogger(), old: &handover.Old{Data: cfg.DataDir, Dir: dir}, look: 5 * time.Millisecond, rest: 5 * time.Millisecond, meet: func(context.Context) error {
			asked.Add(1)
			return nil
		}}
		if aside, err := s.run(t.Context()); aside || err != nil || asked.Load() != want {
			t.Errorf("after %s: %v %v, asked %d times", ago, aside, err, asked.Load())
		}
	}
}

func TestTakeBackSaysWhichDataThereIs(t *testing.T) {
	t.Parallel()
	for state, want := range map[role.State]string{role.Helps: "from before the move", role.Replaced: "when the other server took over"} {
		key := machinetest.NewKey(t)
		cfg := config.Config{DataDir: t.TempDir()}
		dir := machineDir(cfg)
		term, err := json.Marshal(key.Prove(6, "m_homehomehomehome"))
		if err != nil {
			t.Fatal(err)
		}
		if err := errors.Join(
			os.MkdirAll(dir, 0o700), os.WriteFile(cfg.DatabasePath(), nil, 0o600), os.WriteFile(filepath.Join(dir, "main.key"), []byte(key.Open()), 0o600),
			os.WriteFile(filepath.Join(dir, "term.json"), term, 0o600),
		); err != nil {
			t.Fatal(err)
		}
		now := role.Role{State: state, Term: key.Prove(7, "m_atticatticattica")}
		steps := []role.State{role.Replaced}
		if state == role.Helps {
			steps = []role.State{role.Frozen, role.Given, role.Helps}
		}
		for _, s := range steps {
			now.State = s
			if err := role.Change(dir, now, false, time.Now()); err != nil {
				t.Fatal(err)
			}
		}
		var out strings.Builder
		if err := TakeBack(cfg, &out); err != nil || !strings.Contains(out.String(), want) {
			t.Errorf("%s: %q %v", state, out.String(), err)
		}
	}
}

func TestWhatOnlyTheMainServerRunsIsStopped(t *testing.T) {
	t.Parallel()
	var stopped []string
	var refuse atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/containers/json"):
			list := "[]"
			for _, label := range []string{"app.popcan.tunnel", "app.popcan.agent", "app.popcan.backup"} {
				if strings.Contains(r.URL.Query().Get("filters"), `"`+label+`"`) {
					list = `[{"Id":"` + label + `"}]`
				}
			}
			_, _ = io.WriteString(w, list)
		case strings.HasSuffix(r.URL.Path, "/stop"):
			if refuse.Load() {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			stopped = append(stopped, strings.Split(r.URL.Path, "/")[len(strings.Split(r.URL.Path, "/"))-2])
			w.WriteHeader(http.StatusNotModified)
		default:
			_, _ = io.WriteString(w, `{"ApiVersion":"1.44","MinAPIVersion":"1.24"}`)
		}
	}))
	t.Cleanup(srv.Close)
	e := engine.Over(func(ctx context.Context) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", srv.Listener.Addr().String())
	})
	off := serverOff(e)
	if err := off(t.Context()); err != nil || strings.Join(stopped, " ") != "app.popcan.tunnel app.popcan.agent app.popcan.backup" {
		t.Error(stopped, err)
	}
	refuse.Store(true)
	if off(t.Context()) == nil {
		t.Error("a tunnel that goes on counts as off")
	}
}

func TestTheNewPanelIsAskedForItsRole(t *testing.T) {
	t.Parallel()
	state := "waits"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != machines.AsidePath {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(machines.MainAside{State: state})
	}))
	t.Cleanup(srv.Close)
	reach := reachesPanel(srv.Client())
	if err := reach(t.Context(), srv.URL+"/"); err != nil {
		t.Error(err)
	}
	state = "main"
	if err := reach(t.Context(), srv.URL); err == nil {
		t.Error("another Popcan at that address was taken for the new server")
	}
}

func TestWhatAServerThatStandsAsideSays(t *testing.T) {
	t.Parallel()
	now := time.Unix(1_800_000_000, 0)
	for _, x := range []struct {
		state role.State
		ago   time.Duration
		back  bool
		says  string
	}{
		{role.Frozen, time.Hour, false, "Popcan is moving"},
		{role.Given, time.Minute, false, "Popcan is moving"},
		{role.Given, time.Hour, true, "Nobody took over yet"},
		{role.Helps, time.Minute, true, "Popcan moved to Attic"},
		{role.Replaced, time.Minute, true, "Another server took over"},
		{role.Waits, time.Hour, false, "This server helps your Popcan"},
	} {
		got := standing(role.Role{State: x.state, Name: "Attic", Since: now.Add(-x.ago).Unix(), Panel: "http://192.168.1.30:8080"}, nil, now)
		if got.Title != x.says || strings.Contains(got.Back, takeBackCommand) != x.back {
			t.Errorf("%s: %+v", x.state, got)
		}
	}
	if got := standing(role.Role{State: role.Replaced}, nil, now); !strings.Contains(got.Text, "do not sign in there") || !strings.Contains(got.Join, "popcan-join <address of the panel> <code>") {
		t.Error(got.Text)
	}
}

func TestTheOldServerSaysWhatHappensWhenTheOtherOneIsSilent(t *testing.T) {
	t.Parallel()
	now := time.Unix(1_800_000_000, 0)
	r := role.Role{State: role.Given, Name: "Attic", Since: now.Add(-time.Minute).Unix(), Panel: "http://192.168.1.30:8080"}
	if w := (&handover.Waiting{Heard: now.Add(-31 * time.Second)}); silent(r, w, now) != w || silent(r, w, now.Add(-2*time.Second)) != nil || silent(role.Role{State: role.Helps}, w, now) != nil {
		t.Error("the page does not say after 30 seconds, and only while it waits, that the other server is silent")
	}
	got := standing(r, &handover.Waiting{Back: now.Add(110 * time.Second)}, now)
	if !strings.Contains(got.Text, "in about 2 minutes") || got.Back != "" || got.Panel != "" || !got.Again {
		t.Errorf("%+v", got)
	}
	got = standing(r, &handover.Waiting{Asked: true}, now)
	if !strings.Contains(got.Text, "does not take over by itself") || !strings.Contains(got.Back, takeBackCommand) || !got.Again {
		t.Errorf("%+v", got)
	}
}

func TestAMoveSaysThatABackupIsInItsWay(t *testing.T) {
	t.Parallel()
	for busy, want := range map[string]error{admin.BusyBackup: machines.ErrCopying, admin.BusyPhone: machines.ErrState, "": nil} {
		if err := quiet(busy, true); !errors.Is(err, want) {
			t.Errorf("%q: %v", busy, err)
		}
	}
	if err := quiet("", false); !errors.Is(err, machines.ErrState) {
		t.Error(err)
	}
}
