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

func TestITMoveThereAndBackBetweenTwoEngines(t *testing.T) {
	share := os.Getenv("POPCAN_IT_FAR")
	if share == "" {
		t.Skip("POPCAN_IT_FAR is not set (scripts/it-backup.sh runs this test in a container)")
	}
	ctx := t.Context()
	cfg := config.Config{DataDir: t.TempDir(), Listen: ":0"}
	db := storetest.In(t, cfg.DataDir)
	a, err := Build(ctx, cfg, db, store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	err = errors.Join(a.Settings.Set(ctx, "devices.provider", "fake"), a.Settings.Set(ctx, machines.Setting, "true"), a.Settings.Set(ctx, "server.origin", "http://panel.example.com"))
	a.Close()
	if err != nil {
		t.Fatal(err)
	}
	facts := func(context.Context) wire.Facts {
		return wire.Facts{
			Protocol: wire.Protocol, Version: Version, Arch: runtime.GOARCH, CPUs: 4, Binder: "binder", Memory: 8 << 30, MemoryFree: 4 << 30, Disk: 100 << 30, DiskFree: 50 << 30,
		}
	}
	var here *housed
	if a, err = Build(ctx, cfg, db, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn})), func(a *App) {
		a.machines.facts = facts
		a.machines.around = func(p *fake.Provider) devices.Provider {
			here = newHoused(t, "near", engine.DefaultSocket, p)
			return here
		}
	}); err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	owner := apitest.SetUp(t, a.Store)
	panel := httptest.NewServer(a.Handler())
	defer panel.Close()

	do := func(method, path string, in, out any) {
		t.Helper()
		b, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(method, "http://panel.example.com/api/v1"+path, bytes.NewReader(b))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set(api.CSRFHeader, "1")
		r.AddCookie(&http.Cookie{Name: api.SessionCookie, Value: owner})
		w := httptest.NewRecorder()
		a.Handler().ServeHTTP(w, r)
		if w.Code >= http.StatusBadRequest {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body)
		}
		if out != nil {
			if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}
	until := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(3 * time.Minute); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
			if ok() {
				return
			}
		}
		t.Fatalf("never: %s", what)
	}

	line := &cable{to: panel.Listener.Addr().String()}
	client := &http.Client{Transport: &http.Transport{DialContext: line.dial}}
	open := helper.Through(link.HelperOptions{HTTP: client, Bind: machinetest.NewNet(1).Bind(netip.MustParseAddrPort("198.51.100.2:20001"))})
	fakeThere := fake.New(nil)
	defer func() { _ = fakeThere.Close() }()
	there := newHoused(t, "far", filepath.Join(share, "podman.sock"), fakeThere)
	var code machines.NewCode
	do(http.MethodPost, "/machine-codes", nil, &code)
	word := strings.Fields(code.Command)
	dir, wishes := filepath.Join(t.TempDir(), "machine"), filepath.Join(t.TempDir(), "host")
	got, err := helper.Join(ctx, helper.Joining{Dir: dir, Wishes: wishes, Open: open, Facts: facts, HTTP: client, Phone: there}, word[1], word[2])
	if err != nil {
		t.Fatal(err)
	}
	runs, stop := context.WithCancel(ctx)
	ended := make(chan error, 1)
	go func() {
		ended <- helper.Run(runs, helper.Options{Dir: dir, Wishes: wishes, Phone: there, Open: open, Facts: facts})
	}()
	defer func() { stop(); <-ended }()
	until("the machine works", func() bool {
		var d machines.ServerDetail
		do(http.MethodGet, "/machines/"+got.Machine, nil, &d)
		return d.State == machines.Works
	})

	works := func() bool {
		var d fleet.Device
		do(http.MethodGet, "/device", nil, &d)
		return d.State == devices.Running && d.Connected && d.Ready && d.Away == nil
	}
	moved := func() machines.PhoneMoveState {
		t.Helper()
		var s machines.PhoneMoveState
		until("the move ends", func() bool {
			s = machines.PhoneMoveState{}
			do(http.MethodGet, "/device/move", nil, &s)
			return s.Job.Status != "running"
		})
		if s.Job.Status != "done" || s.Job.Bytes == 0 {
			t.Fatalf("%+v", s.Job)
		}
		until("the phone works after its move", works)
		return s
	}
	same := func(got, want []string) {
		t.Helper()
		if !slices.Equal(got, want) {
			t.Fatalf("there\n%s\nnot\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}

	do(http.MethodPost, "/device/start", nil, nil)
	until("the phone runs here", works)
	here.put(t, map[string][]byte{"app/note": []byte("made here"), "app/big": bytes.Repeat([]byte("0123456789abcdef"), 1<<20)})
	was := here.holds(t)
	if len(was) != 2 {
		t.Fatal(was)
	}

	do(http.MethodPost, "/device/move", map[string]string{"machine": got.Machine}, nil)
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
	do(http.MethodPost, "/device/move/back", nil, nil)
	moved()
	here.is(t, devices.Running)
	there.is(t, devices.Stopped)
	if here.tried.Load() != 1 || here.kept.Load() != 1 || here.real.OnTrial(fleet.PhoneID) {
		t.Fatalf("%d trials, %d confirmed", here.tried.Load(), here.kept.Load())
	}
	same(here.holds(t), was)
}
