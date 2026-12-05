package mitm

import (
	"net"
	"net/netip"

	"golang.org/x/sys/unix"
)

func OriginalDst(c net.Conn) (string, error) {
	tc, ok := c.(*net.TCPConn)
	if !ok {
		return "", ErrNoOrigDst
	}
	rc, err := tc.SyscallConn()
	if err != nil {
		return "", err
	}
	var m *unix.IPv6Mreq
	var serr error
	err = rc.Control(func(fd uintptr) {
		m, serr = unix.GetsockoptIPv6Mreq(int(fd), unix.IPPROTO_IP, unix.SO_ORIGINAL_DST) //nolint:gosec // fd fits in int
	})
	if err != nil || serr != nil {
		return "", ErrNoOrigDst
	}
	a := m.Multiaddr
	port := uint16(a[2])<<8 | uint16(a[3])
	return netip.AddrPortFrom(netip.AddrFrom4([4]byte{a[4], a[5], a[6], a[7]}), port).String(), nil
}
