package machinetest_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/machines/helper"
	"github.com/popcan-app/popcan/internal/machines/link"
	"github.com/popcan-app/popcan/internal/machines/machinetest"
	"github.com/popcan-app/popcan/internal/machines/remote"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

var (
	mainAt   = netip.MustParseAddrPort("192.0.2.1:20001")
	helperAt = netip.MustParseAddrPort("198.51.100.2:20001")
)

// held is the fake engine whose copies wait for the test.
type held struct {
	*fake.Provider
	begun, on chan struct{}
	made      atomic.Int32
}

func (h *held) CreateSnapshot(ctx context.Context, id, name string, peer *uint32) (devices.Snapshot, error) {
	h.begun <- struct{}{}
	select {
	case <-h.on:
	case <-ctx.Done():
		return devices.Snapshot{}, ctx.Err()
	}
	h.made.Add(1)
	return h.Provider.CreateSnapshot(ctx, id, name, peer)
}

type popcan struct {
	t    *testing.T
	net  *machinetest.Net
	key  wire.PrivateKey
	desk *machinetest.Desk
	line atomic.Pointer[link.Main]
	stop func()
	// allow is link.MainOptions.Allow.
	allow func(machine string, port uint16) bool
}

func (p *popcan) Dial(ctx context.Context, to netip.AddrPort) (net.Conn, error) {
	return p.line.Load().Dial(ctx, to)
}

func (p *popcan) Listen(at netip.AddrPort) (net.Listener, error) { return p.line.Load().Listen(at) }

func (p *popcan) serve() {
	p.t.Helper()
	m, err := link.Serve(link.MainOptions{Key: p.key, Desk: p.desk, Port: mainAt.Port(), Bind: p.net.Bind(mainAt), Allow: p.allow})
	if err != nil {
		p.t.Fatal(err)
	}
	l, err := m.Listen(netip.AddrPortFrom(wire.Main, wire.PortOrders))
	if err != nil {
		p.t.Fatal(err)
	}
	srv := &http.Server{ReadHeaderTimeout: time.Minute, Handler: m.Orders(http.HandlerFunc(p.join))}
	go func() { _ = srv.Serve(l) }()
	p.line.Store(m)
	p.stop = func() { _, _ = srv.Close(), m.Close() }
}

func (p *popcan) join(w http.ResponseWriter, r *http.Request) {
	who, _ := link.Caller(r.Context())
	var j wire.Join
	err := wire.Decode(r.Body, wire.MaxMessage, &j)
	var got wire.Joined
	if err == nil {
		got, err = p.desk.Join(r.Context(), who.Key, j)
	}
	_ = json.NewEncoder(w).Encode(wire.Say(got, err))
}

func (p *popcan) hello(w http.ResponseWriter, r *http.Request) {
	h, err := p.desk.Hello(r.Context())
	if err != nil || r.URL.Path != wire.HelloPath {
		http.NotFound(w, r)
		return
	}
	_ = json.NewEncoder(w).Encode(h)
}

func TestAMachineJoinsAndItsPhoneIsUsed(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	p := &popcan{t: t, net: machinetest.NewNet(1), key: machinetest.NewKey(t)}
	p.desk = machinetest.NewDesk(p.key.Public(), machinetest.NewClock(), mainAt.String())
	p.serve()
	t.Cleanup(func() { p.stop() })
	panel := httptest.NewServer(http.HandlerFunc(p.hello))
	t.Cleanup(panel.Close)

	phone := &held{Provider: fake.New(nil), begun: make(chan struct{}, 1), on: make(chan struct{})}
	t.Cleanup(func() { _ = phone.Close() })
	open := helper.Through(link.HelperOptions{Bind: p.net.Bind(helperAt)})
	facts := func(context.Context) wire.Facts { return wire.Facts{Protocol: wire.Protocol, Disk: 100, DiskFree: 40} }
	dir, wishes := filepath.Join(t.TempDir(), "machine"), filepath.Join(t.TempDir(), "host")
	joined, err := helper.Join(ctx, helper.Joining{Dir: dir, Wishes: wishes, Open: open, Facts: facts, HTTP: panel.Client(), Phone: devices.Fill(phone)}, panel.URL, p.desk.NewCode(t).Open())
	if err != nil {
		t.Fatal(err)
	}

	run := func() (end func()) {
		ctx, stop := context.WithCancel(ctx)
		ended := make(chan error, 1)
		go func() {
			ended <- helper.Run(ctx, helper.Options{Dir: dir, Wishes: wishes, Phone: devices.Fill(phone), Open: open, Facts: facts})
		}()
		return func() {
			stop()
			if err := <-ended; err != nil {
				t.Errorf("the helper ended: %v", err)
			}
		}
	}
	end := run()
	defer func() { end() }()

	far := remote.New(remote.Options{
		Net: p, Address: joined.Address, Term: func() wire.Term { return joined.Term }, Placement: func() int64 { return 1 },
		Settings: func(context.Context, string) wire.PhoneSettings {
			return wire.PhoneSettings{Image: fake.DefaultImage, CA: "certificate"}
		},
	})
	t.Cleanup(func() { _ = far.Close() })

	if _, err := far.Create(ctx, devices.Spec{ID: "phone", Name: "Phone", Kind: devices.Phone, SidecarToken: strings.Repeat("k", 40)}); err != nil {
		t.Fatal(err)
	}
	if err := far.Start(ctx, "phone"); err != nil {
		t.Fatal(err)
	}
	d, err := far.Get(ctx, "phone")
	if err != nil || d.State != devices.Running {
		t.Fatalf("%+v %v", d, err)
	}
	c, err := far.Connect(ctx, strings.TrimPrefix(d.Endpoint, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(c, "GET / HTTP/1.0\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	if b, err := io.ReadAll(c); err != nil || !strings.HasPrefix(string(b), "HTTP/1.") {
		t.Errorf("the sidecar says %q %v", b, err)
	}
	_ = c.Close()
	if free, err := far.Free(ctx); err != nil || free != 40 {
		t.Errorf("%d %v", free, err)
	}
	if err := far.Stop(ctx, "phone"); err != nil {
		t.Fatal(err)
	}

	type outcome struct {
		made devices.Snapshot
		err  error
	}
	copied := func(name string) <-chan outcome {
		out := make(chan outcome, 1)
		go func() {
			s, err := far.CreateSnapshot(ctx, "phone", name, nil)
			out <- outcome{s, err}
		}()
		<-phone.begun
		return out
	}

	got := copied("the line is cut")
	p.net.Cut(helperAt, true)
	phone.on <- struct{}{}
	time.Sleep(4 * time.Second)
	p.net.Cut(helperAt, false)
	if r := <-got; r.err != nil || r.made.Name != "the line is cut" || phone.made.Load() != 1 {
		t.Fatalf("after a cut: %+v, done %d times", r, phone.made.Load())
	}

	got = copied("the main machine restarts")
	p.stop()
	phone.on <- struct{}{}
	p.serve()
	if r := <-got; r.err != nil || phone.made.Load() != 2 {
		t.Fatalf("after a restart of the main machine: %+v, done %d times", r, phone.made.Load())
	}

	got = copied("the helper restarts")
	end()
	end = run()
	if r := <-got; !errors.Is(r.err, wire.ErrUnknown) || phone.made.Load() != 2 {
		t.Fatalf("after a restart of the helper: %+v, done %d times", r, phone.made.Load())
	}
	list, err := far.ListSnapshots(ctx, "phone")
	if err != nil || len(list) != 2 {
		t.Fatalf("%+v %v", list, err)
	}
	if err := far.Start(ctx, "phone"); err != nil {
		t.Errorf("an order after the restart: %v", err)
	}
}
