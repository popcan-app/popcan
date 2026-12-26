package egress

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/exits"
	"github.com/popcan-app/popcan/internal/exits/exitstest"
	"github.com/popcan-app/popcan/internal/exits/fake"
	"github.com/popcan-app/popcan/internal/netplan"
)

const (
	tokenA = "tok-a-0123456789abcdefghijklmnopqrstuv"
	tokenB = "tok-b-0123456789abcdefghijklmnopqrstuv"
	target = "192.0.2.10:7"
)

type tokens struct{}

func (tokens) Device(tok string) (string, bool) {
	switch tok {
	case tokenA:
		return "dev-a", true
	case tokenB:
		return "dev-b", true
	}
	return "", false
}

func (tokens) Allowed(device, exit string) bool {
	switch device {
	case "dev-a":
		return exit == "wg" || exit == "down" || exit == "gone" || exit == "broken"
	case "dev-b":
		return exit == "other"
	}
	return false
}

type meter struct {
	mu sync.Mutex
	n  map[string]uint64
}

func (m *meter) Add(device, exit string, n uint64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.n[device+"/"+exit] += n
}

func (m *meter) get(k string) uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.n[k]
}

type logBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

type env struct {
	srv  *Server
	addr string
	m    *meter
	log  *logBuf
}

func start(t *testing.T, mod func(*Options)) *env {
	t.Helper()
	echo, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	exitstest.EchoServer(t, echo)
	p := fake.New()
	p.SetDialer(func(ctx context.Context, exit, network, addr string) (net.Conn, error) {
		if exit == "broken" || addr != target {
			return nil, errors.New("unreachable")
		}
		return (&net.Dialer{}).DialContext(ctx, network, echo.Addr().String())
	})
	if err := p.Apply(t.Context(), []exits.Spec{{ID: "wg", Kind: exits.KindWireGuard}, {ID: "down", Kind: exits.KindWireGuard}, {ID: "broken", Kind: exits.KindWireGuard}, {ID: "other", Kind: exits.KindWireGuard}}); err != nil {
		t.Fatal(err)
	}
	p.SetDown("down", true)
	e := &env{m: &meter{n: map[string]uint64{}}, log: &logBuf{}}
	o := Options{Pool: p, Tokens: tokens{}, Meter: e.m, Log: slog.New(slog.NewTextHandler(e.log, &slog.HandlerOptions{Level: slog.LevelDebug}))}
	if mod != nil {
		mod(&o)
	}
	e.srv = New(o)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	e.addr = ln.Addr().String()
	go func() { _ = e.srv.Serve(ln) }()
	t.Cleanup(func() { _ = e.srv.Close() })
	return e
}

func head(target, token, exit string) string {
	h := "CONNECT " + target + " HTTP/1.1\r\nHost: " + target + "\r\n"
	if token != "" {
		h += "Proxy-Authorization: Bearer " + token + "\r\n"
	}
	if exit != "" {
		h += netplan.HeaderExit + ": " + exit + "\r\n"
	}
	return h + "\r\n"
}

func (e *env) send(t *testing.T, raw string) (net.Conn, *http.Response) {
	t.Helper()
	c, err := net.Dial("tcp", e.addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := io.WriteString(c, raw); err != nil {
		t.Fatal(err)
	}
	br := bufio.NewReader(c)
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodConnect})
	if err != nil {
		t.Fatal(err)
	}
	return &bufConn{TCPConn: c.(*net.TCPConn), r: br}, resp
}

type bufConn struct {
	*net.TCPConn
	r *bufio.Reader
}

func (c *bufConn) Read(b []byte) (int, error) { return c.r.Read(b) }

func expect(t *testing.T, resp *http.Response, code int, reason string) {
	t.Helper()
	if resp.StatusCode != code || resp.Header.Get(netplan.HeaderReason) != reason {
		t.Fatalf("got %d %q, want %d %q", resp.StatusCode, resp.Header.Get(netplan.HeaderReason), code, reason)
	}
}

func TestSpliceAndMeter(t *testing.T) {
	e := start(t, nil)
	c, resp := e.send(t, head(target, tokenA, "wg")+"early")
	expect(t, resp, 200, "")
	b := make([]byte, 5)
	if _, err := io.ReadFull(c, b); err != nil || string(b) != "early" {
		t.Fatalf("early data %q %v", b, err)
	}
	exitstest.Echo(t, c)
	_ = c.(*bufConn).CloseWrite()
	if _, err := io.ReadAll(c); err != nil {
		t.Fatal(err)
	}
	if n := e.m.get("dev-a/wg"); n != 18 {
		t.Fatalf("meter %d", n)
	}
	if strings.Contains(e.log.String(), tokenA) {
		t.Fatal("token logged")
	}
}

func TestRefusals(t *testing.T) {
	e := start(t, nil)
	for name, c := range map[string]struct {
		raw    string
		code   int
		reason string
	}{
		"missing token":           {head(target, "", "wg"), 403, netplan.ReasonToken},
		"wrong token":             {head(target, "nope-0123456789abcdefghijklmnopqrstuv", "wg"), 403, netplan.ReasonToken},
		"basic auth":              {strings.Replace(head(target, tokenA, "wg"), "Bearer", "Basic", 1), 403, netplan.ReasonToken},
		"empty bearer":            {strings.Replace(head(target, tokenA, "wg"), "Bearer "+tokenA, "Bearer ", 1), 403, netplan.ReasonToken},
		"token of another device": {head(target, tokenB, "wg"), 403, exits.ReasonDenied},
		"exit not allowed":        {head(target, tokenA, "other"), 403, exits.ReasonDenied},
		"exit not in the pool":    {head(target, tokenA, "gone"), 403, netplan.ReasonExit},
		"exit down":               {head(target, tokenA, "down"), 503, netplan.ReasonDown},
		"dial failed":             {head(target, tokenA, "broken"), 502, netplan.ReasonDial},
		"no exit":                 {head(target, tokenA, ""), 400, netplan.ReasonBadRequest},
		"reserved exit":           {head(target, tokenA, "direct"), 400, netplan.ReasonBadRequest},
		"name target":             {head("example.com:443", tokenA, "wg"), 400, netplan.ReasonBadRequest},
		"loopback target":         {head("127.0.0.1:80", tokenA, "wg"), 400, netplan.ReasonBadRequest},
		"mapped loopback":         {head("[::ffff:127.0.0.1]:80", tokenA, "wg"), 400, netplan.ReasonBadRequest},
		"v6 loopback":             {head("[::1]:80", tokenA, "wg"), 400, netplan.ReasonBadRequest},
		"link-local target":       {head("169.254.169.254:80", tokenA, "wg"), 400, netplan.ReasonBadRequest},
		"unspecified target":      {head("0.0.0.0:80", tokenA, "wg"), 400, netplan.ReasonBadRequest},
		"zone":                    {head("[fe80::1%eth0]:80", tokenA, "wg"), 400, netplan.ReasonBadRequest},
		"no port":                 {head("192.0.2.10", tokenA, "wg"), 400, netplan.ReasonBadRequest},
		"port zero":               {head("192.0.2.10:0", tokenA, "wg"), 400, netplan.ReasonBadRequest},
		"get":                     {"GET http://192.0.2.10/ HTTP/1.1\r\n\r\n", 400, netplan.ReasonBadRequest},
		"http/1.0":                {strings.Replace(head(target, tokenA, "wg"), "HTTP/1.1", "HTTP/1.0", 1), 400, netplan.ReasonBadRequest},
		"bare newlines":           {strings.ReplaceAll(head(target, tokenA, "wg"), "\r\n", "\n") + "\r\n\r\n", 400, netplan.ReasonBadRequest},
		"oversized line":          {"CONNECT " + strings.Repeat("1", MaxHead+10) + " HTTP/1.1\r\n\r\n", 400, netplan.ReasonBadRequest},
		"oversized headers":       {strings.Replace(head(target, tokenA, "wg"), "\r\n\r\n", "\r\n"+strings.Repeat("X-Pad: "+strings.Repeat("a", 100)+"\r\n", 90)+"\r\n", 1), 400, netplan.ReasonBadRequest},
		"two tokens":              {strings.Replace(head(target, tokenA, "wg"), "\r\n\r\n", "\r\nProxy-Authorization: Bearer "+tokenB+"\r\n\r\n", 1), 400, netplan.ReasonBadRequest},
		"two exits":               {strings.Replace(head(target, tokenA, "wg"), "\r\n\r\n", "\r\nPopcan-Exit: down\r\n\r\n", 1), 400, netplan.ReasonBadRequest},
		"folded header":           {strings.Replace(head(target, tokenA, "wg"), "\r\n\r\n", "\r\n continued\r\n\r\n", 1), 400, netplan.ReasonBadRequest},
		"control in value":        {strings.Replace(head(target, tokenA, "wg"), "Host: ", "Host: \x00", 1), 400, netplan.ReasonBadRequest},
	} {
		t.Run(name, func(t *testing.T) {
			_, resp := e.send(t, c.raw)
			expect(t, resp, c.code, c.reason)
		})
	}
	if strings.Contains(e.log.String(), tokenA) || strings.Contains(e.log.String(), tokenB) {
		t.Fatal("token logged")
	}
}

func TestSlowloris(t *testing.T) {
	e := start(t, func(o *Options) { o.HeadTimeout = 200 * time.Millisecond })
	c, err := net.Dial("tcp", e.addr)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	_, _ = io.WriteString(c, "CONNECT 192.0.2.10:7 HTTP/1.1\r\nX: ")
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	resp, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, resp, 400, netplan.ReasonBadRequest)
}

func idleConn(t *testing.T, addr string) net.Conn {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	_, _ = io.WriteString(c, "CONNECT ")
	return c
}

func waitPending(t *testing.T, s *Server, n int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		s.mu.Lock()
		p := s.pending
		s.mu.Unlock()
		if p >= n {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("pending %d", p)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestConnectionCaps(t *testing.T) {
	t.Run("overall", func(t *testing.T) {
		e := start(t, func(o *Options) { o.MaxConns = 2 })
		idleConn(t, e.addr)
		idleConn(t, e.addr)
		waitPending(t, e.srv, 2)
		_, resp := e.send(t, head(target, tokenA, "wg"))
		expect(t, resp, 503, netplan.ReasonBusy)
	})
	t.Run("pending", func(t *testing.T) {
		e := start(t, func(o *Options) { o.MaxPending = 1 })
		idleConn(t, e.addr)
		waitPending(t, e.srv, 1)
		_, resp := e.send(t, head(target, tokenA, "wg"))
		expect(t, resp, 503, netplan.ReasonBusy)
	})
	t.Run("per device", func(t *testing.T) {
		e := start(t, func(o *Options) { o.MaxPerDevice = 1 })
		c, resp := e.send(t, head(target, tokenA, "wg"))
		expect(t, resp, 200, "")
		exitstest.Echo(t, c)
		_, resp = e.send(t, head(target, tokenA, "wg"))
		expect(t, resp, 503, netplan.ReasonBusy)
		_ = c.Close()
		deadline := time.Now().Add(5 * time.Second)
		for {
			c2, resp := e.send(t, head(target, tokenA, "wg"))
			if resp.StatusCode == http.StatusOK {
				exitstest.Echo(t, c2)
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("slot never released")
			}
			time.Sleep(10 * time.Millisecond)
		}
	})
}

func TestIdleTimeout(t *testing.T) {
	e := start(t, func(o *Options) { o.IdleTimeout = 200 * time.Millisecond })
	c, resp := e.send(t, head(target, tokenA, "wg"))
	expect(t, resp, 200, "")
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.Read(make([]byte, 1)); err == nil || errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("idle connection not closed: %v", err)
	}
}

func TestCloseEndsConnections(t *testing.T) {
	e := start(t, nil)
	c, resp := e.send(t, head(target, tokenA, "wg"))
	expect(t, resp, 200, "")
	_ = e.srv.Close()
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.Read(make([]byte, 1)); err == nil {
		t.Fatal("open after close")
	}
}

type addrs struct {
	mu sync.Mutex
	a  netip.Addr
}

func (s *addrs) EgressAddr(context.Context) (netip.Addr, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.a.IsValid() {
		return netip.Addr{}, errors.New("no network")
	}
	return s.a, nil
}

func TestRunBindsTheManagementAddress(t *testing.T) {
	src := &addrs{a: netip.IPv4Unspecified()}
	s := New(Options{Pool: fake.New(), Tokens: tokens{}, Port: -1})
	defer func() { _ = s.Close() }()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.Run(ctx, src, 10*time.Millisecond)
	}()
	time.Sleep(50 * time.Millisecond)
	if s.Addr() != nil {
		t.Fatal("bound the unspecified address")
	}
	src.mu.Lock()
	src.a = netip.MustParseAddr("127.0.0.1")
	src.mu.Unlock()
	deadline := time.Now().Add(5 * time.Second)
	for s.Addr() == nil {
		if time.Now().After(deadline) {
			t.Fatal("never bound")
		}
		time.Sleep(5 * time.Millisecond)
	}
	ap := netip.MustParseAddrPort(s.Addr().String())
	if ap.Addr() != netip.MustParseAddr("127.0.0.1") {
		t.Fatal(ap)
	}
	cancel()
	<-done
}

func TestRunBindsSoonAfterTheNetworkAppears(t *testing.T) {
	src := &addrs{}
	s := New(Options{Pool: fake.New(), Tokens: tokens{}, Port: -1})
	defer func() { _ = s.Close() }()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.Run(ctx, src, time.Hour)
	}()
	defer func() { cancel(); <-done }()
	time.Sleep(100 * time.Millisecond)
	src.mu.Lock()
	src.a = netip.MustParseAddr("127.0.0.1")
	src.mu.Unlock()
	deadline := time.Now().Add(UnboundRetry + time.Second)
	for s.Addr() == nil {
		if time.Now().After(deadline) {
			t.Fatal("not bound soon after the network appeared")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestAddrIsTheListenerOfRun(t *testing.T) {
	e := start(t, func(o *Options) { o.Port = -1 })
	idleConn(t, e.addr)
	waitPending(t, e.srv, 1)
	if a := e.srv.Addr(); a != nil {
		t.Fatal("address of a listener given to Serve", a)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.srv.Run(ctx, &addrs{a: netip.MustParseAddr("127.0.0.1")}, time.Hour)
	}()
	defer func() { cancel(); <-done }()
	for end := time.Now().Add(10 * time.Second); e.srv.Addr() == nil; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("never listened")
		}
	}
	own := e.srv.Addr().String()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = e.srv.Serve(ln) }()
	idleConn(t, ln.Addr().String())
	waitPending(t, e.srv, 2)
	if got := e.srv.Addr().String(); got != own || got == e.addr {
		t.Fatal(got, own)
	}
	cancel()
	<-done
	if a := e.srv.Addr(); a != nil {
		t.Fatal("address after the end of Run", a)
	}
}

func TestParseConnect(t *testing.T) {
	r, err := ParseConnect([]byte(head("[2001:db8::1]:443", tokenA, "wg")))
	if err != nil || r.Target != netip.MustParseAddrPort("[2001:db8::1]:443") || r.Token != tokenA || r.Exit != "wg" {
		t.Fatal(r, err)
	}
	r, err = ParseConnect([]byte(head("[::ffff:192.0.2.1]:443", tokenA, "wg")))
	if err != nil || r.Target != netip.MustParseAddrPort("192.0.2.1:443") {
		t.Fatal(r, err)
	}
	if _, err := ParseConnect([]byte(head(target, "", "wg"))); !errors.Is(err, ErrNoToken) {
		t.Fatal(err)
	}
	lower := strings.ReplaceAll(strings.ReplaceAll(head(target, tokenA, "wg"), "Proxy-Authorization", "proxy-authorization"), "Bearer", "bearer")
	if _, err := ParseConnect([]byte(lower)); err != nil {
		t.Fatal(err)
	}
}

func FuzzParseConnect(f *testing.F) {
	f.Add([]byte(head(target, tokenA, "wg")))
	f.Add([]byte(head("[2001:db8::1]:443", "", "wg")))
	f.Add([]byte("CONNECT a b\r\n\r\n"))
	f.Add([]byte("\r\n\r\n"))
	f.Fuzz(func(t *testing.T, b []byte) {
		r, err := ParseConnect(b)
		if err != nil {
			return
		}
		a := r.Target.Addr()
		if !r.Target.IsValid() || r.Target.Port() == 0 || a.Is4In6() || a.IsLoopback() || a.IsUnspecified() || a.IsLinkLocalUnicast() || a.Zone() != "" {
			t.Fatalf("accepted target %v", r.Target)
		}
		if !exits.ValidID(r.Exit) || r.Token == "" || strings.ContainsAny(r.Token, " \t\r\n") {
			t.Fatal("accepted header values")
		}
	})
}

type revocable struct {
	tokens
	mu      sync.Mutex
	revoked bool
}

func (r *revocable) Allowed(device, exit string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.revoked && exit == "wg" {
		return false
	}
	return r.tokens.Allowed(device, exit)
}

func TestRecheckCutsRevokedConnections(t *testing.T) {
	tok := &revocable{}
	e := start(t, func(o *Options) { o.Tokens = tok })
	c, resp := e.send(t, head(target, tokenA, "wg"))
	expect(t, resp, 200, "")
	other, resp := e.send(t, head(target, tokenB, "other"))
	expect(t, resp, 200, "")
	exitstest.Echo(t, c)
	if n := e.srv.Recheck(); n != 0 {
		t.Fatal(n)
	}
	tok.mu.Lock()
	tok.revoked = true
	tok.mu.Unlock()
	if n := e.srv.Recheck(); n != 1 {
		t.Fatal(n)
	}
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.Read(make([]byte, 1)); err == nil {
		t.Fatal("revoked connection still open")
	}
	exitstest.Echo(t, other)
	_, resp = e.send(t, head(target, tokenA, "wg"))
	expect(t, resp, 403, exits.ReasonDenied)
}

type panicMeter struct{}

func (panicMeter) Add(string, string, uint64) { panic("meter") }

func TestSplicePanicDoesNotKillTheServer(t *testing.T) {
	e := start(t, func(o *Options) { o.Meter = panicMeter{} })
	for range 2 {
		c, resp := e.send(t, head(target, tokenA, "wg"))
		expect(t, resp, 200, "")
		exitstest.Echo(t, c)
		_ = c.(*bufConn).CloseWrite()
		_, _ = io.ReadAll(c)
	}
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(e.log.String(), "panicked") {
		if time.Now().After(deadline) {
			t.Fatal("no panic recovered")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

type flakyListener struct {
	net.Listener
	mu    sync.Mutex
	fails int
}

func (l *flakyListener) Accept() (net.Conn, error) {
	l.mu.Lock()
	if l.fails > 0 {
		l.fails--
		l.mu.Unlock()
		return nil, errors.New("too many open files")
	}
	l.mu.Unlock()
	return l.Listener.Accept()
}

func TestServeSurvivesTemporaryAcceptErrors(t *testing.T) {
	e := start(t, nil)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	served := make(chan error, 1)
	go func() { served <- e.srv.Serve(&flakyListener{Listener: ln, fails: 5}) }()
	e.addr = ln.Addr().String()
	c, resp := e.send(t, head(target, tokenA, "wg"))
	expect(t, resp, 200, "")
	exitstest.Echo(t, c)
	_ = ln.Close()
	select {
	case err := <-served:
		if !errors.Is(err, net.ErrClosed) {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Serve did not return after the listener closed")
	}
}
