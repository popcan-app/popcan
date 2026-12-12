package netapply_test

import (
	"context"
	"slices"
	"strconv"
	"testing"
	"testing/synctest"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/netapply"
	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/routing"
	"github.com/popcan-app/popcan/internal/traffic"
)

var kernel = deviceapi.NetAvailable{Redirect: true, DNS: true}

func (e *env) net() *deviceapitest.Net { return e.fleet.devs["d1"].net }

func (e *env) choose(t *testing.T, pkg, exit string) {
	t.Helper()
	if err := e.n.SetAppExit(context.Background(), "d1", pkg, exit); err != nil {
		t.Fatal(err)
	}
}

func (e *env) apply(t *testing.T) {
	t.Helper()
	if err := e.a.Apply(context.Background(), "d1"); err != nil {
		t.Fatal(err)
	}
}

func neverDirect(t *testing.T, n *deviceapitest.Net, from int, uids ...int) {
	t.Helper()
	for i, s := range n.Steps()[from:] {
		for _, u := range uids {
			if r, ok := s.Routes[u]; ok && r == deviceapitest.RouteDirect {
				t.Fatalf("uid %d is direct after step %d %s", u, i, s.Method)
			}
		}
	}
}

func TestFreshInstallIsNeverDirect(t *testing.T) {
	e := newEnv(t, allFeatures, []deviceapi.NetUID{{UID: 10050, Packages: []string{"com.android.systemui"}, SharedUserID: "android.uid.systemui"}, {UID: 10100, Packages: []string{"com.example.notes"}}}, kernel)
	e.choose(t, "com.example.tv", e.exit(t))
	e.choose(t, "com.example.chat", routing.ExitBlock)
	e.apply(t)
	if r := e.net().Routes(); r[10050] != deviceapitest.RouteDirect || r[10100] != deviceapitest.RouteDirect || e.net().Default() != netplan.RouteID {
		t.Fatal("routes while protected packages are not installed", r)
	}
	tv := deviceapi.NetUID{UID: 10200, Packages: []string{"com.example.tv"}}
	chat := deviceapi.NetUID{UID: 10201, Packages: []string{"com.example.chat"}}
	e.net().Install(tv)
	e.net().Install(chat)
	e.net().Remove(10100)
	e.a.UIDs("d1", []byte(`{"added":[{"uid":10200,"packages":["com.example.tv"]},{"uid":10201,"packages":["com.example.chat"]}],"removed":[]}`))
	if err := e.a.Apply(context.Background(), "d1"); err == nil {
		t.Fatal("choice for an app the device no longer has was accepted")
	}
	neverDirect(t, e.net(), 0, 10200, 10201)
	e.apply(t)
	neverDirect(t, e.net(), 0, 10200, 10201)
	if r := e.net().Routes(); r[10200] != netplan.RouteID || r[10201] != netplan.RouteID || r[10050] != deviceapitest.RouteDirect || e.net().Default() != deviceapitest.RouteDirect {
		t.Fatal(r, e.net().Default())
	}
}

func TestMissingPackageLeavesUnrelatedSharedUIDsAlone(t *testing.T) {
	gms := deviceapi.NetUID{UID: 10110, Packages: []string{"com.example.services"}, SharedUserID: "com.example.uid.shared"}
	cases := map[string]func(*testing.T, *env){
		"uninstalled": func(t *testing.T, e *env) {
			e.choose(t, "com.example.tv", e.exit(t))
			e.apply(t)
			e.net().Remove(tvApp.UID)
			e.a.UIDs("d1", []byte(`{"added":[],"removed":[10100]}`))
		},
		"never installed": func(t *testing.T, e *env) {
			rules := routing.Rules{Default: routing.ExitDirect, Rules: []routing.Rule{{ID: "late", Enabled: true, Exit: routing.ExitBlock, Conditions: []routing.Condition{{Kind: "app", Value: "com.example.late"}}}}}
			if _, err := e.n.SetRules(context.Background(), rules, 0); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, f := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, allFeatures, []deviceapi.NetUID{tvApp, gms, notesApp}, kernel)
			f(t, e)
			e.apply(t)
			if r := e.net().Routes(); r[gms.UID] != deviceapitest.RouteDirect || r[notesApp.UID] != deviceapitest.RouteDirect || e.net().Default() != netplan.RouteID {
				t.Fatal("an unrelated shared uid lost its UDP", r, e.net().Default())
			}
		})
	}
}

func TestProtectedAppsStaySteeredThroughEveryChange(t *testing.T) {
	uids := []deviceapi.NetUID{{UID: 10050, Packages: []string{"com.android.systemui"}, SharedUserID: "android.uid.systemui"}, {UID: 10060, Packages: []string{"com.example.maps", "com.example.mapsvoice"}, SharedUserID: "com.example.shared"}, {UID: 10100, Packages: []string{"com.example.notes"}}}
	e := newEnv(t, allFeatures, uids, kernel)
	ctx := context.Background()
	ex := e.exit(t)
	e.choose(t, "com.example.maps", ex)
	e.choose(t, "com.android.systemui", ex)
	e.apply(t)
	from := len(e.net().Steps())
	e.choose(t, "com.example.notes", routing.ExitBlock)
	e.apply(t)
	if _, err := e.n.SetRules(ctx, routing.Rules{Default: ex}, 0); err != nil {
		t.Fatal(err)
	}
	e.apply(t)
	e.choose(t, "com.example.maps", routing.ExitBlock)
	e.apply(t)
	e.choose(t, "com.android.systemui", routing.ExitBlock)
	if _, err := e.n.SetRules(ctx, routing.Rules{Default: routing.ExitDirect}, 1); err != nil {
		t.Fatal(err)
	}
	e.apply(t)
	if err := e.n.RemoveExit(ctx, ex); err != nil {
		t.Fatal(err)
	}
	e.apply(t)
	neverDirect(t, e.net(), from-1, 10050, 10060)
	if r := e.net().Routes(); r[10050] != netplan.RouteID || r[10060] != netplan.RouteID || r[10100] != netplan.RouteID {
		t.Fatal(r)
	}
}

func TestMoreAppsThanOneCallTakes(t *testing.T) {
	uids := []deviceapi.NetUID{}
	for i := range 1200 {
		uids = append(uids, deviceapi.NetUID{UID: 10000 + i, Packages: []string{"com.example.a" + strconv.Itoa(i)}})
	}
	e := newEnv(t, allFeatures, uids, kernel)
	e.choose(t, "com.example.a1199", routing.ExitBlock)
	e.apply(t)
	if r := e.net().Routes(); r[11199] != netplan.RouteID || r[10000] != deviceapitest.RouteDirect {
		t.Fatal(r[11199], r[10000])
	}
	for _, s := range e.net().Steps() {
		if s.Method == "net.apps.set" {
			if s.Routes[11199] != netplan.RouteID {
				t.Fatal("protected apps are not in the first call")
			}
			break
		}
	}
}

func TestWindowForAnAppThatIsNotInstalled(t *testing.T) {
	e := newEnv(t, allFeatures, []deviceapi.NetUID{{UID: 10100, Packages: []string{"com.example.shop"}}}, kernel)
	ctx := context.Background()
	for _, p := range []string{"com.example.shop", "com.example.gone"} {
		if err := e.n.SetPolicy(ctx, traffic.AppPolicy{Device: "d1", Package: p, Mode: traffic.Task, Consent: true}); err != nil {
			t.Fatal(err)
		}
		if _, err := e.n.OpenWindow(t.Context(), "d1", p, "lease1", 10*time.Minute); err != nil {
			t.Fatal(err)
		}
	}
	e.apply(t)
	if w := e.srv().State().MitmWindows; w["com.example.shop"] == 0 || len(w) != 1 {
		t.Fatal(w)
	}
	e.net().Install(deviceapi.NetUID{UID: 10200, Packages: []string{"com.example.gone"}})
	e.a.UIDs("d1", []byte(`{"added":[{"uid":10200,"packages":["com.example.gone"]}],"removed":[]}`))
	e.apply(t)
	if w := e.srv().State().MitmWindows; w["com.example.gone"] == 0 {
		t.Fatal("window not opened after the install", w)
	}
}

func TestListenerDownIsAnApplyError(t *testing.T) {
	for _, part := range []string{"tcp", "dns-route", "dns", "mitm"} {
		t.Run(part, func(t *testing.T) {
			e := newEnv(t, allFeatures, nil, kernel)
			ctx := context.Background()
			e.apply(t)
			e.a.Ingest("d1", traffic.Event{Health: &traffic.Health{Part: part, Error: "listen", Generation: 1}})
			if err := e.a.Apply(ctx, "d1"); err == nil {
				t.Fatal("apply is fine with a listener down")
			}
			if st, _ := e.a.Status(ctx, "d1"); st.Error != "listener:"+part || st.Applied != st.Generation {
				t.Fatal(st)
			}
			e.a.Ingest("d1", traffic.Event{Health: &traffic.Health{Part: part, Up: true, Generation: 2}})
			e.apply(t)
			if st, _ := e.a.Status(ctx, "d1"); st.Error != "" {
				t.Fatal(st)
			}
		})
	}
}

func TestExitHealthIsNotAnApplyError(t *testing.T) {
	e := newEnv(t, allFeatures, nil, kernel)
	e.apply(t)
	e.a.Ingest("d1", traffic.Event{Health: &traffic.Health{Part: "exit:wg-home", Error: "exit-down", Generation: 1}})
	e.a.Ingest("d1", traffic.Event{Health: &traffic.Health{Part: "egress", Error: "dial", Generation: 1}})
	e.apply(t)
	if e.sc.count() != 1 {
		t.Fatal("an exit's health pushed the plan again")
	}
}

func TestExitWithoutDNSWarns(t *testing.T) {
	e := newEnv(t, allFeatures, []deviceapi.NetUID{{UID: 10100, Packages: []string{"com.example.tv"}}}, kernel)
	ctx := context.Background()
	ex, err := e.n.ImportWireGuard(ctx, "Home", "[Interface]\nPrivateKey = "+key+"\nAddress = 10.64.0.2/32\n[Peer]\nPublicKey = "+key+"\nEndpoint = vpn.example.net:51820\nAllowedIPs = 0.0.0.0/0\n")
	if err != nil {
		t.Fatal(err)
	}
	warned := func() bool {
		e.apply(t)
		st, err := e.a.Status(ctx, "d1")
		if err != nil {
			t.Fatal(err)
		}
		return slices.Contains(st.Warnings, "exit-no-dns")
	}
	if warned() {
		t.Fatal("warning for an exit nothing uses")
	}
	e.choose(t, "com.example.tv", ex.ID)
	if !warned() {
		t.Fatal("no warning though every lookup over the exit fails")
	}
	dns := routing.DefaultDNS()
	dns.Resolver = "quad9"
	if _, err := e.n.SetDNSSettings(ctx, dns, false, nil); err != nil {
		t.Fatal(err)
	}
	if warned() {
		t.Fatal("warning though the resolver is reachable over the exit")
	}
}

func TestShortReconnectReloadsTheUIDs(t *testing.T) {
	e := newEnv(t, allFeatures, nil, kernel)
	runEnv(t, e)
	waitPut(t, e.sc, "no apply on connect")
	waitCall(t, e, 0, "net.dns.set")
	before := len(e.srv().Calls())
	e.fleet.devs["d1"].events <- deviceapi.Event{Name: fleet.EventReconnected}
	waitCall(t, e, before, "net.uids", "net.routes.set")
}

type stuckSidecar struct{ *fakeSidecar }

func (stuckSidecar) NetState(ctx context.Context) (netplan.State, error) {
	<-ctx.Done()
	return netplan.State{}, ctx.Err()
}

func TestStuckSidecarDoesNotStopTheOthers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, allFeatures, nil, kernel)
		one := e.fleet.devs["d1"]
		e.fleet.devs["d0"] = &fakeDevice{srv: one.srv, net: one.net, cl: one.cl, features: one.features, connected: true, events: make(chan deviceapi.Event)}
		a := netapply.New(netapply.Options{
			Network: e.n, Fleet: e.fleet, Egress: e.o.Egress, Guard: e.o.Guard,
			Sidecar: func(_ context.Context, id string) (netplan.Client, error) {
				if id == "d0" {
					return stuckSidecar{e.sc}, nil
				}
				return e.sc, nil
			},
		})
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { a.Run(ctx); close(done) }()
		defer func() { cancel(); <-done; synctest.Wait() }()
		time.Sleep(5 * time.Minute)
		synctest.Wait()
		before := e.sc.count()
		e.choose(t, "com.example.tv", routing.ExitBlock)
		time.Sleep(time.Second)
		synctest.Wait()
		if e.sc.count() != before+1 {
			t.Fatal("a stuck sidecar stopped the changes of another device", before, e.sc.count())
		}
		if st, err := a.Status(ctx, "d0"); err != nil || st.Error != "sidecar-state" {
			t.Fatal("stuck sidecar not reported", st, err)
		}
	})
}

type breakingSidecar struct {
	*fakeSidecar
	opened chan time.Time
}

func (s breakingSidecar) NetEvents(ctx context.Context, _ func(traffic.Event)) error {
	s.opened <- time.Now()
	select {
	case <-ctx.Done():
	case <-time.After(10 * time.Minute):
	}
	return context.Canceled
}

func TestEventsBackoffResetsAfterALongStream(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, allFeatures, nil, kernel)
		sc := breakingSidecar{e.sc, make(chan time.Time, 64)}
		a := netapply.New(netapply.Options{
			Network: e.n, Fleet: e.fleet, Egress: e.o.Egress, Guard: e.o.Guard,
			Sidecar: func(context.Context, string) (netplan.Client, error) { return sc, nil },
		})
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { a.Run(ctx); close(done) }()
		defer func() { cancel(); <-done; synctest.Wait() }()
		last := <-sc.opened
		for i := range 6 {
			at := <-sc.opened
			if gap := at.Sub(last) - 10*time.Minute; gap > 2*time.Second {
				t.Fatal("reconnect", i, "waited", gap)
			}
			last = at
		}
	})
}
