package deviceapitest_test

import (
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
	n.SetAvailable(deviceapi.NetAvailable{})
	call("unsupported", "net.default.set", `{"route":"popcan"}`)
}

type rawJSON string

func (r rawJSON) MarshalJSON() ([]byte, error) { return []byte(r), nil }
