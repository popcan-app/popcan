package netapply_test

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/netapply"
	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/routing"
)

var (
	ownApp  = deviceapi.NetUID{UID: 10071, Packages: []string{deviceapi.SystemApp}}
	ownCopy = deviceapi.NetUID{UID: 1010071, Packages: []string{deviceapi.SystemApp}}
)

func TestThePlanIsAppliedBesideThePhonesOwnApp(t *testing.T) {
	for name, choose := range map[string]func(exit string) routing.Rules{
		"a site rule": func(exit string) routing.Rules {
			return routing.Rules{Default: routing.ExitDirect, Rules: []routing.Rule{{ID: "r1", Enabled: true, Exit: exit, Conditions: []routing.Condition{{Kind: "domain", Value: "*.example.com"}}}}}
		},
		"a VPN for everything": func(exit string) routing.Rules { return routing.Rules{Default: exit} },
	} {
		for kind, features := range map[string][]string{"stored": storedFeatures, "not stored": allFeatures} {
			t.Run(name+"/"+kind, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					e := newEnv(t, features, []deviceapi.NetUID{ownApp, tvApp, notesApp, tvCopy, ownCopy}, kernel)
					ctx := context.Background()
					rules, err := e.n.Rules(ctx)
					if err != nil {
						t.Fatal(err)
					}
					if _, err := e.n.SetRules(ctx, choose(e.exit(t)), rules.Version); err != nil {
						t.Fatal(err)
					}
					blockAds(t, e)
					e.o.Now = nil
					e.a = netapply.New(e.o)
					runEnvUntilDone(t, e)
					time.Sleep(time.Minute)
					synctest.Wait()
					if st := e.status(t); st.Error != "" || st.Applied != st.Generation || len(st.Held) != 0 {
						t.Fatalf("%+v", st)
					}
					r := e.net().Routes()
					if r[tvApp.UID] != netplan.RouteID || r[tvCopy.UID] != netplan.RouteID || r[ownApp.UID] != deviceapitest.RouteDirect || r[ownCopy.UID] != deviceapitest.RouteDirect {
						t.Fatal(r)
					}
					if len(e.sc.blocklists) != 1 || len(e.sc.last().DNS.Blocklists) != 1 || e.srv().State().Net.DNS == nil {
						t.Fatal("a later step is missing", e.sc.blocklists)
					}
					puts, calls := e.sc.count(), len(mutating(e.srv().Calls()))
					time.Sleep(5 * time.Minute)
					synctest.Wait()
					if e.sc.count() != puts || len(mutating(e.srv().Calls())) != calls {
						t.Fatal("sent again", e.sc.count()-puts, mutating(e.srv().Calls())[calls:])
					}
				})
			})
		}
	}
}

func runEnvUntilDone(t *testing.T, e *env) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { e.a.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done; synctest.Wait() })
}

func TestARouteLeftOnThePhonesOwnAppGoes(t *testing.T) {
	e := newEnv(t, storedFeatures, []deviceapi.NetUID{ownApp, tvApp}, kernel)
	e.choose(t, "com.example.tv", routing.ExitBlock)
	e.apply(t)
	route := netplan.RouteID
	e.srv().Update(func(st *deviceapitest.State) {
		st.NetChoices[deviceapi.SystemApp] = deviceapitest.NetChoice{Route: &route}
	})
	e.a.Connected()
	e.apply(t)
	if c := e.srv().State().NetChoices[deviceapi.SystemApp]; c.Route == nil || *c.Route != deviceapitest.RouteDirect {
		t.Fatalf("%+v", c)
	}
}

func TestEveryStepArrivesOnAPhoneThatDoesNotFollow(t *testing.T) {
	e := newEnv(t, storedFeatures, []deviceapi.NetUID{tvApp, notesApp}, kernel)
	e.choose(t, "com.example.tv", routing.ExitBlock)
	blockAds(t, e)
	answering(e, func(m map[string]any) {
		for _, a := range m["apps"].([]any) {
			a.(map[string]any)["route"] = "direct"
		}
	})
	e.a = netapply.New(e.o)
	for range 2 {
		if err := e.a.Apply(context.Background()); netapply.ErrorCode(err) != "net.state:apps" {
			t.Fatal(err)
		}
	}
	if len(e.sc.blocklists) != 1 || len(e.sc.last().DNS.Blocklists) != 1 || e.srv().State().Net.DNS == nil {
		t.Fatal("a later step is missing", e.sc.blocklists)
	}
}
