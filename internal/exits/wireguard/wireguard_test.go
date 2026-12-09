package wireguard

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/curve25519"
	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"

	"github.com/popcan-app/popcan/internal/exits"
	"github.com/popcan-app/popcan/internal/exits/exitstest"
	"github.com/popcan-app/popcan/internal/routing"
)

var (
	peerAddr   = netip.MustParseAddr("10.9.0.1")
	clientAddr = "10.9.0.2/32"
	target     = netip.AddrPortFrom(peerAddr, 7).String()
)

type keypair struct{ priv, pub []byte }

func newKey(t *testing.T) keypair {
	t.Helper()
	priv := make([]byte, 32)
	if _, err := rand.Read(priv); err != nil {
		t.Fatal(err)
	}
	priv[0] &= 248
	priv[31] = priv[31]&127 | 64
	pub, err := curve25519.X25519(priv, curve25519.Basepoint)
	if err != nil {
		t.Fatal(err)
	}
	return keypair{priv, pub}
}

func b64(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

type peer struct {
	dev  *device.Device
	port int
}

func startPeer(t *testing.T, self keypair, client []byte) *peer {
	t.Helper()
	tnet, err := newTun([]netip.Addr{peerAddr}, 1420)
	if err != nil {
		t.Fatal(err)
	}
	dev := device.NewDevice(tnet, conn.NewDefaultBind(), device.NewLogger(device.LogLevelSilent, ""))
	uapi := fmt.Sprintf("private_key=%s\nlisten_port=0\npublic_key=%s\nallowed_ip=%s\n", hex.EncodeToString(self.priv), hex.EncodeToString(client), clientAddr)
	if err := dev.IpcSet(uapi); err != nil {
		t.Fatal(err)
	}
	if err := dev.Up(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(dev.Close)
	text, _ := dev.IpcGet()
	p := &peer{dev: dev}
	for line := range strings.SplitSeq(text, "\n") {
		if v, ok := strings.CutPrefix(line, "listen_port="); ok {
			p.port, _ = strconv.Atoi(v)
		}
	}
	if p.port == 0 {
		t.Fatal("no peer port")
	}
	for _, port := range []uint16{7, 53} {
		ln, err := gonet.ListenTCP(tnet.stack, tcpip.FullAddress{NIC: nicID, Addr: tcpip.AddrFromSlice(peerAddr.AsSlice()), Port: port}, ipv4.ProtocolNumber)
		if err != nil {
			t.Fatal(err)
		}
		exitstest.EchoServer(t, ln)
	}
	return p
}

func liveSpec(t *testing.T, id string) exits.Spec {
	client, server := newKey(t), newKey(t)
	p := startPeer(t, server, client.pub)
	return exits.Spec{ID: id, Kind: exits.KindWireGuard, WireGuard: routing.WireGuard{
		PrivateKey: b64(client.priv), PeerKey: b64(server.pub), Addresses: []string{clientAddr}, DNS: []string{peerAddr.String()},
		Endpoint: "127.0.0.1:" + strconv.Itoa(p.port), AllowedIPs: []string{"10.9.0.0/24"},
	}}
}

func deadSpec(t *testing.T, id string) exits.Spec {
	udp, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = udp.Close() })
	client, server := newKey(t), newKey(t)
	return exits.Spec{ID: id, Kind: exits.KindWireGuard, WireGuard: routing.WireGuard{
		PrivateKey: b64(client.priv), PeerKey: b64(server.pub), Addresses: []string{clientAddr},
		Endpoint: udp.LocalAddr().String(), AllowedIPs: []string{"0.0.0.0/0"},
	}}
}

func TestConformance(t *testing.T) {
	exitstest.Run(t, func(t *testing.T) exitstest.Harness {
		return exitstest.Harness{Pool: New(Options{}), Spec: liveSpec, DeadSpec: deadSpec, Target: target}
	})
}

type clock struct {
	mu  sync.Mutex
	off time.Duration
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return time.Now().Add(c.off)
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	c.off += d
	c.mu.Unlock()
}

func state(p *Pool, id string) exits.Health {
	for _, h := range p.Health() {
		if h.ID == id {
			return h
		}
	}
	return exits.Health{}
}

func TestDownAfterSilenceAndReconnect(t *testing.T) {
	c := &clock{}
	p := New(Options{Now: c.now, Tick: time.Hour})
	defer func() { _ = p.Close() }()
	s := liveSpec(t, "a")
	s.Reconnect = 10 * time.Second
	if err := p.Apply(t.Context(), []exits.Spec{s}); err != nil {
		t.Fatal(err)
	}
	exitstest.WaitUp(t, p, "a", 15*time.Second)

	c.advance(DownAfter + time.Second)
	if h := state(p, "a"); h.State != exits.Down || h.Error != "handshake" {
		t.Fatalf("not down after silence: %+v", h)
	}
	if _, err := p.Dial(t.Context(), "a", "tcp", target); !errors.Is(err, exits.ErrDown) {
		t.Fatal(err)
	}
	p.tick()
	p.tick()
	if p.tunnels["a"].restarts != 0 {
		t.Fatal("restarted before the reconnect delay")
	}
	c.advance(11 * time.Second)
	p.tick()
	if p.tunnels["a"].restarts != 1 {
		t.Fatal("no reconnect after the delay")
	}
	c.advance(-(DownAfter + 12*time.Second))
	if h := state(p, "a"); h.State == exits.Down {
		t.Fatalf("a restarted exit starts connecting: %+v", h)
	}
	exitstest.WaitUp(t, p, "a", 15*time.Second)
}

func TestNeverReconnectsWithZero(t *testing.T) {
	c := &clock{}
	p := New(Options{Now: c.now, Tick: time.Hour})
	defer func() { _ = p.Close() }()
	if err := p.Apply(t.Context(), []exits.Spec{deadSpec(t, "a")}); err != nil {
		t.Fatal(err)
	}
	if h := state(p, "a"); h.State != exits.Connecting {
		t.Fatalf("%+v", h)
	}
	c.advance(DownAfter)
	for range 3 {
		p.tick()
		c.advance(time.Hour)
	}
	if h := state(p, "a"); h.State != exits.Down || p.tunnels["a"].restarts != 0 {
		t.Fatalf("%+v", h)
	}
}

func TestReconnectChangeKeepsTunnel(t *testing.T) {
	p := New(Options{})
	defer func() { _ = p.Close() }()
	s := liveSpec(t, "a")
	if err := p.Apply(t.Context(), []exits.Spec{s}); err != nil {
		t.Fatal(err)
	}
	exitstest.WaitUp(t, p, "a", 15*time.Second)
	c, err := p.Dial(t.Context(), "a", "tcp", target)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	s.Reconnect = 30 * time.Second
	if err := p.Apply(t.Context(), []exits.Spec{s}); err != nil {
		t.Fatal(err)
	}
	exitstest.Echo(t, c)

	moved := liveSpec(t, "a")
	if err := p.Apply(t.Context(), []exits.Spec{moved}); err != nil {
		t.Fatal(err)
	}
	_ = c.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err := c.Write([]byte("x")); err == nil {
		if _, err := c.Read(make([]byte, 1)); err == nil {
			t.Fatal("a changed config must restart the tunnel")
		}
	}
	exitstest.WaitUp(t, p, "a", 15*time.Second)
}

func TestDialRefusesOutsideAllowedIPs(t *testing.T) {
	p := New(Options{})
	defer func() { _ = p.Close() }()
	if err := p.Apply(t.Context(), []exits.Spec{liveSpec(t, "a")}); err != nil {
		t.Fatal(err)
	}
	exitstest.WaitUp(t, p, "a", 15*time.Second)
	for _, addr := range []string{"192.0.2.1:80", "[2001:db8::1]:80", "10.9.0.1:0", "[fe80::1%eth0]:80"} {
		if _, err := p.Dial(t.Context(), "a", "tcp", addr); err == nil {
			t.Fatal(addr)
		}
	}
}

func TestHostileWireGuardFields(t *testing.T) {
	p := New(Options{})
	defer func() { _ = p.Close() }()
	base := deadSpec(t, "a")
	mut := func(f func(w *routing.WireGuard)) exits.Spec {
		s := base
		w := s.WireGuard
		w.Addresses = append([]string(nil), w.Addresses...)
		w.AllowedIPs = append([]string(nil), w.AllowedIPs...)
		f(&w)
		s.WireGuard = w
		return s
	}
	cases := map[string]exits.Spec{
		"short key":         mut(func(w *routing.WireGuard) { w.PrivateKey = b64(make([]byte, 31)) }),
		"uapi injection":    mut(func(w *routing.WireGuard) { w.PrivateKey += "\nlisten_port=1" }),
		"peer key":          mut(func(w *routing.WireGuard) { w.PeerKey = "nope" }),
		"psk":               mut(func(w *routing.WireGuard) { w.PresharedKey = "AAAA" }),
		"endpoint newline":  mut(func(w *routing.WireGuard) { w.Endpoint = "127.0.0.1:1\npublic_key=00" }),
		"endpoint port":     mut(func(w *routing.WireGuard) { w.Endpoint = "127.0.0.1:0" }),
		"endpoint host":     mut(func(w *routing.WireGuard) { w.Endpoint = "a_b.example.com:51820" }),
		"endpoint any":      mut(func(w *routing.WireGuard) { w.Endpoint = "0.0.0.0:51820" }),
		"no address":        mut(func(w *routing.WireGuard) { w.Addresses = nil }),
		"loopback address":  mut(func(w *routing.WireGuard) { w.Addresses = []string{"127.0.0.1/8"} }),
		"bad allowed":       mut(func(w *routing.WireGuard) { w.AllowedIPs = []string{"10.0.0.0/33"} }),
		"allowed injection": mut(func(w *routing.WireGuard) { w.AllowedIPs = []string{"0.0.0.0/0\nendpoint=192.0.2.1:1"} }),
		"no allowed":        mut(func(w *routing.WireGuard) { w.AllowedIPs = nil }),
		"many allowed":      mut(func(w *routing.WireGuard) { w.AllowedIPs = make([]string, 65) }),
		"dns":               mut(func(w *routing.WireGuard) { w.DNS = []string{"resolver.example.com"} }),
		"mtu":               mut(func(w *routing.WireGuard) { w.MTU = 100 }),
		"keepalive":         mut(func(w *routing.WireGuard) { w.Keepalive = -1 }),
	}
	for name, s := range cases {
		if err := p.Apply(t.Context(), []exits.Spec{s}); !errors.Is(err, exits.ErrSpec) {
			t.Errorf("%s accepted: %v", name, err)
		}
	}
	if len(p.Health()) != 0 {
		t.Fatal("a refused set changed the pool")
	}
}

func TestPrivateKeyReusedByTwoExits(t *testing.T) {
	p := New(Options{})
	defer func() { _ = p.Close() }()
	a := deadSpec(t, "a")
	b := deadSpec(t, "b")
	b.WireGuard.PrivateKey = a.WireGuard.PrivateKey
	if err := p.Apply(t.Context(), []exits.Spec{a, b}); !errors.Is(err, exits.ErrSpec) {
		t.Fatal(err)
	}
}

func TestEndpointResolution(t *testing.T) {
	var asked atomic.Int32
	live := liveSpec(t, "a")
	port := live.WireGuard.Endpoint[strings.LastIndexByte(live.WireGuard.Endpoint, ':')+1:]
	live.WireGuard.Endpoint = "vpn.example.com:" + port
	p := New(Options{Resolve: func(_ context.Context, host string) ([]netip.Addr, error) {
		asked.Add(1)
		if host != "vpn.example.com" {
			return nil, errors.New("unknown")
		}
		return []netip.Addr{netip.MustParseAddr("::1"), netip.MustParseAddr("127.0.0.1")}, nil
	}})
	defer func() { _ = p.Close() }()
	bad := deadSpec(t, "b")
	bad.WireGuard.Endpoint = "missing.example.com:51820"
	if err := p.Apply(t.Context(), []exits.Spec{live, bad}); err != nil {
		t.Fatal(err)
	}
	exitstest.WaitUp(t, p, "a", 15*time.Second)
	deadline := time.Now().Add(5 * time.Second)
	for state(p, "b").Error != "resolve" {
		if time.Now().After(deadline) {
			t.Fatalf("%+v", state(p, "b"))
		}
		time.Sleep(10 * time.Millisecond)
	}
	if h := state(p, "b"); h.State != exits.Down {
		t.Fatalf("%+v", h)
	}
	if asked.Load() < 2 {
		t.Fatal("hostname not resolved")
	}
}

func TestResolveFailureRetriesWithoutReconnect(t *testing.T) {
	c := &clock{}
	var ready atomic.Bool
	p := New(Options{Now: c.now, Tick: time.Hour, Resolve: func(context.Context, string) ([]netip.Addr, error) {
		if !ready.Load() {
			return nil, errors.New("not yet")
		}
		return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
	}})
	defer func() { _ = p.Close() }()
	s := liveSpec(t, "a")
	s.WireGuard.Endpoint = "vpn.example.com:" + s.WireGuard.Endpoint[strings.LastIndexByte(s.WireGuard.Endpoint, ':')+1:]
	if err := p.Apply(t.Context(), []exits.Spec{s}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for state(p, "a").Error != "resolve" {
		if time.Now().After(deadline) {
			t.Fatalf("%+v", state(p, "a"))
		}
		time.Sleep(10 * time.Millisecond)
	}
	p.tick()
	p.tick()
	if p.tunnels["a"].restarts != 0 {
		t.Fatal("retried before the backoff")
	}
	ready.Store(true)
	c.advance(time.Hour)
	p.tick()
	if p.tunnels["a"].restarts != 1 {
		t.Fatal("a resolve failure is never retried with Reconnect 0")
	}
	c.advance(-time.Hour)
	exitstest.WaitUp(t, p, "a", 15*time.Second)
	if p.tunnels["a"].failures != 1 {
		t.Fatal(p.tunnels["a"].failures)
	}
	p.tick()
	if p.tunnels["a"].failures != 0 {
		t.Fatal("backoff not reset once up")
	}
}

func TestProbeTargetsInsideTheTunnel(t *testing.T) {
	p := New(Options{})
	defer func() { _ = p.Close() }()
	dual := liveSpec(t, "dual")
	dual.WireGuard.DNS = []string{"2001:db8::53", "192.0.2.53", peerAddr.String()}
	none := liveSpec(t, "none")
	none.WireGuard.DNS = []string{"192.0.2.53"}
	if err := p.Apply(t.Context(), []exits.Spec{dual, none}); err != nil {
		t.Fatal(err)
	}
	exitstest.WaitUp(t, p, "dual", 15*time.Second)
	exitstest.WaitUp(t, p, "none", 15*time.Second)
	if d, err := p.Probe(t.Context(), "dual"); err != nil || d <= 0 {
		t.Fatal(d, err)
	}
	if _, err := p.Probe(t.Context(), "none"); !errors.Is(err, ErrNoProbe) {
		t.Fatal(err)
	}
	if h := state(p, "none"); h.State != exits.Up || h.Error != "" {
		t.Fatalf("a healthy exit without a probe target turned down: %+v", h)
	}
}

func TestProbeTargetChoice(t *testing.T) {
	for _, c := range []struct {
		addrs, allowed, dns []string
		endpoint, want      string
	}{
		{[]string{"10.0.0.2/32"}, []string{"0.0.0.0/0"}, []string{"2001:db8::53", "10.0.0.1"}, "192.0.2.1:51820", "10.0.0.1:53"},
		{[]string{"10.0.0.2/32"}, []string{"10.0.0.0/24"}, []string{"192.0.2.53"}, "192.0.2.1:51820", ""},
		{[]string{"10.0.0.2/32"}, []string{"0.0.0.0/0"}, nil, "192.0.2.1:51820", "192.0.2.1:51820"},
		{[]string{"10.0.0.2/32", "fd00::2/128"}, []string{"::/0"}, []string{"10.0.0.1", "2001:db8::53"}, "192.0.2.1:51820", "[2001:db8::53]:53"},
	} {
		s := exits.Spec{ID: "a", Kind: exits.KindWireGuard, WireGuard: routing.WireGuard{
			PrivateKey: b64(newKey(t).priv), PeerKey: b64(newKey(t).pub), Addresses: c.addrs, AllowedIPs: c.allowed, DNS: c.dns, Endpoint: c.endpoint,
		}}
		cfg, err := parse(s)
		if err != nil {
			t.Fatal(c, err)
		}
		tn := &tunnel{cfg: cfg, endpoint: netip.MustParseAddrPort(c.endpoint)}
		got, ok := tn.probeTarget()
		if (c.want == "") == ok || (ok && got.String() != c.want) {
			t.Fatal(c, got, ok)
		}
	}
}

func TestDialUsesCachedStats(t *testing.T) {
	p := New(Options{Tick: time.Hour})
	defer func() { _ = p.Close() }()
	if err := p.Apply(t.Context(), []exits.Spec{liveSpec(t, "a")}); err != nil {
		t.Fatal(err)
	}
	exitstest.WaitUp(t, p, "a", 15*time.Second)
	tn := p.tunnels["a"]
	tn.mu.Lock()
	tn.cached, tn.statsAt = stats{}, time.Now()
	tn.mu.Unlock()
	if _, err := p.Dial(t.Context(), "a", "tcp", target); !errors.Is(err, exits.ErrDown) {
		t.Fatal("Dial read the device instead of the cache", err)
	}
	if state(p, "a").State != exits.Up {
		t.Fatal("Health must read the device")
	}
	c, err := p.Dial(t.Context(), "a", "tcp", target)
	if err != nil {
		t.Fatal(err)
	}
	_ = c.Close()
}

func TestMappedPrefixes(t *testing.T) {
	for in, want := range map[string]string{
		"::ffff:0.0.0.0/96":   "0.0.0.0/0",
		"::ffff:10.0.0.0/104": "10.0.0.0/8",
		"::ffff:10.0.0.1":     "10.0.0.1/32",
		"10.0.0.0/8":          "10.0.0.0/8",
		"2001:db8::/32":       "2001:db8::/32",
	} {
		if p, ok := prefixOrAddr(in); !ok || p.String() != want {
			t.Fatal(in, p, ok)
		}
	}
	for _, in := range []string{"::ffff:0.0.0.0/95", "::/0%eth0", "fe80::1%eth0"} {
		if _, ok := prefixOrAddr(in); ok {
			t.Fatal(in)
		}
	}
}

func FuzzParseSpec(f *testing.F) {
	f.Add("AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=", "10.0.0.2/32", "0.0.0.0/0", "192.0.2.1:51820", "10.0.0.1", 1420, 25)
	f.Add("x", "::1", "::/0", "[2001:db8::1]:1", "", 0, 0)
	f.Fuzz(func(t *testing.T, key, addr, allowed, ep, dns string, mtu, keepalive int) {
		s := exits.Spec{ID: "a", Kind: exits.KindWireGuard, WireGuard: routing.WireGuard{
			PrivateKey: key, PeerKey: key, Addresses: []string{addr}, AllowedIPs: []string{allowed}, Endpoint: ep, MTU: mtu, Keepalive: keepalive,
		}}
		if dns != "" {
			s.WireGuard.DNS = []string{dns}
		}
		c, err := parse(s)
		if err != nil {
			return
		}
		u := c.uapi(netip.MustParseAddrPort("192.0.2.1:1"))
		if strings.Count(u, "\n") != strings.Count(u, "=") {
			t.Fatalf("uapi line injection: %q", u)
		}
	})
}
