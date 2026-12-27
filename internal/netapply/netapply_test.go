package netapply_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/exits"
	"github.com/popcan-app/popcan/internal/exits/fake"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/netapply"
	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/network"
	"github.com/popcan-app/popcan/internal/routing"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/traffic"
)

const key = "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="

type fakeDevice struct {
	srv       *deviceapitest.Server
	net       *deviceapitest.Net
	cl        *deviceapi.Client
	features  []string
	connected bool
	starting  bool
	replacing bool
	events    chan deviceapi.Event
}

type fakeFleet struct {
	mu  sync.Mutex
	dev *fakeDevice
}

func (f *fakeFleet) Get(context.Context) (fleet.Device, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.dev == nil {
		return fleet.Device{}, fleet.ErrNotRunning
	}
	return fleet.Device{ID: fleet.PhoneID, Connected: f.dev.connected, Ready: f.dev.connected && !f.dev.starting, Replacing: f.dev.replacing, Features: slices.Clone(f.dev.features)}, nil
}

func (f *fakeFleet) Do(_ context.Context, fn func(*deviceapi.Client) error) error {
	f.mu.Lock()
	d := f.dev
	f.mu.Unlock()
	if d == nil || !d.connected {
		return fleet.ErrNotRunning
	}
	return fn(d.cl)
}

func (f *fakeFleet) Subscribe(context.Context) (<-chan deviceapi.Event, func(), error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.dev == nil {
		return nil, nil, fleet.ErrNotRunning
	}
	return f.dev.events, func() {}, nil
}

type fakeSidecar struct {
	mu         sync.Mutex
	state      netplan.State
	puts       []netplan.Sidecar
	blocklists []netplan.BlocklistRef
	put        chan struct{}
	fail       bool
	eventsErr  bool
	onPut      func()
}

func (s *fakeSidecar) PutNet(_ context.Context, c netplan.Sidecar) (netplan.Applied, error) {
	s.mu.Lock()
	hook := s.onPut
	s.mu.Unlock()
	if hook != nil {
		hook()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail {
		return netplan.Applied{}, errors.New("down")
	}
	if _, err := netplan.Encode(c); err != nil {
		return netplan.Applied{}, err
	}
	if c.Generation < s.state.Generation {
		return netplan.Applied{}, netplan.ErrStale
	}
	s.state.Generation = c.Generation
	s.state.Egress, s.state.Guard = c.Egress.Addr, slices.Clone(c.Guard)
	s.state.Policy, s.state.UIDs = c.Prints()
	s.puts = append(s.puts, c)
	if s.put != nil {
		select {
		case s.put <- struct{}{}:
		default:
		}
	}
	return netplan.Applied{Generation: c.Generation}, nil
}

func (s *fakeSidecar) PutBlocklist(_ context.Context, ref netplan.BlocklistRef, body io.Reader) error {
	b, err := io.ReadAll(body)
	if err != nil {
		return err
	}
	h := sha256.Sum256(b)
	if hex.EncodeToString(h[:]) != ref.SHA256 {
		return errors.New("sha")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.blocklists = append(s.blocklists, ref)
	s.state.Blocklists = append(s.state.Blocklists, ref)
	return nil
}

func (s *fakeSidecar) NetState(context.Context) (netplan.State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state, nil
}

func (s *fakeSidecar) NetEvents(ctx context.Context, _ func(traffic.Event)) error {
	s.mu.Lock()
	fail := s.eventsErr
	s.mu.Unlock()
	if fail {
		return errors.New("dropped")
	}
	<-ctx.Done()
	return ctx.Err()
}

func (s *fakeSidecar) setGeneration(g uint64) {
	s.mu.Lock()
	s.state.Generation = g
	s.mu.Unlock()
}

func (s *fakeSidecar) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.puts)
}

func (s *fakeSidecar) last() netplan.Sidecar {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.puts[len(s.puts)-1]
}

type lists map[string][]byte

func (l lists) Open(_ context.Context, ref netplan.BlocklistRef) (io.ReadCloser, error) {
	b, ok := l[ref.ID]
	if !ok {
		return nil, errors.New("missing")
	}
	return io.NopCloser(strings.NewReader(string(b))), nil
}

type env struct {
	n     *network.Service
	fleet *fakeFleet
	sc    *fakeSidecar
	a     *netapply.Applier
	o     netapply.Options
	st    *store.Store
	now   time.Time
}

var allFeatures = []string{"net", "isolation", "dnsSteering", "caCerts", "mitmWindows"}

func newEnv(t *testing.T, features []string, uids []deviceapi.NetUID, av deviceapi.NetAvailable) *env {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	n, err := network.New(ctx, st, clock)
	if err != nil {
		t.Fatal(err)
	}
	n.Holds = func(_, lease string) bool { return lease == "lease1" }
	ds := deviceapitest.Default()
	ds.Features = features
	srv := deviceapitest.New(ds)
	nd := deviceapitest.ServeNet(srv, uids, av)
	cl, err := deviceapi.New(ctx, srv.Pipe(), deviceapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cl.Close() })
	f := &fakeFleet{dev: &fakeDevice{srv: srv, net: nd, cl: cl, features: features, connected: true, events: make(chan deviceapi.Event, 8)}}
	sc := &fakeSidecar{put: make(chan struct{}, 1)}
	o := netapply.Options{
		Network: n, Fleet: f, Now: clock,
		Sidecar:  func(context.Context) (netplan.Client, error) { return sc, nil },
		Egress:   func(context.Context) (netip.Addr, error) { return netip.MustParseAddr("198.51.100.10"), nil },
		Guard:    func(context.Context) []netip.Prefix { return []netip.Prefix{netip.MustParsePrefix("172.30.0.0/16")} },
		Location: func(context.Context) string { return "Europe/Berlin" },
	}
	return &env{n: n, fleet: f, sc: sc, a: netapply.New(o), o: o, st: st, now: now}
}

func (e *env) srv() *deviceapitest.Server { return e.fleet.dev.srv }

func (e *env) exit(t *testing.T) string {
	t.Helper()
	return e.exitOf(t, "Home", key)
}

func (e *env) exitOf(t *testing.T, name, key string) string {
	t.Helper()
	conf := "[Interface]\nPrivateKey = " + key + "\nAddress = 10.64.0.2/32\nDNS = 10.64.0.1\n[Peer]\nPublicKey = " + key + "\nEndpoint = vpn.example.net:51820\nAllowedIPs = 0.0.0.0/0\n"
	ex, err := e.n.ImportWireGuard(context.Background(), name, conf)
	if err != nil {
		t.Fatal(err)
	}
	return ex.ID
}

func mutating(calls []string) []string {
	out := []string{}
	for _, c := range calls {
		if strings.HasSuffix(c, ".set") || c == "ca.add" || c == "net.mitm.window" {
			out = append(out, c)
		}
	}
	return out
}

func TestApplyOrderAndIdempotence(t *testing.T) {
	e := newEnv(t, allFeatures, []deviceapi.NetUID{{UID: 10100, Packages: []string{"com.example.tv"}}, {UID: 10101, Packages: []string{"com.example.notes"}}}, deviceapi.NetAvailable{Redirect: true, DNS: true})
	ctx := context.Background()
	ex := e.exit(t)
	if err := e.n.SetAppExit(ctx, "com.example.tv", ex); err != nil {
		t.Fatal(err)
	}
	if err := e.a.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	got := mutating(e.srv().Calls())
	want := []string{"net.routes.set", "net.apps.set", "net.isolation.set", "net.routes.set", "net.apps.set", "net.default.set", "net.dns.set"}
	if !slices.Equal(got, want) {
		t.Fatalf("calls %v", got)
	}
	if e.sc.count() != 1 || e.sc.last().Generation != 1 || e.sc.last().Location != "Europe/Berlin" {
		t.Fatal("push", e.sc.count())
	}
	if e.sc.last().Egress.Addr != "198.51.100.10:7320" || len(e.sc.last().Egress.Token) < 32 {
		t.Fatal("egress")
	}
	if !slices.Contains(e.sc.last().Guard, netip.MustParsePrefix("172.30.0.0/16")) {
		t.Fatal("guard")
	}
	if routes := e.srv().State().Net.Routes; len(routes) != 1 || routes[0].ID != netplan.RouteID {
		t.Fatal("no route for routed apps", routes)
	}
	if eff, steered, err := e.a.Steered(ctx, "com.example.tv"); err != nil || !steered || eff != ex {
		t.Fatal("routed app not on the route", eff, steered, err)
	}
	if r := e.fleet.dev.net.Routes(); r[10100] != netplan.RouteID || r[10101] != deviceapitest.RouteDirect {
		t.Fatal("effective routes on the device", r)
	}
	for _, r := range e.srv().State().Net.Routes {
		if r.UDP != 0 {
			t.Fatal("routed apps got a udp port")
		}
		if r.DNS != netplan.PortRouteDNS || r.TCP != netplan.PortTCP {
			t.Fatal(r)
		}
	}
	if d := e.srv().State().Net.DNS; d == nil || d.Port != netplan.PortDNS || d.All {
		t.Fatal(d)
	}
	before := len(e.srv().Calls())
	if err := e.a.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	if len(e.srv().Calls()) != before || e.sc.count() != 1 {
		t.Fatalf("re-apply made calls: %v", e.srv().Calls()[before:])
	}
	st, err := e.a.Status(ctx)
	if err != nil || st.Applied != 1 || st.Generation != 1 || st.Error != "" || !slices.Contains(st.Warnings, netapply.WarnUDPBlocked) {
		t.Fatal(st, err)
	}
	if slices.Contains(st.Warnings, netapply.WarnNoDNSSteering) || slices.Contains(st.Warnings, netapply.WarnLookupsDirect) {
		t.Fatal(st.Warnings)
	}
	if err := e.n.SetAppExit(ctx, "com.example.tv", "default"); err != nil {
		t.Fatal(err)
	}
	if err := e.a.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	if e.sc.count() != 2 || e.sc.last().Generation != 2 {
		t.Fatal("change not pushed")
	}
}

func TestMissingFeaturesGetNoCalls(t *testing.T) {
	e := newEnv(t, []string{"net"}, []deviceapi.NetUID{{UID: 10100, Packages: []string{"com.example.shop"}}}, deviceapi.NetAvailable{Redirect: true})
	ctx := context.Background()
	if err := e.n.SetPolicy(ctx, traffic.AppPolicy{Package: "com.example.shop", Mode: traffic.Task, Consent: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.n.OpenWindow(t.Context(), "com.example.shop", "lease1", 10*time.Minute); err != nil {
		t.Fatal(err)
	}
	dns, _ := e.n.DNS(ctx)
	if _, err := e.n.SetDNSSettings(ctx, dns, true, nil); err != nil {
		t.Fatal(err)
	}
	if err := e.a.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	for _, c := range e.srv().Calls() {
		if c == "net.dns.set" || c == "net.mitm.window" || c == "ca.add" || c == "ca.list" || c == "net.isolation.set" {
			t.Fatalf("device without the feature got %s", c)
		}
	}
	st, _ := e.a.Status(ctx)
	if !slices.Contains(st.Warnings, netapply.WarnNoDNSSteering) || !slices.Contains(st.Warnings, netapply.WarnLookupsDirect) {
		t.Fatal(st.Warnings)
	}
	if len(e.sc.last().Mitm.KeyPEM) == 0 {
		t.Fatal("sidecar needs the CA while a window is open")
	}
}

func TestDecryptWindowsAndCA(t *testing.T) {
	e := newEnv(t, allFeatures, []deviceapi.NetUID{{UID: 10100, Packages: []string{"com.example.shop"}}}, deviceapi.NetAvailable{Redirect: true, DNS: true})
	ctx := context.Background()
	if err := e.a.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	if len(e.sc.last().Mitm.KeyPEM) != 0 {
		t.Fatal("CA key pushed without consent or window")
	}
	if err := e.n.SetPolicy(ctx, traffic.AppPolicy{Package: "com.example.shop", Mode: traffic.Task, Consent: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.n.OpenWindow(t.Context(), "com.example.shop", "lease1", 10*time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := e.a.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	calls := mutating(e.srv().Calls())
	if !slices.Contains(calls, "ca.add") || !slices.Contains(calls, "net.mitm.window") {
		t.Fatal(calls)
	}
	if len(e.srv().State().CAs) != 1 {
		t.Fatal("ca not added once")
	}
	e.a.Force()
	if err := e.a.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	if len(e.srv().State().CAs) != 1 {
		t.Fatal("ca added twice")
	}
}

func TestCaptureByDefaultNeedsASystemCA(t *testing.T) {
	uids := []deviceapi.NetUID{{UID: 10100, Packages: []string{"com.example.shop"}}, {UID: 10101, Packages: []string{"com.example.notes"}}}
	e := newEnv(t, allFeatures, uids, deviceapi.NetAvailable{Redirect: true, DNS: true})
	ctx := context.Background()
	if err := e.a.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	if m := e.sc.last().Mitm; m.Default != "" || len(m.KeyPEM) != 0 {
		t.Fatal("capture without a system CA would break apps that ignore user CAs", m.Default)
	}
	cert, _, err := e.n.CAPEM(ctx)
	if err != nil {
		t.Fatal(err)
	}
	boot, _ := deviceapitest.BootCA(cert)
	e.srv().Update(func(st *deviceapitest.State) { st.CAs = append(st.CAs, boot) })
	e.a.Connected()
	if err := e.a.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	m := e.sc.last().Mitm
	if m.Default != traffic.Always || len(m.KeyPEM) == 0 || !e.n.DefaultOn(ctx) {
		t.Fatalf("capture with a system CA: %+v", m.Default)
	}
	if st, _ := e.fleet.dev.cl.NetState(ctx); !slices.ContainsFunc(st.Apps, func(a deviceapi.NetApp) bool { return a.UID == 10101 && a.Mitm && a.Decrypt == "always" }) {
		t.Fatalf("every app is sent to the proxy: %+v", st.Apps)
	}
	if slices.Contains(mutating(e.srv().Calls()), "ca.add") {
		t.Fatal("a CA the device trusts at boot is added again")
	}
	if err := e.n.SetPolicy(ctx, traffic.AppPolicy{Package: "com.example.notes", Mode: traffic.Never}); err != nil {
		t.Fatal(err)
	}
	if err := e.a.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	if m := e.sc.last().Mitm; !slices.Equal(m.Never, []string{deviceapi.PackageStore, deviceapi.PackagePlayStandIn, "com.example.notes", deviceapi.PackageGoogleServices, traffic.Browser}) {
		t.Fatalf("the owner's never: %+v", m.Never)
	}
	if st, _ := e.fleet.dev.cl.NetState(ctx); slices.ContainsFunc(st.Apps, func(a deviceapi.NetApp) bool { return a.UID == 10101 && a.Mitm }) {
		t.Fatal("an app the owner turned off still goes to the proxy")
	}
	e.n.SetDefault(false)
	if err := e.a.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	if m := e.sc.last().Mitm; m.Default != "" || len(m.KeyPEM) != 0 {
		t.Fatal("the switch did not stop capture")
	}
}

func TestCaptureOnAnImageWithoutSystemCAs(t *testing.T) {
	features := slices.DeleteFunc(slices.Clone(allFeatures), func(f string) bool { return f == "caCerts" })
	e := newEnv(t, features, nil, deviceapi.NetAvailable{Redirect: true, DNS: true})
	ctx := context.Background()
	if err := e.a.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	if got := e.n.DeviceCapture(ctx); got != network.CaptureUnsupported {
		t.Fatal("a device that cannot trust a system CA is promised a restart", got)
	}
}

func TestRestartedSidecarGetsFullPush(t *testing.T) {
	e := newEnv(t, allFeatures, nil, deviceapi.NetAvailable{Redirect: true, DNS: true})
	ctx := context.Background()
	if err := e.a.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	e.sc.mu.Lock()
	e.sc.state.Generation = 0
	e.sc.mu.Unlock()
	e.a.Ingest(traffic.Event{Health: &traffic.Health{Part: "config", Up: false}})
	if err := e.a.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	if e.sc.count() != 2 || e.sc.last().Generation != 2 {
		t.Fatal("no push after restart")
	}
	e.sc.mu.Lock()
	e.sc.state.Generation = 9
	e.sc.mu.Unlock()
	e.a.Force()
	if err := e.a.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	if e.sc.last().Generation != 10 {
		t.Fatal("generation not moved past the sidecar's", e.sc.last().Generation)
	}
}

func TestFailedPushRecordsErrorAndLeavesAnUnprotectedDeviceAlone(t *testing.T) {
	e := newEnv(t, allFeatures, nil, deviceapi.NetAvailable{Redirect: true, DNS: true})
	ctx := context.Background()
	e.sc.fail = true
	if err := e.a.Apply(ctx); err == nil {
		t.Fatal("no error")
	}
	if slices.Contains(e.srv().Calls(), "net.routes.set") {
		t.Fatal("device without protected apps steered")
	}
	st, _ := e.a.Status(ctx)
	if st.Error != "sidecar" || st.Applied != 0 {
		t.Fatal(st)
	}
	e.sc.fail = false
	if err := e.a.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	if st, _ := e.a.Status(ctx); st.Error != "" || st.Applied == 0 {
		t.Fatal(st)
	}
}

func TestUnsupportedDevice(t *testing.T) {
	e := newEnv(t, []string{"apps"}, nil, deviceapi.NetAvailable{})
	if err := e.a.Apply(context.Background()); err == nil {
		t.Fatal("no error")
	}
	if st, _ := e.a.Status(context.Background()); st.Error != "unsupported" {
		t.Fatal(st)
	}
	if e.sc.count() != 0 {
		t.Fatal("pushed")
	}
}

func TestNoEgressNoPush(t *testing.T) {
	e := newEnv(t, allFeatures, nil, deviceapi.NetAvailable{Redirect: true, DNS: true})
	a := netapply.New(netapply.Options{Network: e.n, Fleet: e.fleet, Sidecar: func(context.Context) (netplan.Client, error) { return e.sc, nil }})
	if err := a.Apply(context.Background()); !errors.Is(err, netapply.ErrNoEgress) {
		t.Fatal(err)
	}
	d, err := a.Test(context.Background(), netplan.Conn{Packages: []string{"com.example.tv"}, Host: "example.com"})
	if err != nil || d.Exit != routing.ExitDirect {
		t.Fatal(d, err)
	}
}

func TestUIDEventsRecompile(t *testing.T) {
	e := newEnv(t, allFeatures, []deviceapi.NetUID{{UID: 10100, Packages: []string{"com.example.notes"}}}, deviceapi.NetAvailable{Redirect: true, DNS: true})
	ctx := context.Background()
	if err := e.n.SetAppExit(ctx, "com.example.tv", routing.ExitBlock); err != nil {
		t.Fatal(err)
	}
	if err := e.a.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	if e.fleet.dev.net.Default() != netplan.RouteID {
		t.Fatal("pending install not steered by default")
	}
	nd := e.fleet.dev.net
	nd.Install(deviceapi.NetUID{UID: 10200, Packages: []string{"com.example.tv"}})
	e.a.UIDs([]byte(`{"added":[{"uid":10200,"packages":["com.example.tv"]}],"removed":[]}`))
	if err := e.a.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(e.sc.last().UIDs, func(u netplan.UID) bool { return u.UID == 10200 }) {
		t.Fatal("uid not pushed")
	}
	nd.Remove(10200)
	nd.Install(deviceapi.NetUID{UID: 10300, Packages: []string{"com.example.tv"}})
	e.a.UIDs([]byte(`{"added":[{"uid":10300,"packages":["com.example.tv"]}],"removed":[10200]}`))
	if err := e.a.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(e.sc.last().UIDs, func(u netplan.UID) bool { return u.UID == 10200 }) {
		t.Fatal("removed uid kept")
	}
	e.a.UIDs([]byte(`junk`))
}

func TestRouteTestAndKillSwitch(t *testing.T) {
	e := newEnv(t, allFeatures, nil, deviceapi.NetAvailable{Redirect: true, DNS: true})
	ctx := context.Background()
	ex := e.exit(t)
	rules := routing.Rules{Default: routing.ExitDirect, Rules: []routing.Rule{{ID: "tv", Enabled: true, Conditions: []routing.Condition{{Kind: "app", Value: "com.example.tv"}}, Exit: ex}}}
	if _, err := e.n.SetRules(ctx, rules, 0); err != nil {
		t.Fatal(err)
	}
	d, err := e.a.Test(ctx, netplan.Conn{Packages: []string{"com.example.tv"}, Host: "video.example.com"})
	if err != nil || d.Exit != ex || d.Rule != "tv" || d.Source != netplan.SourceRule {
		t.Fatal(d, err)
	}
	eff, steered, err := e.a.Steered(ctx, "com.example.tv")
	if err != nil || !steered || eff != ex {
		t.Fatal(eff, steered, err)
	}
	if _, steered, _ := e.a.Steered(ctx, "com.example.notes"); steered {
		t.Fatal("unrelated app steered")
	}
	if err := e.n.RemoveExit(ctx, ex); err != nil {
		t.Fatal(err)
	}
	d, _ = e.a.Test(ctx, netplan.Conn{Packages: []string{"com.example.tv"}})
	if d.Exit != routing.ExitBlock || d.Reason != netplan.ReasonMissing {
		t.Fatal("kill switch did not block a removed exit", d)
	}
}

func TestTheRouteTestAnswersForThePhonesOwnApp(t *testing.T) {
	e := newEnv(t, allFeatures, nil, deviceapi.NetAvailable{Redirect: true, DNS: true})
	ctx := t.Context()
	ex := e.exit(t)
	rules := routing.Rules{Default: ex, Rules: []routing.Rule{{ID: "own", Enabled: true, Conditions: []routing.Condition{{Kind: "app", Value: deviceapi.SystemApp}}, Exit: routing.ExitBlock}}}
	if _, err := e.n.SetRules(ctx, rules, 0); err != nil {
		t.Fatal(err)
	}
	for _, app := range []string{deviceapi.SystemApp, deviceapi.SystemApp + "@10"} {
		d, err := e.a.Test(ctx, netplan.Conn{UID: -1, Packages: []string{app}, Host: "video.example.com"})
		if err != nil || d.Exit != routing.ExitDirect || d.Wanted != routing.ExitDirect || d.Rule != "" || d.Index != -1 || d.Source != netplan.SourcePhone {
			t.Errorf("%s: %+v %v", app, d, err)
		}
		if eff, steered, err := e.a.Steered(ctx, app); err != nil || steered || eff != routing.ExitDirect {
			t.Errorf("%s: %s %t %v", app, eff, steered, err)
		}
	}
	if d, err := e.a.Test(ctx, netplan.Conn{UID: -1, Packages: []string{"com.example.tv"}}); err != nil || d.Exit != ex {
		t.Errorf("another app: %+v %v", d, err)
	}
}

func TestIngest(t *testing.T) {
	e := newEnv(t, allFeatures, nil, deviceapi.NetAvailable{})
	ctx := context.Background()
	e.a.Ingest(traffic.Event{Flow: &traffic.Flow{Package: "com.example.tv", Exit: "direct", Rule: "r1", ReqSize: 10, RespSize: 90}})
	e.a.Ingest(traffic.Event{DNS: &traffic.DNSQuery{Package: "com.example.tv", Name: "Ads.Example.com.", Blocked: "ads", Ms: 4}})
	e.a.Ingest(traffic.Event{Alert: &traffic.Alert{Package: "com.example.tv", Host: "pinned.example.com", Code: 48}})
	if fl := e.n.Ring.List(traffic.FlowFilter{}); len(fl) != 1 || fl[0].Package != "com.example.tv" {
		t.Fatal(fl)
	}
	items, total, err := e.n.TrafficToday(ctx)
	if err != nil || total != 100 || len(items) != 1 {
		t.Fatal(items, total, err)
	}
	log := e.n.DNSLog(true, 0, 5)
	if len(log) != 1 || log[0].Name != "ads.example.com" {
		t.Fatal(log)
	}
}

func TestIngestTagsFlowsWithTheirWork(t *testing.T) {
	e := newEnv(t, allFeatures, nil, deviceapi.NetAvailable{})
	o := e.o
	o.WorkOf = func(pkg string) string {
		if pkg == "com.example.tv" {
			return "wk_1"
		}
		return ""
	}
	a := netapply.New(o)
	for _, f := range []traffic.Flow{
		{Package: "com.example.tv", Work: "wk_forged"},
		{Package: "com.example.notes", Work: "wk_forged"},
		{Work: "wk_forged"},
	} {
		a.Ingest(traffic.Event{Flow: &f})
	}
	fl := e.n.Ring.List(traffic.FlowFilter{})
	if len(fl) != 3 || fl[2].Work != "wk_1" || fl[1].Work != "" || fl[0].Work != "" {
		t.Fatalf("%+v", fl)
	}
	if l := e.n.Ring.List(traffic.FlowFilter{Work: "wk_1"}); len(l) != 1 {
		t.Fatal(l)
	}
}

func TestRunAppliesConnectedDevices(t *testing.T) {
	e := newEnv(t, allFeatures, nil, deviceapi.NetAvailable{Redirect: true, DNS: true})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { e.a.Run(ctx); close(done) }()
	select {
	case <-e.sc.put:
	case <-time.After(10 * time.Second):
		t.Fatal("no apply on connect")
	}
	if _, err := e.n.SetDNSSettings(context.Background(), routing.DefaultDNS(), true, nil); err != nil {
		t.Fatal(err)
	}
	select {
	case <-e.sc.put:
	case <-time.After(10 * time.Second):
		t.Fatal("no apply on change")
	}
	cancel()
	<-done
}

func TestBlocklistsPushedByHash(t *testing.T) {
	e := newEnv(t, allFeatures, nil, deviceapi.NetAvailable{Redirect: true, DNS: true})
	ctx := context.Background()
	body := []byte("ads.example.com\n")
	h := sha256.Sum256(body)
	sha := hex.EncodeToString(h[:])
	if err := e.n.RecordBlocklist(ctx, "ads", sha, 1); err != nil {
		t.Fatal(err)
	}
	e.fleet.dev.net.SetSubnets("172.31.0.0/16")
	a := netapply.New(netapply.Options{
		Network: e.n, Fleet: e.fleet, Blocklists: lists{"ads": body},
		Sidecar: func(context.Context) (netplan.Client, error) { return e.sc, nil },
		Egress:  func(context.Context) (netip.Addr, error) { return netip.MustParseAddr("198.51.100.10"), nil },
	})
	if err := a.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	if len(e.sc.blocklists) != 1 || e.sc.blocklists[0].SHA256 != sha {
		t.Fatal(e.sc.blocklists)
	}
	if len(e.sc.last().DNS.Blocklists) != 1 {
		t.Fatal(e.sc.last().DNS.Blocklists)
	}
}

func waitPut(t *testing.T, sc *fakeSidecar, what string) {
	t.Helper()
	select {
	case <-sc.put:
	case <-time.After(10 * time.Second):
		t.Fatal(what)
	}
}

func runEnv(t *testing.T, e *env) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { e.a.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
}

func TestGuardComesFromTheDeviceAndIsRequired(t *testing.T) {
	e := newEnv(t, allFeatures, nil, deviceapi.NetAvailable{Redirect: true, DNS: true})
	ctx := context.Background()
	opts := netapply.Options{
		Network: e.n, Fleet: e.fleet,
		Sidecar: func(context.Context) (netplan.Client, error) { return e.sc, nil },
		Egress:  func(context.Context) (netip.Addr, error) { return netip.MustParseAddr("198.51.100.10"), nil },
	}
	a := netapply.New(opts)
	if err := a.Apply(ctx); !errors.Is(err, netapply.ErrNoGuard) {
		t.Fatal(err)
	}
	if e.sc.count() != 0 || len(mutating(e.srv().Calls())) != 0 {
		t.Fatal("pushed or steered without a guard")
	}
	if st, _ := a.Status(ctx); st.Error != "guard" {
		t.Fatal(st)
	}
	e.fleet.dev.net.SetSubnets("172.31.0.0/16", "169.254.0.0/16")
	a = netapply.New(opts)
	if err := a.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	pushed := e.sc.last()
	if !slices.Contains(pushed.Guard, netip.MustParsePrefix("172.31.0.0/16")) {
		t.Fatal(pushed.Guard)
	}
	if !pushed.Guarded(netip.MustParseAddr("172.31.0.1")) || !pushed.Guarded(netip.MustParseAddr("172.31.4.9")) {
		t.Fatal("devices bridge and its gateway reachable through the sidecar")
	}
	if pushed.Guarded(netip.MustParseAddr("203.0.113.5")) {
		t.Fatal("internet guarded")
	}
}

func TestPinnedHostRecompiles(t *testing.T) {
	e := newEnv(t, allFeatures, []deviceapi.NetUID{{UID: 10100, Packages: []string{"com.example.shop"}}}, deviceapi.NetAvailable{Redirect: true, DNS: true})
	if err := e.n.SetPolicy(context.Background(), traffic.AppPolicy{Package: "com.example.shop", Mode: traffic.Always, Consent: true}); err != nil {
		t.Fatal(err)
	}
	runEnv(t, e)
	waitPut(t, e.sc, "no apply on connect")
	for range 3 {
		e.a.Ingest(traffic.Event{Alert: &traffic.Alert{Package: "com.example.shop", Host: "pinned.example.com", Code: 48}})
	}
	waitPut(t, e.sc, "pin did not recompile")
	if !slices.ContainsFunc(e.sc.last().Mitm.Pins, func(p netplan.Pin) bool { return p.Host == "pinned.example.com" }) {
		t.Fatal(e.sc.last().Mitm.Pins)
	}
}

func TestSilentClosesPinAndRecompile(t *testing.T) {
	e := newEnv(t, allFeatures, []deviceapi.NetUID{{UID: 10100, Packages: []string{"com.aurora.store"}}}, deviceapi.NetAvailable{Redirect: true, DNS: true})
	if err := e.n.SetPolicy(context.Background(), traffic.AppPolicy{Package: "com.aurora.store", Mode: traffic.Always, Consent: true}); err != nil {
		t.Fatal(err)
	}
	runEnv(t, e)
	waitPut(t, e.sc, "no apply on connect")
	e.a.Ingest(traffic.Event{Alert: &traffic.Alert{Package: "com.aurora.store", Host: "auroraoss.com", Closed: true}})
	if e.n.Pins.Pinned("com.aurora.store", "auroraoss.com") {
		t.Fatal("one close pinned")
	}
	e.a.Ingest(traffic.Event{Alert: &traffic.Alert{Package: "com.aurora.store", Host: "auroraoss.com", Closed: true}})
	waitPut(t, e.sc, "pin did not recompile")
	if !slices.ContainsFunc(e.sc.last().Mitm.Pins, func(p netplan.Pin) bool { return p.Host == "auroraoss.com" }) {
		t.Fatal(e.sc.last().Mitm.Pins)
	}
	e.n.ForgetPin("com.aurora.store", "auroraoss.com")
	waitPut(t, e.sc, "forgetting a pin did not recompile")
	if len(e.sc.last().Mitm.Pins) != 0 {
		t.Fatal(e.sc.last().Mitm.Pins)
	}
}

func waitCall(t *testing.T, e *env, from int, calls ...string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		got := e.srv().Calls()[from:]
		if !slices.ContainsFunc(calls, func(c string) bool { return !slices.Contains(got, c) }) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("missing calls", calls, got)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestNetChangedTurnsOnKernelDNS(t *testing.T) {
	e := newEnv(t, allFeatures, nil, deviceapi.NetAvailable{Redirect: true})
	runEnv(t, e)
	waitPut(t, e.sc, "no apply on connect")
	if slices.Contains(e.srv().Calls(), "net.dns.set") {
		t.Fatal("dns steered before popcan-net is ready")
	}
	e.fleet.dev.events <- deviceapi.Event{Name: deviceapi.EventNetChanged, Data: []byte(`{"available":{"redirect":true,"dns":true},"routes":[]}`)}
	waitCall(t, e, 0, "net.dns.set")
}

func TestSidecarReconnectPollsAtOnce(t *testing.T) {
	e := newEnv(t, allFeatures, nil, deviceapi.NetAvailable{Redirect: true, DNS: true})
	e.sc.mu.Lock()
	e.sc.eventsErr = true
	e.sc.mu.Unlock()
	runEnv(t, e)
	waitPut(t, e.sc, "no apply on connect")
	e.sc.setGeneration(0)
	waitPut(t, e.sc, "restarted sidecar not pushed on reconnect")
}

func TestForceDuringApplyIsKept(t *testing.T) {
	e := newEnv(t, allFeatures, nil, deviceapi.NetAvailable{Redirect: true, DNS: true})
	ctx := context.Background()
	var once sync.Once
	e.sc.mu.Lock()
	e.sc.onPut = func() { once.Do(func() { e.a.Force() }) }
	e.sc.mu.Unlock()
	if err := e.a.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	if err := e.a.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	if e.sc.count() != 2 {
		t.Fatal("force during apply lost", e.sc.count())
	}
}

func TestUIDEventDuringLoadIsKept(t *testing.T) {
	e := newEnv(t, allFeatures, []deviceapi.NetUID{{UID: 10100, Packages: []string{"com.example.notes"}}}, deviceapi.NetAvailable{Redirect: true, DNS: true})
	ctx := context.Background()
	nd := e.fleet.dev.net
	var once sync.Once
	nd.AfterUIDs(func() {
		once.Do(func() {
			nd.Install(deviceapi.NetUID{UID: 10200, Packages: []string{"com.example.tv"}})
			e.a.UIDs([]byte(`{"added":[{"uid":10200,"packages":["com.example.tv"]}],"removed":[]}`))
		})
	})
	if err := e.a.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	if err := e.a.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(e.sc.last().UIDs, func(u netplan.UID) bool { return u.UID == 10200 }) {
		t.Fatal("uid event during load lost")
	}
}

func TestDeviceReadyReloads(t *testing.T) {
	e := newEnv(t, allFeatures, nil, deviceapi.NetAvailable{Redirect: true, DNS: true})
	runEnv(t, e)
	waitPut(t, e.sc, "no apply on connect")
	waitCall(t, e, 0, "net.routes.set")
	before := len(e.srv().Calls())
	e.fleet.dev.events <- deviceapi.Event{Name: deviceapi.EventDeviceReady, Data: []byte(`{}`)}
	waitCall(t, e, before, "net.uids", "net.routes.set")
}

func TestMissingBlocklistStillSteers(t *testing.T) {
	e := newEnv(t, allFeatures, nil, deviceapi.NetAvailable{Redirect: true, DNS: true})
	ctx := context.Background()
	h := sha256.Sum256([]byte("ads.example.com\n"))
	if err := e.n.RecordBlocklist(ctx, "ads", hex.EncodeToString(h[:]), 1); err != nil {
		t.Fatal(err)
	}
	dns := routing.DefaultDNS()
	dns.Blocks.Ads = true
	if _, err := e.n.SetDNSSettings(ctx, dns, false, nil); err != nil {
		t.Fatal(err)
	}
	a := netapply.New(netapply.Options{
		Network: e.n, Fleet: e.fleet, Blocklists: lists{},
		Sidecar: func(context.Context) (netplan.Client, error) { return e.sc, nil },
		Egress:  func(context.Context) (netip.Addr, error) { return netip.MustParseAddr("198.51.100.10"), nil },
		Guard:   func(context.Context) []netip.Prefix { return []netip.Prefix{netip.MustParsePrefix("172.30.0.0/16")} },
	})
	if err := a.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	if len(e.sc.last().DNS.Blocklists) != 0 || !slices.Contains(e.srv().Calls(), "net.routes.set") {
		t.Fatal("missing list blocked the apply or was referenced")
	}
	if st, _ := a.Status(ctx); st.Error != "" || !slices.Contains(st.Warnings, netapply.WarnBlocklist) {
		t.Fatal(st)
	}
	if err := a.Apply(ctx); err != nil || e.sc.count() != 2 {
		t.Fatal("degraded apply not retried", err, e.sc.count())
	}
}

type countingPool struct {
	*fake.Pool
	applied chan struct{}
}

func (p *countingPool) Apply(ctx context.Context, specs []exits.Spec) error {
	select {
	case p.applied <- struct{}{}:
	default:
	}
	return p.Pool.Apply(ctx, specs)
}

func TestKicksCoalesceAndNeverDropAChange(t *testing.T) {
	e := newEnv(t, allFeatures, nil, deviceapi.NetAvailable{Redirect: true, DNS: true})
	pool := &countingPool{Pool: fake.New(), applied: make(chan struct{}, 8)}
	a := netapply.New(netapply.Options{Network: e.n, Fleet: e.fleet, Pool: pool})
	for range 5000 {
		a.Kick()
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { a.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	for i := range 2 {
		select {
		case <-pool.applied:
		case <-time.After(10 * time.Second):
			t.Fatal("exit pool apply missing", i)
		}
	}
}
