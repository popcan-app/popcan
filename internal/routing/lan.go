package routing

import (
	"cmp"
	"net/netip"
	"slices"
	"strings"
)

const (
	LANAuto   = "auto"
	LANOff    = "off"
	LANCustom = "custom"
	MaxLAN    = 16
)

type Iface struct {
	Name     string
	Up       bool
	Loopback bool
	Prefixes []netip.Prefix
}

var (
	bridgePrefixes = []string{"docker", "br-", "veth", "cni", "flannel", "cali", "cilium", "vxlan", "podman"}
	sharedSpace    = netip.MustParsePrefix("100.64.0.0/10")
	uniqueLocal    = netip.MustParsePrefix("fc00::/7")
)

func PrivateLAN() []netip.Prefix {
	return []netip.Prefix{
		netip.MustParsePrefix("10.0.0.0/8"),
		sharedSpace,
		netip.MustParsePrefix("172.16.0.0/12"),
		netip.MustParsePrefix("192.168.0.0/16"),
		uniqueLocal,
	}
}

func (s Safety) LANMode() string { return cmp.Or(s.LAN, LANAuto) }

func (s Safety) CheckLAN() error {
	switch s.LANMode() {
	case LANAuto, LANOff:
		if len(s.LANSubnets) > MaxLAN {
			return ErrRule
		}
	case LANCustom:
		if len(s.LANSubnets) == 0 || len(s.LANSubnets) > MaxLAN {
			return ErrRule
		}
	default:
		return ErrRule
	}
	for _, v := range s.LANSubnets {
		if _, ok := LANPrefix(v); !ok {
			return ErrRule
		}
	}
	return nil
}

func LANPrefix(v string) (netip.Prefix, bool) {
	p, err := netip.ParsePrefix(strings.TrimSpace(v))
	if err != nil || len(v) > 64 {
		return netip.Prefix{}, false
	}
	p = p.Masked()
	a := p.Addr()
	if a.Zone() != "" || a.Is4In6() || a.IsLoopback() || a.IsUnspecified() || a.IsMulticast() || (a.Is4() && p.Bits() < 8) || (a.Is6() && p.Bits() < 16 && (p.Bits() < uniqueLocal.Bits() || !uniqueLocal.Contains(a))) {
		return netip.Prefix{}, false
	}
	return p, true
}

func DetectLAN(ifaces []Iface, exclude []netip.Prefix) []netip.Prefix {
	out := []netip.Prefix{}
	for _, in := range ifaces {
		name := strings.ToLower(in.Name)
		if !in.Up || in.Loopback || slices.ContainsFunc(bridgePrefixes, func(b string) bool { return strings.HasPrefix(name, b) }) {
			continue
		}
		for _, p := range in.Prefixes {
			p = netip.PrefixFrom(p.Addr().Unmap(), p.Bits()-unmapBits(p)).Masked()
			if !p.IsValid() || !p.Addr().IsPrivate() && !sharedSpace.Contains(p.Addr()) || slices.ContainsFunc(exclude, func(x netip.Prefix) bool { return x.Overlaps(p) }) {
				continue
			}
			if q, ok := LANPrefix(p.String()); ok {
				out = append(out, q)
			}
		}
	}
	return sortedPrefixes(out, MaxLAN)
}

func unmapBits(p netip.Prefix) int {
	if p.Addr().Is4In6() && p.Bits() >= 96 {
		return 96
	}
	return 0
}

func (s Safety) LANPrefixes(detected []netip.Prefix) []netip.Prefix {
	switch s.LANMode() {
	case LANOff:
		return []netip.Prefix{}
	case LANCustom:
		out := []netip.Prefix{}
		for _, v := range s.LANSubnets {
			if p, ok := LANPrefix(v); ok {
				out = append(out, p)
			}
		}
		return sortedPrefixes(out, MaxLAN)
	}
	return sortedPrefixes(slices.Clone(detected), MaxLAN)
}

func sortedPrefixes(in []netip.Prefix, limit int) []netip.Prefix {
	slices.SortFunc(in, func(a, b netip.Prefix) int {
		return cmp.Or(a.Addr().Compare(b.Addr()), cmp.Compare(a.Bits(), b.Bits()))
	})
	in = slices.Compact(in)
	if len(in) > limit {
		in = in[:limit]
	}
	return in
}

// maxOwn leaves room in MaxLAN for every private range.
const maxOwn = 8

// PublicOwn are those of a machine's own addresses that everybody on the internet reaches too, IPv4 first: the phone has no IPv6.
func PublicOwn(list []netip.Addr) []netip.Prefix {
	out := []netip.Prefix{}
	for _, a := range list {
		a = a.WithZone("").Unmap()
		if a.IsGlobalUnicast() && !a.IsPrivate() && !sharedSpace.Contains(a) {
			out = append(out, netip.PrefixFrom(a, a.BitLen()))
		}
	}
	return sortedPrefixes(out, maxOwn)
}
