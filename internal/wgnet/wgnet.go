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
	"time"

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
	"gvisor.dev/gvisor/pkg/waiter"

	"github.com/popcan-app/popcan/internal/wgnet/tcp"
)

const (
	NIC      = 1
	tunQueue = 1024
	backlog  = 64
	probing  = 32

	retransmit  = 3 * time.Second
	retransmits = 40
	keepIdle    = 30 * time.Second
	keepEvery   = 3 * time.Second
)

var (
	errStack = errors.New("wgnet: the network stack refused the config")
	// ErrRefused is a port nobody listens at.
	ErrRefused = errors.New("wgnet: the connection was refused")

	errListen = errors.New("wgnet: the port is taken or the address is not this end's")
)

type Tun struct {
	ep      *channel.Endpoint
	stack   *stack.Stack
	notify  *channel.NotificationHandle
	events  chan tun.Event
	packets chan *stack.PacketBuffer
	done    chan struct{}
	once    sync.Once
	// order keeps the packets of the stack in their order between ep and packets.
	order  sync.Mutex
	probes chan []byte
	mtu    int
	addrs  []netip.Addr
	steady bool

	mu       sync.Mutex
	measured map[netip.Addr]measured
}

func New(addrs []netip.Addr, mtu int) (*Tun, error) { return newTun(addrs, mtu, tcp.NewProtocol) }

func newTun(addrs []netip.Addr, mtu int, protocol stack.TransportProtocolFactory) (*Tun, error) {
	t := &Tun{
		ep: channel.New(tunQueue, uint32(mtu), ""),
		stack: stack.New(stack.Options{
			NetworkProtocols:   []stack.NetworkProtocolFactory{ipv4.NewProtocol, ipv6.NewProtocol},
			TransportProtocols: []stack.TransportProtocolFactory{protocol, icmp.NewProtocol4, icmp.NewProtocol6},
			HandleLocal:        true,
		}),
		events: make(chan tun.Event), packets: make(chan *stack.PacketBuffer, tunQueue), done: make(chan struct{}), mtu: mtu, addrs: slices.Clone(addrs),
		probes: make(chan []byte, probing), measured: map[netip.Addr]measured{},
	}
	t.notify = t.ep.AddNotify(t)
	if err := t.configure(addrs); err != nil {
		_ = t.Close()
		return nil, err
	}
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

// Steady is for a tunnel whose both ends are ours: a connection outlives a cut of about two minutes, is back within
// retransmit after it, and ends when the other end forgot it. TCP hands over large pieces that are cut into packets once.
// It comes before the first connection.
func (t *Tun) Steady() error {
	rto, retries := tcpip.TCPMaxRTOOption(retransmit), tcpip.TCPMaxRetriesOption(retransmits)
	if t.stack.SetTransportProtocolOption(tcp.ProtocolNumber, &rto) != nil || t.stack.SetTransportProtocolOption(tcp.ProtocolNumber, &retries) != nil {
		return errStack
	}
	t.ep.SupportedGSOKind = stack.GVisorGSOSupported
	t.steady = true
	return nil
}

func (t *Tun) keep(ep tcpip.Endpoint) {
	if !t.steady {
		return
	}
	idle, interval := tcpip.KeepaliveIdleOption(keepIdle), tcpip.KeepaliveIntervalOption(keepEvery)
	_ = ep.SetSockOpt(&idle)
	_ = ep.SetSockOpt(&interval)
	_ = ep.SetSockOptInt(tcpip.KeepaliveCountOption, retransmits)
	ep.SocketOptions().SetKeepAlive(true)
}

func (t *Tun) Dial(ctx context.Context, to netip.AddrPort) (net.Conn, error) {
	proto, _ := protocol(to.Addr())
	queue := new(waiter.Queue)
	ep, failed := t.stack.NewEndpoint(tcp.ProtocolNumber, proto, queue)
	if failed != nil {
		return nil, errors.New(failed.String())
	}
	entry, ready := waiter.NewChannelEntry(waiter.WritableEvents)
	queue.EventRegister(&entry)
	defer queue.EventUnregister(&entry)
	failed = ep.Connect(tcpip.FullAddress{NIC: NIC, Addr: tcpip.AddrFromSlice(to.Addr().AsSlice()), Port: to.Port()})
	if _, started := failed.(*tcpip.ErrConnectStarted); started {
		select {
		case <-ctx.Done():
			ep.Close()
			return nil, ctx.Err()
		case <-ready:
		}
		failed = ep.LastError()
	}
	if failed != nil {
		ep.Close()
		if _, refused := failed.(*tcpip.ErrConnectionRefused); refused {
			return nil, ErrRefused
		}
		return nil, errors.New(failed.String())
	}
	t.keep(ep)
	return gonet.NewTCPConn(queue, ep), nil
}

func (t *Tun) Listen(at netip.AddrPort) (net.Listener, error) {
	if !slices.Contains(t.addrs, at.Addr()) {
		return nil, errListen
	}
	proto, _ := protocol(at.Addr())
	queue := new(waiter.Queue)
	ep, failed := t.stack.NewEndpoint(tcp.ProtocolNumber, proto, queue)
	if failed != nil {
		return nil, errListen
	}
	if ep.Bind(tcpip.FullAddress{NIC: NIC, Addr: tcpip.AddrFromSlice(at.Addr().AsSlice()), Port: at.Port()}) != nil || ep.Listen(backlog) != nil {
		ep.Close()
		return nil, errListen
	}
	return gonet.NewTCPListener(t.stack, queue, listening{Endpoint: ep, tun: t}), nil
}

type listening struct {
	tcpip.Endpoint
	tun *Tun
}

func (l listening) Accept(from *tcpip.FullAddress) (tcpip.Endpoint, *waiter.Queue, tcpip.Error) {
	ep, queue, failed := l.Endpoint.Accept(from)
	if failed == nil {
		l.tun.keep(ep)
	}
	return ep, queue, failed
}

// Stack is for what the stack can do and Tun does not.
func (t *Tun) Stack() *stack.Stack { return t.stack }

func (t *Tun) WriteNotify() {
	t.order.Lock()
	defer t.order.Unlock()
	pkt := t.ep.Read()
	if pkt == nil {
		return
	}
	select {
	case t.packets <- pkt:
	case <-t.done:
		pkt.DecRef()
	}
}

func (t *Tun) Read(bufs [][]byte, sizes []int, offset int) (int, error) {
	select {
	case <-t.done:
		return 0, os.ErrClosed
	case pkt := <-t.packets:
		sizes[0] = take(pkt, bufs[0][offset:])
		return 1, nil
	case probe := <-t.probes:
		sizes[0] = copy(bufs[0][offset:], probe)
		return 1, nil
	}
}

func take(pkt *stack.PacketBuffer, into []byte) int {
	defer pkt.DecRef()
	n := 0
	for _, part := range pkt.AsSlices() {
		n += copy(into[n:], part)
	}
	return n
}

func (t *Tun) Write(bufs [][]byte, offset int) (int, error) {
	for _, b := range bufs {
		packet := b[offset:]
		if len(packet) == 0 || t.answer(packet) {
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
