package wireguard

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/exits"
)

const (
	defaultMTU       = 1420
	defaultKeepalive = 25
	maxAddresses     = 8
	maxAllowed       = 64
	maxDNS           = 8
)

type config struct {
	private   string
	peer      string
	psk       string
	host      string
	port      uint16
	addrs     []netip.Addr
	allowed   []netip.Prefix
	dns       []netip.Addr
	mtu       int
	keepalive int
}

func hexKey(s string) (string, bool) {
	b, err := base64.StdEncoding.Strict().DecodeString(s)
	if err != nil || len(b) != 32 {
		return "", false
	}
	return hex.EncodeToString(b), true
}

func parse(s exits.Spec) (config, error) {
	w := s.WireGuard
	var c config
	var ok bool
	if s.Kind != exits.KindWireGuard {
		return c, exits.ErrSpec
	}
	if c.private, ok = hexKey(w.PrivateKey); !ok {
		return c, exits.ErrSpec
	}
	if c.peer, ok = hexKey(w.PeerKey); !ok {
		return c, exits.ErrSpec
	}
	if w.PresharedKey != "" {
		if c.psk, ok = hexKey(w.PresharedKey); !ok {
			return c, exits.ErrSpec
		}
	}
	if !endpoint(w.Endpoint, &c) {
		return c, exits.ErrSpec
	}
	if len(w.Addresses) == 0 || len(w.Addresses) > maxAddresses || len(w.AllowedIPs) == 0 || len(w.AllowedIPs) > maxAllowed || len(w.DNS) > maxDNS {
		return c, exits.ErrSpec
	}
	for _, a := range w.Addresses {
		addr, ok := prefixOrAddr(a)
		if !ok || !addr.Addr().IsValid() || addr.Addr().IsUnspecified() || addr.Addr().IsMulticast() || addr.Addr().IsLoopback() || slices.Contains(c.addrs, addr.Addr()) {
			return c, exits.ErrSpec
		}
		c.addrs = append(c.addrs, addr.Addr())
	}
	for _, a := range w.AllowedIPs {
		p, ok := prefixOrAddr(a)
		if !ok {
			return c, exits.ErrSpec
		}
		c.allowed = append(c.allowed, p.Masked())
	}
	for _, d := range w.DNS {
		a, err := netip.ParseAddr(d)
		if err != nil || a.Zone() != "" || a.IsUnspecified() || a.IsMulticast() {
			return c, exits.ErrSpec
		}
		c.dns = append(c.dns, a.Unmap())
	}
	switch {
	case w.MTU == 0:
		c.mtu = defaultMTU
	case w.MTU >= 576 && w.MTU <= 9000:
		c.mtu = w.MTU
	default:
		return c, exits.ErrSpec
	}
	switch {
	case w.Keepalive == 0:
		c.keepalive = defaultKeepalive
	case w.Keepalive > 0 && w.Keepalive <= 65535:
		c.keepalive = w.Keepalive
	default:
		return c, exits.ErrSpec
	}
	return c, nil
}

func prefixOrAddr(s string) (netip.Prefix, bool) {
	if p, err := netip.ParsePrefix(s); err == nil {
		if p.Addr().Is4In6() {
			if p.Bits() < 96 {
				return netip.Prefix{}, false
			}
			return netip.PrefixFrom(p.Addr().Unmap(), p.Bits()-96), p.Addr().Zone() == ""
		}
		return p, p.Addr().Zone() == ""
	}
	a, err := netip.ParseAddr(s)
	if err != nil || a.Zone() != "" {
		return netip.Prefix{}, false
	}
	a = a.Unmap()
	return netip.PrefixFrom(a, a.BitLen()), true
}

func endpoint(ep string, c *config) bool {
	i := strings.LastIndexByte(ep, ':')
	if i <= 0 {
		return false
	}
	host, port := ep[:i], ep[i+1:]
	if strings.HasPrefix(host, "[") {
		if !strings.HasSuffix(host, "]") {
			return false
		}
		host = host[1 : len(host)-1]
	}
	p, err := strconv.Atoi(port)
	if err != nil || p < 1 || p > 65535 || host == "" || len(host) > 253 {
		return false
	}
	c.port = uint16(p)
	if a, err := netip.ParseAddr(host); err == nil {
		if a.Zone() != "" || a.IsUnspecified() || a.IsMulticast() {
			return false
		}
		c.host = a.Unmap().String()
		return true
	}
	for i := range len(host) {
		ch := host[i]
		if !(ch == '.' || ch == '-' || ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9') { //nolint:staticcheck // reads as the allowed set
			return false
		}
	}
	c.host = strings.ToLower(host)
	return true
}

func (c config) uapi(endpoint netip.AddrPort) string {
	var b strings.Builder
	fmt.Fprintf(&b, "private_key=%s\nreplace_peers=true\npublic_key=%s\n", c.private, c.peer)
	if c.psk != "" {
		fmt.Fprintf(&b, "preshared_key=%s\n", c.psk)
	}
	fmt.Fprintf(&b, "endpoint=%s\npersistent_keepalive_interval=%d\nreplace_allowed_ips=true\n", endpoint, c.keepalive)
	for _, p := range c.allowed {
		fmt.Fprintf(&b, "allowed_ip=%s\n", p)
	}
	return b.String()
}

func (c config) fingerprint() string {
	h := sha256.New()
	fmt.Fprintf(h, "%s|%s|%s|%s|%d|%v|%v|%v|%d|%d", c.private, c.peer, c.psk, c.host, c.port, c.addrs, c.allowed, c.dns, c.mtu, c.keepalive)
	return hex.EncodeToString(h.Sum(nil))
}

func (c config) routes(a netip.Addr) bool {
	for _, p := range c.allowed {
		if p.Contains(a) {
			return true
		}
	}
	return false
}
