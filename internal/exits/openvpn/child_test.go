package openvpn

import (
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func helloJSON(t testing.TB, env map[string]string) []byte {
	t.Helper()
	b, err := json.Marshal(hello{V: helloVersion, Env: env})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParseHello(t *testing.T) {
	cfg, err := parseHello(helloJSON(t, map[string]string{
		"TUNTAP_DEV_TYPE": "tun", "TUNTAP_MTU": "1400", "ifconfig_local": "10.8.0.6", "ifconfig_netmask": "255.255.255.0",
		"ifconfig_ipv6_local": "fd00::6", "ifconfig_ipv6_netbits": "112",
		"foreign_option_2": "dhcp-option DNS 10.8.0.2", "foreign_option_10": "dhcp-option DNS6 fd00::1", "foreign_option_1": "dhcp-option DNS 10.8.0.1",
		"foreign_option_3": "dhcp-option DOMAIN example.com", "dns_server_1_address_1": "10.9.0.1", "dns_server_1_port_1": "53",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.mtu != 1400 || len(cfg.addrs) != 2 || cfg.addrs[0] != netip.MustParsePrefix("10.8.0.6/24") || cfg.addrs[1] != netip.MustParsePrefix("fd00::6/112") {
		t.Fatalf("%+v", cfg)
	}
	want := []string{"10.9.0.1", "10.8.0.1", "10.8.0.2", "fd00::1"}
	if len(cfg.dns) != len(want) {
		t.Fatalf("dns %v", cfg.dns)
	}
	for i, w := range want {
		if cfg.dns[i].String() != w {
			t.Fatalf("dns %v", cfg.dns)
		}
	}
	net30, err := parseHello(helloJSON(t, map[string]string{"TUNTAP_DEV_TYPE": "tun", "ifconfig_local": "10.8.0.6", "ifconfig_remote": "10.8.0.5"}))
	if err != nil || net30.addrs[0].Bits() != 32 || net30.mtu != defaultMTU {
		t.Fatalf("net30 %+v %v", net30, err)
	}
	for name, env := range map[string]map[string]string{
		"tap":          {"TUNTAP_DEV_TYPE": "tap", "ifconfig_local": "10.8.0.6"},
		"no address":   {"TUNTAP_DEV_TYPE": "tun"},
		"v6 in v4":     {"TUNTAP_DEV_TYPE": "tun", "ifconfig_local": "fd00::1"},
		"loopback":     {"TUNTAP_DEV_TYPE": "tun", "ifconfig_local": "127.0.0.1"},
		"bad mask":     {"TUNTAP_DEV_TYPE": "tun", "ifconfig_local": "10.8.0.6", "ifconfig_netmask": "255.0.255.0"},
		"zero mask":    {"TUNTAP_DEV_TYPE": "tun", "ifconfig_local": "10.8.0.6", "ifconfig_netmask": "0.0.0.0"},
		"mtu":          {"TUNTAP_DEV_TYPE": "tun", "ifconfig_local": "10.8.0.6", "TUNTAP_MTU": "70000"},
		"netbits":      {"TUNTAP_DEV_TYPE": "tun", "ifconfig_ipv6_local": "fd00::1", "ifconfig_ipv6_netbits": "129"},
		"mapped":       {"TUNTAP_DEV_TYPE": "tun", "ifconfig_ipv6_local": "::ffff:10.0.0.1"},
		"multicast v6": {"TUNTAP_DEV_TYPE": "tun", "ifconfig_ipv6_local": "ff02::1"},
	} {
		if _, err := parseHello(helloJSON(t, env)); !errors.Is(err, ErrHello) {
			t.Errorf("%s accepted", name)
		}
	}
	for _, raw := range []string{"", "{", `{"v":2,"env":{"TUNTAP_DEV_TYPE":"tun","ifconfig_local":"10.8.0.6"}}`, `[]`, strings.Repeat(" ", maxHello)} {
		if _, err := parseHello([]byte(raw)); !errors.Is(err, ErrHello) {
			t.Errorf("%q accepted", raw)
		}
	}
	many := map[string]string{"TUNTAP_DEV_TYPE": "tun", "ifconfig_local": "10.8.0.6"}
	for i := range 40 {
		many["foreign_option_"+string(rune('a'+i%26))+string(rune('a'+i/26))] = "dhcp-option DNS 10.0.0." + string(rune('1'+i%9))
	}
	if cfg, err := parseHello(helloJSON(t, many)); err != nil || len(cfg.dns) > maxLinkDNS {
		t.Fatalf("dns cap %v %v", cfg.dns, err)
	}
}

func TestHelloEnvOnlyCarriesTheTunVars(t *testing.T) {
	env := helloEnv([]string{"PATH=/bin", "ifconfig_local=10.8.0.6", "foreign_option_1=dhcp-option DNS 10.8.0.1", "password=x", "common_name=vpn", "ifconfig_netmask=" + strings.Repeat("9", maxHelloValue+1)})
	if len(env) != 2 || env["ifconfig_local"] != "10.8.0.6" || env["foreign_option_1"] == "" {
		t.Fatalf("%v", env)
	}
}

func dialHello(t *testing.T, msg []byte, fds ...int) (net.Conn, error) {
	t.Helper()
	dir := shortDir(t)
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(dir, sockName), Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	c, err := net.DialUnix("unix", nil, ln.Addr().(*net.UnixAddr))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	var oob []byte
	if len(fds) > 0 {
		oob = syscall.UnixRights(fds...)
	}
	if _, _, err := c.WriteMsgUnix(msg, oob, nil); err != nil {
		t.Fatal(err)
	}
	_ = c.CloseWrite()
	s, err := ln.AcceptUnix()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	conn, _, err := readHello(s)
	return conn, err
}

func socketpair(t *testing.T, typ int) (int, int) {
	t.Helper()
	fds, err := syscall.Socketpair(syscall.AF_UNIX, typ, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = syscall.Close(fds[0])
		_ = syscall.Close(fds[1])
	})
	return fds[0], fds[1]
}

func TestReadHello(t *testing.T) {
	good := append(helloJSON(t, map[string]string{"TUNTAP_DEV_TYPE": "tun", "ifconfig_local": "10.8.0.6"}), '\n')
	a, _ := socketpair(t, syscall.SOCK_DGRAM)
	conn, err := dialHello(t, good, a)
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()
	b, c := socketpair(t, syscall.SOCK_DGRAM)
	s, _ := socketpair(t, syscall.SOCK_STREAM)
	f, err := os.CreateTemp(t.TempDir(), "f")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	for name, tc := range map[string]struct {
		msg []byte
		fds []int
	}{
		"no descriptor":   {msg: good},
		"two descriptors": {msg: good, fds: []int{b, c}},
		"stream socket":   {msg: good, fds: []int{s}},
		"plain file":      {msg: good, fds: []int{int(f.Fd())}}, //nolint:gosec // a test file descriptor
		"bad hello":       {msg: []byte("{}\n"), fds: []int{b}},
		"no newline":      {msg: []byte("{"), fds: []int{b}},
	} {
		if conn, err := dialHello(t, tc.msg, tc.fds...); !errors.Is(err, ErrHello) {
			if conn != nil {
				_ = conn.Close()
			}
			t.Errorf("%s accepted: %v", name, err)
		}
	}
}

func FuzzParseHello(f *testing.F) {
	f.Add(`{"v":1,"env":{"TUNTAP_DEV_TYPE":"tun","ifconfig_local":"10.8.0.6","ifconfig_netmask":"255.255.255.0","foreign_option_1":"dhcp-option DNS 10.8.0.1"}}`)
	f.Add(`{"v":1,"env":{"TUNTAP_DEV_TYPE":"tun","ifconfig_ipv6_local":"fd00::2","ifconfig_ipv6_netbits":"64","dns_server_1_address_1":"fd00::1"}}`)
	f.Add(`{"v":1,"env":{"TUNTAP_DEV_TYPE":"tun","TUNTAP_MTU":"1500","ifconfig_local":"10.8.0.6","ifconfig_remote":"10.8.0.5"}}`)
	f.Fuzz(func(t *testing.T, raw string) {
		cfg, err := parseHello([]byte(raw))
		if err != nil {
			return
		}
		if len(cfg.addrs) == 0 || len(cfg.addrs) > 2 || cfg.mtu < 576 || cfg.mtu > 9000 || len(cfg.dns) > maxLinkDNS {
			t.Fatalf("%+v", cfg)
		}
		for _, p := range cfg.addrs {
			if !usable(p.Addr()) || !p.IsValid() {
				t.Fatalf("address %v", p)
			}
		}
		for _, d := range cfg.dns {
			if !usable(d) {
				t.Fatalf("dns %v", d)
			}
		}
	})
}
