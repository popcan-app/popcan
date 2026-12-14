package deviceapi_test

import (
	"errors"
	"net/netip"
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
	if _, err := c.NetDefaultSet(t.Context(), "popcan", false); deviceapi.Code(err) != "bad_params" {
		t.Fatal("default on a route that does not exist", err)
	}
	if _, err := c.NetRoutesSet(t.Context(), []deviceapi.Route{{ID: "popcan", TCP: 7310}}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := c.NetDefaultSet(t.Context(), "popcan", false); err != nil || n.Default() != "popcan" {
		t.Fatal(err, n.Default())
	}
	if _, err := c.NetDefaultSet(t.Context(), "Bad Route", false); !errors.Is(err, deviceapi.ErrInvalid) {
		t.Fatal(err)
	}
	n.SetSubnets("172.30.0.0/16", "169.254.0.0/16")
	subnets, err := c.NetIsolationSubnets(t.Context())
	if err != nil || len(subnets) != 2 || subnets[1] != netip.MustParsePrefix("172.30.0.0/16") {
		t.Fatal(subnets, err)
	}
	n.Install(deviceapi.NetUID{UID: 10200, Packages: []string{"com.example.tv"}})
	deadline := time.After(5 * time.Second)
	for {
		select {
		case ev := <-c.Events():
			if ev.Name == deviceapi.EventNetChanged {
				continue
			}
			if ev.Name != deviceapi.EventNetUIDs {
				t.Fatal(ev.Name)
			}
			e, err := deviceapi.DecodeNetUIDsEvent(ev.Data)
			if err != nil || len(e.Added) != 1 || e.Added[0].UID != 10200 {
				t.Fatal(e, err)
			}
			return
		case <-deadline:
			t.Fatal("no event")
		}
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
	clone, err := deviceapi.DecodeNetUIDs([]byte(`{"uids":[{"uid":10100,"packages":["com.example.a"]},{"uid":1010100,"packages":["com.example.a"]},{"uid":99910100,"packages":["com.example.a"]},{"uid":100010100,"packages":["com.example.drop"]}]}`))
	if err != nil || len(clone) != 3 || clone[0].UID != 10100 || clone[1].UID != 1010100 || clone[2].UID != 99910100 {
		t.Fatalf("clone uids: %+v %v", clone, err)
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

func TestDecodeIsolationSubnetsHostile(t *testing.T) {
	var b strings.Builder
	b.WriteString(`{"subnets":["10.1.2.3/8","nonsense","` + strings.Repeat("1", 100) + `","fd00::1/64"`)
	for i := range 200 {
		b.WriteString(`,"10.` + strconv.Itoa(i) + `.0.0/16"`)
	}
	b.WriteString(`]}`)
	got, err := deviceapi.DecodeIsolationSubnets([]byte(b.String()))
	if err != nil || len(got) > deviceapi.MaxSubnets || len(got) == 0 {
		t.Fatal(len(got), err)
	}
	for _, p := range got {
		if p != p.Masked() {
			t.Fatal("not masked", p)
		}
	}
	if !slices.Contains(got, netip.MustParsePrefix("10.0.0.0/8")) {
		t.Fatal(got)
	}
	if _, err := deviceapi.DecodeIsolationSubnets([]byte(`{"subnets":7}`)); err == nil {
		t.Fatal("bad shape accepted")
	}
}

func FuzzDecodeIsolationSubnets(f *testing.F) {
	f.Add([]byte(`{"applied":true,"ports":[5555],"subnets":["172.30.0.0/16","169.254.0.0/16","fd00::/64"]}`))
	f.Add([]byte(`{"subnets":["1.2.3.4/33",""]}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		got, err := deviceapi.DecodeIsolationSubnets(b)
		if err != nil {
			return
		}
		if len(got) > deviceapi.MaxSubnets {
			t.Fatal("too many")
		}
		for _, p := range got {
			if !p.IsValid() || p != p.Masked() {
				t.Fatal(p)
			}
		}
	})
}

func TestDecodeIsolationExtra(t *testing.T) {
	st, err := deviceapi.DecodeIsolation([]byte(`{"subnets":["172.30.0.0/16","192.168.1.0/24"],"extraSubnets":["192.168.1.7/24","x",7]}`))
	if err == nil {
		t.Fatal("mixed types accepted", st)
	}
	st, err = deviceapi.DecodeIsolation([]byte(`{"subnets":["172.30.0.0/16","192.168.1.0/24"],"extraSubnets":["192.168.1.7/24","x"]}`))
	if err != nil || !slices.Equal(st.Extra, []netip.Prefix{netip.MustParsePrefix("192.168.1.0/24")}) || len(st.Subnets) != 2 {
		t.Fatal(st, err)
	}
	st, err = deviceapi.DecodeIsolation([]byte(`{"subnets":[]}`))
	if err != nil || st.Extra == nil || len(st.Extra) != 0 {
		t.Fatal(st, err)
	}
}

func FuzzDecodeIsolation(f *testing.F) {
	f.Add([]byte(`{"subnets":["172.30.0.0/16"],"extraSubnets":["192.168.1.0/24","fd00::/64"]}`))
	f.Add([]byte(`{"extraSubnets":null}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		st, err := deviceapi.DecodeIsolation(b)
		if err != nil {
			return
		}
		if len(st.Subnets) > deviceapi.MaxSubnets || len(st.Extra) > deviceapi.MaxSubnets {
			t.Fatal("too many")
		}
		for _, p := range append(st.Subnets, st.Extra...) {
			if !p.IsValid() || p != p.Masked() {
				t.Fatal(p)
			}
		}
	})
}

func FuzzDecodeNetHelper(f *testing.F) {
	f.Add([]byte(`{"connected":true}`))
	f.Add([]byte(`{"connected":"yes"}`))
	f.Fuzz(func(t *testing.T, b []byte) { _, _ = deviceapi.DecodeNetHelper(b) })
}

func TestDecodeNetHelper(t *testing.T) {
	for in, want := range map[string]bool{`{"connected":true}`: true, `{"connected":false}`: false, `{}`: false} {
		if got, err := deviceapi.DecodeNetHelper([]byte(in)); err != nil || got != want {
			t.Fatal(in, got, err)
		}
	}
	if _, err := deviceapi.DecodeNetHelper([]byte(`[`)); err == nil {
		t.Fatal("junk accepted")
	}
}
