package machinetest_test

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/egress"
	"github.com/popcan-app/popcan/internal/exits"
	fakeexit "github.com/popcan-app/popcan/internal/exits/fake"
	"github.com/popcan-app/popcan/internal/exits/machine"
	"github.com/popcan-app/popcan/internal/exits/mux"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/helper"
	"github.com/popcan-app/popcan/internal/machines/link"
	"github.com/popcan-app/popcan/internal/machines/machinetest"
	"github.com/popcan-app/popcan/internal/machines/public"
	"github.com/popcan-app/popcan/internal/machines/remote"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/netapply"
	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/network"
	"github.com/popcan-app/popcan/internal/routing"
	"github.com/popcan-app/popcan/internal/sidecar/netdata"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/traffic"
)

const (
	uidDirect = 10100
	uidVPN    = 10101
	uidExit   = 10102
	wgKey     = "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="
)

var (
	// onDevices is the address of the phone's machine for its phone; the test listens at one of this computer instead.
	onDevices = netip.MustParseAddr("172.30.255.254")
	attic     = netip.MustParseAddrPort("198.51.100.3:20001")
	site      = netip.MustParseAddrPort("203.0.113.80:80")
	home      = wire.Networks{Guard: []netip.Prefix{netip.MustParsePrefix("172.30.0.0/16")}, Home: []netip.Prefix{netip.MustParsePrefix("192.168.0.0/16"), netip.MustParsePrefix("203.0.113.9/32")}}
)

// lined is machines.Lines over the real tunnel: what the service will be for the network.
type lined struct {
	p *popcan

	mu      sync.Mutex
	site    machines.Site
	exits   map[string]netip.Addr
	changed chan struct{}
}

func (l *lined) set(f func()) {
	l.mu.Lock()
	defer l.mu.Unlock()
	f()
	close(l.changed)
	l.changed = make(chan struct{})
}

func (l *lined) Site(context.Context) (machines.Site, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.site.Networks.Guard) == 0 {
		return machines.Site{Machine: l.site.Machine}, machines.ErrNetworks
	}
	return l.site, nil
}

func (l *lined) Exits(context.Context) ([]machines.Exit, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := []machines.Exit{}
	for id := range l.exits {
		out = append(out, machines.Exit{Machine: id, Name: "Attic"})
	}
	return out, nil
}

func (l *lined) DialExit(ctx context.Context, id string, to netip.AddrPort) (net.Conn, error) {
	l.mu.Lock()
	at, ok := l.exits[id]
	l.mu.Unlock()
	if !ok {
		return nil, machines.ErrNotFound
	}
	return public.Through(ctx, l.p, at, to)
}

func (l *lined) Egress(context.Context) (net.Listener, error) {
	return l.p.Listen(netip.AddrPortFrom(wire.Main, wire.PortEgress))
}

func (l *lined) Changed() <-chan struct{} {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.changed
}

// phoneApps is the sidecar's real data plane with the apps in front of it. Whatever it opens itself is a way past the exits.
type phoneApps struct {
	t     *testing.T
	plane *netdata.Plane

	mu     sync.Mutex
	uid    int
	dst    netip.AddrPort
	egress string
	ports  netplan.Listeners
	direct []string
}

func (p *phoneApps) TCP(netip.AddrPort, netip.AddrPort) (int, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.uid, true
}

func (p *phoneApps) UDP(netip.AddrPort) (int, bool) { return p.TCP(netip.AddrPort{}, netip.AddrPort{}) }

func (p *phoneApps) dial(ctx context.Context, network, addr string) (net.Conn, error) {
	p.mu.Lock()
	out := addr == p.egress
	if !out {
		p.direct = append(p.direct, network+" "+addr)
	}
	p.mu.Unlock()
	if out {
		at, _ := placed{}.EgressAddr(ctx)
		return (&net.Dialer{}).DialContext(ctx, network, netip.AddrPortFrom(at, wire.PortEgress).String())
	}
	return says("direct"), nil
}

func (p *phoneApps) leaks() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := p.direct
	p.direct = nil
	return out
}

func (p *phoneApps) PutNet(_ context.Context, s netplan.Sidecar) (netplan.Applied, error) {
	p.mu.Lock()
	if p.ports == (netplan.Listeners{}) {
		p.ports = listeners(p.t)
	}
	s.Listeners, p.egress = p.ports, s.Egress.Addr
	p.mu.Unlock()
	return p.plane.Apply(s)
}

func (p *phoneApps) PutBlocklist(context.Context, netplan.BlocklistRef, io.Reader) error { return nil }

func (p *phoneApps) NetState(context.Context) (netplan.State, error) { return p.plane.State(), nil }

func (p *phoneApps) NetEvents(ctx context.Context, _ func(traffic.Event)) error {
	<-ctx.Done()
	return ctx.Err()
}

func (p *phoneApps) as(uid int, dst netip.AddrPort) netplan.Listeners {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.uid, p.dst = uid, dst
	return p.ports
}

// opens answers what an app hears from a site, empty when it reaches nothing.
func (p *phoneApps) opens(uid int, to netip.AddrPort) string {
	p.t.Helper()
	c, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", p.as(uid, to).TCP))
	if err != nil {
		p.t.Error(err)
		return ""
	}
	defer func() { _ = c.Close() }()
	_ = c.SetDeadline(time.Now().Add(30 * time.Second))
	_, _ = io.WriteString(c, "GET / HTTP/1.0\r\n\r\n")
	b, _ := io.ReadAll(c)
	return string(b)
}

func (p *phoneApps) looksUp(uid int, name string) (netip.Addr, dnsmessage.RCode) {
	p.t.Helper()
	c, err := net.Dial("udp", fmt.Sprintf("127.0.0.1:%d", p.as(uid, site).RouteDNS))
	if err != nil {
		p.t.Error(err)
		return netip.Addr{}, 0
	}
	defer func() { _ = c.Close() }()
	_ = c.SetDeadline(time.Now().Add(30 * time.Second))
	q, err := traffic.DNSQuestion{Name: name, Type: traffic.DNSTypeA, Class: 1}.Query(9)
	if err != nil {
		p.t.Error(err)
		return netip.Addr{}, 0
	}
	_, _ = c.Write(q)
	b := make([]byte, 1500)
	n, err := c.Read(b)
	if err != nil {
		p.t.Error(err)
		return netip.Addr{}, 0
	}
	var m dnsmessage.Message
	if err := m.Unpack(b[:n]); err != nil {
		p.t.Error(err)
		return netip.Addr{}, 0
	}
	for _, a := range m.Answers {
		if r, ok := a.Body.(*dnsmessage.AResource); ok {
			return netip.AddrFrom4(r.A), m.RCode
		}
	}
	return netip.Addr{}, m.RCode
}

func listeners(t *testing.T) netplan.Listeners {
	t.Helper()
	var ports []int
	for len(ports) < 4 {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = l.Close() }()
		ports = append(ports, l.Addr().(*net.TCPAddr).Port)
	}
	return netplan.Listeners{TCP: ports[0], DNS: ports[1], RouteDNS: ports[2], Mitm: ports[3]}
}

func says(word string) net.Conn {
	a, b := net.Pipe()
	go func() {
		defer func() { _ = b.Close() }()
		if _, err := b.Read(make([]byte, 512)); err == nil {
			_, _ = io.WriteString(b, word)
		}
	}()
	return a
}

func answers(q []byte, a netip.Addr) []byte {
	var m dnsmessage.Message
	if m.Unpack(q) != nil {
		return nil
	}
	m.Response = true
	m.Answers = []dnsmessage.Resource{{Header: dnsmessage.ResourceHeader{Name: m.Questions[0].Name, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET, TTL: 60}, Body: &dnsmessage.AResource{A: a.As4()}}}
	b, _ := m.Pack()
	return b
}

// theNamesAt is the resolver of a machine.
func theNamesAt(t *testing.T, a netip.Addr) func() []netip.AddrPort {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pc.Close() })
	go func() {
		b := make([]byte, 1500)
		for {
			n, from, err := pc.ReadFrom(b)
			if err != nil {
				return
			}
			_, _ = pc.WriteTo(answers(b[:n], a), from)
		}
	}()
	at := netip.MustParseAddrPort(pc.LocalAddr().String())
	return func() []netip.AddrPort { return []netip.AddrPort{at} }
}

// theVPN is what lies behind the VPN: its own resolver, and sites.
func theVPN(_ context.Context, _, _, addr string) (net.Conn, error) {
	if addr != "10.64.0.1:53" {
		return says("vpn"), nil
	}
	a, b := net.Pipe()
	go func() {
		defer func() { _ = b.Close() }()
		var size [2]byte
		if _, err := io.ReadFull(b, size[:]); err != nil {
			return
		}
		q := make([]byte, binary.BigEndian.Uint16(size[:]))
		if _, err := io.ReadFull(b, q); err != nil {
			return
		}
		out := answers(q, netip.MustParseAddr("203.0.113.1"))
		_, _ = b.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(out))), out...))
	}()
	return a, nil
}

// placed is the fake engine whose phone finds its way out where nobody else on this computer listens.
type placed struct{ *fake.Provider }

func (placed) EgressAddr(context.Context) (netip.Addr, error) {
	if runtime.GOOS != "linux" {
		return netip.MustParseAddr("127.0.0.1"), nil
	}
	pid := os.Getpid()
	return netip.AddrFrom4([4]byte{127, 77, byte(pid >> 8), byte(pid)}), nil
}

type oneDevice struct{ c *deviceapi.Client }

func (o oneDevice) Get(context.Context) (fleet.Device, error) {
	return fleet.Device{ID: fleet.PhoneID, Connected: true, Ready: true, Features: []string{"net", "isolation", "isolationSubnets", "dnsSteering"}}, nil
}
func (o oneDevice) Do(_ context.Context, f func(*deviceapi.Client) error) error { return f(o.c) }
func (o oneDevice) Subscribe(context.Context) (<-chan deviceapi.Event, func(), error) {
	return make(chan deviceapi.Event), func() {}, nil
}

func (p *popcan) helps(ctx context.Context, panel *httptest.Server, at netip.AddrPort, phone devices.Provider, way *public.Way) wire.Joined {
	p.t.Helper()
	open := helper.Through(link.HelperOptions{Bind: p.net.Bind(at)})
	facts := func(context.Context) wire.Facts { return wire.Facts{Protocol: wire.Protocol} }
	dir, wishes := filepath.Join(p.t.TempDir(), "machine"), filepath.Join(p.t.TempDir(), "host")
	got, err := helper.Join(ctx, helper.Joining{Dir: dir, Wishes: wishes, Open: open, Facts: facts, HTTP: panel.Client(), Phone: devices.Fill(phone)}, panel.URL, p.desk.NewCode(p.t).Open())
	if err != nil {
		p.t.Fatal(err)
	}
	ctx, stop := context.WithCancel(ctx)
	ended := make(chan error, 1)
	go func() {
		ended <- helper.Run(ctx, helper.Options{Dir: dir, Wishes: wishes, Phone: devices.Fill(phone), Open: open, Facts: facts, Public: way})
	}()
	p.t.Cleanup(func() {
		stop()
		if err := <-ended; err != nil {
			p.t.Errorf("a helper ended: %v", err)
		}
	})
	return got
}

func TestTheWaysOutOfAPhoneOnAnotherMachine(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	p := &popcan{t: t, net: machinetest.NewNet(1), key: machinetest.NewKey(t)}
	p.desk = machinetest.NewDesk(p.key.Public(), machinetest.NewClock(), mainAt.String())
	lines := &lined{p: p, exits: map[string]netip.Addr{}, changed: make(chan struct{})}
	p.allow = func(m string, port uint16) bool {
		lines.mu.Lock()
		defer lines.mu.Unlock()
		return port == wire.PortEgress && m == lines.site.Machine
	}
	p.serve()
	t.Cleanup(func() { p.stop() })
	panel := httptest.NewServer(http.HandlerFunc(p.hello))
	t.Cleanup(panel.Close)

	phone, idle := placed{fake.New(nil)}, fake.New(nil)
	t.Cleanup(func() { _, _ = phone.Close(), idle.Close() })
	frankfurt := p.helps(ctx, panel, helperAt, phone, nil)
	far := p.helps(ctx, panel, attic, idle, public.New(public.Options{
		Dial:      func(context.Context, netip.AddrPort) (net.Conn, error) { return says("attic"), nil },
		Resolvers: theNamesAt(t, netip.MustParseAddr("203.0.113.2")),
	}))
	lines.set(func() {
		lines.site = machines.Site{Machine: frankfurt.Machine}
		lines.exits[far.Machine] = far.Address
	})
	provider := remote.New(remote.Options{
		Net: p, Address: frankfurt.Address, Term: func() wire.Term { return frankfurt.Term }, Placement: func() int64 { return 1 },
		Settings: func(context.Context, string) wire.PhoneSettings { return wire.PhoneSettings{Image: fake.DefaultImage} },
	})
	t.Cleanup(func() { _ = provider.Close() })
	if _, err := provider.Create(ctx, devices.Spec{ID: "phone", Name: "Phone", Kind: devices.Phone, SidecarToken: strings.Repeat("k", 40)}); err != nil {
		t.Fatal(err)
	}
	if err := provider.Start(ctx, "phone"); err != nil {
		t.Fatal(err)
	}

	db, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	rules, err := network.New(ctx, db, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	rules.SetMachines(lines)
	vpns := fakeexit.New()
	vpns.SetDialer(theVPN)
	pool := mux.New(map[string]exits.Pool{exits.KindWireGuard: vpns, exits.KindMachine: machine.New(lines)})
	t.Cleanup(func() { _ = pool.Close() })
	out := egress.New(egress.Options{Pool: pool, Tokens: rules, DialTimeout: 5 * time.Second})
	t.Cleanup(func() { _ = out.Close() })
	listen := func() {
		l, err := lines.Egress(ctx)
		if err != nil {
			t.Fatal(err)
		}
		go func() { _ = out.Serve(l) }()
	}
	listen()

	apps := &phoneApps{t: t}
	apps.plane = netdata.New(netdata.Options{
		Owners: apps, Dial: apps.dial, Emit: func(traffic.Event) {}, Self: func(netip.Addr) bool { return false }, Loopback: []netip.Addr{netip.MustParseAddr("127.0.0.1")},
		OrigDst: func(net.Conn) (netip.AddrPort, error) { apps.mu.Lock(); defer apps.mu.Unlock(); return apps.dst, nil },
		Sniff:   50 * time.Millisecond, Timeout: 10 * time.Second,
	})
	t.Cleanup(func() { _ = apps.plane.Close() })
	android := deviceapitest.Default()
	android.Features = []string{"net", "isolation", "isolationSubnets", "dnsSteering"}
	srv := deviceapitest.New(android)
	deviceapitest.ServeNet(srv, []deviceapi.NetUID{{UID: uidDirect, Packages: []string{"com.example.direct"}}, {UID: uidVPN, Packages: []string{"com.example.vpn"}}, {UID: uidExit, Packages: []string{"com.example.exit"}}}, deviceapi.NetAvailable{Redirect: true, DNS: true})
	client, err := deviceapi.New(ctx, srv.Pipe(), deviceapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	plan := netapply.New(netapply.Options{
		Network: rules, Fleet: oneDevice{client}, Pool: pool, Machines: lines, Egress: func(context.Context) (netip.Addr, error) { return onDevices, nil },
		Sidecar: func(context.Context) (netplan.Client, error) { return apps, nil },
	})

	vpn, err := rules.ImportWireGuard(ctx, "Office", "[Interface]\nPrivateKey = "+wgKey+"\nAddress = 10.64.0.2/32\nDNS = 10.64.0.1\n[Peer]\nPublicKey = "+wgKey+"\nEndpoint = vpn.example.net:51820\nAllowedIPs = 0.0.0.0/0\n")
	if err != nil {
		t.Fatal(err)
	}
	exit := network.ExitOfMachine(far.Machine)
	rule := func(id, app, exit string) routing.Rule {
		return routing.Rule{ID: id, Enabled: true, Conditions: []routing.Condition{{Kind: "app", Value: app}}, Exit: exit}
	}
	if _, err := rules.SetRules(ctx, routing.Rules{Rules: []routing.Rule{rule("vpn", "com.example.vpn", vpn.ID), rule("exit", "com.example.exit", exit)}}, 0); err != nil {
		t.Fatal(err)
	}
	apply := func() error { return errors.Join(plan.ApplyExits(ctx), plan.Apply(ctx)) }
	if err := apply(); !errors.Is(err, netapply.ErrNoGuard) {
		t.Fatalf("a plan without the networks of the machine: %v", err)
	}
	if s := apps.plane.State(); s.Generation != 0 {
		t.Fatalf("%+v", s)
	}
	lines.set(func() { lines.site.Networks = home })
	if err := apply(); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(apps.plane.State().Guard, home.Home[1]) {
		t.Errorf("the networks of the machine are open: %+v", apps.plane.State().Guard)
	}

	works := func(when string) {
		t.Helper()
		for uid, want := range map[int]string{uidVPN: "vpn", uidExit: "attic"} {
			if got := apps.opens(uid, site); got != want {
				t.Errorf("%s, %s: %q", when, want, got)
			}
		}
		if a, _ := apps.looksUp(uidVPN, "vpn.example"); a != netip.MustParseAddr("203.0.113.1") {
			t.Errorf("%s, names behind the VPN: %s", when, a)
		}
		if a, _ := apps.looksUp(uidExit, "exit.example"); a != netip.MustParseAddr("203.0.113.2") {
			t.Errorf("%s, names at the exit: %s", when, a)
		}
		if l := apps.leaks(); len(l) != 0 {
			t.Errorf("%s, went out directly: %v", when, l)
		}
	}
	blocked := func(when string, uid int) {
		t.Helper()
		var both sync.WaitGroup
		both.Go(func() {
			if got := apps.opens(uid, site); got != "" {
				t.Errorf("%s: %q", when, got)
			}
		})
		both.Go(func() {
			if a, code := apps.looksUp(uid, "private.example"); a.IsValid() || code == dnsmessage.RCodeSuccess {
				t.Errorf("%s: a name is %s %v", when, a, code)
			}
		})
		both.Wait()
		if l := apps.leaks(); len(l) != 0 {
			t.Errorf("%s, went out directly: %v", when, l)
		}
	}
	works("at first")
	if got := apps.opens(uidDirect, site); got != "direct" || len(apps.leaks()) != 1 {
		t.Errorf("an app without a rule: %q", got)
	}
	for _, to := range []string{"192.168.1.1:80", "203.0.113.9:22", "10.77.0.1:7400"} {
		if got := apps.opens(uidExit, netip.MustParseAddrPort(to)); got != "" || len(apps.leaks()) != 0 {
			t.Errorf("%s from the exit: %q", to, got)
		}
	}
	p.net.Cut(attic, true)
	blocked("the exit is away", uidExit)
	if got := apps.opens(uidVPN, site); got != "vpn" {
		t.Errorf("the VPN while another exit is away: %q", got)
	}
	p.net.Cut(attic, false)

	p.net.Cut(helperAt, true)
	blocked("the line of the phone's machine is cut", uidVPN)
	p.net.Cut(helperAt, false)

	p.stop()
	blocked("the main machine is away", uidVPN)
	p.serve()
	listen()
	for (apps.opens(uidVPN, site) != "vpn" || apps.opens(uidExit, site) != "attic") && ctx.Err() == nil {
		time.Sleep(100 * time.Millisecond)
	}
	works("after all of it")

	lines.set(func() { delete(lines.exits, far.Machine) })
	if err := apply(); err != nil {
		t.Fatal(err)
	}
	blocked("the owner took the exit away", uidExit)
}
