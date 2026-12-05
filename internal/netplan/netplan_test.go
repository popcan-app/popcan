package netplan

import (
	"bytes"
	"errors"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/routing"
	"github.com/popcan-app/popcan/internal/traffic"
)

var noon = time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)

func input() Input {
	return Input{
		Device:     "d1",
		Generation: 3,
		Location:   "Europe/Example",
		Now:        noon,
		Features:   Features{DNSSteering: true, Windows: true},
		DNS:        routing.DNS{Resolver: "cloudflare", Protocol: "doh", Fallback: true, Blocks: routing.DNSBlocks{Ads: true, Adult: true}, Allow: []string{"b.example", "a.example"}},
		Safety:     routing.Safety{KillSwitch: true, VPNDNS: true, Reconnect: 10},
		Rules: routing.Rules{Default: routing.ExitDirect, Rules: []routing.Rule{
			{ID: "bank", Enabled: true, Conditions: []routing.Condition{{Kind: "app", Value: "com.example.bank"}}, Exit: "wg-home"},
			{ID: "ads", Enabled: true, Conditions: []routing.Condition{{Kind: "domain", Value: "*.ads.example"}}, Exit: routing.ExitBlock},
			{ID: "other", Enabled: true, Conditions: []routing.Condition{{Kind: "device", Value: "d2"}}, Exit: "wg-home"},
			{ID: "gone", Enabled: true, Conditions: []routing.Condition{{Kind: "app", Value: "com.example.video"}}, Exit: "removed"},
			{ID: "off", Enabled: false, Conditions: []routing.Condition{{Kind: "app", Value: "com.example.chat"}}, Exit: "wg-home"},
		}},
		Exits:    []Exit{{ID: "wg-home", Enabled: true, DNS: []string{"10.64.0.1", "not-an-ip"}}, {ID: "nl-1", Enabled: false}},
		AppExits: map[string]string{"com.example.shop": "wg-home"},
		Policies: []traffic.AppPolicy{
			{Device: "d1", Package: "com.example.shop", Mode: traffic.Task, Consent: true},
			{Device: "d1", Package: "com.example.chat", Mode: traffic.Always, Consent: false},
			{Device: "d2", Package: "com.example.bank", Mode: traffic.Always, Consent: true},
		},
		Windows: []traffic.Window{
			{Device: "d1", Package: "com.example.shop", Until: noon.Add(5 * time.Minute)},
			{Device: "d1", Package: "com.example.chat", Until: noon.Add(-time.Minute)},
		},
		Pins: []traffic.Pin{{Device: "d1", Package: "com.example.shop", Host: "pay.example"}},
		UIDs: []UID{
			{UID: 10120, Packages: []string{"com.example.video"}},
			{UID: 10100, Packages: []string{"com.example.bank"}},
			{UID: 10110, Packages: []string{"com.example.shop"}},
			{UID: 10130, Packages: []string{"com.example.chat"}},
			{UID: 10140, Packages: []string{"com.example.suite.b", "com.example.suite.a"}},
		},
		CertPEM:    []byte("-----BEGIN CERTIFICATE-----\nx\n-----END CERTIFICATE-----\n"),
		KeyPEM:     []byte("-----BEGIN EC PRIVATE KEY-----\nx\n-----END EC PRIVATE KEY-----\n"),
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
	if !reflect.DeepEqual(p.Routes, []deviceapi.Route{{ID: RouteID, TCP: PortTCP, DNS: PortDNS}}) || p.Routes[0].UDP != 0 {
		t.Fatalf("routes %+v", p.Routes)
	}
	if p.Mitm.TCP != PortMitm || !slices.Equal(p.Mitm.Ports, []int{80, 443}) {
		t.Fatalf("mitm %+v", p.Mitm)
	}
	if p.DNS != (deviceapi.NetDNS{Port: PortDNS}) || !slices.Equal(p.Isolation, []int{PortTCP, PortDNS, PortMitm}) {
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
	if p.DNS.Port != 0 || choice(p, "com.example.shop").Decrypt != nil {
		t.Fatalf("features ignored: %+v", p.DNS)
	}
	if !reflect.DeepEqual(p.Sidecar.DNS.Upstreams, []Upstream{{Protocol: "system"}}) {
		t.Fatalf("%+v", p.Sidecar.DNS.Upstreams)
	}
	in.DNS = routing.DNS{Resolver: "custom", Custom: []string{"192.0.2.53", "https://dns.example/q"}, Protocol: "plain"}
	in.DNS.Devices = map[string]string{"d1": "quad9"}
	if p, _ = Compile(in); p.Sidecar.DNS.Upstreams[0].Addr != "9.9.9.9" {
		t.Fatalf("device resolver ignored: %+v", p.Sidecar.DNS.Upstreams)
	}
	in.DNS.Devices = nil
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
		{Conn{UID: 19999, Addr: ad, Time: noon}, routing.ExitDirect, "", SourceDefault, ""},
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
		"device":       func(s *Sidecar) { s.Device = "../x" },
		"location":     func(s *Sidecar) { s.Location = "../../etc/passwd" },
		"port":         func(s *Sidecar) { s.Listeners.DNS = 70000 },
		"egress host":  func(s *Sidecar) { s.Egress.Addr = "server.example:7320" },
		"egress token": func(s *Sidecar) { s.Egress.Token = "short" },
		"uid low":      func(s *Sidecar) { s.UIDs[0].UID = 1000 },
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
		"blocklist":  func(s *Sidecar) { s.DNS.Blocklists = []BlocklistRef{{ID: "gambling", SHA256: strings.Repeat("a", 64)}} },
		"exit dns":   func(s *Sidecar) { s.DNS.ExitDNS = []ExitDNS{{Exit: "nl-1", Servers: []string{"10.0.0.1"}}} },
		"no ca":      func(s *Sidecar) { s.Mitm.KeyPEM = nil },
		"big ca":     func(s *Sidecar) { s.Mitm.CertPEM = bytes.Repeat([]byte("a"), MaxPEM+1) },
		"never mode": func(s *Sidecar) { s.Mitm.Apps = []Decrypt{{Package: "com.a.b", Mode: traffic.Never}} },
		"pin host":   func(s *Sidecar) { s.Mitm.Pins = []Pin{{Package: "com.a.b", Host: "a/b"}} },
		"many uids":  func(s *Sidecar) { s.UIDs = make([]UID, MaxUIDs+1) },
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
	if got := IsolationPorts(7300); !slices.Equal(got, []int{7300, PortTCP, PortDNS, PortMitm}) {
		t.Fatal(got)
	}
	if got := IsolationPorts(PortDNS); !slices.Equal(got, []int{PortTCP, PortDNS, PortMitm}) {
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
