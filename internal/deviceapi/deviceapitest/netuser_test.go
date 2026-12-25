package deviceapitest_test

import (
	"errors"
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

func TestAPackageOfAProfileNeedsItsUser(t *testing.T) {
	ds := deviceapitest.Default()
	ds.Features = append(ds.Features, "pendingChoices")
	srv := deviceapitest.New(ds)
	n := deviceapitest.ServeNet(srv, []deviceapi.NetUID{
		{UID: 10100, Packages: []string{"com.example.notes"}},
		{UID: 1010100, Packages: []string{"com.example.notes"}},
		{UID: 1010200, Packages: []string{"com.example.only"}},
	}, deviceapi.NetAvailable{Redirect: true})
	c, err := deviceapi.New(t.Context(), srv.Pipe(), deviceapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	call := func(want, method, params string) {
		t.Helper()
		if err := c.Call(t.Context(), method, rawJSON(params), nil); deviceapi.Code(err) != want {
			t.Fatalf("%s %s: %v, want %q", method, params, err, want)
		}
	}
	call("", "net.routes.set", `{"routes":[{"id":"popcan","tcp":7310,"dns":7313}]}`)
	call("bad_params", "net.apps.set", `{"apps":[{"package":"com.example.notes","uid":1010100,"route":"popcan"}]}`)
	call("not_found", "net.apps.set", `{"apps":[{"package":"com.example.only","uid":1010200,"route":"popcan"}]}`)
	call("bad_params", "net.apps.set", `{"apps":[{"package":"com.example.notes","user":1000,"route":"popcan"}]}`)
	call("not_found", "net.mitm.window", `{"packages":["com.example.only"],"durationMs":1000}`)
	call("", "net.mitm.window", `{"packages":["com.example.only"],"user":10,"durationMs":1000}`)
	call("", "net.apps.set", `{"apps":[{"package":"com.example.notes","user":10,"uid":1010100,"route":"popcan"},{"package":"com.example.later","user":10,"route":"popcan"}]}`)
	if r := n.Routes(); r[1010100] != "popcan" || r[10100] != "direct" {
		t.Fatal(r)
	}
	st, err := c.NetState(t.Context())
	if err != nil || len(st.Apps) != 2 || st.Apps[0].Target() != "com.example.later@10" || st.Apps[0].UID != 0 || st.Apps[1].Target() != "com.example.notes@10" || st.Apps[1].UID != 1010100 {
		t.Fatal(st.Apps, err)
	}
	route := "popcan"
	if _, err := c.NetAppsSet(t.Context(), []deviceapi.NetAppChoice{{Package: "com.example.notes", UID: 1010100, Route: &route}}); !errors.Is(err, deviceapi.ErrInvalid) {
		t.Fatal("a uid of another user was sent", err)
	}
	if st, err = c.NetAppsSet(t.Context(), []deviceapi.NetAppChoice{{Package: "com.example.later", User: 10, Remove: true}}); err != nil || len(st.Apps) != 1 {
		t.Fatal(st.Apps, err)
	}
}

func TestACopyInAProfileGetsAUID(t *testing.T) {
	srv := deviceapitest.New(deviceapitest.Default())
	c, err := deviceapi.New(t.Context(), srv.Pipe(), deviceapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	p, err := c.EnsureProfile(t.Context(), "second")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.InstallProfileApp(t.Context(), "com.example.notes", p.User); err != nil {
		t.Fatal(err)
	}
	copies := func() (n int) {
		uids, err := c.NetUIDs(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		for _, u := range uids {
			if u.UID/100000 == p.User {
				n++
			}
		}
		return n
	}
	if n := copies(); n != 1 {
		t.Fatal(n)
	}
	if err := c.RemoveProfile(t.Context(), p.User); err != nil {
		t.Fatal(err)
	}
	if n := copies(); n != 0 {
		t.Fatal(n)
	}
}
