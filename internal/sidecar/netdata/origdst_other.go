//go:build !linux

package netdata

import (
	"net"
	"net/netip"
)

func OriginalDst(net.Conn) (netip.AddrPort, error) { return netip.AddrPort{}, ErrNoOrigDst }
