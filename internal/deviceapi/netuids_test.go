package deviceapi_test

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

func TestNetUIDsAgainstFake(t *testing.T) {
	srv := deviceapitest.New(deviceapitest.Default())
	n := deviceapitest.ServeNet(srv, []deviceapi.NetUID{{UID: 10100, Packages: []string{"com.example.shop"}}}, deviceapi.NetAvailable{Redirect: true, DNS: true})
	c, err := deviceapi.New(t.Context(), srv.Pipe(), deviceapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	uids, err := c.NetUIDs(t.Context())
	if err != nil || len(uids) != 1 || uids[0].UID != 10100 {
		t.Fatal(uids, err)
	}
	av, err := c.NetAvailable(t.Context())
	if err != nil || !av.DNS || !av.Redirect || av.TProxy {
		t.Fatal(av, err)
	}
	if _, err := c.NetDefaultSet(t.Context(), "popcan", false); err != nil || n.Default() != "popcan" {
		t.Fatal(err, n.Default())
	}
	if _, err := c.NetDefaultSet(t.Context(), "Bad Route", false); !errors.Is(err, deviceapi.ErrInvalid) {
		t.Fatal(err)
	}
	n.Install(deviceapi.NetUID{UID: 10200, Packages: []string{"com.example.tv"}})
	select {
	case ev := <-c.Events():
		if ev.Name != deviceapi.EventNetUIDs {
			t.Fatal(ev.Name)
		}
		e, err := deviceapi.DecodeNetUIDsEvent(ev.Data)
		if err != nil || len(e.Added) != 1 || e.Added[0].UID != 10200 {
			t.Fatal(e, err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no event")
	}
}

func TestDecodeNetUIDsHostile(t *testing.T) {
	var b strings.Builder
	b.WriteString(`{"uids":[`)
	for i := range 5000 {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(`{"uid":` + strconv.Itoa(10000+i%9999) + `,"packages":["com.example.a` + strconv.Itoa(i) + `"]}`)
	}
	b.WriteString(`,{"uid":0,"packages":["com.example.root"]},{"uid":10500,"packages":["bad name","com.example.a1"]}]}`)
	uids, err := deviceapi.DecodeNetUIDs([]byte(b.String()))
	if err != nil || len(uids) > deviceapi.MaxNetUIDs {
		t.Fatal(len(uids), err)
	}
	seen := map[string]bool{}
	for _, u := range uids {
		if u.UID < 10000 || u.UID > 19999 || len(u.Packages) == 0 {
			t.Fatal(u)
		}
		for _, p := range u.Packages {
			if seen[p] || !deviceapi.ValidPackage(p) {
				t.Fatal("duplicate or invalid package", p)
			}
			seen[p] = true
		}
	}
	if !slices.IsSortedFunc(uids, func(a, b deviceapi.NetUID) int { return a.UID - b.UID }) {
		t.Fatal("not sorted")
	}
	if _, err := deviceapi.DecodeNetUIDs([]byte(`{"uids":7}`)); err == nil {
		t.Fatal("bad shape accepted")
	}
}

func FuzzDecodeNetUIDs(f *testing.F) {
	f.Add([]byte(`{"uids":[{"uid":10100,"packages":["com.example.a","com.example.b"],"sharedUserId":"com.example.shared"}]}`))
	f.Add([]byte(`{"uids":[{"uid":-1,"packages":[""]}]}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		uids, err := deviceapi.DecodeNetUIDs(b)
		if err != nil {
			return
		}
		if len(uids) > deviceapi.MaxNetUIDs {
			t.Fatal("too many")
		}
		for _, u := range uids {
			if len(u.Packages) == 0 || len(u.Packages) > deviceapi.MaxUIDPackages {
				t.Fatal(u)
			}
		}
	})
}

func FuzzDecodeNetUIDsEvent(f *testing.F) {
	f.Add([]byte(`{"added":[{"uid":10100,"packages":["com.example.a"]}],"removed":[10101,10101,5]}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		e, err := deviceapi.DecodeNetUIDsEvent(b)
		if err != nil {
			return
		}
		if len(e.Removed) > deviceapi.MaxNetUIDs || !slices.IsSorted(e.Removed) {
			t.Fatal(e.Removed)
		}
	})
}

func FuzzDecodeNetAvailable(f *testing.F) {
	f.Add([]byte(`{"available":{"redirect":true,"tproxy":false,"ipv6":true,"dns":true},"routes":[]}`))
	f.Fuzz(func(t *testing.T, b []byte) { _, _ = deviceapi.DecodeNetAvailable(b) })
}
