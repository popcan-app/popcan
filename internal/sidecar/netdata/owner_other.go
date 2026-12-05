//go:build !linux

package netdata

import "net/netip"

func diagTCP(netip.AddrPort, netip.AddrPort) (int, bool) { return -1, false }

func diagUDP(netip.AddrPort) (int, bool) { return -1, false }
