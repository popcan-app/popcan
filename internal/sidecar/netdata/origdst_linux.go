//go:build linux

package netdata

import (
	"encoding/binary"
	"net"
	"net/netip"

	"golang.org/x/sys/unix"
)

const ip6tSoOriginalDst = 80

func OriginalDst(c net.Conn) (netip.AddrPort, error) {
	tc, ok := c.(*net.TCPConn)
	if !ok {
		return netip.AddrPort{}, ErrNoOrigDst
	}
	local, ok := tc.LocalAddr().(*net.TCPAddr)
	if !ok {
		return netip.AddrPort{}, ErrNoOrigDst
	}
	rc, err := tc.SyscallConn()
	if err != nil {
		return netip.AddrPort{}, ErrNoOrigDst
	}
	var out netip.AddrPort
	var serr error
	v4 := local.IP.To4() != nil
	err = rc.Control(func(fd uintptr) {
		if v4 {
			m, err := unix.GetsockoptIPv6Mreq(int(fd), unix.IPPROTO_IP, unix.SO_ORIGINAL_DST) //nolint:gosec // fd fits in int
			if err != nil {
				serr = err
				return
			}
			a := m.Multiaddr
			out = netip.AddrPortFrom(netip.AddrFrom4([4]byte{a[4], a[5], a[6], a[7]}), binary.BigEndian.Uint16(a[2:4]))
			return
		}
		m, err := unix.GetsockoptIPv6MTUInfo(int(fd), unix.IPPROTO_IPV6, ip6tSoOriginalDst) //nolint:gosec // fd fits in int
		if err != nil {
			serr = err
			return
		}
		var p [2]byte
		binary.NativeEndian.PutUint16(p[:], m.Addr.Port)
		out = netip.AddrPortFrom(netip.AddrFrom16(m.Addr.Addr), binary.BigEndian.Uint16(p[:]))
	})
	if err != nil || serr != nil || !out.IsValid() {
		return netip.AddrPort{}, ErrNoOrigDst
	}
	return out, nil
}
