package netdata

import (
	"bufio"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"syscall"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/popcan-app/popcan/internal/exits"
	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/routing"
	"github.com/popcan-app/popcan/internal/traffic"
)

const liveDst = "198.51.100.30:443"

func loop(port int) string { return net.JoinHostPort("127.0.0.1", strconv.Itoa(port)) }

func (w *world) raw(port int) net.Conn {
	w.t.Helper()
	c, err := net.Dial("tcp4", loop(port))
	if err != nil {
		w.t.Fatal(err)
	}
	w.t.Cleanup(func() { _ = c.Close() })
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	return c
}

func (w *world) open(port, uid int) net.Conn {
	w.t.Helper()
	w.as(uid, liveDst)
	c := w.raw(port)
	_, _ = c.Write([]byte("hello"))
	eventually(w.t, "the connection never became live", func() bool {
		w.p.live.mu.Lock()
		defer w.p.live.mu.Unlock()
		for lc := range w.p.live.m {
			if lc.client.RemoteAddr().String() == c.LocalAddr().String() {
				return true
			}
		}
		return false
	})
	return c
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatal(what)
}

func alive(t *testing.T, name string, c net.Conn) {
	t.Helper()
	if _, err := c.Write([]byte("more\n")); err != nil {
		t.Fatal(name, err)
	}
	if line, err := bufio.NewReader(c).ReadString('\n'); err != nil || line != "echo hellomore\n" {
		t.Fatalf("%s was cut: %q %v", name, line, err)
	}
}

func cut(t *testing.T, name string, c net.Conn) {
	t.Helper()
	_ = c.SetDeadline(time.Now().Add(2 * time.Second))
	_, err := c.Read(make([]byte, 8))
	if ne, ok := errors.AsType[net.Error](err); err == nil || ok && ne.Timeout() {
		t.Fatalf("%s survived: %v", name, err)
	}
}

func (w *world) refused(name string, port int) {
	w.t.Helper()
	c, err := net.Dial("tcp4", loop(port))
	if errors.Is(err, syscall.ECONNRESET) {
		return
	}
	if err != nil {
		w.t.Fatal(name, err)
	}
	defer c.Close()
	cut(w.t, name, c)
}

func (w *world) apply(mod func(*netplan.Sidecar)) {
	w.t.Helper()
	cfg := testConfig()
	st := w.p.State()
	cfg.Listeners, cfg.Generation = st.Listeners, st.Generation+1
	mod(&cfg)
	if _, err := w.p.Apply(cfg); err != nil {
		w.t.Fatal(err)
	}
}

func TestApplyResetsOnlyConnectionsWhoseDecisionChanged(t *testing.T) {
	for _, listener := range []string{"tcp", "mitm"} {
		t.Run(listener, func(t *testing.T) {
			w := newWorld(t, testConfig())
			port := w.p.State().Listeners.TCP
			if listener == "mitm" {
				port = w.p.State().Listeners.Mitm
			}
			free, shop, shared, bank := w.open(port, uidFree), w.open(port, uidShop), w.open(port, uidShared), w.open(port, uidBank)
			w.apply(func(c *netplan.Sidecar) {
				c.Exits = []string{"wg-home", "wg-other"}
				c.Apps = append(c.Apps, netplan.AppExit{Package: "com.example.free", Exit: "wg-other"}, netplan.AppExit{Package: "com.example.shared.a", Exit: routing.ExitBlock})
			})
			cut(t, "direct to vpn", free)
			cut(t, "direct to block", shared)
			alive(t, "unchanged direct", shop)
			alive(t, "unchanged vpn", bank)

			bank, shop = w.open(port, uidBank), w.open(port, uidShop)
			w.apply(func(c *netplan.Sidecar) {
				c.Exits = []string{"wg-home", "wg-other"}
				c.Rules.Rules[0].Exit = "wg-other"
			})
			cut(t, "vpn to another vpn", bank)
			alive(t, "unchanged direct", shop)

			shop = w.open(port, uidShop)
			w.apply(func(c *netplan.Sidecar) { c.Guard = append(c.Guard, netip.MustParsePrefix("198.51.100.0/24")) })
			cut(t, "newly guarded destination", shop)
			if err := w.p.Close(); err != nil {
				t.Fatal(err)
			}
			if len(w.p.live.m) != 0 || len(w.p.uids.n) != 0 || len(w.p.conns) != 0 {
				t.Fatalf("left behind: live %d uids %v conns %d", len(w.p.live.m), w.p.uids.n, len(w.p.conns))
			}
		})
	}
}

func TestTimeRuleCutsOpenConnections(t *testing.T) {
	for _, listener := range []string{"tcp", "mitm"} {
		t.Run(listener, func(t *testing.T) {
			cfg := testConfig()
			cfg.Rules.Rules = append(cfg.Rules.Rules, routing.Rule{ID: "night", Enabled: true, Exit: routing.ExitBlock, Conditions: []routing.Condition{
				{Kind: "app", Value: "com.example.free"}, {Kind: "time", Value: "22:00-06:00"},
			}})
			w := newWorld(t, cfg)
			at := func(h, m int) {
				w.mu.Lock()
				w.clock = time.Date(2026, 12, 5, h, m, 0, 0, time.UTC)
				w.mu.Unlock()
				w.p.tick()
			}
			port := w.p.State().Listeners.TCP
			if listener == "mitm" {
				port = w.p.State().Listeners.Mitm
			}
			at(21, 58)
			free, shop := w.open(port, uidFree), w.open(port, uidShop)
			at(21, 59)
			alive(t, "before the rule starts", free)
			free = w.open(port, uidFree)
			at(22, 0)
			cut(t, "blocked from 22:00", free)
			alive(t, "an app the rule does not name", shop)
		})
	}
}

func TestKillSwitchCutsFallenBackConnections(t *testing.T) {
	cfg := testConfig()
	cfg.KillSwitch = false
	w := newWorld(t, cfg)
	w.reply = egressReply{status: http.StatusServiceUnavailable, reason: netplan.ReasonDown}
	port := w.p.State().Listeners.TCP
	c := w.open(port, uidBank)
	if !slices.Contains(w.dialed(), "tcp "+liveDst) {
		t.Fatal("did not fall back")
	}
	w.apply(func(c *netplan.Sidecar) { c.KillSwitch = false })
	alive(t, "unchanged fallback", c)
	c = w.open(port, uidBank)
	w.apply(func(c *netplan.Sidecar) { c.KillSwitch = true })
	cut(t, "fallback with the kill switch on", c)
}

func TestApplyDuringDialIsNotMissed(t *testing.T) {
	w := newWorld(t, testConfig())
	w.mu.Lock()
	w.onDial = func() {
		w.apply(func(c *netplan.Sidecar) {
			c.Apps = append(c.Apps, netplan.AppExit{Package: "com.example.free", Exit: routing.ExitBlock})
		})
	}
	w.mu.Unlock()
	got, f := w.tcp(uidFree, liveDst, []byte("secret\n"))
	if len(got) != 0 || f.Exit != routing.ExitBlock || f.Reason != ReasonChanged {
		t.Fatalf("connected under the old config: %q %+v", got, f)
	}
}

func TestDeniedExitNeverFallsBack(t *testing.T) {
	cfg := testConfig()
	cfg.KillSwitch = false
	w := newWorld(t, cfg)
	w.reply = egressReply{status: http.StatusForbidden, reason: exits.ReasonDenied}
	if _, f := w.tcp(uidBank, liveDst, []byte("hello\n")); f.Exit != routing.ExitBlock || f.Reason != exits.ReasonDenied {
		t.Fatalf("%+v", f)
	}
	w.as(uidBank, "")
	h, _ := parseReply(t, w.p.answer(t.Context(), dnsRoute, query(t, "bank.example", traffic.DNSTypeA), netip.AddrPort{}, netip.AddrPort{}, false))
	if h.RCode != dnsmessage.RCodeRefused {
		t.Fatal(h.RCode)
	}
	if d := w.dialed(); slices.ContainsFunc(d, func(s string) bool { return s != "tcp "+egressAddr }) {
		t.Fatal(d)
	}
}

func TestListensAndRefusesBeforeTheFirstConfig(t *testing.T) {
	ports := freePorts(t)
	w := startWorld(t, Options{Listen: ports})
	w.as(uidFree, liveDst)
	for _, port := range []int{ports.TCP, ports.Mitm, ports.DNS, ports.RouteDNS} {
		if ln, err := net.Listen("tcp4", loop(port)); err == nil {
			_ = ln.Close()
			t.Fatalf("port %d is free before the first config", port)
		}
	}
	for _, port := range []int{ports.TCP, ports.Mitm} {
		w.refused("connection before the first config", port)
	}
	for _, port := range []int{ports.DNS, ports.RouteDNS} {
		u, err := net.Dial("udp4", loop(port))
		if err != nil {
			t.Fatal(err)
		}
		_ = u.SetDeadline(time.Now().Add(5 * time.Second))
		_, _ = u.Write(query(t, "free.example", traffic.DNSTypeA))
		buf := make([]byte, 512)
		n, err := u.Read(buf)
		_ = u.Close()
		if err != nil {
			t.Fatal(err)
		}
		if h, _ := parseReply(t, buf[:n]); h.RCode != dnsmessage.RCodeRefused {
			t.Fatal(h.RCode)
		}
	}
	if d := w.dialed(); len(d) != 0 {
		t.Fatalf("dialled %v without a config", d)
	}
	if st := w.p.State(); st.Generation != 0 {
		t.Fatal(st)
	}

	first := w.p.running
	cfg := testConfig()
	cfg.Listeners = ports
	if _, err := w.p.Apply(cfg); err != nil {
		t.Fatal(err)
	}
	if w.p.running != first {
		t.Fatal("the same ports were bound again")
	}
	alive(t, "default port", w.open(ports.TCP, uidFree))

	cfg.Generation, cfg.Listeners = 2, freePorts(t)
	if _, err := w.p.Apply(cfg); err != nil {
		t.Fatal(err)
	}
	alive(t, "the config's port", w.open(cfg.Listeners.TCP, uidFree))
}

func TestApplyReportsEveryListener(t *testing.T) {
	ports := freePorts(t)
	hold, err := net.Listen("tcp4", loop(ports.TCP))
	if err != nil {
		t.Fatal(err)
	}
	defer hold.Close()
	w := startWorld(t, Options{Listen: ports})
	w.mu.Lock()
	w.events = nil
	w.mu.Unlock()
	cfg := testConfig()
	cfg.Listeners = ports
	if _, err := w.p.Apply(cfg); err != nil {
		t.Fatal(err)
	}
	for part, up := range map[string]bool{"tcp": false, "mitm": true, "dns": true, "dns-route": true} {
		if h, ok := w.lastHealth(part); !ok || h.Up != up || h.Generation != 1 {
			t.Fatalf("%s: %v %+v", part, ok, h)
		}
	}
}

func TestRetryKeepsTheBoundSockets(t *testing.T) {
	ports := freePorts(t)
	hold, err := net.ListenPacket("udp4", loop(ports.RouteDNS))
	if err != nil {
		t.Fatal(err)
	}
	defer hold.Close()
	w := startWorld(t, Options{Listen: ports})
	var tcp io.Closer
	for _, so := range w.p.running.parts["dns-route"].socks {
		if so.tcp {
			tcp = so.c
		}
	}
	w.p.retryListeners()
	for _, so := range w.p.running.parts["dns-route"].socks {
		if so.tcp && (so.c == nil || so.c != tcp) {
			t.Fatal("a bound socket was released by a retry")
		}
	}
}

func TestHeldIPv6PortIsReported(t *testing.T) {
	probe, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Skip("no IPv6 loopback")
	}
	defer probe.Close()
	ports := freePorts(t)
	ports.TCP = probe.Addr().(*net.TCPAddr).Port
	w := startWorld(t, Options{Listen: ports, Loopback: []netip.Addr{netip.MustParseAddr("127.0.0.1"), netip.MustParseAddr("::1")}})
	if h, ok := w.lastHealth("tcp"); !ok || h.Up {
		t.Fatalf("an app holding [::1] is hidden: %+v", h)
	}
}

func TestPerUIDAndTotalConnectionCaps(t *testing.T) {
	w := startWorld(t, Options{MaxConns: 5, MaxPerUID: 2})
	cfg := testConfig()
	cfg.Listeners = freePorts(t)
	if _, err := w.p.Apply(cfg); err != nil {
		t.Fatal(err)
	}
	ports := cfg.Listeners
	a := w.open(ports.TCP, uidFree)
	_ = w.open(ports.Mitm, uidFree)
	for _, port := range []int{ports.TCP, ports.Mitm, ports.RouteDNS, ports.DNS} {
		w.refused("connection over the app's cap", port)
	}
	eventually(t, "no flow for a refused connection", func() bool { return len(w.flows()) >= 2 })
	if fl := w.flows(); len(fl) != 2 || fl[0].Reason != netplan.ReasonBusy || fl[0].Exit != routing.ExitBlock || fl[0].UID != uidFree {
		t.Fatalf("%+v", fl)
	}
	_ = w.open(ports.TCP, uidShop)
	_ = w.open(ports.TCP, uidShop)
	_ = w.open(ports.TCP, uidBank)
	w.as(uidShared, liveDst)
	w.refused("connection over the total cap", ports.TCP)
	alive(t, "first connection", a)
	_ = a.Close()
	eventually(t, "slot not returned", func() bool { return len(w.p.conns) < 5 })
	alive(t, "connection in the freed slot", w.open(ports.TCP, uidFree))
}

func TestDecryptCapSplices(t *testing.T) {
	cert, key, err := traffic.NewCA("Popcan test CA", func() time.Time { return noon })
	if err != nil {
		t.Fatal(err)
	}
	cfg := testConfig()
	cfg.Mitm = netplan.Mitm{CertPEM: cert, KeyPEM: key, Apps: []netplan.Decrypt{{Package: "com.example.free", Mode: traffic.Always}}, Windows: []netplan.Window{}, Pins: []netplan.Pin{}}
	w := newWorld(t, cfg)
	for range maxDecrypt {
		w.p.decrypts <- struct{}{}
	}
	w.as(uidFree, liveDst)
	c := w.raw(w.p.State().Listeners.Mitm)
	_, _ = c.Write(append(clientHello(t, "free.example"), '\n'))
	if _, err := bufio.NewReader(c).ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	_ = c.Close()
	eventually(t, "no flow", func() bool { return len(w.flows()) == 1 })
	if f := w.flows()[0]; f.Decrypted || f.Reason != "default:busy" {
		t.Fatalf("%+v", f)
	}
	if len(w.p.decrypts) != maxDecrypt {
		t.Fatal("released a slot it never took")
	}
}
