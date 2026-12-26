package netapply_test

import (
	"context"
	"net/netip"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/machinetest"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/netapply"
	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/network"
	"github.com/popcan-app/popcan/internal/routing"
)

const (
	living    = "m_aaaaaaaaaaaaaaaa"
	frankfurt = "m_bbbbbbbbbbbbbbbb"
	attic     = "m_cccccccccccccccc"
)

var around = wire.Networks{Guard: []netip.Prefix{netip.MustParsePrefix("172.31.0.0/16")}, Home: []netip.Prefix{netip.MustParsePrefix("192.168.7.0/24"), netip.MustParsePrefix("203.0.113.9/32")}}

func withMachines(t *testing.T) (*env, *machinetest.Lines) {
	t.Helper()
	e := newEnv(t, append(slices.Clone(allFeatures), "isolationSubnets"), []deviceapi.NetUID{{UID: 10100, Packages: []string{"com.example.tv"}}, {UID: 10101, Packages: []string{"com.example.notes"}}}, deviceapi.NetAvailable{Redirect: true, DNS: true})
	for i, m := range []string{living, frankfurt, attic} {
		if _, err := e.st.DB.ExecContext(t.Context(), "INSERT INTO machines (id, name, public_key, address, exit_on, joined_at) VALUES (?, ?, ?, ?, 1, 1)", m, "Machine", m, "10.77.0."+string(rune('1'+i))); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.st.DB.ExecContext(t.Context(), "INSERT INTO machine_self (id, machine, key_secret) VALUES (1, ?, '')", living); err != nil {
		t.Fatal(err)
	}
	l := machinetest.NewLines()
	l.SetExits(machines.Exit{Machine: frankfurt, Name: "Frankfurt"}, machines.Exit{Machine: attic, Name: "Attic"})
	e.n.SetMachines(l)
	e.o.Machines = l
	e.o.LAN = func(context.Context) []netip.Prefix { return []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")} }
	e.a = netapply.New(e.o)
	return e, l
}

func TestTheNetworksAreThoseAroundThePhone(t *testing.T) {
	t.Parallel()
	e, l := withMachines(t)
	if err := e.a.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	if g := e.sc.last().Guard; !slices.Contains(g, netip.MustParsePrefix("172.30.0.0/16")) || !slices.Contains(g, netip.MustParsePrefix("10.0.0.0/8")) {
		t.Fatal("on the main machine", g)
	}
	for name, n := range map[string]wire.Networks{"never told": {}, "half told": {Home: around.Home}, "the other half": {Guard: around.Guard}} {
		l.SetSite(machines.Site{Machine: frankfurt, Networks: n}, name != "never told")
		if err := e.a.Apply(t.Context()); netapply.ErrorCode(err) != "guard" {
			t.Errorf("%s: %v", name, err)
		}
	}
	l.SetSite(machines.Site{Machine: frankfurt, Networks: around}, true)
	if err := e.a.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	g := e.sc.last().Guard
	for _, p := range slices.Concat(around.Guard, around.Home) {
		if !slices.Contains(g, p) {
			t.Errorf("%s is open", p)
		}
	}
	if slices.Contains(g, netip.MustParsePrefix("10.0.0.0/8")) {
		t.Error("the networks of the main machine are not around the phone", g)
	}
	if lan, err := e.a.LAN(t.Context()); err != nil || !slices.Equal(lan.Detected, []string{"192.168.7.0/24", "203.0.113.9/32"}) {
		t.Error(lan, err)
	}
}

func TestTheExitOnThePhonesOwnMachineIsDirect(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ at, own, other string }{"on the main machine": {"", living, attic}, "on another": {frankfurt, frankfurt, attic}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e, l := withMachines(t)
			l.SetSite(machines.Site{Machine: c.at, Networks: around}, true)
			own, other := network.ExitOfMachine(c.own), network.ExitOfMachine(c.other)
			e.choose(t, "com.example.tv", own)
			e.choose(t, "com.example.notes", other)
			if _, err := e.n.SetRules(t.Context(), routing.Rules{Default: own, Rules: []routing.Rule{{ID: "r", Enabled: true, Exit: own, Conditions: []routing.Condition{{Kind: "domain", Value: "example.com"}}}}}, 0); err != nil {
				t.Fatal(err)
			}
			if err := e.a.Apply(t.Context()); err != nil {
				t.Fatal(err)
			}
			s := e.sc.last()
			if s.Rules.Default != routing.ExitDirect || s.Rules.Rules[0].Exit != routing.ExitDirect || s.Apps[1].Exit != routing.ExitDirect || s.Apps[0].Exit != other || slices.Contains(s.Exits, own) {
				t.Errorf("%+v %+v %v", s.Rules, s.Apps, s.Exits)
			}
			if r, err := e.n.Rules(t.Context()); err != nil || r.Default != own || len(r.Problems) != 0 {
				t.Errorf("what the owner chose changed: %+v %v", r, err)
			}
			if i := slices.IndexFunc(s.DNS.ExitDNS, func(d netplan.ExitDNS) bool { return d.Exit == other }); i < 0 || !slices.Equal(s.DNS.ExitDNS[i].Servers, []string{wire.Names.Addr().String()}) {
				t.Errorf("nobody answers names at the other exit: %+v", s.DNS.ExitDNS)
			}
		})
	}
}

func TestAnExitThatIsGoneBlocks(t *testing.T) {
	t.Parallel()
	e, l := withMachines(t)
	id := network.ExitOfMachine(attic)
	e.choose(t, "com.example.tv", id)
	l.SetExits()
	if err := e.a.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	if exit, steered, err := e.a.Steered(t.Context(), "com.example.tv"); err != nil || exit != routing.ExitBlock || !steered {
		t.Error(exit, steered, err)
	}
	if err := e.n.SetAppExit(t.Context(), "com.example.notes", id); err == nil {
		t.Error("an exit that is gone was chosen")
	}
	if _, err := e.st.DB.ExecContext(t.Context(), "UPDATE machines SET exit_on = 0"); err != nil {
		t.Fatal(err)
	}
	l.SetSite(machines.Site{Machine: attic, Networks: around}, true)
	if exit, _, err := e.a.Steered(t.Context(), "com.example.tv"); err != nil || exit != routing.ExitBlock {
		t.Error("the owner turned the exit off on the phone's own machine:", exit, err)
	}
}

// stuck is a phone whose machine does not answer.
type stuck struct{ *fakeFleet }

func (stuck) Get(ctx context.Context) (fleet.Device, error) {
	<-ctx.Done()
	return fleet.Device{}, ctx.Err()
}

func TestTheOwnerDoesNotWaitForThePhonesMachine(t *testing.T) {
	t.Parallel()
	e, l := withMachines(t)
	l.SetSite(machines.Site{Machine: frankfurt, Networks: around, Away: true}, true)
	o := e.o
	o.Fleet = stuck{e.fleet}
	o.Egress = func(context.Context) (netip.Addr, error) { t.Error("asked for its address"); return netip.Addr{}, nil }
	a := netapply.New(o)
	began := time.Now()
	e.choose(t, "com.example.tv", network.ExitOfMachine(attic))
	if exit, _, err := a.Steered(t.Context(), "com.example.tv"); err != nil || exit != network.ExitOfMachine(attic) {
		t.Error(exit, err)
	}
	if st, err := a.Status(t.Context()); err != nil || st.Waits != frankfurt {
		t.Errorf("%+v %v", st, err)
	}
	if w := a.Waits(t.Context()); w != frankfurt {
		t.Error(w)
	}
	l.SetSite(machines.Site{Machine: frankfurt, Networks: around}, true)
	if w := a.Waits(t.Context()); w != "" {
		t.Error("waits for a machine that answers", w)
	}
	if took := time.Since(began); took > 20*time.Second {
		t.Error("it took", took)
	}
}

func TestARuleWaitsUntilItIsAppliedNotOnlyUntilTheMachineIsBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e, l := withMachines(t)
		e.o.Scan = time.Hour
		l.SetSite(machines.Site{Machine: frankfurt, Networks: around}, true)
		a := netapply.New(e.o)
		ctx, stop := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { a.Run(ctx); close(done) }()
		defer func() { stop(); <-done; synctest.Wait() }()
		waits := func(want string) {
			t.Helper()
			synctest.Wait()
			if got := a.Waits(ctx); got != want {
				t.Fatalf("waits for %q, not %q", got, want)
			}
		}
		waits("")
		e.fleet.set(func(d *fakeDevice) { d.connected = false })
		l.SetSite(machines.Site{Machine: frankfurt, Networks: around, Away: true}, true)
		waits(frankfurt)
		e.choose(t, "com.example.tv", network.ExitOfMachine(attic))
		l.SetSite(machines.Site{Machine: frankfurt, Networks: around}, true)
		waits(frankfurt)
		e.fleet.set(func(d *fakeDevice) { d.connected = true })
		a.Connected()
		if err := a.Apply(ctx); err != nil {
			t.Fatal(err)
		}
		waits("")
	})
}

func TestEverythingIsAppliedAgainWhenAMachineIsBack(t *testing.T) {
	t.Parallel()
	e, l := withMachines(t)
	e.o.Scan = time.Hour
	a := netapply.New(e.o)
	go a.Run(t.Context())
	<-e.sc.put
	for range 2 {
		l.SetSite(machines.Site{Machine: frankfurt, Networks: around}, true)
		select {
		case <-e.sc.put:
		case <-time.After(20 * time.Second):
			t.Fatal("nothing was applied")
		}
	}
}

func TestWhatAMachineTakesAlong(t *testing.T) {
	t.Parallel()
	e, l := withMachines(t)
	vpn := e.exit(t)
	e.choose(t, "com.example.tv", vpn)
	e.choose(t, "com.example.notes", network.ExitOfMachine(attic))
	e.choose(t, "com.example.shop", network.ExitOfMachine(living))
	if _, err := e.n.SetRules(t.Context(), routing.Rules{Default: network.ExitOfMachine(attic)}, 0); err != nil {
		t.Fatal(err)
	}
	uses := func(machine string, want ...machines.Use) {
		t.Helper()
		if got, err := e.a.Uses(t.Context(), machine); err != nil || !slices.Equal(got, want) {
			t.Errorf("%s: %+v %v", machine, got, err)
		}
	}
	exit := func(id string) machines.Use { return machines.Use{Kind: machines.UseExit, ID: id} }
	routed := func(id string) machines.Use { return machines.Use{Kind: machines.UseRouted, ID: id} }
	uses(attic, exit(""), exit("com.example.notes"))
	uses(frankfurt)
	uses(living, routed(""), routed("com.example.notes"), routed("com.example.tv"))
	l.SetSite(machines.Site{Machine: frankfurt, Networks: around}, true)
	l.SetExits(machines.Exit{Machine: living}, machines.Exit{Machine: attic})
	uses(living, exit("com.example.shop"))
	uses(frankfurt, routed(""), routed("com.example.notes"), routed("com.example.shop"), routed("com.example.tv"))
}
