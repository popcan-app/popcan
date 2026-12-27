package netdata

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/routing"
	"github.com/popcan-app/popcan/internal/traffic"
)

func TestDirectAppGoesDirect(t *testing.T) {
	w := newWorld(t, testConfig())
	got, f := w.tcp(uidFree, "198.51.100.7:443", []byte("hello\n"))
	if string(got) != "echo hello\n" || f.Exit != routing.ExitDirect || f.Package != "com.example.free" || f.UID != uidFree {
		t.Fatalf("%q %+v", got, f)
	}
	if d := w.dialed(); !slices.Equal(d, []string{"tcp 198.51.100.7:443"}) {
		t.Fatal(d)
	}
	if f.ReqSize != 6 || f.RespSize != 11 {
		t.Fatal(f.ReqSize, f.RespSize)
	}
}

func TestGuardRefusesProtectedDestinations(t *testing.T) {
	w := newWorld(t, testConfig())
	for _, dst := range []string{
		"127.0.0.1:7300", "[::1]:7300", "169.254.169.254:80", egressAddr, "172.30.1.5:443", "172.17.0.2:5555",
		"[::ffff:127.0.0.1]:7300", "[fe80::1]:80", "0.0.0.0:80", "224.0.0.1:80",
	} {
		for _, uid := range []int{uidFree, uidBank} {
			got, f := w.tcp(uid, dst, []byte("GET / HTTP/1.1\r\nHost: free.example\r\n\r\n"))
			if len(got) != 0 || f.Exit != routing.ExitBlock || f.Reason != ReasonSelf {
				t.Fatalf("%s uid %d: %q %+v", dst, uid, got, f)
			}
		}
	}
	if d := w.dialed(); len(d) != 0 {
		t.Fatalf("dialled %v", d)
	}
}

func TestUnknownUIDBlockedWhilePolicyExists(t *testing.T) {
	w := newWorld(t, testConfig())
	for _, uid := range []int{-1, 10999, 20999, 1000} {
		got, f := w.tcp(uid, "198.51.100.7:443", []byte("x\n"))
		if len(got) != 0 || f.Exit != routing.ExitBlock || f.Reason != netplan.ReasonUID {
			t.Fatalf("uid %d: %+v", uid, f)
		}
	}
	if d := w.dialed(); len(d) != 0 {
		t.Fatal(d)
	}
	cfg := testConfig()
	cfg.Apps = nil
	cfg.Rules.Rules = cfg.Rules.Rules[1:]
	w2 := newWorld(t, cfg)
	if _, f := w2.tcp(-1, "198.51.100.7:443", []byte("x\n")); f.Exit != routing.ExitDirect {
		t.Fatalf("no app policy: %+v", f)
	}
	w2.p.flushMisses()
	if !w2.has(func(e traffic.Event) bool { return e.Miss != nil && e.Miss.Kind == "owner" }) {
		t.Fatal("owner miss not reported")
	}
}

func TestExitThroughEgress(t *testing.T) {
	w := newWorld(t, testConfig())
	got, f := w.tcp(uidBank, "[2001:db8::7]:443", []byte("hello\n"))
	if string(got) != "echo hello\n" || f.Exit != "wg-home" || f.Rule != "bank" {
		t.Fatalf("%q %+v", got, f)
	}
	c := w.connects()
	if len(c) != 1 || c[0].target != "[2001:db8::7]:443" || c[0].exit != "wg-home" || c[0].auth != "Bearer "+token {
		t.Fatalf("%+v", c)
	}
	if d := w.dialed(); !slices.Equal(d, []string{"tcp " + egressAddr}) {
		t.Fatal(d)
	}
}

func TestKillSwitch(t *testing.T) {
	cases := []struct {
		kill   bool
		status int
		reason string
		exit   string
	}{
		{true, http.StatusServiceUnavailable, netplan.ReasonDown, routing.ExitBlock},
		{true, http.StatusForbidden, netplan.ReasonExit, routing.ExitBlock},
		{false, http.StatusServiceUnavailable, netplan.ReasonDown, routing.ExitDirect},
		{false, http.StatusForbidden, netplan.ReasonExit, routing.ExitDirect},
		{false, http.StatusForbidden, netplan.ReasonToken, routing.ExitBlock},
		{false, http.StatusBadGateway, netplan.ReasonDial, routing.ExitBlock},
		{false, http.StatusServiceUnavailable, netplan.ReasonBusy, routing.ExitBlock},
		{false, http.StatusBadRequest, "something-else", routing.ExitBlock},
	}
	for _, c := range cases {
		cfg := testConfig()
		cfg.KillSwitch = c.kill
		w := newWorld(t, cfg)
		w.reply = egressReply{status: c.status, reason: c.reason}
		got, f := w.tcp(uidBank, "198.51.100.7:443", []byte("hello\n"))
		if f.Exit != c.exit {
			t.Fatalf("%+v: %+v", c, f)
		}
		direct := slices.Contains(w.dialed(), "tcp 198.51.100.7:443")
		if direct != (c.exit == routing.ExitDirect) || (c.exit == routing.ExitBlock) != (len(got) == 0) {
			t.Fatalf("%+v: direct %v got %q", c, direct, got)
		}
		q := query(t, "bank.example", traffic.DNSTypeA)
		w.as(uidBank, "")
		h, _ := parseReply(t, w.p.answer(t.Context(), dnsRoute, q, netip.AddrPort{}, netip.AddrPort{}, false))
		want := dnsmessage.RCodeSuccess
		if c.exit == routing.ExitBlock {
			want = dnsmessage.RCodeRefused
		}
		if h.RCode != want {
			t.Fatalf("%+v: dns %v", c, h.RCode)
		}
	}
}

func TestEgressUnreachableNeverFallsBack(t *testing.T) {
	cfg := testConfig()
	cfg.KillSwitch = false
	cfg.Egress.Addr = "192.0.2.99:7320"
	w := newWorld(t, cfg)
	if _, f := w.tcp(uidBank, "198.51.100.7:443", []byte("x\n")); f.Exit != routing.ExitBlock || f.Reason != reasonEgress {
		t.Fatalf("%+v", f)
	}
}

func clientHello(t *testing.T, sni string) []byte {
	t.Helper()
	a, b := net.Pipe()
	go func() {
		c := tls.Client(a, &tls.Config{ServerName: sni, MinVersion: tls.VersionTLS12})
		_ = c.HandshakeContext(context.Background())
		_ = a.Close()
	}()
	buf := make([]byte, 16<<10)
	_ = b.SetReadDeadline(time.Now().Add(5 * time.Second))
	n, err := b.Read(buf)
	_ = b.Close()
	if err != nil {
		t.Fatal(err)
	}
	return buf[:n]
}

func TestDomainRulesFromSNIHostAndLookups(t *testing.T) {
	w := newWorld(t, testConfig())
	got, f := w.tcp(uidFree, "198.51.100.40:443", clientHello(t, "tracker.ads.example"))
	if len(got) != 0 || f.Exit != routing.ExitBlock || f.Host != "tracker.ads.example" || f.Rule != "ads" {
		t.Fatalf("sni: %+v", f)
	}
	_, f = w.tcp(uidFree, "198.51.100.40:80", []byte("GET / HTTP/1.1\r\nHost: Tracker.Ads.Example\r\n\r\n"))
	if f.Exit != routing.ExitBlock || f.Rule != "ads" {
		t.Fatalf("host: %+v", f)
	}
	_, f = w.tcp(uidFree, "198.51.100.40:443", []byte("\x00\x01binary\n"))
	if f.Exit != routing.ExitDirect || f.Host != "" {
		t.Fatalf("no name yet: %+v", f)
	}
	w.as(uidFree, "")
	h, addrs := parseReply(t, w.p.answer(t.Context(), dnsRoute, query(t, "tracker.ads.example", traffic.DNSTypeA), netip.AddrPort{}, netip.AddrPort{}, false))
	if h.RCode != dnsmessage.RCodeRefused || len(addrs) != 0 {
		t.Fatalf("route dns for a blocked domain: %v", h.RCode)
	}
	w.p.names.put(nameKey{uidFree, netip.MustParseAddr("198.51.100.40")}, "tracker.ads.example", noon.Add(time.Minute))
	_, f = w.tcp(uidFree, "198.51.100.40:443", []byte("\x00\x01binary\n"))
	if f.Exit != routing.ExitBlock || f.Host != "tracker.ads.example" {
		t.Fatalf("cached name: %+v", f)
	}
	_, f = w.tcp(uidShop, "198.51.100.40:443", []byte("\x00\x01binary\n"))
	if f.Exit != routing.ExitDirect {
		t.Fatalf("another uid must not see the name: %+v", f)
	}
}

func TestRouteDNS(t *testing.T) {
	w := newWorld(t, testConfig())
	ask := func(uid int, name string, qtype uint16) (dnsmessage.Header, []netip.Addr) {
		w.as(uid, "")
		return parseReply(t, w.p.answer(t.Context(), dnsRoute, query(t, name, qtype), netip.AddrPort{}, netip.AddrPort{}, false))
	}
	if h, _ := ask(uidBlocked, "free.example", traffic.DNSTypeA); h.RCode != dnsmessage.RCodeRefused {
		t.Fatal("blocked app resolved", h.RCode)
	}
	if h, _ := ask(-1, "free.example", traffic.DNSTypeA); h.RCode != dnsmessage.RCodeRefused {
		t.Fatal("unknown uid resolved", h.RCode)
	}
	if d := w.dialed(); len(d) != 0 {
		t.Fatal(d)
	}
	h, addrs := ask(uidBank, "bank.example", traffic.DNSTypeA)
	if h.RCode != dnsmessage.RCodeSuccess || h.ID != 0x4242 || len(addrs) != 1 {
		t.Fatal(h, addrs)
	}
	if c := w.connects(); len(c) != 1 || c[0].target != exitDNSSrv || c[0].exit != "wg-home" {
		t.Fatalf("exit dns not over egress: %+v", c)
	}
	if d := w.dialed(); slices.Contains(d, "udp "+resolver) {
		t.Fatal("exit lookup used the direct resolver")
	}
	if n, ok := w.p.names.get(nameKey{uidBank, addrs[0]}, noon); !ok || n != "bank.example" {
		t.Fatal("name not cached", n)
	}
	if h, addrs := ask(uidBank, "bank.example", traffic.DNSTypeAAAA); h.RCode != dnsmessage.RCodeSuccess || len(addrs) != 0 || len(w.connects()) != 0 {
		t.Fatal("AAAA through an exit", h.RCode)
	}
	if h, addrs := ask(uidFree, "free.example", traffic.DNSTypeA); h.RCode != dnsmessage.RCodeSuccess || len(addrs) != 1 {
		t.Fatal("direct lookup", h.RCode)
	}
	if d := w.dialed(); !slices.Equal(d, []string{"udp " + resolver}) {
		t.Fatal(d)
	}
	ev := w.dnsEvents()
	if len(ev) != 5 || ev[0].Exit != routing.ExitBlock || ev[0].Package != "com.example.blocked" || ev[1].UID != -1 || ev[2].Exit != "wg-home" {
		t.Fatalf("%+v", ev)
	}

	cfg := testConfig()
	cfg.DNS.VPNDNS = false
	w2 := newWorld(t, cfg)
	w2.as(uidBank, "")
	if h, addrs := parseReply(t, w2.p.answer(t.Context(), dnsRoute, query(t, "bank.example", traffic.DNSTypeA), netip.AddrPort{}, netip.AddrPort{}, false)); h.RCode != dnsmessage.RCodeSuccess || len(addrs) != 1 {
		t.Fatal(h.RCode)
	}
	if c := w2.connects(); len(c) != 1 || c[0].target != resolver || c[0].exit != "wg-home" {
		t.Fatalf("vpnDns off must reach the owner's resolver through the exit: %+v", c)
	}
	if d := w2.dialed(); !slices.Equal(d, []string{"tcp " + egressAddr}) {
		t.Fatal("exit lookup left directly", d)
	}
}

func TestRouteDNSNeverLeaksAroundExit(t *testing.T) {
	cases := map[string]func(*netplan.Sidecar){
		"vpnDns off":       func(c *netplan.Sidecar) { c.DNS.VPNDNS = false },
		"exit without dns": func(c *netplan.Sidecar) { c.DNS.ExitDNS = []netplan.ExitDNS{} },
		"dot upstream only": func(c *netplan.Sidecar) {
			c.DNS.VPNDNS = false
			c.DNS.Upstreams = []netplan.Upstream{{Protocol: "dot", Addr: "192.0.2.53", ServerName: "dns.example"}}
		},
	}
	for name, mod := range cases {
		for _, reason := range []string{netplan.ReasonDown, netplan.ReasonExit, netplan.ReasonToken} {
			cfg := testConfig()
			mod(&cfg)
			w := newWorld(t, cfg)
			w.reply = egressReply{status: http.StatusServiceUnavailable, reason: reason}
			w.as(uidBank, "")
			h, addrs := parseReply(t, w.p.answer(t.Context(), dnsRoute, query(t, "bank.example", traffic.DNSTypeA), netip.AddrPort{}, netip.AddrPort{}, false))
			if h.RCode != dnsmessage.RCodeRefused || len(addrs) != 0 {
				t.Fatalf("%s %s: kill switch on answered %v", name, reason, h.RCode)
			}
			if d := w.dialed(); slices.ContainsFunc(d, func(s string) bool { return s != "tcp "+egressAddr }) {
				t.Fatalf("%s %s: dialled around the exit: %v", name, reason, d)
			}
		}
	}

	for name, ups := range map[string][]netplan.Upstream{
		"system only": {{Protocol: "system"}},
		"doh only":    {{Protocol: "doh", URL: "https://dns.example/dns-query"}},
	} {
		cfg := testConfig()
		cfg.DNS.VPNDNS = false
		cfg.DNS.Upstreams = ups
		w := newWorld(t, cfg)
		w.as(uidBank, "")
		h, _ := parseReply(t, w.p.answer(t.Context(), dnsRoute, query(t, "bank.example", traffic.DNSTypeA), netip.AddrPort{}, netip.AddrPort{}, false))
		if h.RCode != dnsmessage.RCodeServerFailure {
			t.Fatalf("%s: %v", name, h.RCode)
		}
		if d := w.dialed(); len(d) != 0 {
			t.Fatalf("%s: dialled %v", name, d)
		}
	}

	cfg := testConfig()
	cfg.DNS.VPNDNS = false
	cfg.KillSwitch = false
	w := newWorld(t, cfg)
	w.reply = egressReply{status: http.StatusServiceUnavailable, reason: netplan.ReasonDown}
	w.as(uidBank, "")
	if h, _ := parseReply(t, w.p.answer(t.Context(), dnsRoute, query(t, "bank.example", traffic.DNSTypeA), netip.AddrPort{}, netip.AddrPort{}, false)); h.RCode != dnsmessage.RCodeSuccess {
		t.Fatal("kill switch off, exit down:", h.RCode)
	}
	if d := w.dialed(); !slices.Equal(d, []string{"tcp " + egressAddr, "udp " + resolver}) {
		t.Fatal(d)
	}
}

func (w *world) lookup(kind dnsKind, tcp bool, uid int, name string) (dnsmessage.RCode, []netip.Addr) {
	w.t.Helper()
	w.as(uid, "")
	h, addrs := parseReply(w.t, w.p.answer(w.t.Context(), kind, query(w.t, name, traffic.DNSTypeA), netip.AddrPort{}, netip.AddrPort{}, tcp))
	return h.RCode, addrs
}

func eachListener(t *testing.T, fn func(t *testing.T, kind dnsKind, tcp bool)) {
	for kind, name := range map[dnsKind]string{dnsSteer: "dns", dnsRoute: "dns-route"} {
		for tcp, proto := range map[bool]string{false: "udp", true: "tcp"} {
			t.Run(name+" "+proto, func(t *testing.T) { fn(t, kind, tcp) })
		}
	}
}

func lookupConfig() netplan.Sidecar {
	cfg := testConfig()
	cfg.UIDs = append(cfg.UIDs, netplan.UID{UID: 1000000 + uidFree, Packages: []string{"com.example.free"}}, netplan.UID{UID: 1000000 + uidBank, Packages: []string{"com.example.bank"}})
	cfg.Apps = append(cfg.Apps, netplan.AppExit{Package: "com.example.free@10", Exit: "wg-home"}, netplan.AppExit{Package: "com.example.bank@10", Exit: routing.ExitDirect})
	return cfg
}

func TestLookupsFollowTheAppAtEveryListener(t *testing.T) {
	direct, exit := []string{"udp " + resolver}, []string{"tcp " + egressAddr}
	body := []byte("tracker.example\n")
	for _, c := range []struct {
		name  string
		uid   int
		host  string
		rcode dnsmessage.RCode
		exit  string
		pkg   string
		list  string
		dials []string
	}{
		{"direct app", uidFree, "free.example", dnsmessage.RCodeSuccess, routing.ExitDirect, "com.example.free", "", direct},
		{"domain rule", uidFree, "tracker.ads.example", dnsmessage.RCodeRefused, routing.ExitBlock, "com.example.free", "", nil},
		{"app of an exit", uidBank, "bank.example", dnsmessage.RCodeSuccess, "wg-home", "com.example.bank", "", exit},
		{"its sandbox", uidBank + 10000, "bank.example", dnsmessage.RCodeSuccess, "wg-home", "com.example.bank", "", exit},
		{"blocked app", uidBlocked, "free.example", dnsmessage.RCodeRefused, routing.ExitBlock, "com.example.blocked", "", nil},
		{"profile's own exit", 1000000 + uidFree, "free.example", dnsmessage.RCodeSuccess, "wg-home", "com.example.free", "", exit},
		{"rule in a profile", 1000000 + uidBank, "bank.example", dnsmessage.RCodeSuccess, "wg-home", "com.example.bank", "", exit},
		{"uid without a package", 10999, "free.example", dnsmessage.RCodeRefused, routing.ExitBlock, "", "", nil},
		{"no owner", -1, "free.example", dnsmessage.RCodeRefused, routing.ExitBlock, "", "", nil},
		{"listed, direct app", uidFree, "tracker.example", dnsmessage.RCodeNameError, routing.ExitDirect, "com.example.free", "ads", nil},
		{"listed, app of an exit", uidBank, "tracker.example", dnsmessage.RCodeNameError, routing.ExitDirect, "com.example.bank", "ads", nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			eachListener(t, func(t *testing.T, kind dnsKind, tcp bool) {
				cfg := lookupConfig()
				ref := netplan.BlocklistRef{ID: "ads", SHA256: sha(body)}
				cfg.DNS.Blocklists = []netplan.BlocklistRef{ref}
				w := newWorld(t, cfg)
				if err := w.p.PutBlocklist(ref, body); err != nil {
					t.Fatal(err)
				}
				if rcode, addrs := w.lookup(kind, tcp, c.uid, c.host); rcode != c.rcode || (len(addrs) == 1) != (rcode == dnsmessage.RCodeSuccess) {
					t.Fatal(rcode, addrs)
				}
				if d := w.dialed(); !slices.Equal(d, c.dials) {
					t.Fatalf("dialled %v, want %v", d, c.dials)
				}
				ev := w.dnsEvents()
				if len(ev) != 1 || ev[0].UID != c.uid || ev[0].Exit != c.exit || ev[0].Package != c.pkg || ev[0].Blocked != c.list || ev[0].Rcode != int(c.rcode) || ev[0].Name != c.host {
					t.Fatalf("%+v", ev)
				}
			})
		})
	}
}

func TestLookupsWhileTheExitIsAway(t *testing.T) {
	for _, c := range []struct {
		name         string
		kill, strict bool
		refused      bool
	}{
		{"kill switch", true, false, true},
		{"strict app", false, true, true},
		{"kill switch off", false, false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			eachListener(t, func(t *testing.T, kind dnsKind, tcp bool) {
				cfg := testConfig()
				cfg.KillSwitch = c.kill
				cfg.Apps = append(cfg.Apps, netplan.AppExit{Package: "com.example.bank", Exit: "wg-home", Strict: c.strict})
				w := newWorld(t, cfg)
				w.reply = egressReply{status: http.StatusServiceUnavailable, reason: netplan.ReasonDown}
				rcode, _ := w.lookup(kind, tcp, uidBank, "bank.example")
				ev := w.dnsEvents()
				if len(ev) != 1 {
					t.Fatalf("%+v", ev)
				}
				if left := slices.Contains(w.dialed(), "udp "+resolver); left == c.refused || (rcode == dnsmessage.RCodeRefused) != c.refused || (ev[0].Exit == routing.ExitBlock) != c.refused {
					t.Fatal(rcode, left, ev[0].Exit)
				}
			})
		})
	}
}

func TestALookupFollowsTheDecisionOfItsMoment(t *testing.T) {
	eachListener(t, func(t *testing.T, kind dnsKind, tcp bool) {
		w := newWorld(t, testConfig())
		set := func(gen uint64, exit string) {
			cfg := testConfig()
			cfg.Generation, cfg.Listeners = gen, w.p.State().Listeners
			if exit != "" {
				cfg.Apps = append(cfg.Apps, netplan.AppExit{Package: "com.example.free", Exit: exit})
			}
			if _, err := w.p.Apply(cfg); err != nil {
				t.Fatal(err)
			}
		}
		for i, step := range []struct {
			exit  string
			dials []string
		}{{"", []string{"udp " + resolver}}, {"wg-home", []string{"tcp " + egressAddr}}, {routing.ExitBlock, nil}, {"", []string{"udp " + resolver}}} {
			set(uint64(i)+2, step.exit) //nolint:gosec // a small index
			_, _ = w.lookup(kind, tcp, uidFree, "free.example")
			if d := w.dialed(); !slices.Equal(d, step.dials) {
				t.Fatalf("step %d: dialled %v, want %v", i, d, step.dials)
			}
		}
	})
}

func TestEveryLookupOfAConnectionIsDecided(t *testing.T) {
	w := newWorld(t, testConfig())
	ports := w.p.State().Listeners
	for name, port := range map[string]int{"dns": ports.DNS, "dns-route": ports.RouteDNS} {
		c := w.raw(port)
		for i, step := range []struct {
			uid   int
			dials []string
		}{{uidFree, []string{"udp " + resolver}}, {uidBank, []string{"tcp " + egressAddr}}, {uidBlocked, nil}} {
			w.as(step.uid, "")
			if _, err := c.Write(frame(query(t, "free.example", traffic.DNSTypeA))); err != nil {
				t.Fatal(err)
			}
			hdr := make([]byte, 2)
			if _, err := io.ReadFull(c, hdr); err != nil {
				t.Fatal(err)
			}
			if _, err := io.CopyN(io.Discard, c, int64(binary.BigEndian.Uint16(hdr))); err != nil {
				t.Fatal(err)
			}
			if d := w.dialed(); !slices.Equal(d, step.dials) {
				t.Fatalf("%s step %d: dialled %v, want %v", name, i, d, step.dials)
			}
		}
	}
}

func TestSystemLookupsUseTheOwnersResolver(t *testing.T) {
	for _, uid := range []int{0, 1000, 1051, 1001000} {
		for _, tcp := range []bool{false, true} {
			cfg := testConfig()
			cfg.Rules.Default = "wg-home"
			w := newWorld(t, cfg)
			if rcode, addrs := w.lookup(dnsSteer, tcp, uid, "free.example"); rcode != dnsmessage.RCodeSuccess || len(addrs) != 1 {
				t.Fatal(uid, rcode)
			}
			if d := w.dialed(); !slices.Equal(d, []string{"udp " + resolver}) {
				t.Fatal(uid, d)
			}
			if rcode, _ := w.lookup(dnsRoute, tcp, uid, "free.example"); rcode != dnsmessage.RCodeRefused || len(w.dialed()) != 0 {
				t.Fatal(uid, rcode)
			}
		}
	}
}

func TestLookupsWithoutAnOwnerAndNoAppRules(t *testing.T) {
	eachListener(t, func(t *testing.T, kind dnsKind, tcp bool) {
		cfg := testConfig()
		cfg.Apps, cfg.Rules.Rules = nil, nil
		w := newWorld(t, cfg)
		if rcode, _ := w.lookup(kind, tcp, -1, "free.example"); rcode != dnsmessage.RCodeSuccess {
			t.Fatal(rcode)
		}
		cfg.Generation, cfg.Listeners, cfg.Rules.Default = 2, w.p.State().Listeners, "wg-home"
		if _, err := w.p.Apply(cfg); err != nil {
			t.Fatal(err)
		}
		_ = w.dialed()
		if rcode, _ := w.lookup(kind, tcp, -1, "free.example"); rcode != dnsmessage.RCodeSuccess {
			t.Fatal(rcode)
		}
		if d := w.dialed(); !slices.Equal(d, []string{"tcp " + egressAddr}) {
			t.Fatal(d)
		}
		w.p.flushMisses()
		if !w.has(func(e traffic.Event) bool { return e.Miss != nil && e.Miss.Kind == "owner" }) {
			t.Fatal("owner miss not reported")
		}
	})
}

func TestNamesOfEveryListenerServeDomainRules(t *testing.T) {
	eachListener(t, func(t *testing.T, kind dnsKind, tcp bool) {
		w := newWorld(t, testConfig())
		_, addrs := w.lookup(kind, tcp, uidFree, "free.example")
		if len(addrs) != 1 {
			t.Fatal(addrs)
		}
		if _, f := w.tcp(uidFree, netip.AddrPortFrom(addrs[0], 443).String(), []byte("\x00\x01binary\n")); f.Host != "free.example" {
			t.Fatalf("%+v", f)
		}
	})
}

func TestConnectionsFollowTheAppAtEveryListener(t *testing.T) {
	w := newWorld(t, lookupConfig())
	const dst = "198.51.100.7:80"
	ports := w.p.State().Listeners
	for name, port := range map[string]int{"tcp": ports.TCP, "mitm": ports.Mitm} {
		for _, c := range []struct {
			uid  int
			exit string
		}{
			{uidFree, routing.ExitDirect},
			{uidBank, "wg-home"},
			{uidBlocked, routing.ExitBlock},
			{1000000 + uidFree, "wg-home"},
			{10999, routing.ExitBlock},
			{-1, routing.ExitBlock},
		} {
			before := len(w.flows())
			_ = w.dialed()
			w.as(c.uid, dst)
			conn := w.raw(port)
			_, _ = conn.Write([]byte("GET / HTTP/1.1\r\nHost: free.example\r\nConnection: close\r\n\r\n"))
			_, _ = conn.Read(make([]byte, 64))
			_ = conn.Close()
			eventually(t, "a flow", func() bool { return len(w.flows()) > before })
			f := w.flows()[before]
			want := map[string][]string{routing.ExitDirect: {"tcp " + dst}, "wg-home": {"tcp " + egressAddr}}[c.exit]
			if d := w.dialed(); f.UID != c.uid || f.Exit != c.exit || !slices.Equal(d, want) {
				t.Fatalf("%s uid %d: %+v, dialled %v", name, c.uid, f, d)
			}
		}
	}
}

func TestBlocklistsAndAllow(t *testing.T) {
	cfg := testConfig()
	body := []byte("ads.example\ntracker.example\n")
	cfg.DNS.Blocklists = []netplan.BlocklistRef{{ID: "ads", SHA256: sha(body)}}
	cfg.DNS.Allow = []string{"ok.tracker.example"}
	cfg.Rules.Rules = cfg.Rules.Rules[:1]
	w := newWorld(t, cfg)
	if err := w.p.PutBlocklist(netplan.BlocklistRef{ID: "ads", SHA256: strings.Repeat("0", 64)}, body); !errors.Is(err, ErrBlocklist) {
		t.Fatal("hash mismatch accepted")
	}
	if err := w.p.PutBlocklist(netplan.BlocklistRef{ID: "porn", SHA256: sha(body)}, body); err == nil {
		t.Fatal("unknown list accepted")
	}
	if err := w.p.PutBlocklist(netplan.BlocklistRef{ID: "ads", SHA256: sha([]byte("a b\n"))}, []byte("a b\n")); err == nil {
		t.Fatal("bad domain accepted")
	}
	w.as(uidFree, "")
	if h, _ := parseReply(t, w.p.answer(t.Context(), dnsSteer, query(t, "x.ads.example", traffic.DNSTypeA), netip.AddrPort{}, netip.AddrPort{}, false)); h.RCode != dnsmessage.RCodeSuccess {
		t.Fatal("list missing must not block", h.RCode)
	}
	if err := w.p.PutBlocklist(netplan.BlocklistRef{ID: "ads", SHA256: sha(body)}, body); err != nil {
		t.Fatal(err)
	}
	if st := w.p.State(); len(st.Blocklists) != 1 || st.Blocklists[0].SHA256 != sha(body) {
		t.Fatal(st)
	}
	for _, kind := range []dnsKind{dnsSteer, dnsRoute} {
		for name, want := range map[string]dnsmessage.RCode{
			"x.ads.example": dnsmessage.RCodeNameError, "ads.example": dnsmessage.RCodeNameError,
			"badads.example": dnsmessage.RCodeSuccess, "ok.tracker.example": dnsmessage.RCodeSuccess,
			"a.ok.tracker.example": dnsmessage.RCodeSuccess, "tracker.example": dnsmessage.RCodeNameError,
		} {
			h, _ := parseReply(t, w.p.answer(t.Context(), kind, query(t, name, traffic.DNSTypeA), netip.AddrPort{}, netip.AddrPort{}, false))
			if h.RCode != want {
				t.Fatalf("%d %s: %v", kind, name, h.RCode)
			}
		}
	}
}

func TestHostileDNS(t *testing.T) {
	w := newWorld(t, testConfig())
	w.as(uidFree, "")
	ok := query(t, "free.example", traffic.DNSTypeA)
	resp := bytes.Clone(ok)
	resp[2] |= 0x80
	two := bytes.Clone(ok)
	two[5] = 2
	big := append(bytes.Clone(ok), make([]byte, 600)...)
	for name, msg := range map[string][]byte{"empty": nil, "short": ok[:5], "response": resp, "two questions": two, "oversized udp": big, "garbage": []byte(strings.Repeat("\xff", 40))} {
		for _, kind := range []dnsKind{dnsSteer, dnsRoute} {
			if out := w.p.answer(t.Context(), kind, msg, netip.AddrPort{}, netip.AddrPort{}, false); out != nil {
				t.Fatalf("%s answered", name)
			}
		}
	}
	if len(w.dialed()) != 0 {
		t.Fatal("hostile query reached an upstream")
	}
	w.answers["huge.example"] = netip.MustParseAddr("198.51.100.1")
	if out := w.p.answer(t.Context(), dnsSteer, big[:len(ok)], netip.AddrPort{}, netip.AddrPort{}, true); out == nil {
		t.Fatal("tcp query not answered")
	}
}

func TestHostileUpstream(t *testing.T) {
	w := newWorld(t, testConfig())
	st := w.p.cur.Load()
	q := traffic.DNSQuestion{ID: 1, Name: "free.example", Type: traffic.DNSTypeA, Class: 1}
	for name, srv := range map[string]func(net.Conn){
		"wrong id": func(c net.Conn) {
			buf := make([]byte, 512)
			n, _ := c.Read(buf)
			out := bytes.Clone(buf[:n])
			out[2] |= 0x80
			out[0]++
			_, _ = c.Write(out)
		},
		"silence": func(c net.Conn) { buf := make([]byte, 512); _, _ = c.Read(buf) },
		"huge":    func(c net.Conn) { buf := make([]byte, 512); _, _ = c.Read(buf); _, _ = c.Write(make([]byte, 513)) },
	} {
		p := New(Options{Dial: func(context.Context, string, string) (net.Conn, error) {
			a, b := net.Pipe()
			go func() { srv(b); _ = b.Close() }()
			return a, nil
		}, Timeout: 200 * time.Millisecond})
		if _, err := p.plain(t.Context(), netip.MustParseAddrPort(resolver), q); err == nil {
			t.Fatal(name, "accepted")
		}
		_ = p.Close()
	}
	_ = st
}

func TestStateNamesWhatTheConfigHolds(t *testing.T) {
	cfg := testConfig()
	cfg.Listeners = freePorts(t)
	w := startWorld(t, Options{})
	b, err := netplan.Encode(cfg)
	if err != nil {
		t.Fatal(err)
	}
	sent, err := netplan.Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.p.Apply(sent); err != nil {
		t.Fatal(err)
	}
	st := w.p.State()
	policy, uids := cfg.Prints()
	if st.Egress != cfg.Egress.Addr || !slices.Equal(st.Guard, cfg.Guard) || st.Policy != policy || st.UIDs != uids {
		t.Fatal(st)
	}
}

func TestApplyStaleAndInvalid(t *testing.T) {
	w := newWorld(t, netplan.Sidecar{})
	if st := w.p.State(); st.Generation != 0 {
		t.Fatal(st)
	}
	cfg := testConfig()
	cfg.Listeners = freePorts(t)
	cfg.Generation = 5
	if a, err := w.p.Apply(cfg); err != nil || a.Generation != 5 {
		t.Fatal(a, err)
	}
	if _, err := w.p.Apply(cfg); err != nil {
		t.Fatal("same generation must re-apply", err)
	}
	cfg.Generation = 4
	if _, err := w.p.Apply(cfg); !errors.Is(err, netplan.ErrStale) {
		t.Fatal(err)
	}
	bad := testConfig()
	bad.Generation = 9
	bad.Listeners.DNS = bad.Listeners.RouteDNS
	if _, err := w.p.Apply(bad); !errors.Is(err, netplan.ErrConfig) {
		t.Fatal(err)
	}
	if w.p.State().Generation != 5 {
		t.Fatal("invalid config replaced the applied one")
	}
}

func TestRealListeners(t *testing.T) {
	w := newWorld(t, testConfig())
	ports := w.p.State().Listeners
	w.as(uidBlocked, "169.254.169.254:80")
	c, err := net.Dial("udp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(ports.RouteDNS)))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	_, _ = c.Write(query(t, "free.example", traffic.DNSTypeA))
	buf := make([]byte, 512)
	n, err := c.Read(buf)
	if err != nil {
		t.Fatal(err)
	}
	if h, _ := parseReply(t, buf[:n]); h.RCode != dnsmessage.RCodeRefused {
		t.Fatal(h.RCode)
	}
	tc, err := net.Dial("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(ports.RouteDNS)))
	if err != nil {
		t.Fatal(err)
	}
	defer tc.Close()
	_ = tc.SetDeadline(time.Now().Add(5 * time.Second))
	_, _ = tc.Write(frame(query(t, "free.example", traffic.DNSTypeA)))
	hdr := make([]byte, 2)
	if _, err := tc.Read(hdr); err != nil {
		t.Fatal(err)
	}
	tcp, err := net.Dial("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(ports.TCP)))
	if err != nil {
		t.Fatal(err)
	}
	_ = tcp.SetDeadline(time.Now().Add(5 * time.Second))
	if n, _ := tcp.Read(buf); n != 0 {
		t.Fatal("guarded destination answered")
	}
	_ = tcp.Close()
	if !w.has(func(e traffic.Event) bool { return e.Health != nil && e.Health.Part == "dns-route" && e.Health.Up }) {
		t.Fatal("no listener health")
	}
}

func (w *world) lastHealth(part string) (traffic.Health, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, e := range slices.Backward(w.events) {
		if h := e.Health; h != nil && h.Part == part {
			return *h, true
		}
	}
	return traffic.Health{}, false
}

func within(t *testing.T, what string, fn func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); fn() }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal(what + " hung")
	}
}

func openSplice(t *testing.T, w *world, port int) net.Conn {
	t.Helper()
	w.as(uidFree, "198.51.100.30:443")
	_ = w.dialed()
	c, err := net.Dial("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case <-tick.C:
			w.mu.Lock()
			up := slices.Contains(w.dials, "tcp 198.51.100.30:443")
			w.mu.Unlock()
			if up {
				return c
			}
		case <-timeout:
			t.Fatal("connection never reached its upstream")
		}
	}
}

func TestOpenConnectionsNeverHoldShutdown(t *testing.T) {
	w := newWorld(t, testConfig())
	c := openSplice(t, w, w.p.State().Listeners.TCP)
	cfg := testConfig()
	cfg.Generation = 2
	cfg.Listeners = freePorts(t)
	within(t, "a port change with an open connection", func() {
		if _, err := w.p.Apply(cfg); err != nil {
			t.Error(err)
		}
	})
	within(t, "state after a port change", func() { _ = w.p.State() })
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.Read(make([]byte, 8)); err == nil {
		t.Fatal("connection of the old listener survived")
	}
	openSplice(t, w, cfg.Listeners.TCP)
	within(t, "close with an open connection", func() { _ = w.p.Close() })
}

func TestListenerBindFailureReportedAndRetried(t *testing.T) {
	w := newWorld(t, netplan.Sidecar{})
	cfg := testConfig()
	cfg.Listeners = freePorts(t)
	hold, err := net.ListenPacket("udp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(cfg.Listeners.RouteDNS)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.p.Apply(cfg); err != nil {
		t.Fatal(err)
	}
	if h, ok := w.lastHealth("dns-route"); !ok || h.Up || h.Error != "listen" {
		t.Fatalf("udp bind failure hidden: %+v", h)
	}
	if h, ok := w.lastHealth("tcp"); !ok || !h.Up {
		t.Fatalf("%+v", h)
	}
	if _, err := w.p.Apply(cfg); err != nil {
		t.Fatal(err)
	}
	if h, _ := w.lastHealth("dns-route"); h.Up {
		t.Fatal("still held port reported up")
	}
	_ = hold.Close()
	w.p.retryListeners()
	if h, _ := w.lastHealth("dns-route"); !h.Up {
		t.Fatalf("failed bind not retried: %+v", h)
	}
	if _, err := net.ListenPacket("udp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(cfg.Listeners.RouteDNS))); err == nil {
		t.Fatal("route dns udp port not bound after retry")
	}
}

func TestDecrypt(t *testing.T) {
	cert, key, err := traffic.NewCA("Popcan test CA", func() time.Time { return noon })
	if err != nil {
		t.Fatal(err)
	}
	cfg := testConfig()
	cfg.Mitm = netplan.Mitm{
		CertPEM: cert, KeyPEM: key,
		Apps: []netplan.Decrypt{
			{Package: "com.example.free", Mode: traffic.Always},
			{Package: "com.example.shop", Mode: traffic.Task},
			{Package: "com.example.bank", Mode: traffic.Task},
			{Package: "com.example.shared.a", Mode: traffic.Always},
		},
		Windows: []netplan.Window{{Package: "com.example.shop", Until: noon.Add(time.Minute)}, {Package: "com.example.bank", Until: noon.Add(-time.Second)}},
		Pins:    []netplan.Pin{{Package: "com.example.free", Host: "pinned.example"}},
	}
	w := newWorld(t, cfg)
	st := w.p.cur.Load()
	pk := func(uid int) []string { p, _ := st.ix.Packages(uid); return p }
	for _, c := range []struct {
		uid    int
		host   string
		want   bool
		reason string
	}{
		{uidFree, "a.example", true, "always"},
		{uidFree, "pinned.example", false, "pinned"},
		{uidShop, "a.example", true, "window"},
		{uidBank, "a.example", false, "no-window"},
		{uidBlocked, "a.example", false, "policy"},
		{uidShared, "a.example", false, "policy"},
		{-1, "a.example", false, "uid"},
	} {
		d := w.p.decrypt(st, c.uid, pk(c.uid), c.host)
		if d.Decrypt != c.want || d.Reason != c.reason {
			t.Fatalf("%+v: %+v", c, d)
		}
	}
	w.p.pinning.Alert("com.example.free", "learned.example", 48)
	w.p.pinning.Alert("com.example.free", "learned.example", 48)
	if d := w.p.decrypt(st, uidFree, pk(uidFree), "learned.example"); d.Decrypt {
		t.Fatal("decrypting a host that pinned")
	}
	if d := newWorld(t, testConfig()).p.decrypt(st2(t), uidFree, []string{"com.example.free"}, "a.example"); d.Decrypt {
		t.Fatal("decrypt without a CA")
	}
}

func TestDecryptByDefault(t *testing.T) {
	cert, key, err := traffic.NewCA("Popcan test CA", func() time.Time { return noon })
	if err != nil {
		t.Fatal(err)
	}
	cfg := testConfig()
	cfg.Mitm = netplan.Mitm{
		CertPEM: cert, KeyPEM: key, Default: traffic.Always, Never: []string{"com.example.bank"},
		Apps: []netplan.Decrypt{{Package: "com.example.shop", Mode: traffic.Task}},
		Pins: []netplan.Pin{{Package: "com.example.free", Host: "pinned.example"}},
	}
	w := newWorld(t, cfg)
	st := w.p.cur.Load()
	pk := func(uid int) []string { p, _ := st.ix.Packages(uid); return p }
	for _, c := range []struct {
		uid    int
		host   string
		want   bool
		reason string
	}{
		{uidFree, "a.example", true, "always"},
		{uidFree, "pinned.example", false, "pinned"},
		{uidShop, "a.example", false, "no-window"},
		{uidBank, "a.example", false, "policy"},
		{-1, "a.example", false, "uid"},
	} {
		if d := w.p.decrypt(st, c.uid, pk(c.uid), c.host); d.Decrypt != c.want || d.Reason != c.reason {
			t.Fatalf("%+v: %+v", c, d)
		}
	}
}

func TestAProfileHasItsOwnChoice(t *testing.T) {
	cert, key, err := traffic.NewCA("Popcan test CA", func() time.Time { return noon })
	if err != nil {
		t.Fatal(err)
	}
	cfg := testConfig()
	cfg.Mitm = netplan.Mitm{
		CertPEM: cert, KeyPEM: key, Default: traffic.Always, Never: []string{"com.example.shop@11", traffic.Browser},
		Apps: []netplan.Decrypt{{Package: traffic.Browser + "@10", Mode: traffic.Always}},
	}
	w := newWorld(t, cfg)
	st := w.p.cur.Load()
	for _, c := range []struct {
		pkg  string
		user int
		want bool
	}{
		{traffic.Browser, 0, false},
		{traffic.Browser, 10, true},
		{traffic.Browser, 11, false},
		{"com.example.shop", 0, true},
		{"com.example.shop", 11, false},
	} {
		if d := w.p.decrypt(st, c.user*100000+10150, []string{c.pkg}, "a.example"); d.Decrypt != c.want {
			t.Errorf("%s in profile %d: %+v", c.pkg, c.user, d)
		}
	}
}

func st2(t *testing.T) *state {
	t.Helper()
	cfg := testConfig()
	return &state{cfg: &cfg, ix: netplan.NewIndex(&cfg), decrypt: map[string]traffic.Mode{"com.example.free": traffic.Always}}
}

func TestMitmGuard(t *testing.T) {
	w := newWorld(t, testConfig())
	w.as(uidFree, "169.254.169.254:80")
	app, side := net.Pipe()
	done := make(chan struct{})
	go func() { defer close(done); w.p.handleMitm(t.Context(), side) }()
	_ = app.SetDeadline(time.Now().Add(5 * time.Second))
	_, _ = app.Write([]byte("GET / HTTP/1.1\r\nHost: free.example\r\n\r\n"))
	buf := make([]byte, 64)
	if n, _ := app.Read(buf); n != 0 {
		t.Fatal("guarded mitm upstream answered")
	}
	_ = app.Close()
	<-done
	fl := w.flows()
	if len(fl) != 1 || fl[0].Exit != routing.ExitBlock || !strings.HasPrefix(fl[0].Reason, ReasonSelf) || len(w.dialed()) != 0 {
		t.Fatalf("%+v", fl)
	}
	w.as(uidFree, "198.51.100.7:80")
	app, side = net.Pipe()
	done = make(chan struct{})
	go func() { defer close(done); w.p.handleMitm(t.Context(), side) }()
	_ = app.SetDeadline(time.Now().Add(5 * time.Second))
	_, _ = app.Write([]byte("GET / HTTP/1.1\r\nHost: free.example\r\n\r\n"))
	n, _ := app.Read(buf)
	_ = app.Close()
	<-done
	if !bytes.HasPrefix(buf[:n], []byte("echo GET")) {
		t.Fatalf("%q", buf[:n])
	}
}

func TestMitmPlainHTTPHostRules(t *testing.T) {
	w := newWorld(t, testConfig())
	w.as(uidFree, "198.51.100.7:80")
	app, side := net.Pipe()
	done := make(chan struct{})
	go func() { defer close(done); w.p.handleMitm(t.Context(), side) }()
	_ = app.SetDeadline(time.Now().Add(5 * time.Second))
	_, _ = app.Write([]byte("GET / HTTP/1.1\r\nHost: tracker.ads.example\r\n\r\n"))
	if n, _ := app.Read(make([]byte, 64)); n != 0 {
		t.Fatal("domain-blocked plain HTTP host answered")
	}
	_ = app.Close()
	<-done
	fl := w.flows()
	if len(fl) != 1 || fl[0].Exit != routing.ExitBlock || fl[0].Rule != "ads" || len(w.dialed()) != 0 {
		t.Fatalf("%+v", fl)
	}
}

func TestALookupRefusedByItsExitAsksTheConfigOfNow(t *testing.T) {
	for _, c := range []struct {
		name   string
		change func(*netplan.Sidecar)
		left   bool
	}{
		{"nothing", func(*netplan.Sidecar) {}, true},
		{"kill switch on", func(s *netplan.Sidecar) { s.KillSwitch = true }, false},
		{"strict", func(s *netplan.Sidecar) { s.Apps[len(s.Apps)-1].Strict = true }, false},
		{"blocked", func(s *netplan.Sidecar) { s.Apps[len(s.Apps)-1].Exit = routing.ExitBlock }, false},
		{"direct", func(s *netplan.Sidecar) { s.KillSwitch, s.Apps[len(s.Apps)-1].Exit = true, routing.ExitDirect }, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			config := func() netplan.Sidecar {
				cfg := testConfig()
				cfg.KillSwitch = false
				cfg.Apps = append(cfg.Apps, netplan.AppExit{Package: "com.example.free", Exit: "wg-home"})
				return cfg
			}
			w := newWorld(t, config())
			w.reply = egressReply{status: http.StatusServiceUnavailable, reason: netplan.ReasonDown}
			var once sync.Once
			w.onDial = func() {
				once.Do(func() {
					cfg := config()
					c.change(&cfg)
					cfg.Generation, cfg.Listeners = 2, w.p.State().Listeners
					if _, err := w.p.Apply(cfg); err != nil {
						t.Error(err)
					}
				})
			}
			rcode, _ := w.lookup(dnsRoute, false, uidFree, "free.example")
			if left := slices.Contains(w.dialed(), "udp "+resolver); left != c.left || (rcode == dnsmessage.RCodeRefused) == c.left {
				t.Fatal(rcode, left)
			}
		})
	}
}

func readProc(s string, local, remote netip.AddrPort) (int, bool) {
	var o sole
	procOwner(strings.NewReader(s), local, remote, &o)
	return o.owner()
}

func TestProcOwner(t *testing.T) {
	tcp := `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 0F02000A:D431 0C6433C6:01BB 01 00000000:00000000 00:00000000 00000000 10101        0 1 1 0000000000000000 100 0 0 10 0
   1: 0100007F:1C8E 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 2 1 0000000000000000 100 0 0 10 0
`
	peer := netip.MustParseAddrPort("10.0.2.15:54321")
	dst := netip.MustParseAddrPort("198.51.100.12:443")
	if uid, ok := readProc(tcp, peer, dst); !ok || uid != uidBank {
		t.Fatal(uid, ok)
	}
	if _, ok := readProc(tcp, peer, netip.MustParseAddrPort("198.51.100.12:80")); ok {
		t.Fatal("wrong remote matched")
	}
	udp6 := `  sl  local_address                         remote_address                        st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 00000000000000000000000000000000:D431 00000000000000000000000000000000:0000 07 00000000:00000000 00:00000000 00000000 10102        0 3 2 0000000000000000 0
`
	if uid, ok := readProc(udp6, peer, netip.AddrPort{}); !ok || uid != uidBlocked {
		t.Fatal(uid, ok)
	}
	for _, bad := range []string{"", "x\n0: zz:zz", "h\n 0: 0F02000A:D431 0C6433C6:01BB 01 0 0 0 notanumber"} {
		if _, ok := readProc(bad, peer, dst); ok {
			t.Fatal("bad proc accepted")
		}
	}
	shared := udp6 + "   1: 00000000000000000000000000000000:D431 00000000000000000000000000000000:0000 07 0:0 0:0 0 10103 0 4\n"
	if _, ok := readProc(shared, peer, netip.AddrPort{}); ok {
		t.Fatal("a port of two apps has an owner")
	}
	if uid, ok := readProc(strings.Replace(shared, "10103", "10102", 1), peer, netip.AddrPort{}); !ok || uid != uidBlocked {
		t.Fatal("two sockets of one app", uid, ok)
	}
	dir := t.TempDir()
	o := newSysOwners(dir)
	if _, ok := o.TCP(peer, dst); ok {
		t.Fatal("missing proc matched")
	}
	if err := os.MkdirAll(filepath.Join(dir, "net"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, uid := range []string{"10101", "10103"} {
		if err := os.WriteFile(filepath.Join(dir, "net", "tcp"), []byte(strings.Replace(tcp, "10101", uid, 1)), 0o600); err != nil {
			t.Fatal(err)
		}
		if got, ok := o.TCP(peer, dst); !ok || strconv.Itoa(got) != uid {
			t.Fatalf("reused tuple decided as uid %d, want %s", got, uid)
		}
	}
	if _, ok := o.TCP(peer, netip.AddrPort{}); ok {
		t.Fatal("a connection without a destination has an owner")
	}
	for inode, want := range map[string]bool{"0": false, "7": true} {
		line := "h\n 0: 0F02000A:D431 0C6433C6:01BB 06 0:0 0:0 0 0 0 " + inode + "\n"
		if uid, ok := readProc(line, peer, dst); ok != want || ok && uid != 0 {
			t.Fatalf("inode %s: uid %d, %v", inode, uid, ok)
		}
	}
	if uid, ok := validUID(overflowUID, true); ok || uid != -1 {
		t.Fatal("overflow uid accepted")
	}
}

func TestDiagWire(t *testing.T) {
	peer := netip.MustParseAddrPort("10.0.2.15:54321")
	dst := netip.MustParseAddrPort("198.51.100.12:443")
	req := diagRequest(6, peer, dst, false, 7)
	if len(req) != diagReqLen || req[16] != 2 || req[17] != 6 || req[24] != 0xd4 || req[25] != 0x31 || req[28] != 10 {
		t.Fatalf("% x", req)
	}
	msg := make([]byte, 16+72)
	binary.NativeEndian.PutUint32(msg[0:], uint32(len(msg)))
	binary.NativeEndian.PutUint16(msg[4:], 20)
	binary.NativeEndian.PutUint32(msg[8:], 7)
	msg[16] = 2
	msg[20], msg[21] = 0xd4, 0x31
	copy(msg[24:], []byte{10, 0, 2, 15})
	binary.NativeEndian.PutUint32(msg[diagMsgUID:], uidShop)
	parse := func(b []byte, seq uint32, peer netip.AddrPort) (int, bool) {
		var s sole
		_ = diagParse(b, seq, peer, &s)
		return s.owner()
	}
	if uid, ok := parse(msg, 7, peer); !ok || uid != uidShop {
		t.Fatal(uid, ok)
	}
	other := slices.Clone(msg)
	if uid, ok := parse(slices.Concat(msg, other), 7, peer); !ok || uid != uidShop {
		t.Fatal("two sockets of one app", uid, ok)
	}
	binary.NativeEndian.PutUint32(other[diagMsgUID:], uidBank)
	if _, ok := parse(slices.Concat(msg, other), 7, peer); ok {
		t.Fatal("a port of two apps has an owner")
	}
	binary.NativeEndian.PutUint32(msg[diagMsgUID:], 0)
	if uid, ok := parse(msg, 7, peer); ok {
		t.Fatal("a closed socket belongs to root", uid)
	}
	binary.NativeEndian.PutUint32(msg[diagMsgIno:], 9)
	if uid, ok := parse(msg, 7, peer); !ok || uid != 0 {
		t.Fatal(uid, ok)
	}
	if _, ok := parse(msg, 8, peer); ok {
		t.Fatal("other sequence matched")
	}
	if _, ok := parse(msg, 7, netip.MustParseAddrPort("10.0.2.15:1")); ok {
		t.Fatal("other port matched")
	}
	for _, n := range []int{0, 5, 16, 40} {
		if _, ok := parse(msg[:n], 7, peer); ok {
			t.Fatal("truncated message matched")
		}
	}
}

func TestRefusedConnectionsAreReset(t *testing.T) {
	cert, key, err := traffic.NewCA("Popcan test CA", func() time.Time { return noon })
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, exit string
		decrypt    bool
		reply      egressReply
	}{
		{"exit down", "wg-home", false, egressReply{http.StatusServiceUnavailable, netplan.ReasonDown}},
		{"exit removed", "wg-gone", false, egressReply{http.StatusForbidden, netplan.ReasonExit}},
		{"exit down, decrypted", "wg-home", true, egressReply{http.StatusServiceUnavailable, netplan.ReasonDown}},
	} {
		t.Run(c.name, func(t *testing.T) {
			cfg := testConfig()
			cfg.Rules.Rules[0].Exit = c.exit
			if c.decrypt {
				cfg.Mitm = netplan.Mitm{Default: traffic.Always, CertPEM: cert, KeyPEM: key, Apps: []netplan.Decrypt{}, Windows: []netplan.Window{}, Pins: []netplan.Pin{}}
			}
			w := newWorld(t, cfg)
			w.reply = c.reply
			w.as(uidBank, "198.51.100.7:443")
			ports := w.p.cur.Load().cfg.Listeners
			for name, port := range map[string]int{"tcp": ports.TCP, "mitm": ports.Mitm} {
				conn, err := net.Dial("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
				if err != nil {
					t.Fatal(err)
				}
				defer conn.Close()
				_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
				if c.decrypt && name == "mitm" {
					conn = tls.Client(conn, &tls.Config{InsecureSkipVerify: true}) //nolint:gosec // the certificate is not what is tested
				}
				if _, err := conn.Write([]byte("probe\n")); errors.Is(err, syscall.ECONNRESET) {
					continue // Linux tells of a reset once, and the read after it is a plain EOF
				} else if err != nil {
					t.Fatal(err)
				}
				if n, err := conn.Read(make([]byte, 16)); n != 0 || !errors.Is(err, syscall.ECONNRESET) {
					t.Errorf("%s: read %d bytes and %v, want a reset", name, n, err)
				}
			}
		})
	}
}
