package deviceapi_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

func TestNetAgainstFake(t *testing.T) {
	st := deviceapitest.Default()
	st.Owner = &deviceapi.NetOwner{UID: 10123, Packages: []string{"com.example.shop"}, Mitm: true, Decrypting: true}
	srv := deviceapitest.New(st)
	c, err := deviceapi.New(t.Context(), srv.Pipe(), deviceapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx := t.Context()
	ns, err := c.NetRoutesSet(ctx, []deviceapi.Route{{ID: "wg0", TCP: 7400}}, &deviceapi.Mitm{TCP: 7401, Ports: []int{443}})
	if err != nil || len(ns.Routes) != 1 || ns.Mitm == nil || ns.Mitm.TCP != 7401 {
		t.Fatal(ns, err)
	}
	on, win := true, "window"
	ns, err = c.NetAppsSet(ctx, []deviceapi.NetAppChoice{{Package: "com.example.notes", Mitm: &on, Decrypt: &win}})
	if err != nil || len(ns.Apps) != 1 || ns.Apps[0].Decrypting {
		t.Fatal(ns, err)
	}
	if err := c.NetMitmWindow(ctx, []string{"com.example.notes"}, 60_000); err != nil {
		t.Fatal(err)
	}
	o, err := c.NetOwner(ctx, netip.MustParseAddrPort("10.0.0.2:40000"), netip.MustParseAddrPort("203.0.113.7:443"))
	if err != nil || o.UID != 10123 || !o.Decrypting {
		t.Fatal(o, err)
	}
	ns, err = c.NetDNSSet(ctx, 7402, true)
	if err != nil || ns.DNS == nil || ns.DNS.Port != 7402 || !ns.DNS.All {
		t.Fatal(ns, err)
	}
	dns := true
	if ns, err = c.NetAppsSet(ctx, []deviceapi.NetAppChoice{{Package: "org.chromium.chrome", DNS: &dns}}); err != nil || !slices.ContainsFunc(ns.Apps, func(a deviceapi.NetApp) bool { return a.Package == "org.chromium.chrome" && a.DNS }) {
		t.Fatal(ns, err)
	}
	if ns, err = c.NetDNSSet(ctx, 0, false); err != nil || ns.DNS != nil {
		t.Fatal(ns, err)
	}
	if _, err := c.NetAppsSet(ctx, make([]deviceapi.NetAppChoice, 501)); !errors.Is(err, deviceapi.ErrInvalid) {
		t.Fatal("more choices than the device takes", err)
	}
	v, err := c.ContactsVisibilitySet(ctx, deviceapi.ContactsVisibility{Package: "com.example.chat", Mode: "some", Groups: []string{"Family"}})
	if err != nil || v.Mode != "some" {
		t.Fatal(v, err)
	}
	if l, err := c.ContactsVisibilityList(ctx); err != nil || !l.Ready || len(l.Apps) != 1 || l.Apps[0].Groups[0] != "Family" {
		t.Fatal(l, err)
	}
	if _, err := c.ContactsVisibilitySet(ctx, deviceapi.ContactsVisibility{Package: "com.example.chat", Mode: "all"}); err != nil {
		t.Fatal(err)
	}
	if l, _ := c.ContactsVisibilityList(ctx); len(l.Apps) != 0 {
		t.Fatal(l)
	}
	cert, err := c.CAAdd(ctx, testCA(t))
	if err != nil || len(cert.SHA256) != 64 {
		t.Fatal(cert, err)
	}
	if l, err := c.CAList(ctx); err != nil || len(l) != 1 || l[0] != cert {
		t.Fatal(l, err)
	}
}

func TestNetAppsSetRemovesStoredChoices(t *testing.T) {
	st := deviceapitest.Default()
	st.Features = append(st.Features, "pendingChoices")
	srv := deviceapitest.New(st)
	deviceapitest.ServeNet(srv, nil, deviceapi.NetAvailable{Redirect: true})
	var sent string
	h := srv.Handler("net.apps.set")
	srv.Handle("net.apps.set", func(c *deviceapitest.Call) (any, error) {
		sent = string(c.Params)
		return h(c)
	})
	c, err := deviceapi.New(t.Context(), srv.Pipe(), deviceapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx := t.Context()
	if _, err := c.NetRoutesSet(ctx, []deviceapi.Route{{ID: "popcan", TCP: 7310}}, &deviceapi.Mitm{TCP: 7312}); err != nil {
		t.Fatal(err)
	}
	route := "popcan"
	ns, err := c.NetAppsSet(ctx, []deviceapi.NetAppChoice{{Package: "com.example.later", Route: &route}})
	if err != nil || ns.NewApps != deviceapi.NewAppsReject || len(ns.Apps) != 1 || ns.Apps[0].UID != 0 {
		t.Fatal(ns, err)
	}
	if _, err := c.NetAppsSet(ctx, []deviceapi.NetAppChoice{{Package: "com.example.later", Remove: true, Route: &route}}); !errors.Is(err, deviceapi.ErrInvalid) {
		t.Fatal("a removal that also sets a field", err)
	}
	ns, err = c.NetAppsSet(ctx, []deviceapi.NetAppChoice{{Package: "com.example.later", Remove: true}})
	if err != nil || ns.NewApps != deviceapi.NewAppsDefault || len(ns.Apps) != 0 {
		t.Fatal(ns, err)
	}
	if want := `{"apps":[{"decrypt":null,"dns":null,"mitm":null,"mitmUntil":null,"package":"com.example.later","route":null}]}`; sent != want {
		t.Fatal(sent)
	}
}

func TestNetValidation(t *testing.T) {
	srv := deviceapitest.New(deviceapitest.Default())
	c, err := deviceapi.New(t.Context(), srv.Pipe(), deviceapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx := t.Context()
	bad := "sometimes"
	for name, err := range map[string]error{
		"mitm port": func() error { _, e := c.NetRoutesSet(ctx, nil, &deviceapi.Mitm{TCP: 0}); return e }(),
		"package": func() error {
			_, e := c.NetAppsSet(ctx, []deviceapi.NetAppChoice{{Package: "not a package"}})
			return e
		}(),
		"decrypt": func() error {
			_, e := c.NetAppsSet(ctx, []deviceapi.NetAppChoice{{Package: "com.a.b", Decrypt: &bad}})
			return e
		}(),
		"route": func() error {
			r := "Popcan!"
			_, e := c.NetAppsSet(ctx, []deviceapi.NetAppChoice{{Package: "com.a.b", Route: &r}})
			return e
		}(),
		"window":   c.NetMitmWindow(ctx, []string{"com.a.b"}, 31*60*1000),
		"empty":    c.NetMitmWindow(ctx, nil, 1000),
		"owner":    func() error { _, e := c.NetOwner(ctx, netip.AddrPort{}, netip.AddrPort{}); return e }(),
		"ca":       func() error { _, e := c.CAAdd(ctx, nil); return e }(),
		"dns port": func() error { _, e := c.NetDNSSet(ctx, 70000, true); return e }(),
		"vis mode": func() error {
			_, e := c.ContactsVisibilitySet(ctx, deviceapi.ContactsVisibility{Package: "com.a.b", Mode: "few"})
			return e
		}(),
		"vis extra": func() error {
			_, e := c.ContactsVisibilitySet(ctx, deviceapi.ContactsVisibility{Package: "com.a.b", Mode: "none", Groups: []string{"x"}})
			return e
		}(),
		"vis label": func() error {
			_, e := c.ContactsVisibilitySet(ctx, deviceapi.ContactsVisibility{Package: "com.a.b", Mode: "some", Groups: []string{""}})
			return e
		}(),
	} {
		if !errors.Is(err, deviceapi.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func testCA(t *testing.T) []byte {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test"}, NotBefore: time.Now(), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}
