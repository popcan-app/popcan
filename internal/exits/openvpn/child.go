package openvpn

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	ChildName     = "popcan-openvpn-tun"
	helloVersion  = 1
	maxHello      = 16 * 1024
	maxHelloVars  = 128
	maxHelloValue = 256
	maxLinkDNS    = 8
	helloTimeout  = 10 * time.Second
)

var ErrHello = errors.New("openvpn: invalid tun hello")

var helloVars = []string{
	"TUNTAP_DEV_TYPE", "TUNTAP_MTU", "ifconfig_local", "ifconfig_netmask", "ifconfig_remote",
	"ifconfig_ipv6_local", "ifconfig_ipv6_netbits",
}

type hello struct {
	V   int               `json:"v"`
	Env map[string]string `json:"env"`
}

type linkConfig struct {
	addrs []netip.Prefix
	mtu   int
	dns   []netip.Addr
}

func IsChild() bool { return filepath.Base(os.Args[0]) == ChildName }

func helloEnv(environ []string) map[string]string {
	env := map[string]string{}
	for _, kv := range environ {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || len(v) > maxHelloValue || len(env) >= maxHelloVars {
			continue
		}
		if slices.Contains(helloVars, k) || strings.HasPrefix(k, "foreign_option_") || strings.HasPrefix(k, "dns_server_") {
			env[k] = v
		}
	}
	return env
}

func Child() int {
	fd, err := strconv.Atoi(os.Getenv("TUNTAP_SOCKET_FD"))
	if err != nil || fd < 3 {
		return 2
	}
	msg, err := json.Marshal(hello{V: helloVersion, Env: helloEnv(os.Environ())})
	if err != nil || len(msg) >= maxHello {
		return 2
	}
	sock := filepath.Join(filepath.Dir(os.Args[0]), sockName)
	c, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: sock, Net: "unix"})
	if err != nil {
		return 1
	}
	defer func() { _ = c.Close() }()
	if _, _, err := c.WriteMsgUnix(append(msg, '\n'), syscall.UnixRights(fd), nil); err != nil {
		return 1
	}
	_ = syscall.Close(fd)
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	done := make(chan struct{})
	go func() {
		_, _ = io.Copy(io.Discard, c)
		close(done)
	}()
	select {
	case <-stop:
	case <-done:
	}
	return 0
}

func readHello(c *net.UnixConn) (net.Conn, linkConfig, error) {
	_ = c.SetReadDeadline(time.Now().Add(helloTimeout))
	defer func() { _ = c.SetReadDeadline(time.Time{}) }()
	buf := make([]byte, maxHello)
	oob := make([]byte, syscall.CmsgSpace(4*4))
	n, oobn, _, _, err := c.ReadMsgUnix(buf, oob)
	if err != nil {
		return nil, linkConfig{}, ErrHello
	}
	fds := rights(oob[:oobn])
	closeAll := func() {
		for _, fd := range fds {
			_ = syscall.Close(fd)
		}
	}
	for !bytes.Contains(buf[:n], []byte{'\n'}) {
		if n == len(buf) {
			closeAll()
			return nil, linkConfig{}, ErrHello
		}
		m, err := c.Read(buf[n:])
		if err != nil {
			closeAll()
			return nil, linkConfig{}, ErrHello
		}
		n += m
	}
	line, _, _ := bytes.Cut(buf[:n], []byte{'\n'})
	cfg, err := parseHello(line)
	if err != nil || len(fds) != 1 {
		closeAll()
		return nil, linkConfig{}, ErrHello
	}
	f := os.NewFile(uintptr(fds[0]), "openvpn-tun") //nolint:gosec // a descriptor received over SCM_RIGHTS
	pc, err := net.FileConn(f)
	_ = f.Close()
	if err != nil {
		return nil, linkConfig{}, ErrHello
	}
	if uc, ok := pc.(*net.UnixConn); !ok || !datagram(uc) {
		_ = pc.Close()
		return nil, linkConfig{}, ErrHello
	}
	return pc, cfg, nil
}

func datagram(c *net.UnixConn) bool {
	raw, err := c.SyscallConn()
	if err != nil {
		return false
	}
	typ := -1
	if raw.Control(func(fd uintptr) {
		typ, err = syscall.GetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_TYPE) //nolint:gosec // a socket descriptor
	}) != nil || err != nil {
		return false
	}
	return typ == syscall.SOCK_DGRAM
}

func rights(oob []byte) []int {
	msgs, err := syscall.ParseSocketControlMessage(oob)
	if err != nil {
		return nil
	}
	var fds []int
	for _, m := range msgs {
		if got, err := syscall.ParseUnixRights(&m); err == nil {
			fds = append(fds, got...)
		}
	}
	return fds
}

func usable(a netip.Addr) bool {
	return a.IsValid() && a.Zone() == "" && !a.IsUnspecified() && !a.IsMulticast() && !a.IsLoopback() && !a.Is4In6()
}

func parseHello(b []byte) (linkConfig, error) {
	var h hello
	cfg := linkConfig{mtu: defaultMTU}
	if len(b) >= maxHello || json.Unmarshal(b, &h) != nil || h.V != helloVersion || len(h.Env) > maxHelloVars {
		return cfg, ErrHello
	}
	env := h.Env
	if env["TUNTAP_DEV_TYPE"] != "tun" {
		return cfg, ErrHello
	}
	if v, ok := env["TUNTAP_MTU"]; ok {
		n, err := strconv.Atoi(v)
		if err != nil || n < 576 || n > 9000 {
			return cfg, ErrHello
		}
		cfg.mtu = n
	}
	if v, ok := env["ifconfig_local"]; ok {
		a, err := netip.ParseAddr(v)
		if err != nil || !a.Is4() || !usable(a) {
			return cfg, ErrHello
		}
		bits := 32
		if m, ok := env["ifconfig_netmask"]; ok {
			ma, err := netip.ParseAddr(m)
			if err != nil || !ma.Is4() {
				return cfg, ErrHello
			}
			ones, size := net.IPMask(ma.AsSlice()).Size()
			if size != 32 || ones < 1 {
				return cfg, ErrHello
			}
			bits = ones
		}
		cfg.addrs = append(cfg.addrs, netip.PrefixFrom(a, bits))
	}
	if v, ok := env["ifconfig_ipv6_local"]; ok {
		a, err := netip.ParseAddr(v)
		if err != nil || !a.Is6() || !usable(a) {
			return cfg, ErrHello
		}
		bits := 64
		if nb, ok := env["ifconfig_ipv6_netbits"]; ok {
			n, err := strconv.Atoi(nb)
			if err != nil || n < 1 || n > 128 {
				return cfg, ErrHello
			}
			bits = n
		}
		cfg.addrs = append(cfg.addrs, netip.PrefixFrom(a, bits))
	}
	if len(cfg.addrs) == 0 {
		return cfg, ErrHello
	}
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, envOrder)
	for _, k := range keys {
		var d string
		switch {
		case strings.HasPrefix(k, "foreign_option_"):
			f := strings.Fields(env[k])
			if len(f) == 3 && f[0] == "dhcp-option" && (f[1] == "DNS" || f[1] == "DNS6") {
				d = f[2]
			}
		case strings.HasPrefix(k, "dns_server_") && strings.Contains(k, "_address_"):
			d = env[k]
		}
		if d == "" {
			continue
		}
		a, err := netip.ParseAddr(d)
		if err != nil || !usable(a) || slices.Contains(cfg.dns, a) {
			continue
		}
		if len(cfg.dns) < maxLinkDNS {
			cfg.dns = append(cfg.dns, a)
		}
	}
	return cfg, nil
}

func envOrder(a, b string) int {
	pa, na := envKey(a)
	pb, nb := envKey(b)
	if pa != pb {
		return strings.Compare(pa, pb)
	}
	if na != nb {
		return na - nb
	}
	return strings.Compare(a, b)
}

func envKey(k string) (string, int) {
	base, num, ok := strings.CutLast(k, "_")
	if !ok {
		return k, 0
	}
	n, err := strconv.Atoi(num)
	if err != nil {
		return k, 0
	}
	return base, n
}
