// Package dialguard decides which addresses the server's own outgoing connections may open.
package dialguard

import (
	"net/netip"
	"slices"
	"syscall"
)

// Policy names what a kind of connection may reach. The zero value reaches nothing, and no policy reaches cloud
// metadata, link-local, multicast, broadcast or unspecified addresses.
type Policy int

const (
	nothing Policy = iota
	// Public is the internet alone.
	Public
	// Network is the internet and the home network, but not this machine.
	Network
	// Home is the internet, the home network and this machine.
	Home
	// Near is the home network and this machine alone.
	Near
)

// metadata are the cloud metadata addresses that are not link-local.
var metadata = []netip.Addr{netip.MustParseAddr("fd00:ec2::254"), netip.MustParseAddr("100.100.100.200")}

var tcp = []string{"tcp", "tcp4", "tcp6"}

var broadcast = netip.AddrFrom4([4]byte{255, 255, 255, 255})

var (
	nat64      = netip.MustParsePrefix("64:ff9b::/96")
	localNAT64 = netip.MustParsePrefix("64:ff9b:1::/48")
	sixToFour  = netip.MustParsePrefix("2002::/16")
	teredo     = netip.MustParsePrefix("2001::/32")
	compatible = netip.MustParsePrefix("::/96")
	translated = netip.MustParsePrefix("::ffff:0:0:0/96")
)

var reserved = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("240.0.0.0/4"),
	nat64,
	localNAT64,
	sixToFour,
	teredo,
	compatible,
	translated,
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("fc00::/7"),
	netip.MustParsePrefix("fec0::/10"),
}

// target is the IPv4 address a mapped or translated IPv6 one stands for.
func target(a netip.Addr) netip.Addr {
	if b := a.As16(); nat64.Contains(a) {
		return netip.AddrFrom4([4]byte(b[12:]))
	}
	return a.Unmap()
}

// stands are all the addresses a connection to a may end at: a itself and every IPv4 one its form can hold.
func stands(a netip.Addr) []netip.Addr {
	out := []netip.Addr{a, target(a)}
	if !a.Is6() {
		return out
	}
	b := a.As16()
	v4 := func(i, j, k, l int) netip.Addr { return netip.AddrFrom4([4]byte{b[i], b[j], b[k], b[l]}) }
	last := v4(12, 13, 14, 15)
	switch {
	case sixToFour.Contains(a):
		out = append(out, v4(2, 3, 4, 5))
	case teredo.Contains(a):
		out = append(out, v4(4, 5, 6, 7), netip.AddrFrom4([4]byte{^b[12], ^b[13], ^b[14], ^b[15]}))
	case translated.Contains(a), compatible.Contains(a):
		out = append(out, last)
	case localNAT64.Contains(a):
		// RFC 6052 puts the IPv4 address where the length of the network's own prefix says, which is not known here.
		held := slices.DeleteFunc([]netip.Addr{v4(6, 7, 9, 10), v4(7, 9, 10, 11), v4(9, 10, 11, 12), last}, netip.Addr.IsUnspecified)
		if len(held) == 0 {
			held = []netip.Addr{last}
		}
		out = append(out, held...)
	}
	// ISATAP, under any prefix.
	if b[8]&^2 == 0 && b[9] == 0 && b[10] == 0x5e && b[11] == 0xfe {
		out = append(out, last)
	}
	return out
}

// Within says whether a, or an IPv4 address inside it, belongs to one of nets.
func Within(nets []netip.Prefix, a netip.Addr) bool {
	return a.IsValid() && anyIn(nets, stands(a.WithZone("").Unmap()))
}

func anyIn(nets []netip.Prefix, as []netip.Addr) bool {
	return slices.ContainsFunc(nets, func(p netip.Prefix) bool { return slices.ContainsFunc(as, p.Contains) })
}

func near(a netip.Addr) bool { return a.IsLoopback() || a.IsPrivate() }

func never(a netip.Addr) bool {
	return a.IsLinkLocalUnicast() || a.IsMulticast() || a.IsUnspecified() || a == broadcast || slices.Contains(metadata, a)
}

// Allows says whether a connection under p may open to a.
func (p Policy) Allows(a netip.Addr) bool {
	if !a.IsValid() {
		return false
	}
	a = a.WithZone("").Unmap()
	all := stands(a)
	if slices.ContainsFunc(all, never) {
		return false
	}
	switch p {
	case Public:
		return !slices.ContainsFunc(all, near) && !anyIn(reserved, all)
	case Network:
		return !slices.ContainsFunc(all, netip.Addr.IsLoopback)
	case Home:
		return true
	case Near:
		return near(target(a))
	}
	return false
}

// Control is the net.Dialer.Control that answers refused for an address p does not allow. It sees the address a
// connection is about to open, so DNS cannot get around it.
func (p Policy) Control(refused error) func(network, address string, _ syscall.RawConn) error {
	return Control(p.Allows, refused)
}

// Control is Policy.Control for a rule of the caller's own; a nil rule allows nothing.
func Control(allow func(netip.Addr) bool, refused error) func(network, address string, _ syscall.RawConn) error {
	return func(network, address string, _ syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil || !slices.Contains(tcp, network) || allow == nil || !allow(ap.Addr()) {
			return refused
		}
		return nil
	}
}
