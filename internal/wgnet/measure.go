package wgnet

import (
	"net/netip"
	"time"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/checksum"
	"gvisor.dev/gvisor/pkg/tcpip/header"
)

type measured struct {
	id uint16
	at time.Time
}

// Measure asks an IPv4 address for a packet of the full size there and back. An answer to another id than that of the
// last call counts for nothing.
func (t *Tun) Measure(to netip.Addr, id uint16) {
	t.mu.Lock()
	if m, ok := t.measured[to]; !ok || m.id != id {
		t.measured[to] = measured{id: id}
	}
	t.mu.Unlock()
	select {
	case t.probes <- echo(t.addrs[0], to, id, t.mtu):
	default:
	}
}

// Measured is when the last packet of the full size came back from an address, or zero.
func (t *Tun) Measured(from netip.Addr) time.Time {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.measured[from].at
}

func echo(from, to netip.Addr, id uint16, size int) []byte {
	b := make([]byte, size)
	ip := header.IPv4(b)
	ip.Encode(&header.IPv4Fields{
		TotalLength: uint16(size), TTL: 64, Protocol: uint8(header.ICMPv4ProtocolNumber), //nolint:gosec // size is the MTU
		SrcAddr: tcpip.AddrFromSlice(from.AsSlice()), DstAddr: tcpip.AddrFromSlice(to.AsSlice()),
	})
	ip.SetChecksum(^ip.CalculateChecksum())
	icmp := header.ICMPv4(b[header.IPv4MinimumSize:])
	icmp.SetType(header.ICMPv4Echo)
	icmp.SetIdent(id)
	icmp.SetChecksum(header.ICMPv4Checksum(icmp, checksum.Checksum(icmp.Payload(), 0)))
	return b
}

// answer says whether a packet is one that Measure asked for.
func (t *Tun) answer(packet []byte) bool {
	ip := header.IPv4(packet)
	if len(packet) != t.mtu || packet[0] != header.IPv4Version<<4|header.IPv4MinimumSize/4 || ip.TransportProtocol() != header.ICMPv4ProtocolNumber {
		return false
	}
	icmp := header.ICMPv4(packet[header.IPv4MinimumSize:])
	if icmp.Type() != header.ICMPv4EchoReply {
		return false
	}
	from := netip.AddrFrom4([4]byte(packet[12:16]))
	t.mu.Lock()
	defer t.mu.Unlock()
	if m, ok := t.measured[from]; ok && m.id == icmp.Ident() {
		m.at = time.Now()
		t.measured[from] = m
	}
	return true
}
