//go:build it

package app

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/docker"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/engine"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/helper"
	"github.com/popcan-app/popcan/internal/machines/link"
	"github.com/popcan-app/popcan/internal/machines/machinetest"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/storetest"
)

// housed is the fake phone with containers, data, trials and copies on a real engine. Only what the phone itself answers
// is made up.
type housed struct {
	*fake.Provider
	real   *docker.Provider
	engine *engine.Engine
	// tried and kept count the trials that began and those that were confirmed while they went on.
	tried, kept atomic.Int32
	// silent is a phone whose containers run and that says nothing.
	silent atomic.Bool
	spec   devices.Spec
}

func newHoused(t *testing.T, name, socket string, p *fake.Provider) *housed {
	t.Helper()
	dir, err := os.MkdirTemp(filepath.Join(os.Getenv("POPCAN_IT_FAR"), "data"), name+"-")
	if err != nil {
		t.Fatal(err)
	}
	binders := filepath.Join(dir, "devices")
	if err := os.WriteFile(binders, []byte("Character devices:\n511 binder\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	inner, outer := "popcan-it-"+name, "popcan-it-"+name+"-uplink"
	h := &housed{Provider: p, engine: engine.New(socket), real: docker.New(func(context.Context) docker.Config {
		return docker.Config{
			Socket: socket, Image: os.Getenv("POPCAN_IT_PHONE_IMAGE"), SidecarImage: os.Getenv("POPCAN_IT_SIDECAR_IMAGE"), Dir: filepath.Join(dir, "phone"), ProcDevices: binders,
			Network: inner, Uplink: outer, Log: slog.New(slog.NewTextHandler(os.Stderr, nil)),
		}
	}, nil)}
	ctx := context.WithoutCancel(t.Context())
	if err := h.real.Delete(ctx, fleet.PhoneID); err != nil && !errors.Is(err, devices.ErrNotFound) {
		t.Fatal(err)
	}
	watch, stop := context.WithCancel(ctx)
	over := make(chan struct{})
	go func() { defer close(over); h.real.WatchTrials(watch) }()
	t.Cleanup(func() {
		stop()
		<-over
		_ = h.real.Delete(ctx, fleet.PhoneID)
		for _, n := range []string{inner, outer} {
			_ = h.engine.Do(ctx, http.MethodDelete, "/networks/"+n, nil, nil, nil)
		}
		_ = os.RemoveAll(dir)
	})
	return h
}

func (h *housed) Create(ctx context.Context, s devices.Spec) (devices.Device, error) {
	if _, err := h.real.Create(ctx, s); err != nil {
		return devices.Device{}, err
	}
	h.spec = s
	return h.Provider.Create(ctx, s)
}

func (h *housed) Get(ctx context.Context, id string) (devices.Device, error) {
	is, err := h.real.Get(ctx, id)
	if err != nil {
		return devices.Device{}, err
	}
	d, err := h.Provider.Get(ctx, id)
	d.State = is.State
	return d, err
}

func (h *housed) DataID(ctx context.Context, id string) (string, error) {
	return h.real.DataID(ctx, id)
}

func (h *housed) HasImage(ctx context.Context) (bool, error) { return h.real.HasImage(ctx) }

func (h *housed) FetchImage(ctx context.Context, said func(devices.Fetched)) error {
	return h.real.FetchImage(ctx, said)
}

func (h *housed) Start(ctx context.Context, id string) error {
	if err := h.real.Start(ctx, id); err != nil {
		return err
	}
	return h.Provider.Start(ctx, id)
}

func (h *housed) Stop(ctx context.Context, id string) error {
	return errors.Join(h.real.Stop(ctx, id), h.Provider.Stop(ctx, id))
}

func (h *housed) Delete(ctx context.Context, id string) error {
	return errors.Join(h.real.Delete(ctx, id), h.Provider.Delete(ctx, id))
}

func (h *housed) StartOnTrial(ctx context.Context, id string, most time.Duration) error {
	if err := h.real.StartOnTrial(ctx, id, most); err != nil {
		return err
	}
	if h.real.OnTrial(id) {
		h.tried.Add(1)
	}
	if h.silent.Load() {
		return nil
	}
	return h.Provider.Start(ctx, id)
}

func (h *housed) ConfirmTrial(ctx context.Context, id string) error {
	on := h.real.OnTrial(id)
	err := h.real.ConfirmTrial(ctx, id)
	if err == nil && on && !h.real.OnTrial(id) {
		h.kept.Add(1)
	}
	return err
}

func (h *housed) StartCarry(ctx context.Context, id string, c devices.Carry) (devices.Dial, error) {
	return h.real.StartCarry(ctx, id, c)
}

func (h *housed) EndCarry(ctx context.Context, id, job string) error {
	return h.real.EndCarry(ctx, id, job)
}

func (h *housed) Mark(ctx context.Context, id string) (devices.Mark, error) {
	return h.real.Mark(ctx, id)
}

func (h *housed) Used(ctx context.Context, id string, number int64) error {
	return h.real.Used(ctx, id, number)
}

func (h *housed) Whole(ctx context.Context, id, job string) error { return h.real.Whole(ctx, id, job) }

func (h *housed) DropCarry(ctx context.Context, id string) error { return h.real.DropCarry(ctx, id) }

const itPhone = "/containers/popcan-" + fleet.PhoneID

func (h *housed) put(t *testing.T, files map[string][]byte) {
	t.Helper()
	var b bytes.Buffer
	w := tar.NewWriter(&b)
	for name, data := range files {
		if err := w.WriteHeader(&tar.Header{Name: name, Mode: 0o640, Uid: 10123, Gid: 10123, Size: int64(len(data)), ModTime: time.Unix(1700000000, 0)}); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := h.engine.Raw(t.Context(), http.MethodPut, itPhone+"/archive", url.Values{"path": {"/data"}}, b.Bytes(), "application/x-tar"); err != nil {
		t.Fatal(err)
	}
}

// holds lists the data of the phone without what the made-up one writes while it runs.
func (h *housed) holds(t *testing.T) []string {
	t.Helper()
	res, err := h.engine.Request(t.Context(), http.MethodGet, itPhone+"/archive", url.Values{"path": {"/data"}}, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out []string
	r := tar.NewReader(res.Body)
	for {
		x, err := r.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(x.Name, "/busy") || x.Typeflag != tar.TypeReg {
			continue
		}
		sum := sha256.New()
		if _, err := io.Copy(sum, r); err != nil {
			t.Fatal(err)
		}
		out = append(out, fmt.Sprintf("%s %o %d %d %x", x.Name, x.Mode, x.Size, x.ModTime.Unix(), sum.Sum(nil)))
	}
	slices.Sort(out)
	return out
}

func (h *housed) is(t *testing.T, want devices.State) {
	t.Helper()
	if d, err := h.real.Get(t.Context(), fleet.PhoneID); err != nil || d.State != want {
		t.Fatalf("the phone is %q, not %q: %v", d.State, want, err)
	}
	if err := h.engine.Do(t.Context(), http.MethodGet, itPhone+"-carry/json", nil, nil, nil); !errors.Is(err, engine.ErrMissing) {
		t.Fatal("a container of the copy stays:", err)
	}
}

// pair is a server and a helper, each with a phone on an engine of its own.
type pair struct {
	t           *testing.T
	a           *App
	stop        context.CancelFunc
	cfg         config.Config
	db          string
	handler     atomic.Pointer[http.Handler]
	owner       string
	here, there *housed
	machine     string
	trial       time.Duration
}

func (x *pair) build() {
	x.t.Helper()
	ctx, stop := context.WithCancel(context.WithoutCancel(x.t.Context()))
	x.stop = stop
	a, err := Build(ctx, x.cfg, x.db, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn})), func(a *App) {
		a.machines.facts, a.machines.trial = itFacts, x.trial
		a.machines.around = func(p *fake.Provider) devices.Provider {
			if x.here == nil {
				x.here = newHoused(x.t, "near", engine.DefaultSocket, p)
				return x.here
			}
			if _, err := p.Create(context.WithoutCancel(x.t.Context()), x.here.spec); err != nil {
				x.t.Error(err)
			}
			x.here.Provider = p
			return x.here
		}
	})
	if err != nil {
		x.t.Fatal(err)
	}
	x.a = a
	h := a.Handler()
	x.handler.Store(&h)
}

// down ends the server as the end of its process does.
func (x *pair) down() {
	x.a.Close()
	x.stop()
}

func itFacts(context.Context) wire.Facts {
	return wire.Facts{
		Protocol: wire.Protocol, Version: Version, Arch: runtime.GOARCH, CPUs: 4, Binder: "binder", Memory: 8 << 30, MemoryFree: 4 << 30, Disk: 100 << 30, DiskFree: 50 << 30,
	}
}

func (x *pair) do(method, path string, in, out any) {
	x.t.Helper()
	b, err := json.Marshal(in)
	if err != nil {
		x.t.Fatal(err)
	}
	r := httptest.NewRequest(method, "http://panel.example.com/api/v1"+path, bytes.NewReader(b))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set(api.CSRFHeader, "1")
	r.AddCookie(&http.Cookie{Name: api.SessionCookie, Value: x.owner})
	w := httptest.NewRecorder()
	(*x.handler.Load()).ServeHTTP(w, r)
	if w.Code >= http.StatusBadRequest {
		x.t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body)
	}
	if out != nil {
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
			x.t.Fatal(err)
		}
	}
}

func (x *pair) until(what string, ok func() bool) {
	x.t.Helper()
	for end := time.Now().Add(3 * time.Minute); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if ok() {
			return
		}
	}
	x.t.Fatalf("never: %s", what)
}

func (x *pair) works() bool {
	var d fleet.Device
	x.do(http.MethodGet, "/device", nil, &d)
	return d.State == devices.Running && d.Connected && d.Ready && d.Away == nil
}

func (x *pair) ends() machines.PhoneMoveState {
	x.t.Helper()
	var s machines.PhoneMoveState
	x.until("the move ends", func() bool {
		s = machines.PhoneMoveState{}
		x.do(http.MethodGet, "/device/move", nil, &s)
		return s.Job.Status != "running"
	})
	return s
}

func paired(t *testing.T, trial time.Duration) *pair {
	t.Helper()
	share := os.Getenv("POPCAN_IT_FAR")
	if share == "" {
		t.Skip("POPCAN_IT_FAR is not set (scripts/it-backup.sh runs this test in a container)")
	}
	ctx := context.WithoutCancel(t.Context())
	x := &pair{t: t, cfg: config.Config{DataDir: t.TempDir(), Listen: ":0"}, trial: trial}
	x.db = storetest.In(t, x.cfg.DataDir)
	a, err := Build(ctx, x.cfg, x.db, store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	err = errors.Join(a.Settings.Set(ctx, "devices.provider", "fake"), a.Settings.Set(ctx, machines.Setting, "true"), a.Settings.Set(ctx, "server.origin", "http://panel.example.com"))
	a.Close()
	if err != nil {
		t.Fatal(err)
	}
	x.build()
	t.Cleanup(x.down)
	x.owner = apitest.SetUp(t, x.a.Store)
	panel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { (*x.handler.Load()).ServeHTTP(w, r) }))
	t.Cleanup(panel.Close)

	line := &cable{to: panel.Listener.Addr().String()}
	client := &http.Client{Transport: &http.Transport{DialContext: line.dial}}
	open := helper.Through(link.HelperOptions{HTTP: client, Bind: machinetest.NewNet(1).Bind(netip.MustParseAddrPort("198.51.100.2:20001"))})
	fakeThere := fake.New(nil)
	t.Cleanup(func() { _ = fakeThere.Close() })
	x.there = newHoused(t, "far", filepath.Join(share, "podman.sock"), fakeThere)
	var code machines.NewCode
	x.do(http.MethodPost, "/machine-codes", nil, &code)
	word := strings.Fields(code.Command)
	dir, wishes := filepath.Join(t.TempDir(), "machine"), filepath.Join(t.TempDir(), "host")
	got, err := helper.Join(ctx, helper.Joining{Dir: dir, Wishes: wishes, Open: open, Facts: itFacts, HTTP: client, Phone: x.there}, word[1], word[2])
	if err != nil {
		t.Fatal(err)
	}
	x.machine = got.Machine
	runs, stop := context.WithCancel(ctx)
	ended := make(chan error, 1)
	go func() {
		ended <- helper.Run(runs, helper.Options{Dir: dir, Wishes: wishes, Phone: x.there, Open: open, Facts: itFacts})
	}()
	t.Cleanup(func() { stop(); <-ended })
	x.until("the machine works", func() bool {
		var d machines.ServerDetail
		x.do(http.MethodGet, "/machines/"+x.machine, nil, &d)
		return d.State == machines.Works
	})
	return x
}

func TestITMoveThereAndBackBetweenTwoEngines(t *testing.T) {
	x := paired(t, 0)
	here, there := x.here, x.there
	moved := func() machines.PhoneMoveState {
		t.Helper()
		s := x.ends()
		if s.Job.Status != "done" || s.Job.Bytes == 0 {
			t.Fatalf("%+v", s.Job)
		}
		x.until("the phone works after its move", x.works)
		return s
	}
	same := func(got, want []string) {
		t.Helper()
		if !slices.Equal(got, want) {
			t.Fatalf("there\n%s\nnot\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}

	x.do(http.MethodPost, "/device/start", nil, nil)
	x.until("the phone runs here", x.works)
	here.put(t, map[string][]byte{"app/note": []byte("made here"), "app/big": bytes.Repeat([]byte("0123456789abcdef"), 1<<20)})
	was := here.holds(t)
	if len(was) != 2 {
		t.Fatal(was)
	}

	x.do(http.MethodPost, "/device/move", map[string]string{"machine": x.machine}, nil)
	if s := moved(); s.Back == nil || s.Back.Machine != s.Job.From {
		t.Fatalf("no way back: %+v", s.Back)
	}
	here.is(t, devices.Stopped)
	there.is(t, devices.Running)
	if there.tried.Load() != 1 || there.kept.Load() != 1 || there.real.OnTrial(fleet.PhoneID) {
		t.Fatalf("%d trials, %d confirmed", there.tried.Load(), there.kept.Load())
	}
	same(there.holds(t), was)

	there.put(t, map[string][]byte{"app/note": []byte("changed there"), "app/more": []byte("made there")})
	was = there.holds(t)
	x.do(http.MethodPost, "/device/move/back", nil, nil)
	moved()
	here.is(t, devices.Running)
	there.is(t, devices.Stopped)
	if here.tried.Load() != 1 || here.kept.Load() != 1 || here.real.OnTrial(fleet.PhoneID) {
		t.Fatalf("%d trials, %d confirmed", here.tried.Load(), here.kept.Load())
	}
	same(here.holds(t), was)
}

func TestITMoveTrialEndsWhileTheServerIsAway(t *testing.T) {
	const trial = 30 * time.Second
	x := paired(t, trial)
	x.do(http.MethodPost, "/device/start", nil, nil)
	x.until("the phone runs here", x.works)
	x.here.put(t, map[string][]byte{"app/note": []byte("made here")})
	was := x.here.holds(t)
	x.there.silent.Store(true)
	x.do(http.MethodPost, "/device/move", map[string]string{"machine": x.machine}, nil)
	x.until("the phone runs there on trial", func() bool { return x.there.tried.Load() == 1 })
	began := time.Now()
	x.down()
	x.here.is(t, devices.Stopped)
	x.there.is(t, devices.Running)
	for end := began.Add(trial + time.Minute); ; time.Sleep(200 * time.Millisecond) {
		d, err := x.there.real.Get(t.Context(), fleet.PhoneID)
		if err != nil {
			t.Fatal(err)
		}
		if d.State != devices.Running && !x.there.real.OnTrial(fleet.PhoneID) {
			break
		}
		if time.Now().After(end) {
			t.Fatal("a phone nobody asked about runs on")
		}
	}
	took := time.Since(began)
	t.Log("the trial of", trial, "ended after", took)
	if took < trial-10*time.Second || took > trial+25*time.Second || x.there.kept.Load() != 0 {
		t.Fatal(took, x.there.kept.Load())
	}
	x.build()
	if s := x.ends(); s.Job.Status != "back" || s.Job.Code == "" {
		t.Fatalf("%+v", s.Job)
	}
	x.until("the phone runs here again", x.works)
	x.here.is(t, devices.Running)
	if got := x.here.holds(t); !slices.Equal(got, was) {
		t.Fatal(got, was)
	}
}
