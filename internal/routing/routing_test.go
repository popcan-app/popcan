package routing

import (
	"errors"
	"net/netip"
	"testing"
	"time"
)

const key = "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="

func conf(extra string) string {
	return `# exported
[Interface]
PrivateKey = ` + key + `
Address = 10.64.0.2/32, fd00::2/128
DNS = 10.64.0.1
MTU = 1420

[Peer]
PublicKey = ` + key + `
Endpoint = vpn.example.net:51820
AllowedIPs = 0.0.0.0/0, ::/0
PersistentKeepalive = 25
` + extra
}

func TestParseWireGuard(t *testing.T) {
	w, err := ParseWireGuard(conf(""))
	if err != nil {
		t.Fatal(err)
	}
	if w.Endpoint != "vpn.example.net:51820" || len(w.Addresses) != 2 || w.MTU != 1420 || w.Keepalive != 25 || len(w.AllowedIPs) != 2 {
		t.Fatalf("%+v", w)
	}
	bad := []string{
		"",
		conf("[Peer]\nPublicKey = " + key + "\n"),
		conf("PresharedKey = short\n"),
		"[Interface]\nPrivateKey = x\n[Peer]\nPublicKey = " + key + "\nEndpoint = a:1\nAllowedIPs = 0.0.0.0/0\n",
		"[Interface]\nPrivateKey = " + key + "\nAddress = 10.0.0.2/32\n[Peer]\nPublicKey = " + key + "\nEndpoint = host:99999\nAllowedIPs = 0.0.0.0/0\n",
		"[Interface]\nPrivateKey = " + key + "\nAddress = nope\n[Peer]\nPublicKey = " + key + "\nEndpoint = host:1\nAllowedIPs = 0.0.0.0/0\n",
		"garbage line",
	}
	for i, b := range bad {
		if _, err := ParseWireGuard(b); !errors.Is(err, ErrConfig) {
			t.Fatalf("bad %d accepted", i)
		}
	}
}

func FuzzParseWireGuard(f *testing.F) {
	f.Add(conf(""))
	f.Add("[Peer]\nEndpoint = [::1]:1\n")
	f.Fuzz(func(t *testing.T, s string) {
		w, err := ParseWireGuard(s)
		if err == nil && (w.PrivateKey == "" || w.Endpoint == "") {
			t.Fatal("accepted without keys")
		}
	})
}

func TestRules(t *testing.T) {
	r := Rules{Default: "wg-1", Rules: []Rule{
		{ID: "bank", Enabled: true, Conditions: []Condition{{Kind: "app", Value: "com.example.bank"}}, Exit: ExitDirect},
		{ID: "lan", Enabled: true, Conditions: []Condition{{Kind: "net", Value: "local"}}, Exit: ExitDirect},
		{ID: "ads", Enabled: true, Conditions: []Condition{{Kind: "app", Value: "com.example.shop"}, {Kind: "domain", Value: "*.ads.example"}}, Exit: ExitBlock},
		{ID: "night", Enabled: true, Conditions: []Condition{{Kind: "time", Value: "22:00-07:00"}}, Exit: "gone"},
		{ID: "off", Enabled: false, Conditions: []Condition{{Kind: "app", Value: "com.example.off"}}, Exit: ExitBlock},
		{ID: "workbank", Enabled: true, Conditions: []Condition{{Kind: "app", Value: "com.example.bank@10"}}, Exit: ExitBlock},
		{ID: "range", Enabled: true, Conditions: []Condition{{Kind: "net", Value: "203.0.113.0/24"}}, Exit: ExitBlock},
	}}
	problems, err := Check(r, map[string]bool{"wg-1": true})
	if err != nil {
		t.Fatal(err)
	}
	if problems["night"] != "exit" || len(problems) != 1 {
		t.Fatalf("%v", problems)
	}
	noon := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		q    Request
		want string
	}{
		{Request{App: "com.example.bank", Host: "x.example.com", Time: noon}, ExitDirect},
		{Request{App: "com.example.bank@10", Host: "x.example.com", Time: noon}, ExitDirect},
		{Request{App: "com.example.shop@10", Host: "t.ads.example", Time: noon}, ExitBlock},
		{Request{App: "x", Host: "192.168.1.5", Time: noon}, ExitDirect},
		{Request{App: "com.example.shop", Host: "t.ads.example", Time: noon}, ExitBlock},
		{Request{App: "com.example.shop", Host: "ads.example", Time: noon}, "wg-1"},
		{Request{App: "x", Host: "a.example.com", Time: noon.Add(11 * time.Hour)}, "gone"},
		{Request{App: "x", Host: "a.example.com", Time: noon.Add(-6 * time.Hour)}, "gone"},
		{Request{App: "com.example.off", Host: "a.example.com", Time: noon}, "wg-1"},
		{Request{Host: "203.0.113.7", Time: noon}, ExitBlock},
		{Request{App: "x", Host: "cdn.example.com", Addr: netip.MustParseAddr("203.0.113.9"), Time: noon}, ExitBlock},
		{Request{App: "x", Host: "cdn.example.com", Addr: netip.MustParseAddr("::ffff:192.168.1.5"), Time: noon}, ExitDirect},
	}
	for i, c := range cases {
		if got := exitOf(r, c.q); got != c.want {
			t.Fatalf("case %d: %s, want %s", i, got, c.want)
		}
	}
	for _, bad := range []Rules{
		{Rules: []Rule{{ID: "a", Conditions: []Condition{{Kind: "geo", Value: "US"}}}}},
		{Rules: []Rule{{ID: "a", Conditions: []Condition{{Kind: "device", Value: "d1"}}}}},
		{Rules: []Rule{{ID: "a", Conditions: []Condition{{Kind: "time", Value: "25:00-01:00"}}}}},
		{Rules: []Rule{{ID: "a", Conditions: []Condition{{Kind: "domain", Value: "a b"}}}}},
		{Rules: []Rule{{ID: "a"}}},
		{Rules: []Rule{{ID: "A!", Conditions: []Condition{{Kind: "app", Value: "x"}}}}},
		{Rules: []Rule{{ID: "a", Conditions: []Condition{{Kind: "app", Value: "x"}}}, {ID: "a", Conditions: []Condition{{Kind: "app", Value: "x"}}}}},
	} {
		if _, err := Check(bad, nil); !errors.Is(err, ErrRule) {
			t.Fatalf("accepted %+v", bad)
		}
	}
	if exitOf(Rules{}, Request{}) != ExitDirect {
		t.Fatal("empty default")
	}
}

func TestDNS(t *testing.T) {
	d := DefaultDNS()
	if err := d.Check(); err != nil {
		t.Fatal(err)
	}
	d.Resolver = "custom"
	if d.Check() == nil {
		t.Fatal("custom without servers")
	}
	d.Custom = []string{"192.0.2.53", "https://dns.example.com/dns-query"}
	d.Allow = []string{" Ads.Example.com "}
	if err := d.Check(); err != nil || d.Allow[0] != "ads.example.com" {
		t.Fatal(err, d.Allow)
	}
	for _, f := range []func(*DNS){
		func(d *DNS) { d.Custom = []string{"http://dns.example.com"} },
		func(d *DNS) { d.Protocol = "quic" },
		func(d *DNS) { d.Resolver = "nope" },
		func(d *DNS) { d.Allow = []string{"a b"} },
	} {
		c := DefaultDNS()
		c.Custom = []string{"192.0.2.53"}
		f(&c)
		if !errors.Is(c.Check(), ErrDNS) {
			t.Fatalf("accepted %+v", c)
		}
	}
}

func TestResolversNeverSendNullLists(t *testing.T) {
	for _, r := range Resolvers {
		if r.Servers == nil || r.Tags == nil {
			t.Errorf("%s: servers and tags must be lists, not null", r.ID)
		}
	}
}

func exitOf(r Rules, q Request) string {
	if i := Match(r, q); i >= 0 {
		return r.Rules[i].Exit
	}
	if r.Default == "" {
		return ExitDirect
	}
	return r.Default
}
