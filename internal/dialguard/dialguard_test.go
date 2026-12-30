package dialguard

import (
	"errors"
	"net"
	"net/netip"
	"testing"
)

func TestPolicies(t *testing.T) {
	t.Parallel()
	type want struct{ public, network, home, near bool }
	all, none := want{true, true, true, false}, want{}
	for in, w := range map[string]want{
		"93.184.216.34":                     all,
		"2606:4700::1111":                   all,
		"::ffff:93.184.216.34":              all,
		"64:ff9b::5db8:d822":                {network: true, home: true},
		"192.168.1.20":                      {network: true, home: true, near: true},
		"10.1.2.3":                          {network: true, home: true, near: true},
		"::ffff:10.1.2.3":                   {network: true, home: true, near: true},
		"64:ff9b::a01:203":                  {network: true, home: true, near: true},
		"fd12:3456::1":                      {network: true, home: true, near: true},
		"100.64.0.1":                        {network: true, home: true},
		"127.0.0.1":                         {home: true, near: true},
		"::1":                               {home: true, near: true},
		"::ffff:127.0.0.1":                  {home: true, near: true},
		"64:ff9b::7f00:1":                   {home: true, near: true},
		"169.254.169.254":                   none,
		"::ffff:169.254.169.254":            none,
		"64:ff9b::a9fe:a9fe":                none,
		"fe80::1":                           none,
		"fe80::1%eth0":                      none,
		"fd00:ec2::254":                     none,
		"fd00:ec2::254%eth0":                none,
		"100.100.100.200":                   none,
		"::ffff:100.100.100.200":            none,
		"64:ff9b::6464:64c8":                none,
		"2002:5db8:d822::1":                 {network: true, home: true},
		"2002:a01:203::1":                   {network: true, home: true},
		"2002:7f00:1::1":                    {home: true},
		"2002:a9fe:a9fe::1":                 none,
		"2002:6464:64c8::":                  none,
		"2002::1":                           none,
		"2001:0:5db8:d822:0:ffff:a247:27dd": {network: true, home: true},
		"2001:0:5db8:d822:0:ffff:f5fe:fdfc": {network: true, home: true},
		"2001:0:5db8:d822:0:ffff:80ff:fffe": {home: true},
		"2001:0:5db8:d822:0:ffff:5601:5601": none,
		"2001:0:a9fe:a9fe:0:ffff:a247:27dd": none,
		"2001:0:5db8:d822:0:ffff:ffff:ffff": none,
		"::5db8:d822":                       {network: true, home: true},
		"::a01:203":                         {network: true, home: true},
		"::7f00:1":                          {home: true},
		"::a9fe:a9fe":                       none,
		"::ffff:0:a01:203":                  {network: true, home: true},
		"::ffff:0:7f00:1":                   {home: true},
		"::ffff:0:a9fe:a9fe":                none,
		"64:ff9b:1::5db8:d822":              {network: true, home: true},
		"64:ff9b:1::a01:203":                {network: true, home: true},
		"64:ff9b:1::7f00:1":                 {home: true},
		"64:ff9b:1::a9fe:a9fe":              none,
		"64:ff9b:1:a9fe:a9:fe00::":          none,
		"64:ff9b:1:a9:fe:a9fe::":            none,
		"64:ff9b:1:5:a9:fea9:fe00:0":        none,
		"64:ff9b:1:7f00:0:100::":            {home: true},
		"64:ff9b:1::":                       none,
		"2606:4700::5efe:5db8:d822":         all,
		"2606:4700::5efe:a01:203":           {network: true, home: true},
		"2606:4700::200:5efe:7f00:1":        {home: true},
		"2606:4700::5efe:a9fe:a9fe":         none,
		"fec0::1":                           {network: true, home: true},
		"2001:4860:4860::8888":              all,
		"0.0.0.0":                           none,
		"::":                                none,
		"64:ff9b::":                         none,
		"224.0.0.1":                         none,
		"ff02::1":                           none,
		"ff01::1":                           none,
		"255.255.255.255":                   none,
	} {
		a := netip.MustParseAddr(in)
		if got := (want{Public.Allows(a), Network.Allows(a), Home.Allows(a), Near.Allows(a)}); got != w {
			t.Errorf("%s: %+v, want %+v", in, got, w)
		}
		if nothing.Allows(a) || Policy(99).Allows(a) {
			t.Errorf("%s: a policy without a name allows it", in)
		}
	}
	for _, p := range []Policy{Public, Network, Home, Near} {
		if p.Allows(netip.Addr{}) {
			t.Error("no address at all is allowed")
		}
	}
	for _, in := range []string{"0.1.2.3", "192.0.0.8", "198.18.0.1", "240.0.0.1", "2001:db8::1", "64:ff9b::5db8:d822%eth0", "64:ff9b:1::a01:203", "2002:5db8:d822::1", "2001:0:5db8:d822:0:ffff:a247:27dd", "::5db8:d822", "::ffff:0:5db8:d822", "fec0::1", "feff::1", "2606:4700::5efe:6440:1"} {
		if Public.Allows(netip.MustParseAddr(in)) {
			t.Errorf("%s is reserved and counts as public", in)
		}
	}
}

func TestControl(t *testing.T) {
	t.Parallel()
	refused := errors.New("refused")
	for _, c := range []struct {
		network, address string
		ok               bool
	}{
		{"tcp4", "93.184.216.34:443", true},
		{"tcp6", "[2606:4700::1111]:443", true},
		{"tcp4", "127.0.0.1:443", false},
		{"tcp6", "[fe80::1%eth0]:443", false},
		{"udp4", "93.184.216.34:443", false},
		{"unix", "/var/run/docker.sock", false},
		{"tcp4", "example.com:443", false},
		{"tcp4", "", false},
	} {
		if err := Public.Control(refused)(c.network, c.address, nil); (err == nil) != c.ok || err != nil && !errors.Is(err, refused) {
			t.Errorf("%s %s: %v", c.network, c.address, err)
		}
	}
	if err := Control(nil, refused)("tcp4", "93.184.216.34:443", nil); !errors.Is(err, refused) {
		t.Error("no rule allows everything")
	}
}

func TestADialerIsRefusedAfterTheNameResolved(t *testing.T) {
	t.Parallel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	refused := errors.New("refused")
	for p, ok := range map[Policy]bool{Public: false, Network: false, Home: true, Near: true} {
		d := net.Dialer{Control: p.Control(refused)}
		c, err := d.DialContext(t.Context(), "tcp", net.JoinHostPort("localhost", port))
		if ok != (err == nil) || !ok && !errors.Is(err, refused) {
			t.Errorf("policy %d: %v", p, err)
		}
		if err == nil {
			_ = c.Close()
		}
	}
}
