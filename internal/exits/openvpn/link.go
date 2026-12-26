package openvpn

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"

	"gvisor.dev/gvisor/pkg/buffer"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/link/channel"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv6"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport/icmp"

	"github.com/popcan-app/popcan/internal/wgnet/tcp"
)

const (
	nicID      = 1
	linkQueue  = 1024
	maxPacket  = 65535
	defaultMTU = 1500
)

var errStack = errors.New("openvpn: the network stack refused the config")

type link struct {
	conn  net.Conn
	cfg   linkConfig
	ep    *channel.Endpoint
	stack *stack.Stack
	note  *channel.NotificationHandle
	out   chan *buffer.View
	done  chan struct{}
	once  sync.Once
	rx    atomic.Uint64
	tx    atomic.Uint64
}

func newLink(conn net.Conn, cfg linkConfig) (*link, error) {
	l := &link{
		conn: conn, cfg: cfg,
		ep: channel.New(linkQueue, uint32(cfg.mtu), ""), //nolint:gosec // mtu is checked to 576..9000
		stack: stack.New(stack.Options{
			NetworkProtocols:   []stack.NetworkProtocolFactory{ipv4.NewProtocol, ipv6.NewProtocol},
			TransportProtocols: []stack.TransportProtocolFactory{tcp.NewProtocol, icmp.NewProtocol4, icmp.NewProtocol6},
			HandleLocal:        true,
		}),
		out:  make(chan *buffer.View, linkQueue),
		done: make(chan struct{}),
	}
	l.note = l.ep.AddNotify(l)
	if err := l.configure(); err != nil {
		l.close()
		return nil, err
	}
	go l.readLoop()
	go l.writeLoop()
	return l, nil
}

func (l *link) configure() error {
	sack := tcpip.TCPSACKEnabled(true)
	if l.stack.SetTransportProtocolOption(tcp.ProtocolNumber, &sack) != nil || l.stack.CreateNIC(nicID, l.ep) != nil {
		return errStack
	}
	for _, p := range l.cfg.addrs {
		proto, all := protocol(p.Addr())
		pa := tcpip.ProtocolAddress{Protocol: proto, AddressWithPrefix: tcpip.AddressWithPrefix{Address: tcpip.AddrFromSlice(p.Addr().AsSlice()), PrefixLen: p.Bits()}}
		if l.stack.AddProtocolAddress(nicID, pa, stack.AddressProperties{}) != nil {
			return errStack
		}
		l.stack.AddRoute(tcpip.Route{Destination: all, NIC: nicID})
	}
	return nil
}

func protocol(a netip.Addr) (tcpip.NetworkProtocolNumber, tcpip.Subnet) {
	if a.Is4() {
		return ipv4.ProtocolNumber, header.IPv4EmptySubnet
	}
	return ipv6.ProtocolNumber, header.IPv6EmptySubnet
}

func (l *link) has(a netip.Addr) bool {
	for _, p := range l.cfg.addrs {
		if p.Addr().Is4() == a.Is4() {
			return true
		}
	}
	return false
}

func (l *link) dial(ctx context.Context, to netip.AddrPort) (*gonet.TCPConn, error) {
	proto, _ := protocol(to.Addr())
	return gonet.DialContextTCP(ctx, l.stack, tcpip.FullAddress{NIC: nicID, Addr: tcpip.AddrFromSlice(to.Addr().AsSlice()), Port: to.Port()}, proto)
}

func (l *link) WriteNotify() {
	pkt := l.ep.Read()
	if pkt == nil {
		return
	}
	v := pkt.ToView()
	pkt.DecRef()
	select {
	case <-l.done:
		v.Release()
	case l.out <- v:
	default:
		v.Release()
	}
}

func (l *link) writeLoop() {
	for {
		select {
		case <-l.done:
			return
		case v := <-l.out:
			n, err := l.conn.Write(v.AsSlice())
			v.Release()
			if err != nil {
				go l.close()
				return
			}
			l.tx.Add(uint64(n)) //nolint:gosec // n is a write count
		}
	}
}

func (l *link) readLoop() {
	buf := make([]byte, maxPacket)
	for {
		n, err := l.conn.Read(buf)
		if err != nil {
			go l.close()
			return
		}
		if n == 0 {
			continue
		}
		var proto tcpip.NetworkProtocolNumber
		switch buf[0] >> 4 {
		case 4:
			proto = header.IPv4ProtocolNumber
		case 6:
			proto = header.IPv6ProtocolNumber
		default:
			continue
		}
		l.rx.Add(uint64(n)) //nolint:gosec // n is a read count
		pkt := stack.NewPacketBuffer(stack.PacketBufferOptions{Payload: buffer.MakeWithData(buf[:n])})
		l.ep.InjectInbound(proto, pkt)
		pkt.DecRef()
	}
}

func (l *link) closed() bool {
	select {
	case <-l.done:
		return true
	default:
		return false
	}
}

func (l *link) close() {
	l.once.Do(func() {
		close(l.done)
		_ = l.conn.Close()
		l.stack.RemoveNIC(nicID)
		l.stack.Close()
		l.ep.RemoveNotify(l.note)
		l.ep.Close()
		for {
			select {
			case v := <-l.out:
				v.Release()
			default:
				return
			}
		}
	})
}
