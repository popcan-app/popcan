package wireguard

import (
	"context"
	"errors"
	"net/netip"
	"os"
	"sync"
	"syscall"

	"golang.zx2c4.com/wireguard/tun"
	"gvisor.dev/gvisor/pkg/buffer"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/link/channel"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv6"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport/icmp"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
)

const (
	nicID    = 1
	tunQueue = 1024
)

var errTun = errors.New("wireguard: the network stack refused the config")

type netTun struct {
	ep      *channel.Endpoint
	stack   *stack.Stack
	notify  *channel.NotificationHandle
	events  chan tun.Event
	packets chan *buffer.View
	done    chan struct{}
	once    sync.Once
	mtu     int
}

func newTun(addrs []netip.Addr, mtu int) (*netTun, error) {
	t := &netTun{
		ep: channel.New(tunQueue, uint32(mtu), ""),
		stack: stack.New(stack.Options{
			NetworkProtocols:   []stack.NetworkProtocolFactory{ipv4.NewProtocol, ipv6.NewProtocol},
			TransportProtocols: []stack.TransportProtocolFactory{tcp.NewProtocol, icmp.NewProtocol4, icmp.NewProtocol6},
			HandleLocal:        true,
		}),
		events: make(chan tun.Event, 1), packets: make(chan *buffer.View), done: make(chan struct{}), mtu: mtu,
	}
	t.notify = t.ep.AddNotify(t)
	if err := t.configure(addrs); err != nil {
		_ = t.Close()
		return nil, err
	}
	t.events <- tun.EventUp
	return t, nil
}

func (t *netTun) configure(addrs []netip.Addr) error {
	sack := tcpip.TCPSACKEnabled(true)
	if t.stack.SetTransportProtocolOption(tcp.ProtocolNumber, &sack) != nil || t.stack.CreateNIC(nicID, t.ep) != nil {
		return errTun
	}
	for _, a := range addrs {
		proto, all := protocol(a)
		pa := tcpip.ProtocolAddress{Protocol: proto, AddressWithPrefix: tcpip.AddrFromSlice(a.AsSlice()).WithPrefix()}
		if t.stack.AddProtocolAddress(nicID, pa, stack.AddressProperties{}) != nil {
			return errTun
		}
		t.stack.AddRoute(tcpip.Route{Destination: all, NIC: nicID})
	}
	return nil
}

func protocol(a netip.Addr) (tcpip.NetworkProtocolNumber, tcpip.Subnet) {
	if a.Is4() {
		return ipv4.ProtocolNumber, header.IPv4EmptySubnet
	}
	return ipv6.ProtocolNumber, header.IPv6EmptySubnet
}

func (t *netTun) dial(ctx context.Context, to netip.AddrPort) (*gonet.TCPConn, error) {
	proto, _ := protocol(to.Addr())
	return gonet.DialContextTCP(ctx, t.stack, tcpip.FullAddress{NIC: nicID, Addr: tcpip.AddrFromSlice(to.Addr().AsSlice()), Port: to.Port()}, proto)
}

func (t *netTun) WriteNotify() {
	pkt := t.ep.Read()
	if pkt == nil {
		return
	}
	v := pkt.ToView()
	pkt.DecRef()
	select {
	case t.packets <- v:
	case <-t.done:
		v.Release()
	}
}

func (t *netTun) Read(bufs [][]byte, sizes []int, offset int) (int, error) {
	select {
	case <-t.done:
		return 0, os.ErrClosed
	case v := <-t.packets:
		defer v.Release()
		n, err := v.Read(bufs[0][offset:])
		if err != nil {
			return 0, err
		}
		sizes[0] = n
		return 1, nil
	}
}

func (t *netTun) Write(bufs [][]byte, offset int) (int, error) {
	for _, b := range bufs {
		packet := b[offset:]
		if len(packet) == 0 {
			continue
		}
		var proto tcpip.NetworkProtocolNumber
		switch packet[0] >> 4 {
		case 4:
			proto = header.IPv4ProtocolNumber
		case 6:
			proto = header.IPv6ProtocolNumber
		default:
			return 0, syscall.EAFNOSUPPORT
		}
		pkt := stack.NewPacketBuffer(stack.PacketBufferOptions{Payload: buffer.MakeWithData(packet)})
		t.ep.InjectInbound(proto, pkt)
		pkt.DecRef()
	}
	return len(bufs), nil
}

func (t *netTun) Close() error {
	t.once.Do(func() {
		close(t.done)
		t.stack.RemoveNIC(nicID)
		t.stack.Close()
		t.ep.RemoveNotify(t.notify)
		t.ep.Close()
		close(t.events)
	})
	return nil
}

func (t *netTun) Name() (string, error)    { return "popcan", nil }
func (t *netTun) File() *os.File           { return nil }
func (t *netTun) Events() <-chan tun.Event { return t.events }
func (t *netTun) MTU() (int, error)        { return t.mtu, nil }
func (t *netTun) BatchSize() int           { return 1 }
