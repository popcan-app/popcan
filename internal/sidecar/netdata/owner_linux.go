//go:build linux

package netdata

import (
	"encoding/binary"
	"net/netip"
	"sync/atomic"

	"golang.org/x/sys/unix"
)

const (
	diagRecvBuf = 32 << 10
	diagMaxRead = 4096
)

var diagSeq atomic.Uint32

func diagTCP(peer, dst netip.AddrPort) (int, bool) {
	return diagQuery(unix.IPPROTO_TCP, peer, dst, false, netip.AddrPort{})
}

func diagUDP(peer netip.AddrPort) (int, bool) {
	if uid, ok := diagQuery(unix.IPPROTO_UDP, peer, netip.AddrPort{}, true, peer); ok {
		return uid, true
	}
	if peer.Addr().Unmap().Is4() {
		v6 := netip.AddrPortFrom(netip.AddrFrom16(peer.Addr().Unmap().As16()), peer.Port())
		return diagQuery(unix.IPPROTO_UDP, v6, netip.AddrPort{}, true, peer)
	}
	return -1, false
}

func diagQuery(proto uint8, peer, dst netip.AddrPort, dump bool, match netip.AddrPort) (int, bool) {
	fd, err := unix.Socket(unix.AF_NETLINK, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, unix.NETLINK_SOCK_DIAG)
	if err != nil {
		return -1, false
	}
	defer unix.Close(fd)
	tv := unix.Timeval{Usec: 500000}
	_ = unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &tv)
	seq := diagSeq.Add(1)
	req := diagRequest(proto, peer, dst, dump, seq)
	if peer.Addr().Is6() && !peer.Addr().Is4In6() || dump && peer.Addr().Is4In6() {
		req[16] = unix.AF_INET6
	}
	if err := unix.Sendto(fd, req, 0, &unix.SockaddrNetlink{Family: unix.AF_NETLINK}); err != nil {
		return -1, false
	}
	buf := make([]byte, diagRecvBuf)
	for range diagMaxRead {
		n, _, err := unix.Recvfrom(fd, buf, 0)
		if err != nil || n < 16 {
			return -1, false
		}
		if binary.NativeEndian.Uint32(buf[0:]) > uint32(n) {
			return -1, false
		}
		uid, res := diagParse(buf[:n], seq, match)
		switch res {
		case diagFound:
			return uid, true
		case diagDone:
			return -1, false
		}
		if !dump {
			return -1, false
		}
	}
	return -1, false
}
