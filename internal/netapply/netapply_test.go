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
	events    chan deviceapi.Event
}

type fakeFleet struct {
	mu   sync.Mutex
	devs map[string]*fakeDevice
}

func (f *fakeFleet) List(context.Context) ([]fleet.Device, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []fleet.Device{}
	for id, d := range f.devs {
		out = append(out, fleet.Device{ID: id, Connected: d.connected, Features: slices.Clone(d.features)})
	}
	return out, nil
}

func (f *fakeFleet) Do(_ context.Context, id string, fn func(*deviceapi.Client) error) error {
	f.mu.Lock()
	d, ok := f.devs[id]
	f.mu.Unlock()
	if !ok || !d.connected {
		return fleet.ErrNotRunning
	}
	return fn(d.cl)
}

func (f *fakeFleet) Subscribe(_ context.Context, id string) (<-chan deviceapi.Event, func(), error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, ok := f.devs[id]
	if !ok {
		return nil, nil, fleet.ErrNotRunning
	}
	return d.events, func() {}, nil
}

type fakeSidecar struct {
	mu         sync.Mutex
	state      netplan.State
	puts       []netplan.Sidecar
	blocklists []netplan.BlocklistRef
	put        chan struct{}
	fail       bool
}

func (s *fakeSidecar) PutNet(_ context.Context, c netplan.Sidecar) (netplan.Applied, error) {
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
	<-ctx.Done()
	return ctx.Err()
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
	n, err := network.New(ctx, st.Q, clock)
	if err != nil {
		t.Fatal(err)
	}
	ds := deviceapitest.Default()
	ds.Features = features
	srv := deviceapitest.New(ds)
	nd := deviceapitest.ServeNet(srv, uids, av)
	cl, err := deviceapi.New(ctx, srv.Pipe(), deviceapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cl.Close() })
	f := &fakeFleet{devs: map[string]*fakeDevice{"d1": {srv: srv, net: nd, cl: cl, features: features, connected: true, events: make(chan deviceapi.Event, 8)}}}
	sc := &fakeSidecar{put: make(chan struct{}, 1)}
	a := netapply.New(netapply.Options{
		Network: n, Fleet: f, Now: clock,
		Sidecar:  func(context.Context, string) (netplan.Client, error) { return sc, nil },
		Egress:   func(context.Context) (netip.Addr, error) { return netip.MustParseAddr("198.51.100.10"), nil },
		Guard:    func(context.Context) []netip.Prefix { return []netip.Prefix{netip.MustParsePrefix("172.30.0.0/16")} },
		Location: func(context.Context) string { return "Europe/Berlin" },
	})
	return &env{n: n, fleet: f, sc: sc, a: a, now: now}
}

func (e *env) srv() *deviceapitest.Server { return e.fleet.devs["d1"].srv }

func (e *env) exit(t *testing.T) string {
	t.Helper()
	conf := "[Interface]\nPrivateKey = " + key + "\nAddress = 10.64.0.2/32\nDNS = 10.64.0.1\n[Peer]\nPublicKey = " + key + "\nEndpoint = vpn.example.net:51820\nAllowedIPs = 0.0.0.0/0\n"
	ex, err := e.n.ImportWireGuard(context.Background(), "Home", conf)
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
	if err := e.n.SetAppExit(ctx, "d1", "com.example.tv", ex); err != nil {
		t.Fatal(err)
	}
	if err := e.a.Apply(ctx, "d1"); err != nil {
		t.Fatal(err)
	}
	got := mutating(e.srv().Calls())
	want := []string{"net.isolation.set", "net.routes.set", "net.default.set", "net.apps.set", "net.dns.set"}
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
	if err := e.a.Apply(ctx, "d1"); err != nil {
		t.Fatal(err)
	}
	if len(e.srv().Calls()) != before || e.sc.count() != 1 {
		t.Fatalf("re-apply made calls: %v", e.srv().Calls()[before:])
	}
	st, err := e.a.Status(ctx, "d1")
	if err != nil || st.Applied != 1 || st.Generation != 1 || st.Error != "" || !slices.Contains(st.Warnings, netapply.WarnUDPBlocked) {
		t.Fatal(st, err)
	}
	if slices.Contains(st.Warnings, netapply.WarnNoDNSSteering) || slices.Contains(st.Warnings, netapply.WarnLookupsDirect) {
		t.Fatal(st.Warnings)
	}
	if err := e.n.SetAppExit(ctx, "d1", "com.example.tv", "default"); err != nil {
		t.Fatal(err)
	}
	if err := e.a.Apply(ctx, "d1"); err != nil {
		t.Fatal(err)
	}
	if e.sc.count() != 2 || e.sc.last().Generation != 2 {
		t.Fatal("change not pushed")
	}
}

func TestMissingFeaturesGetNoCalls(t *testing.T) {
	e := newEnv(t, []string{"net"}, []deviceapi.NetUID{{UID: 10100, Packages: []string{"com.example.shop"}}}, deviceapi.NetAvailable{Redirect: true})
	ctx := context.Background()
	if err := e.n.SetPolicy(ctx, traffic.AppPolicy{Device: "d1", Package: "com.example.shop", Mode: traffic.Task, Consent: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.n.OpenWindow("d1", "com.example.shop", "lease1", 10*time.Minute); err != nil {
		t.Fatal(err)
	}
	dns, _ := e.n.DNS(ctx)
	if _, err := e.n.SetDNSSettings(ctx, dns, true); err != nil {
		t.Fatal(err)
	}
	if err := e.a.Apply(ctx, "d1"); err != nil {
		t.Fatal(err)
	}
	for _, c := range e.srv().Calls() {
		if c == "net.dns.set" || c == "net.mitm.window" || c == "ca.add" || c == "ca.list" || c == "net.isolation.set" {
			t.Fatalf("device without the feature got %s", c)
		}
	}
	st, _ := e.a.Status(ctx, "d1")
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
	if err := e.a.Apply(ctx, "d1"); err != nil {
		t.Fatal(err)
	}
	if len(e.sc.last().Mitm.KeyPEM) != 0 {
		t.Fatal("CA key pushed without consent or window")
	}
	if err := e.n.SetPolicy(ctx, traffic.AppPolicy{Device: "d1", Package: "com.example.shop", Mode: traffic.Task, Consent: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.n.OpenWindow("d1", "com.example.shop", "lease1", 10*time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := e.a.Apply(ctx, "d1"); err != nil {
		t.Fatal(err)
	}
	calls := mutating(e.srv().Calls())
	if !slices.Contains(calls, "ca.add") || !slices.Contains(calls, "net.mitm.window") {
		t.Fatal(calls)
	}
	if len(e.srv().State().CAs) != 1 {
		t.Fatal("ca not added once")
	}
	e.a.Force("d1")
	if err := e.a.Apply(ctx, "d1"); err != nil {
		t.Fatal(err)
	}
	if len(e.srv().State().CAs) != 1 {
		t.Fatal("ca added twice")
	}
}

func TestRestartedSidecarGetsFullPush(t *testing.T) {
	e := newEnv(t, allFeatures, nil, deviceapi.NetAvailable{Redirect: true, DNS: true})
	ctx := context.Background()
	if err := e.a.Apply(ctx, "d1"); err != nil {
		t.Fatal(err)
	}
	e.sc.mu.Lock()
	e.sc.state.Generation = 0
	e.sc.mu.Unlock()
	e.a.Ingest("d1", traffic.Event{Health: &traffic.Health{Part: "config", Up: false}})
	if err := e.a.Apply(ctx, "d1"); err != nil {
		t.Fatal(err)
	}
	if e.sc.count() != 2 || e.sc.last().Generation != 2 {
		t.Fatal("no push after restart")
	}
	e.sc.mu.Lock()
	e.sc.state.Generation = 9
	e.sc.mu.Unlock()
	e.a.Force("d1")
	if err := e.a.Apply(ctx, "d1"); err != nil {
		t.Fatal(err)
	}
	if e.sc.last().Generation != 10 {
		t.Fatal("generation not moved past the sidecar's", e.sc.last().Generation)
	}
}

func TestFailedPushRecordsErrorAndSkipsDevice(t *testing.T) {
	e := newEnv(t, allFeatures, nil, deviceapi.NetAvailable{Redirect: true, DNS: true})
	ctx := context.Background()
	e.sc.fail = true
	if err := e.a.Apply(ctx, "d1"); err == nil {
		t.Fatal("no error")
	}
	if slices.Contains(e.srv().Calls(), "net.routes.set") {
		t.Fatal("device steered to a sidecar without config")
	}
	st, _ := e.a.Status(ctx, "d1")
	if st.Error != "sidecar" || st.Applied != 0 {
		t.Fatal(st)
	}
	e.sc.fail = false
	if err := e.a.Apply(ctx, "d1"); err != nil {
		t.Fatal(err)
	}
	if st, _ := e.a.Status(ctx, "d1"); st.Error != "" || st.Applied == 0 {
		t.Fatal(st)
	}
}

func TestUnsupportedDevice(t *testing.T) {
	e := newEnv(t, []string{"apps"}, nil, deviceapi.NetAvailable{})
	if err := e.a.Apply(context.Background(), "d1"); err == nil {
		t.Fatal("no error")
	}
	if st, _ := e.a.Status(context.Background(), "d1"); st.Error != "unsupported" {
		t.Fatal(st)
	}
	if e.sc.count() != 0 {
		t.Fatal("pushed")
	}
}

func TestNoEgressNoPush(t *testing.T) {
	e := newEnv(t, allFeatures, nil, deviceapi.NetAvailable{Redirect: true, DNS: true})
	a := netapply.New(netapply.Options{Network: e.n, Fleet: e.fleet, Sidecar: func(context.Context, string) (netplan.Client, error) { return e.sc, nil }})
	if err := a.Apply(context.Background(), "d1"); !errors.Is(err, netapply.ErrNoEgress) {
		t.Fatal(err)
	}
	d, err := a.Test(context.Background(), "d1", netplan.Conn{Packages: []string{"com.example.tv"}, Host: "example.com"})
	if err != nil || d.Exit != routing.ExitDirect {
		t.Fatal(d, err)
	}
}

func TestUIDEventsRecompile(t *testing.T) {
	e := newEnv(t, allFeatures, []deviceapi.NetUID{{UID: 10100, Packages: []string{"com.example.notes"}}}, deviceapi.NetAvailable{Redirect: true, DNS: true})
	ctx := context.Background()
	if err := e.n.SetAppExit(ctx, "d1", "com.example.tv", routing.ExitBlock); err != nil {
		t.Fatal(err)
	}
	if err := e.a.Apply(ctx, "d1"); err != nil {
		t.Fatal(err)
	}
	if e.fleet.devs["d1"].net.Default() != netplan.RouteID {
		t.Fatal("pending install not steered by default")
	}
	e.a.UIDs("d1", []byte(`{"added":[{"uid":10200,"packages":["com.example.tv"]}],"removed":[]}`))
	if err := e.a.Apply(ctx, "d1"); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(e.sc.last().UIDs, func(u netplan.UID) bool { return u.UID == 10200 }) {
		t.Fatal("uid not pushed")
	}
	e.a.UIDs("d1", []byte(`{"added":[{"uid":10300,"packages":["com.example.tv"]}],"removed":[10200]}`))
	if err := e.a.Apply(ctx, "d1"); err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(e.sc.last().UIDs, func(u netplan.UID) bool { return u.UID == 10200 }) {
		t.Fatal("removed uid kept")
	}
	e.a.UIDs("d1", []byte(`junk`))
}

func TestRouteTestAndKillSwitch(t *testing.T) {
	e := newEnv(t, allFeatures, nil, deviceapi.NetAvailable{Redirect: true, DNS: true})
	ctx := context.Background()
	ex := e.exit(t)
	rules := routing.Rules{Default: routing.ExitDirect, Rules: []routing.Rule{{ID: "tv", Enabled: true, Conditions: []routing.Condition{{Kind: "app", Value: "com.example.tv"}}, Exit: ex}}}
	if _, err := e.n.SetRules(ctx, rules, 0); err != nil {
		t.Fatal(err)
	}
	d, err := e.a.Test(ctx, "d9", netplan.Conn{Packages: []string{"com.example.tv"}, Host: "video.example.com"})
	if err != nil || d.Exit != ex || d.Rule != "tv" || d.Source != netplan.SourceRule {
		t.Fatal(d, err)
	}
	eff, steered, err := e.a.Steered(ctx, "d1", "com.example.tv")
	if err != nil || !steered || eff != ex {
		t.Fatal(eff, steered, err)
	}
	if _, steered, _ := e.a.Steered(ctx, "d1", "com.example.notes"); steered {
		t.Fatal("unrelated app steered")
	}
	if err := e.n.RemoveExit(ctx, ex); err != nil {
		t.Fatal(err)
	}
	d, _ = e.a.Test(ctx, "d1", netplan.Conn{Packages: []string{"com.example.tv"}})
	if d.Exit != routing.ExitBlock || d.Reason != netplan.ReasonMissing {
		t.Fatal("kill switch did not block a removed exit", d)
	}
}

func TestIngest(t *testing.T) {
	e := newEnv(t, allFeatures, nil, deviceapi.NetAvailable{})
	ctx := context.Background()
	e.a.Ingest("d1", traffic.Event{Flow: &traffic.Flow{Device: "forged", Package: "com.example.tv", Exit: "direct", Rule: "r1", ReqSize: 10, RespSize: 90}})
	e.a.Ingest("d1", traffic.Event{DNS: &traffic.DNSQuery{Package: "com.example.tv", Name: "Ads.Example.com.", Blocked: "ads", Ms: 4}})
	e.a.Ingest("d1", traffic.Event{Alert: &traffic.Alert{Package: "com.example.tv", Host: "pinned.example.com", Code: 48}})
	if fl := e.n.Ring.List(traffic.FlowFilter{Device: "d1"}); len(fl) != 1 || fl[0].Device != "d1" {
		t.Fatal(fl)
	}
	items, total, err := e.n.TrafficToday(ctx, "d1")
	if err != nil || total != 100 || len(items) != 1 {
		t.Fatal(items, total, err)
	}
	log := e.n.DNSLog("d1", true, 0, 5)
	if len(log) != 1 || log[0].Name != "ads.example.com" {
		t.Fatal(log)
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
	if _, err := e.n.SetDNSSettings(context.Background(), routing.DefaultDNS(), true); err != nil {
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
	a := netapply.New(netapply.Options{
		Network: e.n, Fleet: e.fleet, Blocklists: lists{"ads": body},
		Sidecar: func(context.Context, string) (netplan.Client, error) { return e.sc, nil },
		Egress:  func(context.Context) (netip.Addr, error) { return netip.MustParseAddr("198.51.100.10"), nil },
	})
	if err := a.Apply(ctx, "d1"); err != nil {
		t.Fatal(err)
	}
	if len(e.sc.blocklists) != 1 || e.sc.blocklists[0].SHA256 != sha {
		t.Fatal(e.sc.blocklists)
	}
	if len(e.sc.last().DNS.Blocklists) != 1 {
		t.Fatal(e.sc.last().DNS.Blocklists)
	}
}
