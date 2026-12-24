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

var nat64 = netip.MustParsePrefix("64:ff9b::/96")

var reserved = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("240.0.0.0/4"),
	nat64,
	netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("fc00::/7"),
}

// target is the IPv4 address a mapped or translated IPv6 one stands for.
func target(a netip.Addr) netip.Addr {
	if b := a.As16(); nat64.Contains(a) {
		return netip.AddrFrom4([4]byte(b[12:]))
	}
	return a.Unmap()
}

func never(a netip.Addr) bool {
	return a.IsLinkLocalUnicast() || a.IsMulticast() || a.IsUnspecified() || a == broadcast || slices.Contains(metadata, a)
}

// Allows says whether a connection under p may open to a.
func (p Policy) Allows(a netip.Addr) bool {
	if !a.IsValid() {
		return false
	}
	a = a.WithZone("").Unmap()
	t := target(a)
	if never(t) {
		return false
	}
	near := t.IsLoopback() || t.IsPrivate()
	switch p {
	case Public:
		return !near && !slices.ContainsFunc(reserved, func(r netip.Prefix) bool { return r.Contains(a) })
	case Network:
		return !t.IsLoopback()
	case Home:
		return true
	case Near:
		return near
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
