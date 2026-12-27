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
	"sync"
	"sync/atomic"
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
	d, err := e.m.Get(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestLifecycle(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	d := e.create(t)
	if d.ID != PhoneID || d.State != devices.Stopped || d.Desired != desiredStopped {
		t.Fatalf("initial: %+v", d)
	}
	if err := e.m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	got, err := e.m.Get(ctx)
	if err != nil || got.State != devices.Running || got.Desired != desiredRunning {
		t.Fatalf("get: %+v %v", got, err)
	}
	var disp []deviceapi.Display
	if err := e.m.Do(ctx, func(c *deviceapi.Client) error {
		var err error
		disp, err = c.Displays(ctx)
		return err
	}); err != nil || len(disp) == 0 {
		t.Fatalf("displays: %v %v", disp, err)
	}
	if err := e.m.Restart(ctx); err != nil {
		t.Fatal(err)
	}
	if err := e.m.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	if err := e.m.Do(ctx, func(*deviceapi.Client) error { return nil }); !errors.Is(err, ErrNotRunning) {
		t.Fatalf("stopped do: %v", err)
	}
	name := "Renamed"
	if got, err := e.m.Update(ctx, UpdateInput{Name: &name}); err != nil || got.Name != name {
		t.Fatalf("rename %+v %v", got, err)
	}
	bad := " "
	if _, err := e.m.Update(ctx, UpdateInput{Name: &bad}); !errors.Is(err, devices.ErrInvalid) {
		t.Fatal(err)
	}
	if _, err := e.m.Update(ctx, UpdateInput{Resources: &devices.Resources{MemoryMiB: 10}}); !errors.Is(err, devices.ErrInvalid) {
		t.Fatal(err)
	}
}

func TestMissingWhenProviderLost(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	if err := e.m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := e.p.Delete(ctx, PhoneID); err != nil {
		t.Fatal(err)
	}
	got, err := e.m.Get(ctx)
	if err != nil || got.State != devices.Missing {
		t.Fatalf("%+v %v", got, err)
	}
	if err := e.m.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	got, err = e.m.Get(ctx)
	if err != nil || got.State != devices.Stopped {
		t.Fatalf("%+v %v", got, err)
	}
	if err := e.m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	got, err = e.m.Get(ctx)
	if err != nil || got.State != devices.Running {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestSnapshots(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	_ = e.create(t)
	if list, err := e.m.Snapshots(ctx); err != nil || len(list) != 0 {
		t.Fatalf("before container: %v %v", list, err)
	}
	s, err := e.m.CreateSnapshot(ctx, "clean")
	if err != nil {
		t.Fatal(err)
	}
	list, err := e.m.Snapshots(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("%v %v", list, err)
	}
	if err := e.m.RestoreSnapshot(ctx, s.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.m.DeleteSnapshot(ctx, s.ID); err != nil {
		t.Fatal(err)
	}
}

func TestPoolBoundsAndReuse(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	_ = e.create(t)
	if err := e.m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	a, ra, err := e.m.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_, rb, err := e.m.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	short, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	if _, _, err := e.m.Acquire(short); !errors.Is(err, ErrBusy) {
		t.Fatalf("third acquire: %v", err)
	}
	ra()
	ra()
	c, rc, err := e.m.Acquire(ctx)
	if err != nil || c != a {
		t.Fatalf("idle reuse: %v", err)
	}
	rc()
	rb()
}

func TestApartHoldsUpNobody(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	_ = e.create(t)
	if err := e.m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	var kept *deviceapi.Client
	if err := e.m.Apart(ctx, func(c *deviceapi.Client) error {
		kept = c
		for range 2 {
			_, release, err := e.m.Acquire(ctx)
			if err != nil {
				return err
			}
			defer release()
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if kept.Err() == nil {
		t.Fatal("the connection stayed open")
	}
	for range maxApart {
		hold := make(chan struct{})
		began := make(chan struct{})
		go func() { _ = e.m.Apart(ctx, func(*deviceapi.Client) error { close(began); <-hold; return nil }) }()
		<-began
		defer close(hold)
	}
	short, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	if err := e.m.Apart(short, func(*deviceapi.Client) error { return nil }); !errors.Is(err, ErrBusy) {
		t.Fatal(err)
	}
}

func TestEventsFanOut(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	d := e.create(t)
	if err := e.m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	ch, cancel, err := e.m.Subscribe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	slow, cancelSlow, _ := e.m.Subscribe(ctx)
	defer cancelSlow()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if got, _ := e.m.Get(ctx); got.Connected {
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
	if err := e.m.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	for range slow {
	}
}

func TestUpload(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	_ = e.create(t)
	if err := e.m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	body := bytes.Repeat([]byte("a"), 1000)
	counted := false
	res, err := e.m.Upload(ctx, deviceapi.UploadHeader{ID: "base", Name: "base.apk", Size: int64(len(body))}, io.TeeReader(bytes.NewReader(body), watching(func() { counted = counted || e.m.Streaming() })))
	if err != nil || res.Size != 1000 {
		t.Fatalf("%+v %v", res, err)
	}
	if !counted || e.m.Streaming() {
		t.Fatal("an upload does not count while it goes on, or still does after it")
	}
}

func TestRunResumesDesired(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	d := e.create(t)
	if err := e.m.Start(ctx); err != nil {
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
		got, _ := e.m.Get(ctx)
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

type unreachable struct {
	*fake.Provider
	down atomic.Bool
}

func (u *unreachable) Get(ctx context.Context, id string) (devices.Device, error) {
	if u.down.Load() {
		return devices.Device{}, errors.New("permission denied")
	}
	return u.Provider.Get(ctx, id)
}

func TestRunResumesOnceTheEngineAnswers(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	d := e.create(t)
	if err := e.m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := e.p.Stop(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	u := &unreachable{Provider: e.p}
	u.down.Store(true)
	e.m.p, e.m.tick = u, 10*time.Millisecond
	rctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	wg.Go(func() { e.m.Run(rctx) })
	defer func() { cancel(); wg.Wait() }()
	time.Sleep(50 * time.Millisecond)
	u.down.Store(false)
	deadline := time.Now().Add(5 * time.Second)
	for {
		got, _ := e.m.Get(ctx)
		if got.State == devices.Running {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the phone stayed down after the engine came back: %+v", got)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestPinsPeerAndIsolatesSidecarPort(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	d := e.create(t)
	if err := e.m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := e.m.Do(ctx, func(*deviceapi.Client) error { return nil }); err != nil {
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
	err = e.m.Do(ctx, func(*deviceapi.Client) error {
		return e.m.Do(ctx, func(*deviceapi.Client) error { return nil })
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
	if err := e.m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := e.m.Do(ctx, func(*deviceapi.Client) error { return nil }); err != nil {
		t.Fatal(err)
	}
	got, _ := e.m.Get(ctx)
	for wait := time.Now().Add(5 * time.Second); !got.Connected && time.Now().Before(wait); {
		time.Sleep(10 * time.Millisecond)
		got, _ = e.m.Get(ctx)
	}
	if !got.Connected || got.Ready {
		t.Fatalf("booting device: %+v", got)
	}
	e.p.Device(d.ID).Emit(deviceapi.EventDeviceReady, map[string]any{})
	deadline := time.Now().Add(5 * time.Second)
	for !got.Ready && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
		got, _ = e.m.Get(ctx)
	}
	if !got.Ready {
		t.Fatal("device.ready did not mark the device ready")
	}
}

func TestSideSocketsAreBounded(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	d := e.create(t)
	if err := e.m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	e.p.Device(d.ID).HandleSocket("logs", func(c net.Conn) {
		_, _ = c.Write([]byte("{\"ok\":true}\n"))
		_, _ = io.Copy(io.Discard, c)
	})
	if e.m.Streaming() {
		t.Fatal("a socket is open before anybody asked for one")
	}
	var open []net.Conn
	for range 6 {
		c, err := e.m.Socket(ctx, "logs")
		if err != nil {
			t.Fatal(err)
		}
		open = append(open, c)
	}
	if _, err := e.m.Socket(ctx, "logs"); !errors.Is(err, sidecar.ErrBusy) {
		t.Fatalf("seventh socket: %v", err)
	}
	_ = open[0].Close()
	_ = open[0].Close()
	c, err := e.m.Socket(ctx, "logs")
	if err != nil {
		t.Fatal(err)
	}
	line := make([]byte, 12)
	if _, err := io.ReadFull(c, line); err != nil || string(line) != "{\"ok\":true}\n" {
		t.Fatalf("%q %v", line, err)
	}
	_ = c.Close()
	if _, err := e.m.Socket(ctx, "screen"); err == nil {
		t.Fatal("unhandled socket opened")
	}
	for _, c := range open[1:] {
		if !e.m.Streaming() {
			t.Fatal("a socket is open and nobody knows")
		}
		_ = c.Close()
	}
	if e.m.Streaming() {
		t.Fatal("a closed socket still counts")
	}
}

type stalled struct {
	*fake.Provider
}

func (stalled) Get(ctx context.Context, _ string) (devices.Device, error) {
	<-ctx.Done()
	return devices.Device{}, ctx.Err()
}

func TestTheMemoryLimitIsReadWithoutTheEngine(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.create(t)
	if _, err := e.m.Update(ctx, UpdateInput{Resources: &devices.Resources{CPUMillis: 2000, MemoryMiB: 3072}}); err != nil {
		t.Fatal(err)
	}
	e.m.p = stalled{Provider: e.p}
	done := make(chan int, 1)
	go func() { done <- e.m.MemoryMiB(ctx) }()
	select {
	case n := <-done:
		if n != 3072 {
			t.Fatal(n)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a stalled engine holds up the memory limit")
	}
}

type watching func()

func (w watching) Write(b []byte) (int, error) { w(); return len(b), nil }
