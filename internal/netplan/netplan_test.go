package netplan

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net/netip"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/routing"
	"github.com/popcan-app/popcan/internal/traffic"
)

var noon = time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)

var testCA = sync.OnceValues(func() ([]byte, []byte) {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		panic(err)
	}
	tpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Popcan test CA"},
		NotBefore: noon.Add(-time.Hour), NotAfter: noon.Add(time.Hour), IsCA: true, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &k.PublicKey, k)
	if err != nil {
		panic(err)
	}
	kd, err := x509.MarshalECPrivateKey(k)
	if err != nil {
		panic(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kd})
})

func input() Input {
	cert, key := testCA()
	return Input{
		Generation: 3,
		APIPort:    7300,
		Guard:      []netip.Prefix{netip.MustParsePrefix("172.30.0.0/16"), netip.MustParsePrefix("192.0.2.0/24")},
		Location:   "Europe/Berlin",
		Now:        noon,
		Features:   Features{DNSSteering: true, Windows: true, KernelDNS: true},
		DNS:        routing.DNS{Resolver: "cloudflare", Protocol: "doh", Fallback: true, Blocks: routing.DNSBlocks{Ads: true, Adult: true}, Allow: []string{"b.example", "a.example"}},
		Safety:     routing.Safety{KillSwitch: true, VPNDNS: true, Reconnect: 10},
		Rules: routing.Rules{Default: routing.ExitDirect, Rules: []routing.Rule{
			{ID: "bank", Enabled: true, Conditions: []routing.Condition{{Kind: "app", Value: "com.example.bank"}}, Exit: "wg-home"},
			{ID: "ads", Enabled: true, Conditions: []routing.Condition{{Kind: "domain", Value: "*.ads.example"}}, Exit: routing.ExitBlock},
			{ID: "gone", Enabled: true, Conditions: []routing.Condition{{Kind: "app", Value: "com.example.video"}}, Exit: "removed"},
			{ID: "off", Enabled: false, Conditions: []routing.Condition{{Kind: "app", Value: "com.example.chat"}}, Exit: "wg-home"},
		}},
		Exits:    []Exit{{ID: "wg-home", Enabled: true, DNS: []string{"10.64.0.1", "not-an-ip"}}, {ID: "nl-1", Enabled: false}},
		AppExits: map[string]string{"com.example.shop": "wg-home"},
		Policies: []traffic.AppPolicy{
			{Package: "com.example.shop", Mode: traffic.Task, Consent: true},
			{Package: "com.example.chat", Mode: traffic.Always, Consent: false},
		},
		Windows: []traffic.Window{
			{Package: "com.example.shop", Until: noon.Add(5 * time.Minute)},
			{Package: "com.example.chat", Until: noon.Add(-time.Minute)},
		},
		Pins: []traffic.Pin{{Package: "com.example.shop", Host: "pay.example"}},
		UIDs: []UID{
			{UID: 10120, Packages: []string{"com.example.video"}},
			{UID: 10100, Packages: []string{"com.example.bank"}},
			{UID: 10110, Packages: []string{"com.example.shop"}},
			{UID: 10130, Packages: []string{"com.example.chat"}},
			{UID: 10140, Packages: []string{"com.example.suite.b", "com.example.suite.a"}},
		},
		CertPEM:    cert,
		KeyPEM:     key,
		Egress:     Egress{Addr: "172.30.0.2:7320", Token: strings.Repeat("t", 43)},
		Blocklists: map[string]string{"ads": strings.Repeat("A", 64), "malware": strings.Repeat("b", 64)},
	}
}

func choice(p Plan, pkg string) deviceapi.NetAppChoice {
	for _, a := range p.Apps {
		if a.Package == pkg {
			return a
		}
	}
	return deviceapi.NetAppChoice{}
}

func TestCompile(t *testing.T) {
	p, err := Compile(input())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(p.Routes, []deviceapi.Route{{ID: RouteID, TCP: PortTCP, DNS: PortRouteDNS}}) || p.Routes[0].UDP != 0 {
		t.Fatalf("routes %+v", p.Routes)
	}
	if p.DNS == nil || p.Routes[0].DNS == p.DNS.Port || p.Sidecar.Listeners.RouteDNS == p.Sidecar.Listeners.DNS {
		t.Fatalf("routed lookups and steered lookups share a listener: %+v %+v", p.Routes, p.DNS)
	}
	if p.Mitm.TCP != PortMitm || !slices.Equal(p.Mitm.Ports, []int{80, 443}) {
		t.Fatalf("mitm %+v", p.Mitm)
	}
	if *p.DNS != (deviceapi.NetDNS{Port: PortDNS}) || !slices.Equal(p.Isolation, []int{7300, PortTCP, PortDNS, PortMitm, PortRouteDNS}) {
		t.Fatalf("dns %+v isolation %v", p.DNS, p.Isolation)
	}
	if p.Default != RouteID {
		t.Fatalf("default %s: the ads rule can move any app", p.Default)
	}
	for pkg, want := range map[string]string{
		"com.example.bank":    RouteID,
		"com.example.shop":    RouteID,
		"com.example.video":   RouteID,
		"com.example.chat":    RouteID,
		"com.example.suite.a": RouteID,
	} {
		c := choice(p, pkg)
		if c.Route == nil || *c.Route != want {
			t.Errorf("%s route %v", pkg, c.Route)
		}
	}
	shop := choice(p, "com.example.shop")
	if !*shop.Mitm || shop.Decrypt == nil || *shop.Decrypt != "window" {
		t.Fatalf("shop %+v", shop)
	}
	if chat := choice(p, "com.example.chat"); *chat.Mitm {
		t.Fatal("decrypt without consent")
	}
	if suite := choice(p, "com.example.suite.a"); suite.UID != 10140 {
		t.Fatalf("shared uid sent without uid: %+v", suite)
	}
	s := p.Sidecar
	if s.DNS.Upstreams[0] != (Upstream{Protocol: "doh", URL: "https://cloudflare-dns.com/dns-query"}) || len(s.DNS.Fallback) != 2 {
		t.Fatalf("dns %+v", s.DNS)
	}
	if !reflect.DeepEqual(s.DNS.Blocklists, []BlocklistRef{{ID: "ads", SHA256: strings.Repeat("a", 64)}}) {
		t.Fatalf("blocklists %+v", s.DNS.Blocklists)
	}
	if !slices.Equal(s.DNS.Allow, []string{"a.example", "b.example"}) || !reflect.DeepEqual(s.DNS.ExitDNS, []ExitDNS{{Exit: "wg-home", Servers: []string{"10.64.0.1"}}}) {
		t.Fatalf("dns %+v", s.DNS)
	}
	if !slices.Equal(s.Exits, []string{"wg-home"}) || len(s.Mitm.Windows) != 1 || len(p.MitmWindows) != 1 || p.MitmWindows[0].DurationMs != 300000 {
		t.Fatalf("exits %v windows %+v %+v", s.Exits, s.Mitm.Windows, p.MitmWindows)
	}
	if len(s.Mitm.Apps) != 1 || len(s.Mitm.Pins) != 1 || s.UIDs[0].UID != 10100 || s.UIDs[4].Packages[0] != "com.example.suite.a" {
		t.Fatalf("sidecar %+v", s)
	}
}

func TestALANTooWideForThePhoneStaysInTheGuard(t *testing.T) {
	in := input()
	in.LAN = routing.PrivateLAN()
	p, err := Compile(in)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"10.0.0.0/8", "100.64.0.0/10", "172.16.0.0/12", "192.168.0.0/16"}; !slices.Equal(p.LAN, want) {
		t.Errorf("the phone gets %v", p.LAN)
	}
	for _, a := range []string{"10.1.2.3", "192.168.178.20", "fd12:3456::7"} {
		if !p.Sidecar.Guarded(netip.MustParseAddr(a)) {
			t.Errorf("%s is open to an app with a connection", a)
		}
	}
}

func TestCompileKeepsDirectAppsDirect(t *testing.T) {
	in := input()
	in.Rules.Rules = slices.DeleteFunc(slices.Clone(in.Rules.Rules), func(r routing.Rule) bool { return r.ID == "ads" })
	p, err := Compile(in)
	if err != nil {
		t.Fatal(err)
	}
	if p.Default != routing.ExitDirect {
		t.Fatalf("default %s", p.Default)
	}
	for pkg, want := range map[string]string{
		"com.example.bank":    RouteID,
		"com.example.shop":    RouteID,
		"com.example.video":   RouteID,
		"com.example.chat":    routing.ExitDirect,
		"com.example.suite.a": routing.ExitDirect,
	} {
		if c := choice(p, pkg); *c.Route != want {
			t.Errorf("%s route %s, want %s", pkg, *c.Route, want)
		}
	}
	in.Rules.Default = "wg-home"
	in.AppExits["com.example.chat"] = routing.ExitDirect
	p, err = Compile(in)
	if err != nil {
		t.Fatal(err)
	}
	if p.Default != RouteID || *choice(p, "com.example.chat").Route != routing.ExitDirect || *choice(p, "com.example.suite.a").Route != RouteID {
		t.Fatalf("%+v", p.Apps)
	}
}

func TestCompileIsDeterministic(t *testing.T) {
	a, err := Compile(input())
	if err != nil {
		t.Fatal(err)
	}
	in := input()
	slices.Reverse(in.UIDs)
	slices.Reverse(in.Policies)
	slices.Reverse(in.Exits)
	in.AppExits["com.example.chat"] = routing.ExitBlock
	delete(in.AppExits, "com.example.chat")
	b, err := Compile(in)
	if err != nil {
		t.Fatal(err)
	}
	ea, _ := Encode(a.Sidecar)
	eb, _ := Encode(b.Sidecar)
	if !bytes.Equal(ea, eb) || !reflect.DeepEqual(a.Apps, b.Apps) {
		t.Fatal("output depends on input order")
	}
}

func TestCompileFeatures(t *testing.T) {
	in := input()
	in.Features = Features{}
	in.DNS = routing.DNS{Resolver: "default", Protocol: "plain"}
	p, err := Compile(in)
	if err != nil {
		t.Fatal(err)
	}
	if p.DNS != nil || choice(p, "com.example.shop").Decrypt != nil || len(p.MitmWindows) != 0 {
		t.Fatalf("features ignored: %+v", p.DNS)
	}
	in.Features = Features{DNSSteering: true}
	if p, _ = Compile(in); p.DNS != nil {
		t.Fatal("net.dns.set planned on a device without available.dns")
	}
	if !reflect.DeepEqual(p.Sidecar.DNS.Upstreams, []Upstream{{Protocol: "system"}}) {
		t.Fatalf("%+v", p.Sidecar.DNS.Upstreams)
	}
	in.DNS = routing.DNS{Resolver: "custom", Custom: []string{"192.0.2.53", "https://dns.example/q"}, Protocol: "plain"}
	if p, _ = Compile(in); len(p.Sidecar.DNS.Upstreams) != 2 || p.Sidecar.DNS.Upstreams[0].Protocol != "doh" {
		t.Fatalf("custom %+v", p.Sidecar.DNS.Upstreams)
	}
}

func TestDecide(t *testing.T) {
	p, err := Compile(input())
	if err != nil {
		t.Fatal(err)
	}
	ix := NewIndex(&p.Sidecar)
	ad := netip.MustParseAddr("203.0.113.7")
	cases := []struct {
		c      Conn
		exit   string
		rule   string
		source string
		reason string
	}{
		{Conn{UID: 10100, Addr: ad, Host: "bank.example", Time: noon}, "wg-home", "bank", SourceRule, ""},
		{Conn{UID: 10100, Addr: ad, Host: "t.ads.example", Time: noon}, "wg-home", "bank", SourceRule, ""},
		{Conn{UID: 10110, Addr: ad, Host: "t.ads.example", Time: noon}, routing.ExitBlock, "ads", SourceRule, ""},
		{Conn{UID: 10110, Addr: ad, Host: "shop.example", Time: noon}, "wg-home", "", SourceApp, ""},
		{Conn{UID: 10130, Addr: ad, Time: noon}, routing.ExitDirect, "", SourceDefault, ""},
		{Conn{UID: 10120, Addr: ad, Time: noon}, routing.ExitBlock, "gone", SourceRule, ReasonMissing},
		{Conn{UID: 19999, Addr: ad, Time: noon}, routing.ExitBlock, "", SourceUID, ReasonUID},
		{Conn{UID: -1, Addr: ad, Time: noon}, routing.ExitBlock, "", SourceUID, ReasonUID},
		{Conn{UID: 1051, Addr: ad, Time: noon}, routing.ExitBlock, "", SourceUID, ReasonUID},
		{Conn{UID: 20110, Addr: ad, Host: "shop.example", Time: noon}, "wg-home", "", SourceApp, ""},
		{Conn{UID: 20100, Addr: ad, Host: "x.example", Time: noon}, "wg-home", "bank", SourceRule, ""},
		{Conn{UID: -1, Packages: []string{"com.example.bank"}, Addr: ad, Time: noon}, "wg-home", "bank", SourceRule, ""},
	}
	for i, c := range cases {
		d := ix.Decide(c.c)
		if d.Exit != c.exit || d.Rule != c.rule || d.Source != c.source || d.Reason != c.reason {
			t.Errorf("case %d: %+v", i, d)
		}
	}
	p.Sidecar.KillSwitch = false
	if d := NewIndex(&p.Sidecar).Decide(Conn{UID: 10120, Addr: ad, Time: noon}); d.Exit != routing.ExitDirect || d.Wanted != "removed" {
		t.Fatalf("%+v", d)
	}
}

func TestValidateRefusesBadConfigs(t *testing.T) {
	p, err := Compile(input())
	if err != nil {
		t.Fatal(err)
	}
	for name, mut := range map[string]func(s *Sidecar){
		"version":      func(s *Sidecar) { s.Version = 2 },
		"generation":   func(s *Sidecar) { s.Generation = 0 },
		"location":     func(s *Sidecar) { s.Location = "../../etc/passwd" },
		"no such zone": func(s *Sidecar) { s.Location = "Europe/Example" },
		"long zone":    func(s *Sidecar) { s.Location = "Europe/" + strings.Repeat("a", 64) },
		"port":         func(s *Sidecar) { s.Listeners.DNS = 70000 },
		"same dns port": func(s *Sidecar) {
			s.Listeners.RouteDNS = s.Listeners.DNS
		},
		"egress host":     func(s *Sidecar) { s.Egress.Addr = "server.example:7320" },
		"egress loopback": func(s *Sidecar) { s.Egress.Addr = "127.0.0.1:7320" },
		"egress any":      func(s *Sidecar) { s.Egress.Addr = "[::]:7320" },
		"dup package":     func(s *Sidecar) { s.UIDs[1].Packages = slices.Clone(s.UIDs[0].Packages) },
		"dup app exit": func(s *Sidecar) {
			s.Apps = []AppExit{{Package: "com.a.b", Exit: "direct"}, {Package: "com.a.b", Exit: "block"}}
		},
		"dup decrypt": func(s *Sidecar) {
			s.Mitm.Apps = []Decrypt{{Package: "com.a.b", Mode: traffic.Always}, {Package: "com.a.b", Mode: traffic.Task}}
		},
		"dup pin":      func(s *Sidecar) { s.Mitm.Pins = append(s.Mitm.Pins, s.Mitm.Pins...) },
		"guard":        func(s *Sidecar) { s.Guard = []netip.Prefix{netip.MustParsePrefix("10.0.0.1/8")} },
		"many guards":  func(s *Sidecar) { s.Guard = make([]netip.Prefix, MaxGuard+1) },
		"egress token": func(s *Sidecar) { s.Egress.Token = "short" },
		"uid low":      func(s *Sidecar) { s.UIDs[0].UID = 1000 },
		"uid user cap": func(s *Sidecar) { s.UIDs[0].UID = 1000*100000 + 10100 },
		"uid app cap":  func(s *Sidecar) { s.UIDs[0].UID = 10*100000 + 30000 },
		"uid dup":      func(s *Sidecar) { s.UIDs[1].UID = s.UIDs[0].UID },
		"package":      func(s *Sidecar) { s.UIDs[0].Packages = []string{"not a package"} },
		"app exit":     func(s *Sidecar) { s.Apps = []AppExit{{Package: "com.a.b", Exit: "Bad!"}} },
		"exit id":      func(s *Sidecar) { s.Exits = []string{"direct"} },
		"rule":         func(s *Sidecar) { s.Rules.Rules = []routing.Rule{{ID: "x"}} },
		"no upstream":  func(s *Sidecar) { s.DNS.Upstreams = nil },
		"doh userinfo": func(s *Sidecar) { s.DNS.Upstreams = []Upstream{{Protocol: "doh", URL: "https://u@dns.example/q"}} },
		"dot name": func(s *Sidecar) {
			s.DNS.Upstreams = []Upstream{{Protocol: "dot", Addr: "192.0.2.1", ServerName: "a b"}}
		},
		"blocklist": func(s *Sidecar) { s.DNS.Blocklists = []BlocklistRef{{ID: "gambling", SHA256: strings.Repeat("a", 64)}} },
		"exit dns":  func(s *Sidecar) { s.DNS.ExitDNS = []ExitDNS{{Exit: "nl-1", Servers: []string{"10.0.0.1"}}} },
		"no ca":     func(s *Sidecar) { s.Mitm.KeyPEM = nil },
		"fake ca": func(s *Sidecar) {
			s.Mitm.CertPEM = []byte("-----BEGIN CERTIFICATE-----\nx\n-----END CERTIFICATE-----\n")
		},
		"other key": func(s *Sidecar) {
			k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
			d, _ := x509.MarshalECPrivateKey(k)
			s.Mitm.KeyPEM = pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: d})
		},
		"unneeded key": func(s *Sidecar) { s.Mitm.Apps, s.Mitm.Windows = nil, nil },
		"big ca":       func(s *Sidecar) { s.Mitm.CertPEM = bytes.Repeat([]byte("a"), MaxPEM+1) },
		"never mode":   func(s *Sidecar) { s.Mitm.Apps = []Decrypt{{Package: "com.a.b", Mode: traffic.Never}} },
		"pin host":     func(s *Sidecar) { s.Mitm.Pins = []Pin{{Package: "com.a.b", Host: "a/b"}} },
		"many uids":    func(s *Sidecar) { s.UIDs = make([]UID, MaxUIDs+1) },
	} {
		s := p.Sidecar
		s.UIDs = slices.Clone(s.UIDs)
		for i := range s.UIDs {
			s.UIDs[i].Packages = slices.Clone(s.UIDs[i].Packages)
		}
		mut(&s)
		if err := s.Validate(); !errors.Is(err, ErrConfig) {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestDecode(t *testing.T) {
	p, err := Compile(input())
	if err != nil {
		t.Fatal(err)
	}
	b, err := Encode(p.Sidecar)
	if err != nil {
		t.Fatal(err)
	}
	s, err := Decode(b)
	if err != nil || s.Generation != 3 || len(s.UIDs) != 5 {
		t.Fatal(err)
	}
	for _, bad := range [][]byte{nil, []byte("{}"), append(bytes.Clone(b), []byte(" {}")...), bytes.Replace(b, []byte(`"version"`), []byte(`"extra":1,"version"`), 1), bytes.Repeat([]byte(" "), MaxConfig+1)} {
		if _, err := Decode(bad); err == nil {
			t.Errorf("accepted %.40q", bad)
		}
	}
}

func TestIsolationPorts(t *testing.T) {
	if got := IsolationPorts(7300); !slices.Equal(got, []int{7300, PortTCP, PortDNS, PortMitm, PortRouteDNS}) {
		t.Fatal(got)
	}
	if got := IsolationPorts(PortDNS); !slices.Equal(got, []int{PortTCP, PortDNS, PortMitm, PortRouteDNS}) {
		t.Fatal(got)
	}
}

func FuzzDecode(f *testing.F) {
	p, err := Compile(input())
	if err != nil {
		f.Fatal(err)
	}
	b, _ := Encode(p.Sidecar)
	f.Add(b)
	f.Add([]byte(`{"version":1}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		s, err := Decode(b)
		if err != nil {
			return
		}
		if _, err := Encode(s); err != nil {
			t.Fatal(err)
		}
		NewIndex(&s).Decide(Conn{UID: 10000, Host: "a.example"})
	})
}

func steered(t *testing.T, p Plan, pkg string) {
	t.Helper()
	c := choice(p, pkg)
	if c.Route == nil || *c.Route != RouteID {
		t.Errorf("%s not steered: %+v", pkg, c.Route)
	}
	for _, r := range p.Routes {
		if r.UDP != 0 {
			t.Errorf("route %s carries udp", r.ID)
		}
	}
}

func TestCompileSteersEveryAppThatMayLeave(t *testing.T) {
	base := func() Input {
		in := input()
		in.Rules = routing.Rules{Default: routing.ExitDirect, Rules: []routing.Rule{}}
		in.AppExits = map[string]string{}
		in.UIDs = []UID{{UID: 10100, Packages: []string{"com.example.app"}}, {UID: 10200, Packages: []string{"com.example.other"}}}
		return in
	}
	rule := func(cond routing.Condition, exit string) routing.Rule {
		return routing.Rule{ID: "r", Enabled: true, Conditions: []routing.Condition{{Kind: "app", Value: "com.example.app"}, cond}, Exit: exit}
	}
	ad := netip.MustParseAddr("203.0.113.7")
	cases := map[string]struct {
		mut  func(in *Input)
		conn Conn
		exit string
	}{
		"app rule": {func(in *Input) {
			in.Rules.Rules = []routing.Rule{{ID: "r", Enabled: true, Conditions: []routing.Condition{{Kind: "app", Value: "com.example.app"}}, Exit: "wg-home"}}
		}, Conn{Host: "a.example"}, "wg-home"},
		"domain rule only": {func(in *Input) {
			in.Rules.Rules = []routing.Rule{rule(routing.Condition{Kind: "domain", Value: "*.vpn.example"}, "wg-home")}
		}, Conn{Host: "x.vpn.example"}, "wg-home"},
		"net rule only": {func(in *Input) {
			in.Rules.Rules = []routing.Rule{rule(routing.Condition{Kind: "net", Value: "203.0.113.0/24"}, "wg-home")}
		}, Conn{}, "wg-home"},
		"time rule only": {func(in *Input) {
			in.Rules.Rules = []routing.Rule{rule(routing.Condition{Kind: "time", Value: "00:00-23:59"}, routing.ExitBlock)}
		}, Conn{}, routing.ExitBlock},
		"rule to removed": {func(in *Input) {
			in.Rules.Rules = []routing.Rule{{ID: "r", Enabled: true, Conditions: []routing.Condition{{Kind: "app", Value: "com.example.app"}}, Exit: "gone"}}
		}, Conn{}, routing.ExitBlock},
		"own exit removed": {func(in *Input) { in.AppExits["com.example.app"] = "gone" }, Conn{}, routing.ExitBlock},
		"own exit block":   {func(in *Input) { in.AppExits["com.example.app"] = routing.ExitBlock }, Conn{}, routing.ExitBlock},
		"default exit":     {func(in *Input) { in.Rules.Default = "wg-home" }, Conn{}, "wg-home"},
		"default block":    {func(in *Input) { in.Rules.Default = routing.ExitBlock }, Conn{}, routing.ExitBlock},
		"default removed":  {func(in *Input) { in.Rules.Default = "gone" }, Conn{}, routing.ExitBlock},
		"shared uid conflict": {func(in *Input) {
			in.UIDs[0].Packages = []string{"com.example.app", "com.example.app.helper"}
			in.AppExits["com.example.app"] = routing.ExitDirect
			in.AppExits["com.example.app.helper"] = "wg-home"
		}, Conn{}, "wg-home"},
		"shared uid block wins": {func(in *Input) {
			in.UIDs[0].Packages = []string{"com.example.app", "com.example.app.helper"}
			in.AppExits["com.example.app"] = "wg-home"
			in.AppExits["com.example.app.helper"] = routing.ExitBlock
		}, Conn{}, routing.ExitBlock},
	}
	for name, c := range cases {
		in := base()
		c.mut(&in)
		p, err := Compile(in)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		steered(t, p, "com.example.app")
		if in.Rules.Default == routing.ExitDirect && choice(p, "com.example.other").Route != nil && *choice(p, "com.example.other").Route != routing.ExitDirect {
			t.Errorf("%s: unrelated app lost UDP", name)
		}
		if strings.HasPrefix(name, "default") && p.Default != RouteID {
			t.Errorf("%s: default route %s", name, p.Default)
		}
		ix := NewIndex(&p.Sidecar)
		for _, uid := range []int{10100, 20100} {
			conn := c.conn
			conn.UID, conn.Addr, conn.Time = uid, ad, noon
			if d := ix.Decide(conn); d.Exit != c.exit {
				t.Errorf("%s uid %d: %+v, want %s", name, uid, d, c.exit)
			}
		}
	}
}

func TestCompileGuardsAppsNotInstalledYet(t *testing.T) {
	for name, mut := range map[string]func(in *Input){
		"own exit": func(in *Input) { in.AppExits = map[string]string{"com.example.later": "wg-home"} },
		"app rule": func(in *Input) {
			in.AppExits = map[string]string{}
			in.Rules.Rules = []routing.Rule{{ID: "later", Enabled: true, Conditions: []routing.Condition{{Kind: "app", Value: "com.example.later"}}, Exit: "wg-home"}}
		},
	} {
		in := input()
		in.Rules.Rules = []routing.Rule{}
		mut(&in)
		p, err := Compile(in)
		if err != nil {
			t.Fatal(err)
		}
		if p.Default != RouteID {
			t.Errorf("%s: a fresh install would start direct", name)
		}
		if d := NewIndex(&p.Sidecar).Decide(Conn{UID: 10999, Addr: netip.MustParseAddr("203.0.113.7"), Time: noon}); d.Exit != routing.ExitBlock || d.Reason != ReasonUID {
			t.Errorf("%s: unknown uid %+v", name, d)
		}
	}
	in := input()
	in.Rules.Rules, in.AppExits = []routing.Rule{}, map[string]string{"com.example.later": routing.ExitDirect}
	p, err := Compile(in)
	if err != nil {
		t.Fatal(err)
	}
	if p.Default != routing.ExitDirect {
		t.Fatalf("default %s with nothing that can leave", p.Default)
	}
	if d := NewIndex(&p.Sidecar).Decide(Conn{UID: 10999, Time: noon}); d.Exit != routing.ExitDirect {
		t.Fatalf("%+v", d)
	}
}

func TestCompileStoresChoicesOfMissingApps(t *testing.T) {
	in := input()
	in.Rules = routing.Rules{Default: routing.ExitDirect, Rules: []routing.Rule{
		{ID: "late", Enabled: true, Exit: routing.ExitBlock, Conditions: []routing.Condition{{Kind: "app", Value: "com.example.late"}}},
		{ID: "odd", Enabled: true, Exit: routing.ExitBlock, Conditions: []routing.Condition{{Kind: "app", Value: "not a package"}}},
		{ID: "free", Enabled: true, Exit: routing.ExitDirect, Conditions: []routing.Condition{{Kind: "app", Value: "com.example.free"}}},
	}}
	in.AppExits = map[string]string{"com.example.later": "wg-home", "com.example.shop": "wg-home", "com.example.gone": routing.ExitDirect}
	legacy, err := Compile(in)
	if err != nil {
		t.Fatal(err)
	}
	if legacy.Stored || legacy.Pending != nil || legacy.Default != RouteID {
		t.Fatal("a device without pendingChoices changed", legacy.Stored, legacy.Pending, legacy.Default)
	}
	in.Features.PendingChoices = true
	p, err := Compile(in)
	if err != nil {
		t.Fatal(err)
	}
	if !p.Stored || p.Default != routing.ExitDirect {
		t.Fatal("the default still routes every app", p.Stored, p.Default)
	}
	var got []string
	for _, c := range p.Pending {
		if c.UID != 0 || c.Route == nil || *c.Route != RouteID || c.Mitm == nil || *c.Mitm {
			t.Fatalf("%+v", c)
		}
		got = append(got, c.Package)
	}
	if !slices.Equal(got, []string{"com.example.late", "com.example.later"}) {
		t.Fatal(got)
	}
	if !slices.EqualFunc(p.Apps, legacy.Apps, func(a, b deviceapi.NetAppChoice) bool { return a.UID == b.UID && *a.Route == *b.Route }) {
		t.Fatal("installed choices differ")
	}
	in.AppExits["com.1bad"] = routing.ExitBlock
	if p, _ := Compile(in); !p.Stored || p.Default != RouteID || slices.ContainsFunc(p.Pending, func(c deviceapi.NetAppChoice) bool { return c.Package == "com.1bad" }) {
		t.Fatal("a missing app the device cannot store left the default direct", p.Default)
	}
	delete(in.AppExits, "com.1bad")
	in.Rules.Default = "wg-home"
	if p, _ := Compile(in); p.Default != RouteID {
		t.Fatal("apps without a choice may leave and the default is direct")
	}
	in.Rules.Default = routing.ExitDirect
	for i := range deviceapi.MaxNetChoices {
		in.UIDs = append(in.UIDs, UID{UID: 10200 + i, Packages: []string{"com.example.many" + strconv.Itoa(i)}})
	}
	in.UIDs = in.UIDs[:MaxUIDs]
	in.AppExits = map[string]string{}
	for i := range 2 {
		in.AppExits["com.example.missing"+strconv.Itoa(i)] = routing.ExitBlock
	}
	full, err := Compile(in)
	if err != nil {
		t.Fatal(err)
	}
	if full.Stored || full.Pending != nil || full.Default != RouteID {
		t.Fatal("more choices than the device stores", len(full.Apps), len(full.Pending), full.Default)
	}
}

func TestCompileKeepsSharedUIDsDirectWhileAPackageIsMissing(t *testing.T) {
	in := input()
	in.Rules, in.AppExits = routing.Rules{Default: routing.ExitDirect}, map[string]string{"com.example.late": routing.ExitBlock}
	in.UIDs = []UID{{UID: 10110, Packages: []string{"com.example.a", "com.example.b"}}, {UID: 10111, Packages: []string{"com.example.alone"}}}
	routes := func() (string, string, string) {
		p, err := Compile(in)
		if err != nil {
			t.Fatal(err)
		}
		return p.Default, *choice(p, "com.example.a").Route, *choice(p, "com.example.alone").Route
	}
	if d, shared, alone := routes(); d != RouteID || shared != routing.ExitDirect || alone != routing.ExitDirect {
		t.Fatal(d, shared, alone)
	}
	in.AppExits = nil
	rule := routing.Rule{ID: "late", Enabled: false, Exit: routing.ExitBlock, Conditions: []routing.Condition{{Kind: "app", Value: "com.example.late"}}}
	in.Rules.Rules = []routing.Rule{rule}
	if d, shared, alone := routes(); d != routing.ExitDirect || shared != routing.ExitDirect || alone != routing.ExitDirect {
		t.Fatal("disabled rule steers the phone", d, shared, alone)
	}
	in.Rules.Rules[0].Enabled = true
	if d, shared, _ := routes(); d != RouteID || shared != routing.ExitDirect {
		t.Fatal(d, shared)
	}
}

func TestPrintsSurviveTheWireAndFollowThePolicy(t *testing.T) {
	p, err := Compile(input())
	if err != nil {
		t.Fatal(err)
	}
	b, err := Encode(p.Sidecar)
	if err != nil {
		t.Fatal(err)
	}
	back, err := Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	policy, uids := p.Sidecar.Prints()
	if bp, bu := back.Prints(); bp != policy || bu != uids {
		t.Fatal("prints change on the wire")
	}
	moved := p.Sidecar
	moved.Generation, moved.Guard, moved.Egress.Addr = 9, nil, "198.51.100.99:7320"
	if mp, mu := moved.Prints(); mp != policy || mu != uids {
		t.Fatal("prints follow more than the policy")
	}
	moved.KillSwitch = !moved.KillSwitch
	moved.UIDs = moved.UIDs[:0]
	if mp, mu := moved.Prints(); mp == policy || mu == uids {
		t.Fatal("prints miss a policy change")
	}
}

func TestDecideUsesServerZone(t *testing.T) {
	in := input()
	in.AppExits = map[string]string{}
	in.Rules = routing.Rules{Default: routing.ExitDirect, Rules: []routing.Rule{
		{ID: "night", Enabled: true, Conditions: []routing.Condition{{Kind: "time", Value: "00:00-06:00"}}, Exit: routing.ExitBlock},
	}}
	p, err := Compile(in)
	if err != nil {
		t.Fatal(err)
	}
	ix := NewIndex(&p.Sidecar)
	utc := time.Date(2026, 12, 5, 23, 30, 0, 0, time.UTC)
	if d := ix.Decide(Conn{UID: 10100, Time: utc}); d.Exit != routing.ExitBlock {
		t.Fatalf("23:30 UTC is 00:30 in Berlin: %+v", d)
	}
	tokyo := time.FixedZone("x", 9*3600)
	if d := ix.Decide(Conn{UID: 10100, Time: utc.Add(-6 * time.Hour).In(tokyo)}); d.Exit != routing.ExitDirect {
		t.Fatalf("the caller's zone leaked into the decision: %+v", d)
	}
}

func TestGuarded(t *testing.T) {
	p, err := Compile(input())
	if err != nil {
		t.Fatal(err)
	}
	s := &p.Sidecar
	for _, a := range []string{"127.0.0.1", "::1", "169.254.169.254", "fe80::1", "0.0.0.0", "::", "224.0.0.1", "172.30.0.2", "172.30.9.9", "192.0.2.10", "::ffff:127.0.0.1", "::ffff:169.254.169.254", "64:ff9b::ac1e:2", "2002:ac1e:2::1"} {
		if !s.Guarded(netip.MustParseAddr(a)) {
			t.Errorf("%s reachable through the sidecar", a)
		}
	}
	if s.Guarded(netip.Addr{}) != true {
		t.Error("invalid address allowed")
	}
	for _, a := range []string{"203.0.113.7", "2001:db8::1", "64:ff9b::cb00:7107"} {
		if s.Guarded(netip.MustParseAddr(a)) {
			t.Errorf("%s refused", a)
		}
	}
}

func TestAfterRefusal(t *testing.T) {
	p, err := Compile(input())
	if err != nil {
		t.Fatal(err)
	}
	for _, ks := range []bool{true, false} {
		p.Sidecar.KillSwitch = ks
		ix := NewIndex(&p.Sidecar)
		for _, r := range []string{ReasonToken, ReasonDial, ReasonBusy, ReasonBadRequest, "anything"} {
			if got := ix.AfterRefusal(r); got != routing.ExitBlock {
				t.Errorf("kill switch %v, %s fell back to %s", ks, r, got)
			}
		}
		want := routing.ExitBlock
		if !ks {
			want = routing.ExitDirect
		}
		for _, r := range []string{ReasonExit, ReasonDown, ReasonMissing} {
			if got := ix.AfterRefusal(r); got != want {
				t.Errorf("kill switch %v, %s gave %s", ks, r, got)
			}
		}
	}
}

func TestCompileMitmMaterial(t *testing.T) {
	in := input()
	in.Windows = append(in.Windows, traffic.Window{Package: "com.example.shop", Until: noon.Add(3 * time.Hour)})
	p, err := Compile(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.MitmWindows) != 1 || p.MitmWindows[0].DurationMs != MaxWindow.Milliseconds() || !p.Sidecar.Mitm.Windows[0].Until.Equal(noon.Add(MaxWindow)) {
		t.Fatalf("window not clamped: %+v %+v", p.MitmWindows, p.Sidecar.Mitm.Windows)
	}
	in = input()
	in.Policies, in.Windows = nil, nil
	if p, err = Compile(in); err != nil {
		t.Fatal(err)
	}
	if p.Sidecar.Mitm.KeyPEM != nil || p.Sidecar.Mitm.CertPEM != nil || p.CAPEM != nil {
		t.Fatal("CA sent with nothing to decrypt")
	}
	in.CertPEM, in.KeyPEM = nil, nil
	if _, err = Compile(in); err != nil {
		t.Fatalf("a device without a CA cannot be compiled: %v", err)
	}
}

func TestTheBrowserIsReadOnlyByTheOwnersChoice(t *testing.T) {
	in := input()
	in.Capture = true
	in.UIDs = append(in.UIDs, UID{UID: 10150, Packages: []string{traffic.Browser}}, UID{UID: 1010150, Packages: []string{traffic.Browser}})
	read := func(own ...traffic.AppPolicy) (first, second bool) {
		t.Helper()
		pol := traffic.NewPolicies(func() time.Time { return noon }, nil)
		pol.SetDefault(traffic.Always)
		for _, ap := range own {
			if err := pol.Set(ap); err != nil {
				t.Fatal(err)
			}
		}
		in := in
		in.Policies = pol.List()
		p, err := Compile(in)
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range p.Apps {
			if a.Package != traffic.Browser {
				continue
			}
			target := deviceapi.FormatAppTarget(a.Package, a.User)
			if d := pol.Decide(target, "a.example"); d.Decrypt != *a.Mitm {
				t.Errorf("%s with %+v: the server says %+v, the phone %v", target, own, d, *a.Mitm)
			}
			if a.User == 0 {
				first = *a.Mitm
			} else {
				second = *a.Mitm
			}
		}
		return first, second
	}
	always := traffic.AppPolicy{Package: traffic.Browser, Mode: traffic.Always, Consent: true}
	there := always
	there.Package += "@10"
	for name, c := range map[string]struct {
		own           []traffic.AppPolicy
		first, second bool
	}{
		"no choice":         {},
		"always":            {[]traffic.AppPolicy{always}, true, true},
		"in one profile":    {[]traffic.AppPolicy{there}, false, true},
		"never":             {[]traffic.AppPolicy{{Package: traffic.Browser, Mode: traffic.Never}}, false, false},
		"another app alone": {[]traffic.AppPolicy{{Package: "com.example.free", Mode: traffic.Always, Consent: true}}, false, false},
	} {
		if first, second := read(c.own...); first != c.first || second != c.second {
			t.Errorf("%s: %v %v", name, first, second)
		}
	}
}

func TestCompileCaptureByDefault(t *testing.T) {
	in := input()
	in.Policies = append(in.Policies, traffic.AppPolicy{Package: "com.example.video", Mode: traffic.Never})
	in.Capture = true
	p, err := Compile(in)
	if err != nil {
		t.Fatal(err)
	}
	m := p.Sidecar.Mitm
	if m.Default != traffic.Always || !slices.Equal(m.Never, []string{"com.example.chat", "com.example.video", traffic.Browser}) || len(p.CAPEM) == 0 {
		t.Fatalf("default capture: %+v", m)
	}
	for pkg, want := range map[string]string{"com.example.bank": "always", "com.example.suite.a": "always", "com.example.shop": "window", "com.example.video": "", "com.example.chat": ""} {
		c := choice(p, pkg)
		got := ""
		if c.Decrypt != nil {
			got = *c.Decrypt
		}
		if got != want || *c.Mitm != (want != "") {
			t.Fatalf("%s: decrypt %q mitm %v, want %q", pkg, got, *c.Mitm, want)
		}
	}
	raw, err := json.Marshal(p.Sidecar)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Decode(raw); err != nil {
		t.Fatalf("a capture plan must decode: %v", err)
	}
	in.Policies = nil
	in.CertPEM, in.KeyPEM = nil, nil
	if _, err := Compile(in); err == nil {
		t.Fatal("capture without a CA compiled")
	}
	bad := p.Sidecar
	bad.Mitm.Default = traffic.Task
	if bad.Validate() == nil {
		t.Fatal("default other than always")
	}
	bad = p.Sidecar
	bad.Mitm.Default, bad.Mitm.Never = "", []string{"com.example.video"}
	bad.Mitm.CertPEM, bad.Mitm.KeyPEM = nil, nil
	bad.Mitm.Apps, bad.Mitm.Windows = nil, nil
	if bad.Validate() == nil {
		t.Fatal("never list without a default")
	}
}

func TestCaptureLimits(t *testing.T) {
	in := input()
	in.Windows = append(in.Windows, traffic.Window{Package: "com.example.video", Until: in.Now.Add(5 * time.Minute)})
	p, err := Compile(in)
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(p.Sidecar.Mitm.Windows, func(w Window) bool { return w.Package == "com.example.video" }) {
		t.Fatal("a window of an app without a choice opened while the default is not in effect")
	}
	in.Capture = true
	if p, err = Compile(in); err != nil || !slices.ContainsFunc(p.Sidecar.Mitm.Windows, func(w Window) bool { return w.Package == "com.example.video" }) {
		t.Fatal("a window of an app without a choice under the default", err)
	}
	in.Windows = nil
	for i := range MaxAppExits {
		in.Policies = append(in.Policies, traffic.AppPolicy{Package: fmt.Sprintf("com.example.n%d", i), Mode: traffic.Never})
	}
	if p, err = Compile(in); err != nil {
		t.Fatal(err)
	}
	m := p.Sidecar.Mitm
	if m.Default != "" || len(m.Never) != 0 || choice(p, "com.example.video").Decrypt != nil {
		t.Fatalf("over the cap the owner's nevers must not be dropped: default %q, %d nevers", m.Default, len(m.Never))
	}
}

func TestSidecarNeverPrintsSecrets(t *testing.T) {
	p, err := Compile(input())
	if err != nil {
		t.Fatal(err)
	}
	s := p.Sidecar
	for _, out := range []string{fmt.Sprint(s), fmt.Sprintf("%+v", s), fmt.Sprintf("%#v", s), fmt.Sprintf("%v", &s), s.LogValue().String()} {
		if strings.Contains(out, "PRIVATE KEY") || strings.Contains(out, s.Egress.Token) {
			t.Fatalf("secret printed: %.80s", out)
		}
	}
}

func TestMultiProfileUIDsAndTargets(t *testing.T) {
	in := input()
	in.Rules.Rules = []routing.Rule{in.Rules.Rules[0]}
	in.UIDs = append(in.UIDs,
		UID{UID: 1010100, Packages: []string{"com.example.bank"}},
		UID{UID: 1010110, Packages: []string{"com.example.shop"}},
		UID{UID: 1010130, Packages: []string{"com.example.chat"}},
	)
	in.AppExits["com.example.bank@10"] = routing.ExitBlock
	in.AppExits["com.example.chat@10"] = "wg-home"
	in.Policies = append(in.Policies,
		traffic.AppPolicy{Package: "com.example.bank", Mode: traffic.Always, Consent: true},
		traffic.AppPolicy{Package: "com.example.bank@10", Mode: traffic.Never},
		traffic.AppPolicy{Package: "com.example.shop@10", Mode: traffic.Always, Consent: true},
	)
	p, err := Compile(in)
	if err != nil {
		t.Fatal(err)
	}
	byUID := map[int]deviceapi.NetAppChoice{}
	for _, a := range p.Apps {
		byUID[a.UID] = a
	}
	if a := byUID[1010100]; a.Package != "com.example.bank" || *a.Route != RouteID || *a.Mitm {
		t.Fatalf("work bank: %+v", a)
	}
	if a := byUID[10100]; a.Package != "com.example.bank" || *a.Route != RouteID || !*a.Mitm {
		t.Fatalf("personal bank: %+v", a)
	}
	if a := byUID[1010110]; a.Package != "com.example.shop" || *a.Route != RouteID || *a.Decrypt != "always" {
		t.Fatalf("work shop: %+v", a)
	}
	if a := byUID[1010130]; a.Package != "com.example.chat" || *a.Route != RouteID {
		t.Fatalf("work chat: %+v", a)
	}
	if a := byUID[10130]; *a.Route != routing.ExitDirect {
		t.Fatalf("personal chat should stay direct: %+v", a)
	}
	ix := NewIndex(&p.Sidecar)
	ad := netip.MustParseAddr("203.0.113.7")
	if d := ix.Decide(Conn{UID: 1010100, Addr: ad, Time: noon}); d.Exit != "wg-home" || d.Rule != "bank" {
		t.Fatalf("base app rule must match profile uid: %+v", d)
	}
	if d := ix.Decide(Conn{UID: 1020110, Addr: ad, Time: noon}); d.Exit != "wg-home" || d.Source != SourceApp {
		t.Fatalf("work profile sandbox uid fallback to base exit: %+v", d)
	}
	if d := ix.Decide(Conn{UID: 1020130, Addr: ad, Time: noon}); d.Exit != "wg-home" || d.Source != SourceApp {
		t.Fatalf("work profile sandbox uid exact exit: %+v", d)
	}
}

func TestAStrictAppNeverGoesDirect(t *testing.T) {
	in := input()
	in.Safety.KillSwitch = false
	in.AppExits = map[string]string{"com.example.shop": "wg-gone", "com.example.tv": "wg-gone"}
	in.Strict = map[string]bool{"com.example.shop": true}
	p, err := Compile(in)
	if err != nil {
		t.Fatal(err)
	}
	ix := NewIndex(&p.Sidecar)
	for pkg, want := range map[string]string{"com.example.shop": routing.ExitBlock, "com.example.shop@10": routing.ExitBlock, "com.example.tv": routing.ExitDirect} {
		d := ix.Decide(Conn{UID: -1, Packages: []string{pkg}, Addr: netip.MustParseAddr("203.0.113.9"), Host: "x.example"})
		if d.Source != SourceApp || d.Exit != want || ix.Refused(d, ReasonDown) != want {
			t.Errorf("%s: %+v, refused %s", pkg, d, ix.Refused(d, ReasonDown))
		}
	}
}

func TestAStrictAppStaysCutOffUnderARule(t *testing.T) {
	in := input()
	in.Safety.KillSwitch = false
	in.AppExits = map[string]string{"com.example.shop": routing.ExitBlock}
	in.Strict = map[string]bool{"com.example.shop": true}
	in.Rules = routing.Rules{Rules: []routing.Rule{{ID: "r1", Enabled: true, Exit: "wg-gone", Conditions: []routing.Condition{{Kind: "domain", Value: "x.example"}}}}}
	p, err := Compile(in)
	if err != nil {
		t.Fatal(err)
	}
	ix := NewIndex(&p.Sidecar)
	for pkg, want := range map[string]string{"com.example.shop": routing.ExitBlock, "com.example.tv": routing.ExitDirect} {
		d := ix.Decide(Conn{UID: -1, Packages: []string{pkg}, Addr: netip.MustParseAddr("203.0.113.9"), Host: "x.example"})
		if d.Source != SourceRule || d.Exit != want || ix.Refused(d, ReasonDown) != want {
			t.Errorf("%s: %+v, refused %s", pkg, d, ix.Refused(d, ReasonDown))
		}
	}
}
