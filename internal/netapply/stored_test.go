package netapply_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/netapply"
	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/network"
	"github.com/popcan-app/popcan/internal/routing"
)

var storedFeatures = append(slices.Clone(allFeatures), "pendingChoices")

func uidsEvent(t *testing.T, e *env, added []deviceapi.NetUID, removed ...int) {
	t.Helper()
	b, err := json.Marshal(deviceapi.NetUIDsEvent{Added: append([]deviceapi.NetUID{}, added...), Removed: append([]int{}, removed...)})
	if err != nil {
		t.Fatal(err)
	}
	e.a.UIDs(b)
}

func neverDirectPkg(t *testing.T, n *deviceapitest.Net, from int, pkgs ...string) {
	t.Helper()
	for i, s := range n.Steps()[from:] {
		for _, p := range pkgs {
			if s.Route(p) == deviceapitest.RouteDirect {
				t.Fatalf("%s may be direct after step %d %s", p, from+i, s.Method)
			}
		}
	}
}

func staysProtected(t *testing.T, n *deviceapitest.Net, from int, pkgs ...string) {
	t.Helper()
	for _, p := range pkgs {
		on := false
		for i, s := range n.Steps()[from:] {
			direct := s.Route(p) == deviceapitest.RouteDirect
			if on && direct {
				t.Fatalf("%s direct again after step %d %s", p, from+i, s.Method)
			}
			on = on || !direct
		}
	}
}

func noClear(t *testing.T, e *env) {
	t.Helper()
	if slices.Contains(e.srv().Calls(), "net.apps.clear") {
		t.Fatal("net.apps.clear on a device that stores choices")
	}
}

func stored(e *env, pkg string) (deviceapitest.NetChoice, bool) {
	c, ok := e.srv().State().NetChoices[pkg]
	return c, ok
}

func TestStoredChoiceProtectsAnUninstalledAppAlone(t *testing.T) {
	for _, exit := range []string{routing.ExitBlock, "vpn"} {
		t.Run(exit, func(t *testing.T) {
			e := newEnv(t, storedFeatures, []deviceapi.NetUID{tvApp, chatApp, notesApp}, kernel)
			if exit == "vpn" {
				exit = e.exit(t)
			}
			e.choose(t, "com.example.tv", exit)
			e.apply(t)
			from := len(e.net().Steps())
			e.net().Remove(tvApp.UID)
			uidsEvent(t, e, nil, tvApp.UID)
			e.apply(t)
			e.a = netapply.New(e.o)
			e.apply(t)
			if e.net().Default() != deviceapitest.RouteDirect {
				t.Fatal("the default routes every app while a protected app is missing")
			}
			if r := e.net().Routes(); r[chatApp.UID] != deviceapitest.RouteDirect || r[notesApp.UID] != deviceapitest.RouteDirect {
				t.Fatal("unrelated apps lost their UDP", r)
			}
			if c, ok := stored(e, "com.example.tv"); !ok || c.Route == nil || *c.Route != netplan.RouteID {
				t.Fatal("no stored choice for the missing app", c)
			}
			tv := deviceapi.NetUID{UID: 10200, Packages: []string{"com.example.tv"}}
			e.net().Install(tv)
			uidsEvent(t, e, []deviceapi.NetUID{tv})
			e.apply(t)
			neverDirectPkg(t, e.net(), from, "com.example.tv")
			neverDirect(t, e.net(), from, 10200)
			noClear(t, e)
			if got := e.decides(t, 10200); got != exit {
				t.Fatal(got)
			}
		})
	}
}

func TestLooseStoredChoiceOfAnUninstalledAppIsReplaced(t *testing.T) {
	for _, push := range []bool{true, false} {
		t.Run(fmt.Sprint("push=", push), func(t *testing.T) {
			e := newEnv(t, storedFeatures, []deviceapi.NetUID{tvApp, notesApp}, kernel)
			e.choose(t, "com.example.tv", routing.ExitDirect)
			e.apply(t)
			from := len(e.net().Steps())
			e.net().Remove(tvApp.UID)
			uidsEvent(t, e, nil, tvApp.UID)
			if c, ok := stored(e, "com.example.tv"); !ok || *c.Route != deviceapitest.RouteDirect {
				t.Fatal("no leftover direct choice to start from", c)
			}
			e.choose(t, "com.example.tv", e.exit(t))
			e.sc.fail = !push
			err := e.a.Apply(context.Background())
			if push != (err == nil) {
				t.Fatal(err)
			}
			staysProtected(t, e.net(), from, "com.example.tv")
			if s := e.net().Steps(); s[len(s)-1].Route("com.example.tv") != netplan.RouteID {
				t.Fatal("the leftover direct choice still wins", s[len(s)-1])
			}
			if e.net().Default() != deviceapitest.RouteDirect || e.net().Routes()[notesApp.UID] != deviceapitest.RouteDirect {
				t.Fatal("other apps were routed", e.net().Routes())
			}
			noClear(t, e)
			at := len(e.net().Steps())
			e.net().Install(deviceapi.NetUID{UID: 10200, Packages: []string{"com.example.tv"}})
			neverDirectPkg(t, e.net(), at, "com.example.tv")
		})
	}
}

func TestPackageJoiningASharedUIDKeepsItsStoredChoice(t *testing.T) {
	shared := deviceapi.NetUID{UID: 10110, Packages: []string{"com.example.a"}, SharedUserID: "com.example.shared"}
	e := newEnv(t, storedFeatures, []deviceapi.NetUID{shared, notesApp}, kernel)
	e.choose(t, "com.example.b", routing.ExitBlock)
	e.apply(t)
	if r := e.net().Routes(); r[shared.UID] != deviceapitest.RouteDirect || e.net().Default() != deviceapitest.RouteDirect {
		t.Fatal(r, e.net().Default())
	}
	from := len(e.net().Steps())
	joined := shared
	joined.Packages = []string{"com.example.a", "com.example.b"}
	e.net().Install(joined)
	uidsEvent(t, e, []deviceapi.NetUID{joined})
	e.apply(t)
	neverDirect(t, e.net(), from, shared.UID)
	staysProtected(t, e.net(), 0, "com.example.b")
	if r := e.net().Routes(); r[shared.UID] != netplan.RouteID || r[notesApp.UID] != deviceapitest.RouteDirect {
		t.Fatal(r)
	}
	if got := e.decides(t, shared.UID); got != routing.ExitBlock {
		t.Fatal(got)
	}
}

func TestStaleStoredChoicesGoOnlyAfterThePush(t *testing.T) {
	e := newEnv(t, storedFeatures, []deviceapi.NetUID{tvApp, chatApp, notesApp}, kernel)
	e.choose(t, "com.example.tv", routing.ExitBlock)
	e.choose(t, "com.example.notes", routing.ExitDirect)
	e.apply(t)
	e.net().Remove(tvApp.UID)
	e.net().Remove(notesApp.UID)
	uidsEvent(t, e, nil, tvApp.UID, notesApp.UID)
	e.apply(t)
	e.choose(t, "com.example.tv", network.ExitDefault)
	e.choose(t, "com.example.notes", network.ExitDefault)
	e.sc.fail = true
	if err := e.a.Apply(context.Background()); err == nil {
		t.Fatal("no error")
	}
	if c, ok := stored(e, "com.example.tv"); !ok || *c.Route != netplan.RouteID {
		t.Fatal("a stored choice was loosened before the sidecar had the new rules", c)
	}
	e.sc.fail = false
	e.apply(t)
	for _, p := range []string{"com.example.tv", "com.example.notes"} {
		if c, ok := stored(e, p); ok {
			t.Fatal("stale stored choice kept", p, c)
		}
	}
	if st, err := e.fleet.dev.cl.NetState(context.Background()); err != nil || st.NewApps != deviceapi.NewAppsDefault {
		t.Fatal("new apps are still refused", st.NewApps, err)
	}
	noClear(t, e)
}

func failing(n int, h deviceapitest.Handler, count *int) deviceapitest.Handler {
	return func(c *deviceapitest.Call) (any, error) {
		*count++
		if *count == n {
			return nil, &deviceapi.Error{Code: "internal"}
		}
		return h(c)
	}
}

func TestEveryPartialStoredApplyIsFailClosed(t *testing.T) {
	for k := 1; ; k++ {
		done := false
		t.Run(strconv.Itoa(k), func(t *testing.T) {
			e := newEnv(t, storedFeatures, []deviceapi.NetUID{tvApp, chatApp, notesApp, {UID: 10103, Packages: []string{"com.example.maps"}}}, kernel)
			ex := e.exit(t)
			e.choose(t, "com.example.tv", ex)
			e.choose(t, "com.example.chat", routing.ExitBlock)
			e.choose(t, "com.example.gone", routing.ExitBlock)
			e.choose(t, "com.example.maps", routing.ExitDirect)
			e.apply(t)
			e.net().Remove(tvApp.UID)
			e.net().Remove(10103)
			uidsEvent(t, e, nil, tvApp.UID, 10103)
			e.apply(t)
			from := len(e.net().Steps())
			e.choose(t, "com.example.chat", routing.ExitDirect)
			e.choose(t, "com.example.gone", network.ExitDefault)
			e.choose(t, "com.example.notes", routing.ExitBlock)
			e.choose(t, "com.example.maps", ex)
			e.choose(t, "com.example.late", routing.ExitBlock)
			count := 0
			for _, m := range []string{"net.apps.set", "net.default.set"} {
				e.srv().Handle(m, failing(k, e.srv().Handler(m), &count))
			}
			pushed := -1
			e.sc.onPut = func() {
				if pushed < 0 {
					pushed = len(e.net().Steps())
				}
			}
			err := e.a.Apply(context.Background())
			e.sc.onPut = nil
			done = err == nil
			neverDirectPkg(t, e.net(), from, "com.example.tv")
			staysProtected(t, e.net(), from, "com.example.notes", "com.example.maps", "com.example.late")
			if pushed < 0 {
				pushed = len(e.net().Steps())
			}
			for _, s := range e.net().Steps()[from:pushed] {
				for _, p := range []string{"com.example.chat", "com.example.gone"} {
					if s.Route(p) == deviceapitest.RouteDirect {
						t.Fatal(p, "loosened before the sidecar had the new rules", s.Method)
					}
				}
			}
			e.apply(t)
			at := len(e.net().Steps())
			neverDirectPkg(t, e.net(), at-1, "com.example.tv", "com.example.notes", "com.example.maps", "com.example.late")
			for i, p := range []string{"com.example.tv", "com.example.maps", "com.example.late"} {
				e.net().Install(deviceapi.NetUID{UID: 10300 + i, Packages: []string{p}})
			}
			neverDirectPkg(t, e.net(), at, "com.example.tv", "com.example.notes", "com.example.maps", "com.example.late")
			if r := e.net().Routes(); r[chatApp.UID] != deviceapitest.RouteDirect || e.net().Default() != deviceapitest.RouteDirect {
				t.Fatal(r, e.net().Default())
			}
			noClear(t, e)
		})
		if done || k > 64 {
			break
		}
	}
}

func TestStoredChoiceCapFallsBackUnderTheRoute(t *testing.T) {
	e := newEnv(t, storedFeatures, []deviceapi.NetUID{tvApp, notesApp}, kernel)
	e.choose(t, "com.example.tv", routing.ExitBlock)
	e.apply(t)
	route := netplan.RouteID
	e.srv().Update(func(st *deviceapitest.State) {
		for i := range deviceapi.MaxNetChoices - 3 {
			st.NetChoices["com.example.old"+strconv.Itoa(i)] = deviceapitest.NetChoice{Route: &route}
		}
	})
	from := len(e.net().Steps())
	e.net().Remove(tvApp.UID)
	uidsEvent(t, e, nil, tvApp.UID)
	e.choose(t, "com.example.late", routing.ExitBlock)
	e.choose(t, "com.example.later", routing.ExitBlock)
	e.apply(t)
	neverDirectPkg(t, e.net(), from, "com.example.tv")
	staysProtected(t, e.net(), from, "com.example.late", "com.example.later")
	if !slices.Contains(e.srv().Calls(), "net.apps.clear") {
		t.Fatal("the cap was not hit")
	}
	if n := len(e.srv().State().NetChoices); n != 4 || e.net().Default() != deviceapitest.RouteDirect {
		t.Fatal(n, e.net().Default())
	}
}

func TestDeviceThatDoesNotRejectNewAppsKeepsTheRouteDefault(t *testing.T) {
	e := newEnv(t, storedFeatures, []deviceapi.NetUID{notesApp}, kernel)
	e.choose(t, "com.example.tv", routing.ExitBlock)
	h := e.srv().Handler("net.default.set")
	e.srv().Handle("net.default.set", func(c *deviceapitest.Call) (any, error) {
		v, err := h(c)
		if err != nil {
			return v, err
		}
		b, _ := json.Marshal(v)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		delete(m, "newApps")
		return m, nil
	})
	if err := e.a.Apply(context.Background()); netapply.ErrorCode(err) != "net.default.set:newApps" {
		t.Fatal(err)
	}
	if e.net().Default() != netplan.RouteID {
		t.Fatal("default left direct on a device that lets new apps through")
	}
}

func TestSharedLeftoverUnderTheRouteDefaultIsCleared(t *testing.T) {
	shared := deviceapi.NetUID{UID: 10110, Packages: []string{"com.example.a"}, SharedUserID: "com.example.shared"}
	e := newEnv(t, storedFeatures, []deviceapi.NetUID{shared, notesApp}, kernel)
	e.apply(t)
	e.net().Remove(shared.UID)
	uidsEvent(t, e, nil, shared.UID)
	e.apply(t)
	if _, ok := stored(e, "shared:com.example.shared"); !ok {
		t.Fatal("no leftover choice of the shared uid")
	}
	if _, err := e.n.SetRules(context.Background(), routing.Rules{Default: routing.ExitBlock}, 0); err != nil {
		t.Fatal(err)
	}
	e.apply(t)
	if !slices.Contains(e.srv().Calls(), "net.apps.clear") {
		t.Fatal("the shared uid's direct leftover was kept under the route default")
	}
	at := len(e.net().Steps())
	back := shared
	back.UID = 10210
	e.net().Install(back)
	neverDirect(t, e.net(), at, back.UID)
	if e.net().Routes()[notesApp.UID] != netplan.RouteID {
		t.Fatal(e.net().Routes())
	}
}

func TestFailedApplyStoresChoicesOnADeviceWithoutApps(t *testing.T) {
	e := newEnv(t, storedFeatures, nil, kernel)
	e.choose(t, "com.example.tv", routing.ExitBlock)
	o := e.o
	o.Egress = func(context.Context) (netip.Addr, error) { return netip.Addr{}, errors.New("down") }
	if err := netapply.New(o).Apply(context.Background()); err == nil {
		t.Fatal("no error")
	}
	if c, ok := stored(e, "com.example.tv"); !ok || *c.Route != netplan.RouteID {
		t.Fatal("the missing app is not protected while the apply fails", c)
	}
}

func TestMissingAppTheDeviceCannotStoreStillProtectsTheRest(t *testing.T) {
	for _, odd := range []string{"com.1bad", "com.android.settings"} {
		t.Run(odd, func(t *testing.T) {
			e := newEnv(t, storedFeatures, []deviceapi.NetUID{notesApp}, kernel)
			e.srv().Update(func(st *deviceapitest.State) { st.NetSystem = []string{"com.android.settings"} })
			e.choose(t, odd, routing.ExitBlock)
			e.choose(t, "com.example.new", routing.ExitBlock)
			e.apply(t)
			e.apply(t)
			e.a = netapply.New(e.o)
			e.apply(t)
			if e.net().Default() != netplan.RouteID {
				t.Fatal("the default stays direct while a missing app cannot be stored", e.net().Default())
			}
			at := len(e.net().Steps())
			e.net().Install(deviceapi.NetUID{UID: 10200, Packages: []string{"com.example.new"}})
			neverDirectPkg(t, e.net(), at, "com.example.new")
		})
	}
}

func TestRoutedSharedLeftoverGoesWhenNothingProtectsIt(t *testing.T) {
	shared := deviceapi.NetUID{UID: 10110, Packages: []string{"com.example.a"}, SharedUserID: "com.example.shared"}
	e := newEnv(t, storedFeatures, []deviceapi.NetUID{shared, notesApp}, kernel)
	e.choose(t, "com.example.a", routing.ExitBlock)
	e.apply(t)
	e.net().Remove(shared.UID)
	uidsEvent(t, e, nil, shared.UID)
	e.choose(t, "com.example.a", network.ExitDefault)
	e.apply(t)
	e.apply(t)
	if _, ok := stored(e, "shared:com.example.shared"); ok {
		t.Fatal("the shared uid's routed leftover was kept")
	}
	if st, err := e.fleet.dev.cl.NetState(context.Background()); err != nil || st.NewApps != deviceapi.NewAppsDefault {
		t.Fatal("new apps are still refused", st.NewApps, err)
	}
	if e.net().Default() != deviceapitest.RouteDirect || e.net().Routes()[notesApp.UID] != deviceapitest.RouteDirect {
		t.Fatal(e.net().Default(), e.net().Routes())
	}
}

func TestAChoiceOfAProfileThatIsGoneGoes(t *testing.T) {
	for _, exit := range []string{routing.ExitBlock, "vpn"} {
		t.Run(exit, func(t *testing.T) {
			e := newEnv(t, storedFeatures, []deviceapi.NetUID{tvApp, notesApp, tvCopy}, kernel)
			if exit == "vpn" {
				exit = e.exit(t)
			}
			e.choose(t, "com.example.tv", exit)
			e.choose(t, "com.example.tv@10", routing.ExitBlock)
			e.apply(t)
			e.net().Remove(tvCopy.UID)
			uidsEvent(t, e, nil, tvCopy.UID)
			e.choose(t, "com.example.tv@10", network.ExitDefault)
			route := netplan.RouteID
			e.srv().Update(func(st *deviceapitest.State) {
				st.NetChoices["10:com.example.tv"] = deviceapitest.NetChoice{Route: &route}
			})
			e.apply(t)
			if _, ok := stored(e, "10:com.example.tv"); ok || e.net().Default() != deviceapitest.RouteDirect {
				t.Fatal("the choice stays", e.net().Default())
			}
			if st, err := e.fleet.dev.cl.NetState(context.Background()); err != nil || st.NewApps != deviceapi.NewAppsDefault {
				t.Fatal("new apps are refused", st.NewApps, err)
			}
			if r := e.net().Routes(); r[tvApp.UID] != netplan.RouteID || r[notesApp.UID] != deviceapitest.RouteDirect {
				t.Fatal(r)
			}
			noClear(t, e)
		})
	}
}
