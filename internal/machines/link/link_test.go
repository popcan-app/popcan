package link

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"runtime"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"golang.zx2c4.com/wireguard/conn"

	"github.com/popcan-app/popcan/internal/machines/machinetest"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

// patience is long because the race detector on a busy machine slows WireGuard down many times.
const patience = time.Minute

var (
	mainAt   = netip.MustParseAddrPort("192.0.2.1:20001")
	helperAt = netip.MustParseAddrPort("198.51.100.2:20001")
	orders   = netip.AddrPortFrom(wire.Main, wire.PortOrders)
	quick    = pace{
		look: 20 * time.Millisecond, hello: 100 * time.Millisecond, quiet: slow * 800 * time.Millisecond, knock: slow * 500 * time.Millisecond,
		udp: slow * 900 * time.Millisecond, web: slow * 5 * time.Second, soon: 300 * time.Millisecond, better: 300 * time.Millisecond, fit: slow * 500 * time.Millisecond, small: slow * 500 * time.Millisecond,
		again: slow * 500 * time.Millisecond, stale: slow * 2 * time.Second,
		around: slow * 500 * time.Millisecond, widest: slow * time.Second,
	}
)

func TestMain(m *testing.M) {
	runtime.GOMAXPROCS(2)
	flag.Parse()
	_ = flag.Set("test.parallel", strconv.Itoa(4/slow))
	os.Exit(m.Run())
}

type world struct {
	t       *testing.T
	net     *machinetest.Net
	desk    *machinetest.Desk
	clock   *machinetest.Clock
	key     wire.PrivateKey
	main    *Main
	helper  *Helper
	joined  wire.Joined
	own     wire.PrivateKey
	panel   *httptest.Server
	handler atomic.Pointer[Main]
	allow   func(string, uint16) bool
	pace    pace
}

func newWorld(t *testing.T, p pace, web bool) *world {
	t.Helper()
	w := &world{t: t, pace: p, net: machinetest.NewNet(1), clock: machinetest.NewClock(), key: machinetest.NewKey(t), own: machinetest.NewKey(t)}
	w.desk = machinetest.NewDesk(w.key.Public(), w.clock, mainAt.String())
	w.panel = httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if m := w.handler.Load(); m != nil && r.URL.Path == wire.LinkPath {
			m.ServeHTTP(rw, r)
			return
		}
		http.NotFound(rw, r)
	}))
	t.Cleanup(w.panel.Close)
	w.allow = func(machine string, port uint16) bool { return machine == w.joined.Machine && port != wire.PortEgress }
	w.serve()
	code := w.desk.NewCode(t)
	var err error
	if w.joined, err = w.desk.Join(t.Context(), code.Key(w.key.Public()).Public(), wire.Join{Protocol: wire.Protocol, Key: w.own.Public(), Facts: wire.Facts{Protocol: wire.Protocol}}); err != nil {
		t.Fatal(err)
	}
	w.connect(p, web)
	return w
}

func (w *world) serve() {
	w.t.Helper()
	o := MainOptions{Key: w.key, Desk: w.desk, Port: mainAt.Port(), Bind: w.net.Bind(mainAt), Allow: w.allow, Now: w.clock.Now}
	if w.pace == quick {
		o.tick, o.hello, o.reopen = 100*time.Millisecond, slow*500*time.Millisecond, slow*time.Second
	}
	m, err := Serve(o)
	if err != nil {
		w.t.Fatal(err)
	}
	w.main = m
	w.handler.Store(m)
	w.t.Cleanup(func() { _ = m.Close() })
	echo(w.t, m, orders)
}

func (w *world) connect(p pace, web bool) {
	w.t.Helper()
	o := HelperOptions{Key: w.own, Address: w.joined.Address, Main: w.joined.Main, UDP: []string{mainAt.String()}, Bind: w.net.Bind(helperAt), pace: p}
	if web {
		o.Panel = w.panel.URL
	}
	h, err := Connect(o)
	if err != nil {
		w.t.Fatal(err)
	}
	w.helper = h
	w.t.Cleanup(func() { _ = h.Close() })
}

func echo(t *testing.T, n wire.Net, at netip.AddrPort) {
	t.Helper()
	l, err := n.Listen(at)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = c.Close() }()
				_, _ = io.Copy(c, c)
			}()
		}
	}()
}

func (w *world) dial() net.Conn {
	w.t.Helper()
	ctx, cancel := context.WithTimeout(w.t.Context(), patience)
	defer cancel()
	c, err := w.helper.Dial(ctx, orders)
	for errors.Is(err, wire.ErrAway) && ctx.Err() == nil {
		time.Sleep(10 * time.Millisecond)
		c, err = w.helper.Dial(ctx, orders)
	}
	if err != nil {
		w.t.Fatal(err)
	}
	w.t.Cleanup(func() { _ = c.Close() })
	_ = c.SetDeadline(time.Now().Add(patience))
	return c
}

func said(t *testing.T, c net.Conn, n int) {
	t.Helper()
	sent := bytes.Repeat([]byte("popcan "), n)
	go func() { _, _ = c.Write(sent) }()
	got := make([]byte, len(sent))
	if _, err := io.ReadFull(c, got); err != nil || !bytes.Equal(got, sent) {
		t.Fatalf("%d bytes came back differently: %v", len(sent), err)
	}
}

func until(t testing.TB, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(patience); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("never: %s", what)
		}
	}
}

func (w *world) known() {
	w.t.Helper()
	until(w.t, "the helper is heard", func() bool { s, ok := w.main.State(w.joined.Machine); return ok && !s.Away(time.Now()) })
}

func (w *world) way() Way { return w.helper.State().Way }

func TestBothEndsReachEachOther(t *testing.T) {
	t.Parallel()
	w := newWorld(t, usual, false)
	said(t, w.dial(), 1000)
	at := netip.AddrPortFrom(w.joined.Address, wire.PortOrders)
	echo(t, w.helper, at)
	w.known()
	c, err := w.main.Dial(t.Context(), at)
	if err != nil {
		t.Fatal(err)
	}
	said(t, c, 1000)
	if _, err := w.main.Dial(t.Context(), netip.AddrPortFrom(w.joined.Address, 9)); !errors.Is(err, ErrRefused) {
		t.Fatal(err)
	}
	if _, err := w.main.Dial(t.Context(), netip.AddrPortFrom(w.joined.Address.Next(), wire.PortOrders)); !errors.Is(err, wire.ErrAway) {
		t.Fatal(err)
	}
	if s, _ := w.main.State(w.joined.Machine); s.Way != UDP {
		t.Fatalf("%+v", s)
	}
}

// WireGuard alone needs 15 seconds and more. Without the race detector it is less than 4.
func TestARestartOfTheMainMachineIsFoundSoon(t *testing.T) {
	t.Parallel()
	w := newWorld(t, usual, false)
	said(t, w.dial(), 1)
	_ = w.main.Close()
	w.serve()
	began := time.Now()
	said(t, w.dial(), 1)
	if d := time.Since(began); d >= 12*time.Second {
		t.Fatalf("the helper was back after %v", d)
	} else {
		t.Log(d)
	}
}

func TestARestartOfTheMainMachineOverTheWebSocket(t *testing.T) {
	t.Parallel()
	w := newWorld(t, quick, true)
	w.net.Cut(mainAt, true)
	said(t, w.dial(), 1)
	_ = w.main.Close()
	w.serve()
	began := time.Now()
	said(t, w.dial(), 1)
	if d := time.Since(began); d >= slow*12*time.Second {
		t.Fatalf("the helper was back after %v", d)
	}
}

func TestARestartOfTheHelper(t *testing.T) {
	t.Parallel()
	w := newWorld(t, quick, false)
	old := w.dial()
	said(t, old, 1)
	_ = w.helper.Close()
	if _, err := io.ReadAll(old); err == nil {
		t.Fatal("a connection of an end that is closed has a clean end")
	}
	time.Sleep(60 * time.Millisecond)
	w.connect(quick, false)
	said(t, w.dial(), 10)
}

func TestAConnectionOutlivesACutLossAndDelay(t *testing.T) {
	t.Parallel()
	w := newWorld(t, quick, false)
	c := w.dial()
	w.net.Delay(10 * time.Millisecond)
	w.net.Lose(2)
	said(t, c, 3000)
	w.net.Cut(helperAt, true)
	time.AfterFunc(1500*time.Millisecond, func() { w.net.Cut(helperAt, false) })
	said(t, c, 100)
}

type mute struct {
	conn.Bind
	on atomic.Bool
}

func (m *mute) Send(bufs [][]byte, to conn.Endpoint) error {
	if m.on.Load() {
		return nil
	}
	return m.Bind.Send(bufs, to)
}

// The main machine must not go on saying hello for as long as it takes to count a machine as away.
func TestAWayThatCarriesOnlyOneDirectionIsLeft(t *testing.T) {
	t.Parallel()
	w := newWorld(t, usual, true)
	_ = w.helper.Close()
	card := &mute{Bind: w.net.Bind(helperAt)}
	var err error
	if w.helper, err = Connect(HelperOptions{Key: w.own, Address: w.joined.Address, Main: w.joined.Main, UDP: []string{mainAt.String()}, Panel: w.panel.URL, Bind: card}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.helper.Close() })
	c := w.dial()
	said(t, c, 1)
	if w.way() != UDP {
		t.Fatal(w.way())
	}
	card.on.Store(true)
	began := time.Now()
	said(t, c, 1)
	if d := time.Since(began); w.way() != Web || d >= 25*time.Second {
		t.Fatalf("over %q after %v", w.way(), d)
	}
}

func TestAConnectionOutlivesANewAddress(t *testing.T) {
	t.Parallel()
	w := newWorld(t, usual, false)
	c := w.dial()
	said(t, c, 10)
	w.net.Move(helperAt, netip.MustParseAddrPort("203.0.113.7:4000"))
	began := time.Now()
	said(t, c, 10)
	if d := time.Since(began); d > 10*time.Second {
		t.Fatalf("a new address cost %v", d)
	}
}

func TestAConnectionOutlivesAChangeOfTheWay(t *testing.T) {
	t.Parallel()
	w := newWorld(t, quick, true)
	c := w.dial()
	said(t, c, 100)
	until(t, "UDP carries", func() bool { return w.way() == UDP })
	w.net.Cut(mainAt, true)
	said(t, c, 1000)
	until(t, "the WebSocket carries", func() bool { return w.way() == Web })
	said(t, c, 1000)
	w.net.Cut(mainAt, false)
	until(t, "UDP is back", func() bool { said(t, c, 1); return w.way() == UDP })
	said(t, c, 1000)
	until(t, "the main machine knows", func() bool { s, _ := w.main.State(w.joined.Machine); return s.Way == UDP })
}

func TestUDPIsAskedSoonAfterTheWebSocketWon(t *testing.T) {
	t.Parallel()
	p := quick
	p.better = time.Hour
	w := newWorld(t, p, true)
	w.net.Cut(mainAt, true)
	c := w.dial()
	until(t, "the WebSocket carries", func() bool { return w.way() == Web })
	w.net.Cut(mainAt, false)
	until(t, "UDP is back", func() bool { said(t, c, 1); return w.way() == UDP })
}

func TestAnAddressThatLeadsNowhereDoesNotEndTheLine(t *testing.T) {
	t.Parallel()
	w := newWorld(t, quick, true)
	reached := make(chan wire.Addresses, 100)
	again := func(at string, last wire.Addresses) {
		_ = w.helper.Close()
		h, err := Connect(HelperOptions{
			Key: w.own, Address: w.joined.Address, Main: w.joined.Main, Panel: at, Last: last, Bind: w.net.Bind(helperAt), pace: quick,
			Reached: func(a wire.Addresses) { reached <- a },
		})
		if err != nil {
			t.Fatal(err)
		}
		w.helper = h
		t.Cleanup(func() { _ = h.Close() })
	}
	nowhere := "http://127.0.0.1:1"
	again(w.panel.URL, wire.Addresses{})
	said(t, w.dial(), 1)
	if at := <-reached; at.Panel != w.panel.URL {
		t.Fatal(at)
	}
	w.helper.SetAddresses(nil, nowhere)
	_ = w.main.Close()
	w.serve()
	said(t, w.dial(), 1)
	again(nowhere, wire.Addresses{Panel: w.panel.URL})
	said(t, w.dial(), 1)

	other := httptest.NewServer(w.panel.Config.Handler)
	t.Cleanup(other.Close)
	w.helper.SetAddresses(nil, other.URL)
	w.panel.Close()
	_ = w.main.Close()
	w.serve()
	said(t, w.dial(), 1)
	if at := <-reached; at.Panel != other.URL {
		t.Fatal(at)
	}
}

// TestAMainMachineAtANewAddressIsFoundByItsKey has another panel near by, which does not have it.
func TestAMainMachineAtANewAddressIsFoundByItsKey(t *testing.T) {
	t.Parallel()
	w, other := newWorld(t, quick, true), newWorld(t, quick, true)
	_ = w.helper.Close()
	known, reached := make(chan []string, 100), make(chan wire.Addresses, 100)
	nowhere := "http://127.0.0.1:1"
	h, err := Connect(HelperOptions{
		Key: w.own, Address: w.joined.Address, Main: w.joined.Main, Panel: nowhere, Bind: w.net.Bind(helperAt), pace: quick,
		Around: func(_ context.Context, at []string) []string {
			select {
			case known <- at:
			default:
			}
			return []string{other.panel.URL, w.panel.URL}
		},
		Reached: func(a wire.Addresses) { reached <- a },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Close() })
	w.helper = h
	said(t, w.dial(), 1)
	if at := <-reached; at.Panel != w.panel.URL {
		t.Error(at)
	}
	if at := <-known; len(at) != 1 || at[0] != nowhere {
		t.Error(at)
	}
}

func TestAMainMachineIsFoundWhereItWasBeforeAnotherOneAnswered(t *testing.T) {
	t.Parallel()
	w := newWorld(t, quick, true)
	reached := make(chan wire.Addresses, 100)
	_ = w.helper.Close()
	h, err := Connect(HelperOptions{
		Key: w.own, Address: w.joined.Address, Main: w.joined.Main, Panel: w.panel.URL, Bind: w.net.Bind(helperAt), pace: quick,
		Reached: func(a wire.Addresses) { reached <- a },
	})
	if err != nil {
		t.Fatal(err)
	}
	w.helper = h
	t.Cleanup(func() { _ = h.Close() })
	said(t, w.dial(), 1)
	<-reached
	other := httptest.NewServer(w.panel.Config.Handler)
	h.SetAddresses(nil, other.URL)
	w.panel.CloseClientConnections()
	_ = w.main.Close()
	w.serve()
	for at := range reached {
		if at.Panel == other.URL {
			break
		}
	}
	other.Close()
	_ = w.main.Close()
	w.serve()
	said(t, w.dial(), 1)
}

func TestARemovedMachineIsOut(t *testing.T) {
	t.Parallel()
	w := newWorld(t, quick, true)
	at := netip.AddrPortFrom(wire.Main, wire.PortCopies)
	l, err := w.main.Listen(at)
	if err != nil {
		t.Fatal(err)
	}
	c, err := w.helper.Dial(t.Context(), at)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	served, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	w.desk.Remove(w.joined.Machine)
	_ = served.SetReadDeadline(time.Now().Add(patience))
	if _, err := served.Read(make([]byte, 1)); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("the connection of a removed machine goes on: %v", err)
	}
	until(t, "the machine is unknown", func() bool { _, ok := w.main.State(w.joined.Machine); return !ok })
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if _, err := w.helper.Dial(ctx, orders); err == nil {
		t.Fatal("a removed machine got in")
	}
	if _, err := w.main.Dial(t.Context(), netip.AddrPortFrom(w.joined.Address, 1)); !errors.Is(err, wire.ErrAway) {
		t.Fatal(err)
	}
}

func TestPortsAreForThoseWhoMayCallThem(t *testing.T) {
	t.Parallel()
	w := newWorld(t, quick, false)
	for _, port := range []uint16{wire.PortEgress, wire.PortCopies} {
		echo(t, w.main, netip.AddrPortFrom(wire.Main, port))
		c, err := w.helper.Dial(t.Context(), netip.AddrPortFrom(wire.Main, port))
		if err != nil {
			t.Fatal(err)
		}
		_ = c.SetDeadline(time.Now().Add(patience))
		_, _ = c.Write([]byte("x"))
		_, err = io.ReadFull(c, make([]byte, 1))
		if may := port != wire.PortEgress; may != (err == nil) {
			t.Errorf("port %d: %v", port, err)
		}
		_ = c.Close()
	}
}

func TestACodeOpensOnlyTheWayToJoin(t *testing.T) {
	t.Parallel()
	w := newWorld(t, quick, false)
	code := w.desk.NewCode(t)
	const other = 7999
	at := netip.AddrPortFrom(wire.Main, other)
	echo(t, w.main, at)
	l, err := w.main.line.tun.Listen(netip.AddrPortFrom(wire.Main, 8000))
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{ReadHeaderTimeout: time.Minute, Handler: w.main.Orders(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		p, _ := Caller(r.Context())
		_, _ = io.WriteString(rw, p.Key.String())
	}))}
	go func() { _ = srv.Serve(l) }()
	t.Cleanup(func() { _ = srv.Close() })
	temporary := code.Key(w.key.Public())
	h, err := Connect(HelperOptions{Key: temporary, Address: code.Address(w.key.Public()), Main: w.key.Public(), UDP: []string{mainAt.String()}, Bind: w.net.Bind(netip.MustParseAddrPort("203.0.113.5:1")), pace: quick})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = h.Close() }()
	hc := &http.Client{Timeout: patience, Transport: &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return h.Dial(ctx, netip.AddrPortFrom(wire.Main, 8000))
	}}}
	for _, c := range []struct {
		method, path string
		want         int
	}{{http.MethodPost, wire.JoinPath, 200}, {http.MethodGet, wire.JoinPath, 404}, {http.MethodPost, wire.OrdersPath, 404}, {http.MethodGet, wire.FactsPath, 404}} {
		req, _ := http.NewRequestWithContext(t.Context(), c.method, "http://main"+c.path, nil)
		res, err := hc.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if res.StatusCode != c.want || c.want == 200 && string(b) != temporary.Public().String() {
			t.Errorf("%s %s: %d %s", c.method, c.path, res.StatusCode, b)
		}
	}
	c, err := h.Dial(t.Context(), at)
	if err != nil {
		t.Fatal(err)
	}
	_ = c.SetDeadline(time.Now().Add(patience))
	_, _ = c.Write([]byte("x"))
	if _, err := io.ReadFull(c, make([]byte, 1)); err == nil {
		t.Fatal("a code opens another port")
	}
	w.clock.Advance(wire.CodeLives)
	until(t, "the code runs out", func() bool {
		w.main.mu.Lock()
		defer w.main.mu.Unlock()
		return len(w.main.peers) == 1
	})
}

func TestNothingListensWithoutPeers(t *testing.T) {
	t.Parallel()
	n, clock, key := machinetest.NewNet(1), machinetest.NewClock(), machinetest.NewKey(t)
	desk := machinetest.NewDesk(key.Public(), clock)
	m, err := Serve(MainOptions{Key: key, Desk: desk, Bind: n.Bind(mainAt), Now: clock.Now})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = m.Close() }()
	rec := httptest.NewRecorder()
	m.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, wire.LinkPath, nil))
	if rec.Code != http.StatusNotFound {
		t.Fatal(rec.Code)
	}
	taken := n.Bind(mainAt)
	if _, _, err := taken.Open(0); err != nil {
		t.Fatal("the port is open", err)
	}
	_ = taken.Close()
	code := desk.NewCode(t)
	until(t, "an open code opens the port", m.busy)
	_ = code
	clock.Advance(wire.CodeLives)
	until(t, "the port is closed again", func() bool { return !m.busy() })
}

func TestAPortThatWasTakenIsOpenedLater(t *testing.T) {
	t.Parallel()
	w := newWorld(t, quick, true)
	said(t, w.dial(), 1)
	_ = w.main.Close()
	taken := w.net.Bind(mainAt)
	if _, _, err := taken.Open(0); err != nil {
		t.Fatal(err)
	}
	w.serve()
	c := w.dial()
	said(t, c, 1)
	if w.way() != Web {
		t.Fatal(w.way())
	}
	_ = taken.Close()
	until(t, "UDP is back", func() bool { said(t, c, 1); return w.way() == UDP })
}

func TestAMachineCannotOpenConnectionsWithoutEnd(t *testing.T) {
	t.Parallel()
	w := newWorld(t, quick, false)
	w.known()
	w.main.mu.Lock()
	for _, p := range w.main.peers {
		p.came = maxConns - 1
	}
	w.main.mu.Unlock()
	last := w.dial()
	said(t, last, 1)
	more := w.dial()
	if _, err := io.ReadFull(more, make([]byte, 1)); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatal(err)
	}
	_ = last.Close()
	until(t, "a place is free again", func() bool {
		w.main.mu.Lock()
		defer w.main.mu.Unlock()
		for _, p := range w.main.peers {
			if p.came >= maxConns {
				return false
			}
		}
		return true
	})
	said(t, w.dial(), 1)
}
