package netapply_test

import (
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/netapply"
	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/routing"
	"github.com/popcan-app/popcan/internal/traffic"
)

func TestARejectionWithoutAHostKeepsThePlan(t *testing.T) {
	const shop = "com.example.shop"
	e := newEnv(t, allFeatures, []deviceapi.NetUID{{UID: 10100, Packages: []string{shop}}}, deviceapi.NetAvailable{Redirect: true, DNS: true})
	if err := e.n.SetPolicy(t.Context(), traffic.AppPolicy{Package: shop, Mode: traffic.Always, Consent: true}); err != nil {
		t.Fatal(err)
	}
	a := netapply.New(e.o)
	for _, host := range []string{"", "a/b", "192.0.2.9", "2001:DB8::9", "Pay.Example."} {
		for range 2 {
			a.Ingest(traffic.Event{Alert: &traffic.Alert{Package: shop, Host: host, Code: 48}})
		}
	}
	if err := a.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	want := []netplan.Pin{{Package: shop, Host: "192.0.2.9"}, {Package: shop, Host: "2001:db8::9"}, {Package: shop, Host: "pay.example"}}
	if got := e.sc.last(); got.Rules.Default == routing.ExitBlock || !slices.Equal(got.Mitm.Pins, want) {
		t.Fatalf("%+v %+v", got.Rules, got.Mitm.Pins)
	}
}

func TestAServerThatRefusesUsIsPlannedAround(t *testing.T) {
	const shop = "com.example.shop"
	e := newEnv(t, allFeatures, []deviceapi.NetUID{{UID: 10100, Packages: []string{shop}}}, deviceapi.NetAvailable{Redirect: true, DNS: true})
	a := netapply.New(e.o)
	for range 2 {
		a.Ingest(traffic.Event{Alert: &traffic.Alert{Package: shop, Host: "api.example.com", Upstream: true}})
	}
	if err := a.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := e.sc.last().Mitm.Pins; !slices.Equal(got, []netplan.Pin{{Package: shop, Host: "api.example.com", Reason: traffic.ReasonUpstream}}) {
		t.Fatalf("%+v", got)
	}
}
