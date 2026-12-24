package app

import (
	"encoding/hex"
	"net/netip"
	"os"
	"strings"
)

// hostProxy recognises a proxy on this host: it comes from loopback or, when the server runs in a container, from the
// gateway of the container's network.
func hostProxy(readFile func(string) ([]byte, error), stat func(string) (os.FileInfo, error)) func(netip.Addr) bool {
	container := inContainer(stat)
	return func(peer netip.Addr) bool {
		if peer.IsLoopback() {
			return true
		}
		if !container {
			return false
		}
		b, err := readFile("/proc/net/route")
		return err == nil && peer == defaultGateway(string(b))
	}
}

func defaultGateway(routes string) netip.Addr {
	for line := range strings.Lines(routes) {
		f := strings.Fields(line)
		if len(f) < 8 || f[1] != "00000000" || f[7] != "00000000" {
			continue
		}
		if b, err := hex.DecodeString(f[2]); err == nil && len(b) == 4 && f[2] != "00000000" {
			return netip.AddrFrom4([4]byte{b[3], b[2], b[1], b[0]})
		}
	}
	return netip.Addr{}
}
