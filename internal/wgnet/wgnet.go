// Package wgnet is a network stack in this process behind a WireGuard device: no root, no interface of the kernel.
package wgnet

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"os"
	"slices"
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
	NIC      = 1
	tunQueue = 1024
)

var (
	errStack  = errors.New("wgnet: the network stack refused the config")
	errListen = errors.New("wgnet: the port is taken or the address is not this end's")
)

type Tun struct {
	ep      *channel.Endpoint
	stack   *stack.Stack
	notify  *channel.NotificationHandle
	events  chan tun.Event
	packets chan *buffer.View
	done    chan struct{}
	once    sync.Once
	mtu     int
	addrs   []netip.Addr
}

func New(addrs []netip.Addr, mtu int) (*Tun, error) {
	t := &Tun{
		ep: channel.New(tunQueue, uint32(mtu), ""),
		stack: stack.New(stack.Options{
			NetworkProtocols:   []stack.NetworkProtocolFactory{ipv4.NewProtocol, ipv6.NewProtocol},
			TransportProtocols: []stack.TransportProtocolFactory{tcp.NewProtocol, icmp.NewProtocol4, icmp.NewProtocol6},
			HandleLocal:        true,
		}),
		events: make(chan tun.Event, 1), packets: make(chan *buffer.View), done: make(chan struct{}), mtu: mtu, addrs: slices.Clone(addrs),
	}
	t.notify = t.ep.AddNotify(t)
	if err := t.configure(addrs); err != nil {
		_ = t.Close()
		return nil, err
	}
	t.events <- tun.EventUp
	return t, nil
}

func (t *Tun) configure(addrs []netip.Addr) error {
	sack := tcpip.TCPSACKEnabled(true)
	if t.stack.SetTransportProtocolOption(tcp.ProtocolNumber, &sack) != nil || t.stack.CreateNIC(NIC, t.ep) != nil {
		return errStack
	}
	for _, a := range addrs {
		proto, all := protocol(a)
		pa := tcpip.ProtocolAddress{Protocol: proto, AddressWithPrefix: tcpip.AddrFromSlice(a.AsSlice()).WithPrefix()}
		if t.stack.AddProtocolAddress(NIC, pa, stack.AddressProperties{}) != nil {
			return errStack
		}
		t.stack.AddRoute(tcpip.Route{Destination: all, NIC: NIC})
	}
	return nil
}

func protocol(a netip.Addr) (tcpip.NetworkProtocolNumber, tcpip.Subnet) {
	if a.Is4() {
		return ipv4.ProtocolNumber, header.IPv4EmptySubnet
	}
	return ipv6.ProtocolNumber, header.IPv6EmptySubnet
}

func (t *Tun) Dial(ctx context.Context, to netip.AddrPort) (net.Conn, error) {
	proto, _ := protocol(to.Addr())
	c, err := gonet.DialContextTCP(ctx, t.stack, tcpip.FullAddress{NIC: NIC, Addr: tcpip.AddrFromSlice(to.Addr().AsSlice()), Port: to.Port()}, proto)
	if err != nil {
		return nil, err
	}
	return c, nil
}

func (t *Tun) Listen(at netip.AddrPort) (net.Listener, error) {
	if !slices.Contains(t.addrs, at.Addr()) {
		return nil, errListen
	}
	proto, _ := protocol(at.Addr())
	l, err := gonet.ListenTCP(t.stack, tcpip.FullAddress{NIC: NIC, Addr: tcpip.AddrFromSlice(at.Addr().AsSlice()), Port: at.Port()}, proto)
	if err != nil {
		return nil, errListen
	}
	return l, nil
}

// Stack is for what the stack can do and Tun does not.
func (t *Tun) Stack() *stack.Stack { return t.stack }

func (t *Tun) WriteNotify() {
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

func (t *Tun) Read(bufs [][]byte, sizes []int, offset int) (int, error) {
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

func (t *Tun) Write(bufs [][]byte, offset int) (int, error) {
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

func (t *Tun) Close() error {
	t.once.Do(func() {
		close(t.done)
		t.stack.RemoveNIC(NIC)
		t.stack.Close()
		t.ep.RemoveNotify(t.notify)
		t.ep.Close()
		close(t.events)
	})
	return nil
}

func (t *Tun) Name() (string, error)    { return "popcan", nil }
func (t *Tun) File() *os.File           { return nil }
func (t *Tun) Events() <-chan tun.Event { return t.events }
func (t *Tun) MTU() (int, error)        { return t.mtu, nil }
func (t *Tun) BatchSize() int           { return 1 }
