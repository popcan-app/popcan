package routing

import (
	"net/netip"
	"slices"
	"strconv"
	"testing"
)

func pfx(s ...string) []netip.Prefix {
	out := []netip.Prefix{}
	for _, v := range s {
		out = append(out, netip.MustParsePrefix(v))
	}
	return out
}

func prefixTexts(in []netip.Prefix) []string {
	out := []string{}
	for _, p := range in {
		out = append(out, p.String())
	}
	return out
}

func TestDetectLAN(t *testing.T) {
	ifaces := []Iface{
		{Name: "lo", Up: true, Loopback: true, Prefixes: pfx("127.0.0.1/8", "::1/128")},
		{Name: "eth0", Up: true, Prefixes: pfx("192.168.1.20/24", "203.0.113.7/24", "fe80::1/64", "fd12:3456::7/64")},
		{Name: "wlan0", Up: false, Prefixes: pfx("10.9.0.4/16")},
		{Name: "docker0", Up: true, Prefixes: pfx("172.17.0.1/16")},
		{Name: "br-1a2b3c", Up: true, Prefixes: pfx("172.18.0.1/16")},
		{Name: "veth12", Up: true, Prefixes: pfx("10.200.0.1/30")},
		{Name: "tailscale0", Up: true, Prefixes: pfx("100.101.102.103/32")},
		{Name: "eth1", Up: true, Prefixes: pfx("172.30.0.2/16")},
		{Name: "ens5", Up: true, Prefixes: pfx("10.0.0.5/8", "192.168.1.30/24")},
	}
	got := DetectLAN(ifaces, pfx("172.30.0.0/16"))
	want := pfx("10.0.0.0/8", "100.101.102.103/32", "192.168.1.0/24", "fd12:3456::/64")
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if got := DetectLAN(nil, nil); got == nil || len(got) != 0 {
		t.Fatal(got)
	}
	many := []Iface{}
	for i := range 40 {
		many = append(many, Iface{Name: "eth" + strconv.Itoa(i), Up: true, Prefixes: pfx("10." + strconv.Itoa(i) + ".0.1/16")})
	}
	if got := DetectLAN(many, nil); len(got) != MaxLAN {
		t.Fatal(len(got))
	}
	if got := DetectLAN([]Iface{{Name: "eth0", Up: true, Prefixes: pfx("::ffff:192.168.7.2/120")}}, nil); !slices.Equal(got, pfx("192.168.7.0/24")) {
		t.Fatal(got)
	}
}

func TestCheckLAN(t *testing.T) {
	ok := []Safety{
		{},
		{LAN: LANAuto},
		{LAN: LANOff},
		{LAN: LANCustom, LANSubnets: []string{"192.168.1.0/24", "fd00::/48", "10.0.0.0/8"}},
		{LAN: LANCustom, LANSubnets: []string{"fc00::/7", "fd00::/8", "fd00::/15"}},
		{LAN: LANCustom, LANSubnets: prefixTexts(PrivateLAN())},
		{LAN: LANAuto, LANSubnets: []string{"192.168.1.0/24"}},
	}
	for _, s := range ok {
		if err := s.CheckLAN(); err != nil {
			t.Errorf("%+v: %v", s, err)
		}
	}
	bad := []Safety{
		{LAN: "everything"},
		{LAN: LANCustom},
		{LAN: LANCustom, LANSubnets: []string{"0.0.0.0/0"}},
		{LAN: LANCustom, LANSubnets: []string{"10.0.0.0/7"}},
		{LAN: LANCustom, LANSubnets: []string{"fc00::/6"}},
		{LAN: LANCustom, LANSubnets: []string{"2001::/15"}},
		{LAN: LANCustom, LANSubnets: []string{"127.0.0.0/8"}},
		{LAN: LANCustom, LANSubnets: []string{"224.0.0.0/8"}},
		{LAN: LANCustom, LANSubnets: []string{"fe80::%eth0/64"}},
		{LAN: LANCustom, LANSubnets: []string{"::ffff:10.0.0.0/104"}},
		{LAN: LANCustom, LANSubnets: []string{"192.168.1.1"}},
		{LAN: LANCustom, LANSubnets: []string{"nonsense"}},
		{LAN: LANOff, LANSubnets: []string{"nonsense"}},
		{LAN: LANCustom, LANSubnets: slices.Repeat([]string{"10.0.0.0/8"}, MaxLAN+1)},
	}
	for _, s := range bad {
		if err := s.CheckLAN(); err == nil {
			t.Errorf("%+v accepted", s)
		}
	}
}

func TestLANPrefixes(t *testing.T) {
	detected := pfx("192.168.1.0/24", "10.0.0.0/8")
	cases := []struct {
		s    Safety
		want []netip.Prefix
	}{
		{Safety{}, pfx("10.0.0.0/8", "192.168.1.0/24")},
		{Safety{LAN: LANOff, LANSubnets: []string{"10.1.0.0/16"}}, pfx()},
		{Safety{LAN: LANCustom, LANSubnets: []string{"192.168.5.9/24", "192.168.5.0/24", "fd00::1/64"}}, pfx("192.168.5.0/24", "fd00::/64")},
		{Safety{LAN: LANAuto, LANSubnets: []string{"10.1.0.0/16"}}, pfx("10.0.0.0/8", "192.168.1.0/24")},
	}
	for _, c := range cases {
		if got := c.s.LANPrefixes(detected); !slices.Equal(got, c.want) {
			t.Errorf("%+v: %v, want %v", c.s, got, c.want)
		}
	}
	if !slices.Equal(detected, pfx("192.168.1.0/24", "10.0.0.0/8")) {
		t.Fatal("detected changed")
	}
}
