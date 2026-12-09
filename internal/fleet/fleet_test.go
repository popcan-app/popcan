package fleet

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/sidecar"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

type env struct {
	m  *Manager
	p  *fake.Provider
	st *store.Store
}

func newEnv(t *testing.T) *env {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	p := fake.New(func() time.Time { return time.Unix(1_700_000_000, 0) })
	m := New(Options{Provider: p, Queries: st.Q, Now: func() time.Time { return time.Unix(1_700_000_000, 0) }, Pool: PoolLimits{Open: 2, Idle: 1, EventsBuf: 4}})
	t.Cleanup(func() {
		_ = m.Close()
		_ = p.Close()
		_ = st.Close()
	})
	return &env{m: m, p: p, st: st}
}

func (e *env) create(t *testing.T) Device {
	t.Helper()
	d, err := e.m.Create(context.Background(), CreateInput{Name: "Pixel test", Kind: devices.Phone})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestLifecycle(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	d := e.create(t)
	if !devices.ValidID(d.ID) || !strings.HasPrefix(d.ID, "d") || d.State != devices.Stopped || d.Desired != desiredStopped {
		t.Fatalf("created: %+v", d)
	}
	if err := e.m.Start(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	got, err := e.m.Get(ctx, d.ID)
	if err != nil || got.State != devices.Running || got.Desired != desiredRunning {
		t.Fatalf("get: %+v %v", got, err)
	}
	if total, running := e.m.Counts(ctx); total != 1 || running != 1 {
		t.Fatalf("counts %d %d", total, running)
	}
	var disp []deviceapi.Display
	if err := e.m.Do(ctx, d.ID, func(c *deviceapi.Client) error {
		var err error
		disp, err = c.Displays(ctx)
		return err
	}); err != nil || len(disp) == 0 {
		t.Fatalf("displays: %v %v", disp, err)
	}
	if err := e.m.Restart(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.m.Stop(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.m.Do(ctx, d.ID, func(*deviceapi.Client) error { return nil }); !errors.Is(err, ErrNotRunning) {
		t.Fatalf("stopped do: %v", err)
	}
	name := "Renamed"
	if got, err := e.m.Update(ctx, d.ID, UpdateInput{Name: &name}); err != nil || got.Name != name {
		t.Fatalf("rename %+v %v", got, err)
	}
	bad := " "
	if _, err := e.m.Update(ctx, d.ID, UpdateInput{Name: &bad}); !errors.Is(err, devices.ErrInvalid) {
		t.Fatal(err)
	}
	list, err := e.m.List(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("list %v %v", list, err)
	}
	if err := e.m.Delete(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.m.Get(ctx, d.ID); !errors.Is(err, devices.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestNotFoundAndInvalid(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	for _, id := range []string{"", "nope", "../x", "UPPER", strings.Repeat("a", 64)} {
		if err := e.m.Start(ctx, id); !errors.Is(err, devices.ErrNotFound) {
			t.Errorf("%q: %v", id, err)
		}
		if _, err := e.m.Snapshots(ctx, id); !errors.Is(err, devices.ErrNotFound) {
			t.Errorf("%q: %v", id, err)
		}
	}
	for _, in := range []CreateInput{
		{Name: "", Kind: devices.Phone},
		{Name: "x", Kind: "watch"},
		{Name: "x", Kind: devices.Phone, Resources: devices.Resources{MemoryMiB: 10}},
		{Name: "x", Kind: devices.Phone, Identity: map[string]string{"evil": "1"}},
	} {
		if _, err := e.m.Create(ctx, in); !errors.Is(err, devices.ErrInvalid) {
			t.Errorf("%+v: %v", in, err)
		}
	}
	if n, _ := e.st.Q.CountDevices(ctx); n != 0 {
		t.Fatalf("invalid creates stored %d rows", n)
	}
}

func TestMissingWhenProviderLost(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	d := e.create(t)
	if err := e.p.Delete(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	got, err := e.m.Get(ctx, d.ID)
	if err != nil || got.State != devices.Missing {
		t.Fatalf("%+v %v", got, err)
	}
	if err := e.m.Delete(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
}

func TestSnapshots(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	d := e.create(t)
	s, err := e.m.CreateSnapshot(ctx, d.ID, "clean")
	if err != nil {
		t.Fatal(err)
	}
	list, err := e.m.Snapshots(ctx, d.ID)
	if err != nil || len(list) != 1 {
		t.Fatalf("%v %v", list, err)
	}
	if err := e.m.RestoreSnapshot(ctx, d.ID, s.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.m.DeleteSnapshot(ctx, d.ID, s.ID); err != nil {
		t.Fatal(err)
	}
}

func TestPoolBoundsAndReuse(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	d := e.create(t)
	if err := e.m.Start(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	a, ra, err := e.m.Acquire(ctx, d.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, rb, err := e.m.Acquire(ctx, d.ID)
	if err != nil {
		t.Fatal(err)
	}
	short, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	if _, _, err := e.m.Acquire(short, d.ID); !errors.Is(err, ErrBusy) {
		t.Fatalf("third acquire: %v", err)
	}
	ra()
	ra()
	c, rc, err := e.m.Acquire(ctx, d.ID)
	if err != nil || c != a {
		t.Fatalf("idle reuse: %v", err)
	}
	rc()
	rb()
}

func TestEventsFanOut(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	d := e.create(t)
	if err := e.m.Start(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	ch, cancel, err := e.m.Subscribe(ctx, d.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	slow, cancelSlow, _ := e.m.Subscribe(ctx, d.ID)
	defer cancelSlow()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if got, _ := e.m.Get(ctx, d.ID); got.Connected {
			if len(got.Features) == 0 {
				t.Fatal("no features")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("events connection never came up")
		}
		time.Sleep(5 * time.Millisecond)
	}
	for i := range 20 {
		e.p.Device(d.ID).Emit("notification.posted", map[string]int{"n": i})
	}
	select {
	case ev := <-ch:
		if ev.Name != "notification.posted" {
			t.Fatal(ev.Name)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no event")
	}
	time.Sleep(50 * time.Millisecond)
	if n := len(slow); n > 4 {
		t.Fatalf("slow subscriber buffered %d", n)
	}
	cancel()
	cancel()
	if err := e.m.Stop(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	for range slow {
	}
}

func TestUpload(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	d := e.create(t)
	if err := e.m.Start(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	body := bytes.Repeat([]byte("a"), 1000)
	res, err := e.m.Upload(ctx, d.ID, deviceapi.UploadHeader{ID: "base", Name: "base.apk", Size: int64(len(body))}, bytes.NewReader(body))
	if err != nil || res.Size != 1000 {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestRunResumesDesired(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	d := e.create(t)
	if err := e.m.Start(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.p.Stop(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	rctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	wg.Go(func() { e.m.Run(rctx) })
	deadline := time.Now().Add(5 * time.Second)
	for {
		got, _ := e.m.Get(ctx, d.ID)
		if got.State == devices.Running && got.Connected {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("not resumed: %+v", got)
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	wg.Wait()
}

func TestLimit(t *testing.T) {
	e := newEnv(t)
	for range maxDevices {
		e.create(t)
	}
	if _, err := e.m.Create(context.Background(), CreateInput{Name: "x", Kind: devices.Phone}); !errors.Is(err, devices.ErrLimit) {
		t.Fatal(err)
	}
}

func TestPinsPeerAndIsolatesSidecarPort(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	d := e.create(t)
	if err := e.m.Start(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.m.Do(ctx, d.ID, func(*deviceapi.Client) error { return nil }); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	var row db.Device
	for {
		var err error
		row, err = e.st.Q.GetDevice(ctx, d.ID)
		if err != nil {
			t.Fatal(err)
		}
		if row.PeerUid.Valid || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !row.PeerUid.Valid || row.PeerUid.Int64 != 10026 {
		t.Fatalf("peer uid %+v", row.PeerUid)
	}
	pd, err := e.p.Get(ctx, d.ID)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(pd.Endpoint)
	port, _ := strconv.Atoi(u.Port())
	dev := e.p.Device(d.ID)
	for dev.State().Isolated == nil && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := dev.State().Isolated; !slices.Equal(got, netplan.IsolationPorts(port)) || !slices.Contains(got, port) {
		t.Fatalf("isolated %v, want %v", got, netplan.IsolationPorts(port))
	}

	impostor := uint32(10099)
	dev.Update(func(s *deviceapitest.State) { s.SocketUID = &impostor })
	err = e.m.Do(ctx, d.ID, func(*deviceapi.Client) error {
		return e.m.Do(ctx, d.ID, func(*deviceapi.Client) error { return nil })
	})
	if !errors.Is(err, sidecar.ErrPeer) {
		t.Fatalf("impostor socket: %v", err)
	}
}

func TestReadyFollowsHelloAndEvent(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.p.SetInitial(func() deviceapitest.State {
		st := deviceapitest.Default()
		f := false
		st.Ready = &f
		return st
	})
	d := e.create(t)
	if err := e.m.Start(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.m.Do(ctx, d.ID, func(*deviceapi.Client) error { return nil }); err != nil {
		t.Fatal(err)
	}
	got, _ := e.m.Get(ctx, d.ID)
	for wait := time.Now().Add(5 * time.Second); !got.Connected && time.Now().Before(wait); {
		time.Sleep(10 * time.Millisecond)
		got, _ = e.m.Get(ctx, d.ID)
	}
	if !got.Connected || got.Ready {
		t.Fatalf("booting device: %+v", got)
	}
	e.p.Device(d.ID).Emit(deviceapi.EventDeviceReady, map[string]any{})
	deadline := time.Now().Add(5 * time.Second)
	for !got.Ready && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
		got, _ = e.m.Get(ctx, d.ID)
	}
	if !got.Ready {
		t.Fatal("device.ready did not mark the device ready")
	}
}

func TestSideSocketsAreBounded(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	d := e.create(t)
	if err := e.m.Start(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	e.p.Device(d.ID).HandleSocket("logs", func(c net.Conn) {
		_, _ = c.Write([]byte("{\"ok\":true}\n"))
		_, _ = io.Copy(io.Discard, c)
	})
	var open []net.Conn
	for range 6 {
		c, err := e.m.Socket(ctx, d.ID, "logs")
		if err != nil {
			t.Fatal(err)
		}
		open = append(open, c)
	}
	if _, err := e.m.Socket(ctx, d.ID, "logs"); !errors.Is(err, sidecar.ErrBusy) {
		t.Fatalf("seventh socket: %v", err)
	}
	_ = open[0].Close()
	_ = open[0].Close()
	c, err := e.m.Socket(ctx, d.ID, "logs")
	if err != nil {
		t.Fatal(err)
	}
	line := make([]byte, 12)
	if _, err := io.ReadFull(c, line); err != nil || string(line) != "{\"ok\":true}\n" {
		t.Fatalf("%q %v", line, err)
	}
	_ = c.Close()
	if _, err := e.m.Socket(ctx, d.ID, "screen"); err == nil {
		t.Fatal("unhandled socket opened")
	}
	for _, c := range open[1:] {
		_ = c.Close()
	}
}

func TestOnDeleteRunsAfterASuccessfulDelete(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	var got []string
	e.m.OnDelete(func(_ context.Context, id string) { got = append(got, id) })
	e.m.OnDelete(func(_ context.Context, id string) { got = append(got, "second:"+id) })
	d := e.create(t)
	if err := e.m.Delete(ctx, "dnosuch"); !errors.Is(err, devices.ErrNotFound) {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("hooks ran for a failed delete: %v", got)
	}
	if err := e.m.Delete(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []string{d.ID, "second:" + d.ID}) {
		t.Fatalf("hooks %v", got)
	}
}
