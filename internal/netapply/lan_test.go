package netapply_test

import (
	"context"
	"net/netip"
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/netapply"
	"github.com/popcan-app/popcan/internal/routing"
)

func lanEnv(t *testing.T, features []string, detected ...string) (*env, *netapply.Applier) {
	t.Helper()
	e := newEnv(t, features, nil, deviceapi.NetAvailable{Redirect: true, DNS: true})
	e.fleet.devs["d1"].net.SetSubnets("172.31.0.0/16")
	o := e.o
	o.LAN = func(context.Context) []netip.Prefix {
		out := []netip.Prefix{}
		for _, d := range detected {
			out = append(out, netip.MustParsePrefix(d))
		}
		return out
	}
	return e, netapply.New(o)
}

func setLAN(t *testing.T, e *env, mode string, subnets ...string) {
	t.Helper()
	s := routing.DefaultSafety()
	s.LAN, s.LANSubnets = mode, subnets
	if _, err := e.n.SetSafety(context.Background(), s, nil); err != nil {
		t.Fatal(err)
	}
}

func TestLANGoesToTheDeviceAndTheGuard(t *testing.T) {
	ctx := context.Background()
	e, a := lanEnv(t, append(slices.Clone(allFeatures), "isolationSubnets"), "192.168.1.0/24")
	if err := a.Apply(ctx, "d1"); err != nil {
		t.Fatal(err)
	}
	if got := e.srv().State().ExtraSubnets; !slices.Equal(got, []string{"192.168.1.0/24"}) {
		t.Fatal(got)
	}
	g := e.sc.last()
	if !g.Guarded(netip.MustParseAddr("192.168.1.40")) || !g.Guarded(netip.MustParseAddr("172.31.0.9")) || g.Guarded(netip.MustParseAddr("192.168.2.1")) {
		t.Fatal(g.Guard)
	}
	v, err := a.LAN(ctx)
	if err != nil || v.Mode != routing.LANAuto || !slices.Equal(v.Detected, []string{"192.168.1.0/24"}) || !slices.Equal(v.Applied, v.Detected) {
		t.Fatal(v, err)
	}

	setLAN(t, e, routing.LANCustom, "10.20.0.0/16", "192.168.1.0/24")
	if err := a.Apply(ctx, "d1"); err != nil {
		t.Fatal(err)
	}
	if got := e.srv().State().ExtraSubnets; !slices.Equal(got, []string{"10.20.0.0/16", "192.168.1.0/24"}) {
		t.Fatal(got)
	}
	if g = e.sc.last(); !g.Guarded(netip.MustParseAddr("10.20.3.4")) {
		t.Fatal(g.Guard)
	}

	setLAN(t, e, routing.LANOff)
	if err := a.Apply(ctx, "d1"); err != nil {
		t.Fatal(err)
	}
	if got := e.srv().State().ExtraSubnets; got == nil || len(got) != 0 {
		t.Fatalf("subnets %v", got)
	}
	if err := a.Apply(ctx, "d1"); err != nil {
		t.Fatal(err)
	}
	g = e.sc.last()
	if g.Guarded(netip.MustParseAddr("192.168.1.40")) || g.Guarded(netip.MustParseAddr("10.20.3.4")) || !g.Guarded(netip.MustParseAddr("172.31.0.9")) {
		t.Fatal("stale LAN in the guard", g.Guard)
	}
}

func TestLANLeftOverOnTheDeviceLeavesTheGuard(t *testing.T) {
	ctx := context.Background()
	e, a := lanEnv(t, append(slices.Clone(allFeatures), "isolationSubnets"))
	e.srv().Update(func(s *deviceapitest.State) { s.ExtraSubnets = []string{"192.168.9.0/24"} })
	if err := a.Apply(ctx, "d1"); err != nil {
		t.Fatal(err)
	}
	if g := e.sc.last(); !g.Guarded(netip.MustParseAddr("192.168.9.1")) {
		t.Fatal("the guard dropped what the device still refused")
	}
	if got := e.srv().State().ExtraSubnets; len(got) != 0 {
		t.Fatal(got)
	}
	if err := a.Apply(ctx, "d1"); err != nil {
		t.Fatal(err)
	}
	if g := e.sc.last(); g.Guarded(netip.MustParseAddr("192.168.9.1")) {
		t.Fatal(g.Guard)
	}
}

func TestLANWithoutTheDeviceFeature(t *testing.T) {
	ctx := context.Background()
	e, a := lanEnv(t, allFeatures, "192.168.1.0/24")
	if err := a.Apply(ctx, "d1"); err != nil {
		t.Fatal(err)
	}
	if got := e.srv().State().ExtraSubnets; got != nil {
		t.Fatal(got)
	}
	if g := e.sc.last(); !g.Guarded(netip.MustParseAddr("192.168.1.40")) {
		t.Fatal(g.Guard)
	}
}
