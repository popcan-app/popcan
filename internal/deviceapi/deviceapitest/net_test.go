package deviceapitest_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

func TestNetRulesOfTheDevice(t *testing.T) {
	srv := deviceapitest.New(deviceapitest.Default())
	n := deviceapitest.ServeNet(srv, []deviceapi.NetUID{{UID: 10050, Packages: []string{"com.android.systemui"}, SharedUserID: "android.uid.systemui"}, {UID: 10100, Packages: []string{"com.example.notes"}}}, deviceapi.NetAvailable{Redirect: true})
	c, err := deviceapi.New(t.Context(), srv.Pipe(), deviceapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx := t.Context()
	call := func(want, method, params string) {
		t.Helper()
		if err := c.Call(ctx, method, rawJSON(params), nil); deviceapi.Code(err) != want {
			t.Fatalf("%s %s: %v, want %q", method, params, err, want)
		}
	}
	call("bad_params", "net.default.set", `{"route":"popcan"}`)
	call("bad_params", "net.routes.set", `{"routes":[{"id":"direct","tcp":7310}]}`)
	call("bad_params", "net.routes.set", `{"routes":[{"id":"popcan","tcp":7310},{"id":"popcan","tcp":7311}]}`)
	call("", "net.routes.set", `{"routes":[{"id":"popcan","tcp":7310,"dns":7313}]}`)
	call("bad_params", "net.apps.set", `{"apps":[{"package":"com.android.systemui","route":"popcan"}]}`)
	call("bad_params", "net.apps.set", `{"apps":[{"package":"com.example.notes","uid":10050,"route":"popcan"}]}`)
	call("bad_params", "net.apps.set", `{"apps":[{"package":"com.example.notes","route":"nope"}]}`)
	call("bad_params", "net.apps.set", `{"apps":[{"package":"com.example.notes","mitm":true}]}`)
	call("not_found", "net.apps.set", `{"apps":[{"package":"com.example.notes","route":"popcan"},{"package":"com.example.gone","route":"popcan"}]}`)
	if r := n.Routes(); r[10100] != "direct" {
		t.Fatal("a refused call changed something", r)
	}
	call("not_found", "net.mitm.window", `{"packages":["com.example.gone"],"durationMs":1000}`)
	call("unsupported", "net.dns.set", `{"port":7311}`)
	call("", "net.apps.set", `{"apps":[{"package":"com.android.systemui","uid":10050,"route":"popcan"}]}`)
	call("bad_params", "net.routes.set", `{"routes":[]}`)
	call("", "net.default.set", `{"route":"popcan"}`)
	if r := n.Routes(); r[10050] != "popcan" || r[10100] != "popcan" {
		t.Fatal(r)
	}
	call("", "net.apps.set", `{"apps":[{"uid":10100,"route":"direct"}]}`)
	n.Remove(10100)
	n.Install(deviceapi.NetUID{UID: 10300, Packages: []string{"com.example.notes"}})
	if r := n.Routes(); r[10300] != "direct" {
		t.Fatal("the choice did not follow the reinstall", r)
	}
	call("", "net.apps.set", `{"apps":[{"uid":10300,"route":null}]}`)
	if r := n.Routes(); r[10300] != "popcan" {
		t.Fatal("null did not fall back to the default", r)
	}
	if s := n.Steps(); s[len(s)-1].Method != "net.apps.set" || s[len(s)-2].Method != "install" {
		t.Fatal(s)
	}
	call("", "net.apps.set", `{"apps":[{"uid":10300,"route":"direct"}]}`)
	n.Remove(10300)
	st, err := c.NetState(ctx)
	if err != nil || st.Default.Route != "popcan" {
		t.Fatal(st, err)
	}
	left := false
	for _, a := range st.Apps {
		left = left || (a.Package == "com.example.notes" && a.UID == 0 && a.Route == "direct")
	}
	if !left {
		t.Fatal("the choice of an uninstalled app is not listed", st.Apps)
	}
	call("not_found", "net.apps.set", `{"apps":[{"package":"com.example.notes","route":"popcan"}]}`)
	if st, err = c.NetAppsClear(ctx); err != nil || len(st.Apps) != 0 || st.Default.Route != "popcan" {
		t.Fatal(st, err)
	}
	n.Install(deviceapi.NetUID{UID: 10301, Packages: []string{"com.example.notes"}})
	if r := n.Routes(); r[10050] != "popcan" || r[10301] != "popcan" {
		t.Fatal("cleared apps do not follow the default", r)
	}
	n.SetAvailable(deviceapi.NetAvailable{})
	call("unsupported", "net.default.set", `{"route":"popcan"}`)
}

func TestUninstallFromASharedUIDKeepsTheOthers(t *testing.T) {
	ds := deviceapitest.Default()
	ds.Packages = append(ds.Packages, deviceapi.Package{Package: "com.example.b"})
	srv := deviceapitest.New(ds)
	n := deviceapitest.ServeNet(srv, []deviceapi.NetUID{{UID: 10110, Packages: []string{"com.example.a", "com.example.b"}, SharedUserID: "com.example.shared"}}, deviceapi.NetAvailable{Redirect: true})
	c, err := deviceapi.New(t.Context(), srv.Pipe(), deviceapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Call(t.Context(), "packages.uninstall", rawJSON(`{"package":"com.example.b"}`), nil); err != nil {
		t.Fatal(err)
	}
	uids, err := c.NetUIDs(t.Context())
	if err != nil || len(uids) != 1 || len(uids[0].Packages) != 1 || uids[0].Packages[0] != "com.example.a" || len(n.Routes()) != 1 {
		t.Fatal(uids, err)
	}
}

type rawJSON string

func (r rawJSON) MarshalJSON() ([]byte, error) { return []byte(r), nil }

func TestPendingChoicesOfTheDevice(t *testing.T) {
	ds := deviceapitest.Default()
	ds.Features = append(ds.Features, "pendingChoices")
	srv := deviceapitest.New(ds)
	shared := deviceapi.NetUID{UID: 10110, Packages: []string{"com.example.a"}, SharedUserID: "com.example.shared"}
	n := deviceapitest.ServeNet(srv, []deviceapi.NetUID{shared, {UID: 10100, Packages: []string{"com.example.notes"}}}, deviceapi.NetAvailable{Redirect: true})
	c, err := deviceapi.New(t.Context(), srv.Pipe(), deviceapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx := t.Context()
	call := func(want, method, params string) {
		t.Helper()
		if err := c.Call(ctx, method, rawJSON(params), nil); deviceapi.Code(err) != want {
			t.Fatalf("%s: %v, want %q", method, err, want)
		}
	}
	newApps := func(want string) {
		t.Helper()
		if st, err := c.NetState(ctx); err != nil || st.NewApps != want {
			t.Fatalf("newApps %q, want %q (%v)", st.NewApps, want, err)
		}
	}
	call("", "net.routes.set", `{"routes":[{"id":"popcan","tcp":7310,"dns":7313}]}`)
	call("bad_params", "net.apps.set", `{"apps":[{"package":"not a package","route":"popcan"}]}`)
	call("not_found", "net.apps.set", `{"apps":[{"package":"com.example.tv","uid":10200,"route":"popcan"}]}`)
	newApps(deviceapi.NewAppsDefault)
	call("", "net.apps.set", `{"apps":[{"package":"com.example.tv","route":"direct"}]}`)
	newApps(deviceapi.NewAppsDefault)
	call("", "net.apps.set", `{"apps":[{"package":"com.example.tv","route":"popcan"},{"package":"com.example.b","route":"popcan"}]}`)
	newApps(deviceapi.NewAppsReject)
	n.Install(deviceapi.NetUID{UID: 10200, Packages: []string{"com.example.tv"}})
	steps := n.Steps()
	if s := steps[len(steps)-2]; s.Method != "install-new" || s.Routes[10200] != deviceapitest.RouteReject || s.Route("com.example.tv") != deviceapitest.RouteReject {
		t.Fatal("a new uid was not rejected while a stricter choice is pending", s)
	}
	if r := n.Routes(); r[10200] != "popcan" || r[10100] != "direct" {
		t.Fatal("the stored choice does not hold from the install", r)
	}
	newApps(deviceapi.NewAppsReject)
	joined := shared
	joined.Packages = []string{"com.example.a", "com.example.b"}
	n.Install(joined)
	if r := n.Routes(); r[10110] != "popcan" {
		t.Fatal("a package joining a shared uid lost its stricter choice", r)
	}
	newApps(deviceapi.NewAppsDefault)
	call("", "net.apps.set", `{"apps":[{"package":"com.example.a","uid":10110,"mitm":false}]}`)
	if r := n.Routes(); r[10110] != "popcan" {
		t.Fatal("the next call did not start from the merged choice", r)
	}
	if _, ok := srv.State().NetChoices["com.example.b"]; ok {
		t.Fatal("the package's own choice was not replaced")
	}
	n.Remove(10200)
	call("", "net.apps.set", `{"apps":[{"package":"com.example.tv","route":null,"mitm":null}]}`)
	newApps(deviceapi.NewAppsDefault)
	if _, ok := srv.State().NetChoices["com.example.tv"]; ok {
		t.Fatal("null did not remove the stored choice")
	}
	for i := range 9 {
		items := make([]string, 0, 500)
		for j := range 500 {
			items = append(items, `{"package":"com.example.p`+strconv.Itoa(i*500+j)+`","route":"popcan"}`)
		}
		want := ""
		if i == 8 {
			want = "bad_params"
		}
		call(want, "net.apps.set", `{"apps":[`+strings.Join(items, ",")+`]}`)
	}
}
