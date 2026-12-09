package fleet

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/sidecar"
	"github.com/popcan-app/popcan/internal/store"
)

type halfProvider struct {
	*fake.Provider
	mu     sync.Mutex
	half   bool
	broken bool
	starts int
	onStop func()
}

func (p *halfProvider) set(half, broken bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.half, p.broken = half, broken
}

func (p *halfProvider) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.starts
}

func (p *halfProvider) shape(d devices.Device) devices.Device {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.half && d.State == devices.Running {
		d.State, d.Endpoint = devices.Starting, ""
	}
	return d
}

func (p *halfProvider) Get(ctx context.Context, id string) (devices.Device, error) {
	d, err := p.Provider.Get(ctx, id)
	return p.shape(d), err
}

func (p *halfProvider) List(ctx context.Context) ([]devices.Device, error) {
	list, err := p.Provider.List(ctx)
	for i := range list {
		list[i] = p.shape(list[i])
	}
	return list, err
}

func (p *halfProvider) Start(ctx context.Context, id string) error {
	p.mu.Lock()
	p.starts++
	if p.broken {
		p.mu.Unlock()
		return devices.ErrUnavailable
	}
	p.half = false
	p.mu.Unlock()
	return p.Provider.Start(ctx, id)
}

func (p *halfProvider) Stop(ctx context.Context, id string) error {
	if p.onStop != nil {
		p.onStop()
	}
	return p.Provider.Stop(ctx, id)
}

func halfEnv(t *testing.T) (*Manager, *halfProvider, *testClock, string) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	c := &testClock{t: time.Unix(1_700_000_000, 0)}
	p := &halfProvider{Provider: fake.New(c.now)}
	m := New(Options{Provider: p, Queries: st.Q, Now: c.now})
	t.Cleanup(func() {
		m.reviving.Wait()
		_ = m.Close()
		_ = p.Close()
		_ = st.Close()
	})
	d, err := m.Create(ctx, CreateInput{Name: "Phone", Kind: devices.Phone})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Start(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	return m, p, c, d.ID
}

func TestDeadSidecarIsStartedAgain(t *testing.T) {
	m, p, _, id := halfEnv(t)
	ctx := context.Background()
	p.set(true, false)
	m.reconcile(ctx)
	m.reviving.Wait()
	if d, err := m.Get(ctx, id); err != nil || d.State != devices.Running || p.count() != 2 {
		t.Fatal(d.State, p.count(), err)
	}
}

func TestReviveBacksOff(t *testing.T) {
	m, p, c, _ := halfEnv(t)
	ctx := context.Background()
	p.set(true, true)
	for range 360 {
		m.reconcile(ctx)
		m.reviving.Wait()
		c.add(10 * time.Second)
	}
	if n := p.count() - 1; n < 10 || n > 18 {
		t.Fatal("tries in an hour:", n)
	}
}

func TestReviveLeavesStoppedDevicesAlone(t *testing.T) {
	m, p, _, id := halfEnv(t)
	ctx := context.Background()
	p.onStop = func() {
		p.set(true, false)
		m.reconcile(ctx)
	}
	if err := m.Stop(ctx, id); err != nil {
		t.Fatal(err)
	}
	m.reviving.Wait()
	m.reconcile(ctx)
	m.reviving.Wait()
	if d, _ := m.Get(ctx, id); d.State != devices.Stopped || p.count() != 1 {
		t.Fatal("a device being stopped was started", d.State, p.count())
	}
}

func TestReconnectIsAnnounced(t *testing.T) {
	dev := deviceapitest.New(deviceapitest.Default())
	var mu sync.Mutex
	pipes := []net.Conn{}
	token := strings.Repeat("t", sidecar.MinTokenLen)
	sc := &sidecar.Server{Token: token, Dialer: sidecar.DialerFunc(func(_ context.Context, s sidecar.Socket) (net.Conn, error) {
		if s != sidecar.SocketDevice {
			return nil, errors.New("test: only the device socket")
		}
		c := dev.Pipe()
		mu.Lock()
		pipes = append(pipes, c)
		mu.Unlock()
		return c, nil
	})}
	hs := httptest.NewServer(sc.Handler())
	defer hs.Close()
	cl, err := sidecar.NewClient(hs.URL, token, nil)
	if err != nil {
		t.Fatal(err)
	}
	c := newConn("d1", hs.URL, cl, PoolLimits{Open: 2, Idle: 1, EventsBuf: 16}, slog.New(slog.DiscardHandler))
	ch, cancel := c.subscribe()
	defer cancel()
	c.start()
	defer c.close()
	if err := c.waitConnected(t.Context()); err != nil {
		t.Fatal(err)
	}
	select {
	case ev := <-ch:
		t.Fatal("event on the first connection", ev.Name)
	case <-time.After(50 * time.Millisecond):
	}
	mu.Lock()
	for _, p := range pipes {
		_ = p.Close()
	}
	mu.Unlock()
	select {
	case ev := <-ch:
		if ev.Name != EventReconnected {
			t.Fatal(ev.Name)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("a short disconnect is invisible to subscribers")
	}
}
