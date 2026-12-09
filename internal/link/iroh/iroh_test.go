package iroh

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/contracts/relay"

	"github.com/popcan-app/popcan/internal/link"
)

type fakePortal struct {
	mu      sync.Mutex
	on      bool
	relays  []string
	subject relay.EndpointID
	now     time.Time
	err     error
	tickets int
	probes  []string
	dead    string
}

func (p *fakePortal) RelayOn(context.Context) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.on
}

func (p *fakePortal) Relays(context.Context) []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.relays
}

func (p *fakePortal) RelayTicket(context.Context, ed25519.PrivateKey) (relay.TicketResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.tickets++
	if p.err != nil {
		return relay.TicketResponse{}, p.err
	}
	return issue(p.subject, p.now), nil
}

func (p *fakePortal) probe(_ context.Context, url string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.probes = append(p.probes, url)
	return url != p.dead
}

func (p *fakePortal) clock() time.Time {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.now
}

func (p *fakePortal) set(f func(*fakePortal)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	f(p)
}

func issue(subject relay.EndpointID, now time.Time) relay.TicketResponse {
	tk, err := relay.Issue(testKey(3), relay.Claims{EndpointID: subject, IssuedAt: now, ExpiresAt: now.Add(relay.Lifetime)})
	if err != nil {
		panic(err)
	}
	res, err := relay.NewTicketResponse(tk)
	if err != nil {
		panic(err)
	}
	return res
}

type safeBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *safeBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *safeBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

type rig struct {
	l      *Link
	portal *fakePortal
	dir    string
	log    *safeBuffer
}

func setup(t *testing.T) rig {
	t.Helper()
	root, err := os.MkdirTemp("", "pl")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	key := testKey(1)
	p := &fakePortal{on: true, relays: []string{"https://r1.example.test"}, subject: peerID(1), now: time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)}
	log := &safeBuffer{}
	dir := filepath.Join(root, "link")
	l, err := New(Options{Dir: dir, Binary: exe, Key: key, Portal: p, Probe: p.probe, Now: p.clock, Log: slog.New(slog.NewTextHandler(log, nil)), Poll: 10 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	return rig{l: l, portal: p, dir: dir, log: log}
}

func (r rig) run(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		r.l.Run(ctx)
	}()
	t.Cleanup(func() { cancel(); <-done })
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("%s did not happen", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (r rig) waitUp(t *testing.T) {
	t.Helper()
	eventually(t, "start", func() bool { _, up := r.l.Status(); return up })
}

func TestDialCarriesBytes(t *testing.T) {
	r := setup(t)
	r.run(t)
	r.waitUp(t)
	c, err := r.l.Dial(t.Context(), peerID(peerEcho), ALPNJoin, Route{Addrs: []netip.AddrPort{netip.MustParseAddrPort("192.0.2.1:7000")}})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if c.RemoteID() != peerID(peerEcho) || c.RemoteAddr().Network() != "iroh" || c.LocalAddr().String() != r.l.ID().String() {
		t.Fatal("wrong addresses")
	}
	if _, err := c.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	if err := c.CloseWrite(); err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(c)
	if err != nil || string(got) != "hello" {
		t.Fatalf("%q %v", got, err)
	}
}

func TestDialRefusesHostilePeersAndAnswers(t *testing.T) {
	r := setup(t)
	r.run(t)
	r.waitUp(t)
	many := make([]netip.AddrPort, MaxAddrs+1)
	for i := range many {
		many[i] = netip.AddrPortFrom(netip.AddrFrom4([4]byte{192, 0, 2, byte(i + 1)}), 7)
	}
	addr := func(s string) Route { return Route{Addrs: []netip.AddrPort{netip.MustParseAddrPort(s)}} }
	cases := []struct {
		name  string
		id    relay.EndpointID
		alpn  string
		route Route
		want  error
	}{
		{"another key answers", peerID(peerImpostor), ALPNJoin, Route{}, ErrProtocol},
		{"another ALPN answers", peerID(peerOtherALPN), ALPNJoin, Route{}, ErrProtocol},
		{"oversized header", peerID(peerFlood), ALPNJoin, Route{}, ErrProtocol},
		{"busy", peerID(peerBusy), ALPNJoin, Route{}, ErrBusy},
		{"unreachable", peerID(99), ALPNJoin, Route{}, ErrUnreachable},
		{"itself", r.l.ID(), ALPNJoin, Route{}, ErrInput},
		{"zero key", relay.EndpointID{}, ALPNJoin, Route{}, ErrInput},
		{"unknown ALPN", peerID(peerEcho), "h3\nSTATUS", Route{}, ErrInput},
		{"relay outside the signed map", peerID(peerEcho), ALPNJoin, Route{Relay: "https://evil.example.test"}, ErrInput},
		{"too many hints", peerID(peerEcho), ALPNJoin, Route{Addrs: many}, ErrInput},
		{"unspecified hint", peerID(peerEcho), ALPNJoin, addr("0.0.0.0:7"), ErrInput},
		{"multicast hint", peerID(peerEcho), ALPNJoin, addr("224.0.0.1:7"), ErrInput},
		{"port zero", peerID(peerEcho), ALPNJoin, addr("192.0.2.1:0"), ErrInput},
		{"zone", peerID(peerEcho), ALPNJoin, addr("[fe80::1%eth0]:7"), ErrInput},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if c, err := r.l.Dial(t.Context(), tc.id, tc.alpn, tc.route); !errors.Is(err, tc.want) || c != nil {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}
}

func TestDialFollowsItsContext(t *testing.T) {
	r := setup(t)
	r.run(t)
	r.waitUp(t)
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, err := r.l.Dial(ctx, peerID(peerSilent), ALPNJoin, Route{}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}

func TestListen(t *testing.T) {
	r := setup(t)
	if _, err := r.l.Listen("h3"); !errors.Is(err, ErrInput) {
		t.Fatal(err)
	}
	ln, err := r.l.Listen(ALPNJoin)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.l.Listen(ALPNJoin); !errors.Is(err, ErrInUse) {
		t.Fatal(err)
	}
	r.run(t)
	r.waitUp(t)
	out, err := r.l.Dial(t.Context(), peerID(peerAccept), ALPNJoin, Route{})
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	in, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	if in.(*Conn).RemoteID() != peerID(peerAccept) {
		t.Fatal("wrong remote")
	}
	if _, err := out.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4)
	if _, err := io.ReadFull(in, buf); err != nil || string(buf) != "ping" {
		t.Fatalf("%q %v", buf, err)
	}
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := ln.Accept(); !errors.Is(err, net.ErrClosed) {
		t.Fatal(err)
	}
	again, err := r.l.Listen(ALPNJoin)
	if err != nil {
		t.Fatal(err)
	}
	_ = again.Close()
}

func TestFilesAndLogs(t *testing.T) {
	r := setup(t)
	r.run(t)
	r.waitUp(t)
	eventually(t, "key removal", func() bool { _, err := os.Stat(filepath.Join(r.dir, "key")); return errors.Is(err, os.ErrNotExist) })
	dir, err := os.Stat(r.dir)
	if err != nil || dir.Mode().Perm() != 0o700 {
		t.Fatalf("%v %v", dir.Mode(), err)
	}
	raw, err := os.ReadFile(filepath.Join(r.dir, "ticket"))
	if err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(filepath.Join(r.dir, "ticket"))
	if info.Mode().Perm() != 0o600 {
		t.Fatal(info.Mode())
	}
	eventually(t, "connected", func() bool { return strings.Contains(r.log.String(), "connected") })
	logs := r.log.String()
	for _, secret := range []string{strings.TrimSpace(string(raw)), hex.EncodeToString(testKey(1).Seed()), r.l.ID().String()} {
		if strings.Contains(logs, secret) {
			t.Fatal("a secret reached the log")
		}
	}
	if !strings.Contains(logs, "fake: ready") {
		t.Fatal("helper output is not logged")
	}
}

func TestTicketRenewal(t *testing.T) {
	r := setup(t)
	ctx := t.Context()
	defer r.l.stop()
	r.l.step(ctx)
	r.l.step(ctx)
	if r.portal.tickets != 1 {
		t.Fatalf("%d requests for one ticket", r.portal.tickets)
	}
	first, _ := os.ReadFile(filepath.Join(r.dir, "ticket"))

	r.portal.set(func(p *fakePortal) { p.now = p.now.Add(21 * 24 * time.Hour); p.err = &link.Busy{After: 3 * time.Hour} })
	r.l.step(ctx)
	r.l.step(ctx)
	if r.portal.tickets != 2 || r.l.sup.proc == nil {
		t.Fatalf("%d requests; the old ticket is still valid", r.portal.tickets)
	}
	r.portal.set(func(p *fakePortal) { p.now = p.now.Add(2 * time.Hour); p.err = nil })
	r.l.step(ctx)
	if r.portal.tickets != 2 {
		t.Fatal("asked again inside the retry window")
	}
	r.portal.set(func(p *fakePortal) { p.now = p.now.Add(2 * time.Hour) })
	r.l.step(ctx)
	second, _ := os.ReadFile(filepath.Join(r.dir, "ticket"))
	if r.portal.tickets != 3 || bytes.Equal(first, second) {
		t.Fatal("ticket not renewed")
	}

	r.portal.set(func(p *fakePortal) { p.now = p.now.Add(31 * 24 * time.Hour); p.err = link.ErrFetch })
	r.l.step(ctx)
	if r.l.sup.proc != nil {
		t.Fatal("helper kept without a valid ticket")
	}
}

func TestStoredTicketIsChecked(t *testing.T) {
	r := setup(t)
	good := issue(r.l.ID(), r.portal.now)
	cases := []struct {
		name, content string
		ok            bool
	}{
		{"own", good.Ticket + "\n", true},
		{"for another endpoint", issue(peerID(2), r.portal.now).Ticket + "\n", false},
		{"no newline", good.Ticket, false},
		{"trailing bytes", good.Ticket + "\n\n", false},
		{"garbage", strings.Repeat("a", 100000), false},
		{"empty", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := writeFile(r.dir, "ticket", tc.content); err != nil {
				t.Fatal(err)
			}
			if got := r.l.storedTicket().Ticket != ""; got != tc.ok {
				t.Fatalf("accepted %v", got)
			}
		})
	}
}

func TestSwitchedOffSendsNothing(t *testing.T) {
	r := setup(t)
	r.portal.on = false
	ctx := t.Context()
	for range 3 {
		r.l.step(ctx)
	}
	if r.portal.tickets != 0 || len(r.portal.probes) != 0 || r.l.sup.proc != nil {
		t.Fatalf("%d tickets, %d probes", r.portal.tickets, len(r.portal.probes))
	}
	if _, err := os.Stat(r.dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("files written while off")
	}
	if _, err := r.l.Dial(ctx, peerID(peerEcho), ALPNJoin, Route{}); !errors.Is(err, ErrOff) {
		t.Fatal(err)
	}
	r.portal.set(func(p *fakePortal) { p.on = true })
	r.l.step(ctx)
	p := r.l.sup.proc
	if p == nil {
		t.Fatal("not started")
	}
	c, err := r.l.Dial(ctx, peerID(peerEcho), ALPNJoin, Route{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	r.portal.set(func(p *fakePortal) { p.on = false })
	r.l.step(ctx)
	<-p.done
	if _, err := c.Read(make([]byte, 1)); err == nil {
		t.Fatal("a stream outlived the switch")
	}
	if _, err := net.Dial("unix", r.l.socket); err == nil {
		t.Fatal("the helper still runs")
	}
	if _, err := os.Stat(filepath.Join(r.dir, "ticket")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the relay ticket outlived the switch")
	}
	tickets := r.portal.tickets
	r.portal.set(func(p *fakePortal) { p.on = true })
	r.l.step(ctx)
	if r.portal.tickets != tickets+1 || r.l.sup.proc == nil {
		t.Fatal("no fresh ticket after switching back on")
	}
	r.l.stop()
}

func TestAStaleKeyFileIsRemovedAtStart(t *testing.T) {
	r := setup(t)
	r.portal.on = false
	if err := writeFile(r.dir, "key", strings.Repeat("ab", 32)+"\n"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.dir, ".key-123"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.run(t)
	eventually(t, "stale key removal", func() bool {
		left, _ := filepath.Glob(filepath.Join(r.dir, "*key*"))
		hidden, _ := filepath.Glob(filepath.Join(r.dir, ".key-*"))
		return len(left)+len(hidden) == 0
	})
}

func TestRelayChoice(t *testing.T) {
	r := setup(t)
	ctx := t.Context()
	defer r.l.stop()
	r.portal.set(func(p *fakePortal) {
		p.relays = []string{"https://dead.example.test", "https://refused.example.test", "https://r3.example.test"}
		p.dead = p.relays[0]
	})
	r.l.step(ctx)
	if r.l.sup.proc == nil || r.l.sup.proc.relay != "https://refused.example.test" {
		t.Fatal("not the first healthy relay")
	}
	r.l.step(ctx)
	r.portal.set(func(p *fakePortal) { p.now = p.now.Add(2 * time.Hour) })
	r.l.step(ctx)
	r.l.step(ctx)
	if r.portal.tickets != 2 {
		t.Fatalf("%d tickets: a healthy relay that refuses the ticket asks for a fresh one", r.portal.tickets)
	}
	r.portal.set(func(p *fakePortal) {
		p.dead = "https://refused.example.test"
		p.relays = p.relays[1:]
		p.now = p.now.Add(3 * time.Minute)
	})
	r.l.step(ctx)
	if r.l.sup.proc == nil || r.l.sup.proc.relay != "https://r3.example.test" {
		t.Fatal("did not move off a dead relay")
	}
	r.portal.set(func(p *fakePortal) { p.relays = []string{"https://r4.example.test"} })
	r.l.step(ctx)
	if r.l.sup.proc == nil || r.l.sup.proc.relay != "https://r4.example.test" {
		t.Fatal("kept a relay that left the map")
	}
	r.portal.set(func(p *fakePortal) { p.relays = nil })
	r.l.step(ctx)
	if r.l.sup.proc != nil {
		t.Fatal("kept running without a relay map")
	}
}

func TestCrashesBackOff(t *testing.T) {
	r := setup(t)
	ctx := t.Context()
	r.portal.relays = []string{"https://crash.example.test"}
	for range 5 {
		r.l.step(ctx)
	}
	if r.l.sup.fails != 1 {
		t.Fatalf("%d starts without waiting", r.l.sup.fails)
	}
	r.portal.set(func(p *fakePortal) { p.now = p.now.Add(time.Second) })
	r.l.step(ctx)
	if r.l.sup.fails != 2 || !r.l.sup.nextStart.Equal(r.portal.now.Add(2*time.Second)) {
		t.Fatalf("%+v", r.l.sup)
	}
	for _, tc := range []struct {
		fails int
		want  time.Duration
	}{{0, time.Second}, {1, time.Second}, {3, 4 * time.Second}, {50, 5 * time.Minute}} {
		if got := backoff(tc.fails, time.Second, 5*time.Minute); got != tc.want {
			t.Errorf("backoff(%d) = %v", tc.fails, got)
		}
	}
}

func TestHelperWithAnotherKeyIsRefused(t *testing.T) {
	r := setup(t)
	r.portal.relays = []string{"https://impostor.example.test"}
	r.l.step(t.Context())
	if _, up := r.l.Status(); up || r.l.sup.proc != nil {
		t.Fatal("accepted a helper with another endpoint ID")
	}
}

func TestRestartAfterCrashKeepsListening(t *testing.T) {
	r := setup(t)
	ln, err := r.l.Listen(ALPNMesh)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	r.run(t)
	r.waitUp(t)
	if _, err := r.l.Dial(t.Context(), peerID(peerCrash), ALPNMesh, Route{}); !errors.Is(err, ErrDown) {
		t.Fatal(err)
	}
	eventually(t, "crash seen", func() bool { _, up := r.l.Status(); return !up })
	eventually(t, "restart", func() bool {
		r.portal.set(func(p *fakePortal) { p.now = p.now.Add(time.Minute) })
		_, up := r.l.Status()
		return up
	})
	out, err := r.l.Dial(t.Context(), peerID(peerAccept), ALPNMesh, Route{})
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	in, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	_ = in.Close()
}

func TestProbe(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		hits++
		switch q.URL.Path {
		case "/ping":
		case "/moved/ping":
			http.Redirect(w, q, "/ping", http.StatusFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	if !probe(t.Context(), srv.URL) || !probe(t.Context(), srv.URL+"/") {
		t.Fatal("healthy relay refused")
	}
	if probe(t.Context(), srv.URL+"/moved") || probe(t.Context(), srv.URL+"/x") || probe(t.Context(), "://") || hits != 4 {
		t.Fatalf("unhealthy relay accepted or redirect followed, %d hits", hits)
	}
}

func TestNewRefusesBadOptions(t *testing.T) {
	p := &fakePortal{}
	for _, o := range []Options{{}, {Dir: "d", Binary: "b", Portal: p}, {Dir: "d", Binary: "b", Key: testKey(1)}, {Dir: "d", Key: testKey(1), Portal: p}} {
		if _, err := New(o); !errors.Is(err, ErrInput) {
			t.Fatal(err)
		}
	}
}

func TestLogWriterIsCapped(t *testing.T) {
	b := &safeBuffer{}
	w := &logWriter{log: slog.New(slog.NewTextHandler(b, nil))}
	for range 200 {
		for _, s := range []string{strings.Repeat("a", 1<<16), "\n"} {
			if n, err := io.WriteString(w, s); err != nil || n != len(s) {
				t.Fatal(n, err)
			}
		}
	}
	if n := strings.Count(b.String(), "\n"); n != maxLogLines || b.b.Len() > maxLogLines*(maxLogLine+100) {
		t.Fatalf("%d lines, %d bytes", n, b.b.Len())
	}
}
