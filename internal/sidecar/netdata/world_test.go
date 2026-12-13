package netdata

import (
	"bufio"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/routing"
	"github.com/popcan-app/popcan/internal/traffic"
)

var noon = time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)

const (
	uidFree    = 10100
	uidBank    = 10101
	uidBlocked = 10102
	uidShop    = 10103
	uidShared  = 10104
	egressAddr = "192.0.2.10:7320"
	resolver   = "192.0.2.53:53"
	exitDNSSrv = "10.64.0.1:53"
)

var token = strings.Repeat("t", 40)

func testConfig() netplan.Sidecar {
	return netplan.Sidecar{
		Version: netplan.Version, Generation: 1, Device: "d1", Location: "UTC",
		Listeners:  netplan.Listeners{TCP: 17310, DNS: 17311, RouteDNS: 17313, Mitm: 17312},
		Egress:     netplan.Egress{Addr: egressAddr, Token: token},
		KillSwitch: true,
		UIDs: []netplan.UID{
			{UID: uidFree, Packages: []string{"com.example.free"}},
			{UID: uidBank, Packages: []string{"com.example.bank"}},
			{UID: uidBlocked, Packages: []string{"com.example.blocked"}},
			{UID: uidShop, Packages: []string{"com.example.shop"}},
			{UID: uidShared, Packages: []string{"com.example.shared.a", "com.example.shared.b"}},
		},
		Rules: routing.Rules{Default: routing.ExitDirect, Rules: []routing.Rule{
			{ID: "bank", Enabled: true, Conditions: []routing.Condition{{Kind: "app", Value: "com.example.bank"}}, Exit: "wg-home"},
			{ID: "ads", Enabled: true, Conditions: []routing.Condition{{Kind: "domain", Value: "*.ads.example"}}, Exit: routing.ExitBlock},
		}},
		Apps:  []netplan.AppExit{{Package: "com.example.blocked", Exit: routing.ExitBlock}},
		Exits: []string{"wg-home"},
		Guard: []netip.Prefix{netip.MustParsePrefix("172.30.0.0/16")},
		DNS: netplan.DNS{
			Upstreams: []netplan.Upstream{{Protocol: "plain", Addr: "192.0.2.53"}},
			Fallback:  []netplan.Upstream{}, Blocklists: []netplan.BlocklistRef{}, Allow: []string{},
			VPNDNS: true, ExitDNS: []netplan.ExitDNS{{Exit: "wg-home", Servers: []string{"10.64.0.1"}}},
		},
		Mitm: netplan.Mitm{Apps: []netplan.Decrypt{}, Windows: []netplan.Window{}, Pins: []netplan.Pin{}},
	}
}

type egressReply struct {
	status int
	reason string
}

type connectReq struct {
	target, exit, auth string
}

type world struct {
	t       *testing.T
	p       *Plane
	mu      sync.Mutex
	uid     int
	known   bool
	dst     netip.AddrPort
	events  []traffic.Event
	dials   []string
	connect []connectReq
	reply   egressReply
	answers map[string]netip.Addr
	onDial  func()
	clock   time.Time
	tlsUp   *traffic.CA
}

func newWorld(t *testing.T, cfg netplan.Sidecar) *world {
	t.Helper()
	w := startWorld(t, Options{})
	if cfg.Generation > 0 {
		cfg.Listeners = freePorts(t)
		if _, err := w.p.Apply(cfg); err != nil {
			t.Fatal(err)
		}
	}
	return w
}

func startWorld(t *testing.T, o Options) *world {
	t.Helper()
	w := &world{t: t, known: true, reply: egressReply{status: http.StatusOK}, answers: map[string]netip.Addr{
		"bank.example": netip.MustParseAddr("198.51.100.20"), "free.example": netip.MustParseAddr("198.51.100.30"),
		"tracker.ads.example": netip.MustParseAddr("198.51.100.40"),
	}}
	w.clock = noon
	o.Now = func() time.Time { w.mu.Lock(); defer w.mu.Unlock(); return w.clock }
	o.Emit, o.Owners, o.Dial = w.emit, w, w.dial
	o.OrigDst = func(net.Conn) (netip.AddrPort, error) { w.mu.Lock(); defer w.mu.Unlock(); return w.dst, nil }
	o.Self = func(a netip.Addr) bool { return a == netip.MustParseAddr("172.17.0.2") }
	o.Sniff, o.Timeout = 50*time.Millisecond, 2*time.Second
	if o.Loopback == nil {
		o.Loopback = []netip.Addr{netip.MustParseAddr("127.0.0.1")}
	}
	w.p = New(o)
	t.Cleanup(func() { _ = w.p.Close() })
	return w
}

func freePorts(t *testing.T) netplan.Listeners {
	t.Helper()
	var ports []int
	for len(ports) < 4 {
		ln, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		port := ln.Addr().(*net.TCPAddr).Port
		_ = ln.Close()
		pc, err := net.ListenPacket("udp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		if err != nil {
			continue
		}
		_ = pc.Close()
		if !slices.Contains(ports, port) {
			ports = append(ports, port)
		}
	}
	return netplan.Listeners{TCP: ports[0], DNS: ports[1], RouteDNS: ports[2], Mitm: ports[3]}
}

func (w *world) emit(e traffic.Event) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.events = append(w.events, e)
}

func (w *world) TCP(netip.AddrPort, netip.AddrPort) (int, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.uid, w.known
}

func (w *world) UDP(netip.AddrPort) (int, bool) { return w.TCP(netip.AddrPort{}, netip.AddrPort{}) }

func (w *world) as(uid int, dst string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.uid, w.known = uid, uid >= 0
	if dst != "" {
		w.dst = netip.MustParseAddrPort(dst)
	}
}

func (w *world) dialed() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := w.dials
	w.dials = nil
	return out
}

func (w *world) connects() []connectReq {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := w.connect
	w.connect = nil
	return out
}

func (w *world) flows() []traffic.Flow {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []traffic.Flow
	for _, e := range w.events {
		if e.Flow != nil {
			out = append(out, *e.Flow)
		}
	}
	return out
}

func (w *world) has(fn func(traffic.Event) bool) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.ContainsFunc(w.events, fn)
}

func (w *world) dnsEvents() []traffic.DNSQuery {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []traffic.DNSQuery
	for _, e := range w.events {
		if e.DNS != nil {
			out = append(out, *e.DNS)
		}
	}
	return out
}

func (w *world) dial(_ context.Context, network, addr string) (net.Conn, error) {
	w.mu.Lock()
	w.dials = append(w.dials, network+" "+addr)
	reply, hook, up := w.reply, w.onDial, w.tlsUp
	w.onDial = nil
	w.mu.Unlock()
	if hook != nil {
		hook()
	}
	a, b := net.Pipe()
	switch {
	case network == "tcp" && addr == egressAddr:
		go w.serveEgress(b, reply)
	case network == "udp" && addr == resolver:
		go w.serveDNS(b, false)
	case network == "tcp" && addr == resolver:
		go w.serveDNS(b, true)
	case network == "tcp" && up != nil:
		go serveTLS(b, up)
	case network == "tcp":
		go serveEcho(b)
	default:
		_ = a.Close()
		_ = b.Close()
		return nil, errors.New("unreachable")
	}
	return a, nil
}

func serveTLS(c net.Conn, ca *traffic.CA) {
	defer c.Close()
	ts := tls.Server(c, &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: func(h *tls.ClientHelloInfo) (*tls.Certificate, error) {
		return ca.Leaf(h.ServerName)
	}})
	_, _ = io.Copy(io.Discard, ts)
}

func serveEcho(c net.Conn) {
	defer c.Close()
	line, err := bufio.NewReader(c).ReadString('\n')
	if err != nil {
		return
	}
	_, _ = io.WriteString(c, "echo "+line)
}

func (w *world) serveEgress(c net.Conn, reply egressReply) {
	br := bufio.NewReader(c)
	req, err := http.ReadRequest(br)
	if err != nil {
		_ = c.Close()
		return
	}
	w.mu.Lock()
	w.connect = append(w.connect, connectReq{target: req.RequestURI, exit: req.Header.Get(netplan.HeaderExit), auth: req.Header.Get("Proxy-Authorization")})
	w.mu.Unlock()
	if reply.status != http.StatusOK {
		_, _ = io.WriteString(c, "HTTP/1.1 "+strconv.Itoa(reply.status)+" No\r\n"+netplan.HeaderReason+": "+reply.reason+"\r\nContent-Length: 0\r\n\r\n")
		_ = c.Close()
		return
	}
	_, _ = io.WriteString(c, "HTTP/1.1 200 OK\r\n\r\n")
	rc := &bufConn{Conn: c, r: br}
	if req.RequestURI == exitDNSSrv || req.RequestURI == resolver {
		w.serveDNS(rc, true)
		return
	}
	serveEcho(rc)
}

func (w *world) serveDNS(c net.Conn, stream bool) {
	defer c.Close()
	var msg []byte
	if stream {
		var hdr [2]byte
		if _, err := io.ReadFull(c, hdr[:]); err != nil {
			return
		}
		msg = make([]byte, binary.BigEndian.Uint16(hdr[:]))
		if _, err := io.ReadFull(c, msg); err != nil {
			return
		}
	} else {
		buf := make([]byte, 600)
		n, err := c.Read(buf)
		if err != nil {
			return
		}
		msg = buf[:n]
	}
	q, err := traffic.ParseDNSQuestion(msg, traffic.DNSMaxMessage)
	if err != nil {
		return
	}
	out := w.answerFor(q)
	if stream {
		out = frame(out)
	}
	_, _ = c.Write(out)
}

func (w *world) answerFor(q traffic.DNSQuestion) []byte {
	b := dnsmessage.NewBuilder(nil, dnsmessage.Header{ID: q.ID, Response: true, RecursionAvailable: true})
	name := dnsmessage.MustNewName(q.Name + ".")
	_ = b.StartQuestions()
	_ = b.Question(dnsmessage.Question{Name: name, Type: dnsmessage.Type(q.Type), Class: dnsmessage.ClassINET})
	_ = b.StartAnswers()
	if a, ok := w.answers[q.Name]; ok && q.Type == traffic.DNSTypeA {
		_ = b.AResource(dnsmessage.ResourceHeader{Name: name, Class: dnsmessage.ClassINET, TTL: 300}, dnsmessage.AResource{A: a.As4()})
	}
	out, _ := b.Finish()
	return out
}

func query(t *testing.T, name string, qtype uint16) []byte {
	t.Helper()
	b, err := traffic.DNSQuestion{Name: name, Type: qtype, Class: 1}.Query(0x4242)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func parseReply(t *testing.T, b []byte) (dnsmessage.Header, []netip.Addr) {
	t.Helper()
	if b == nil {
		t.Fatal("no reply")
	}
	var p dnsmessage.Parser
	h, err := p.Start(b)
	if err != nil {
		t.Fatal(err)
	}
	_ = p.SkipAllQuestions()
	var addrs []netip.Addr
	for {
		rh, err := p.AnswerHeader()
		if err != nil {
			break
		}
		if rh.Type == dnsmessage.TypeA {
			r, _ := p.AResource()
			addrs = append(addrs, netip.AddrFrom4(r.A))
		} else {
			_ = p.SkipAnswer()
		}
	}
	return h, addrs
}

func sha(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func (w *world) tcp(uid int, dst string, send []byte) ([]byte, traffic.Flow) {
	w.t.Helper()
	w.as(uid, dst)
	before := len(w.flows())
	app, side := net.Pipe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		w.p.handleTCP(w.t.Context(), side)
	}()
	_ = app.SetDeadline(time.Now().Add(5 * time.Second))
	var got []byte
	if send != nil {
		if _, err := app.Write(send); err == nil {
			got, _ = io.ReadAll(app)
		}
	} else {
		got, _ = io.ReadAll(app)
	}
	_ = app.Close()
	<-done
	fl := w.flows()
	if len(fl) != before+1 {
		w.t.Fatalf("flows %d, want %d", len(fl), before+1)
	}
	return got, fl[len(fl)-1]
}
