package copies

import (
	"context"
	"net"
	"net/netip"
	"sync"
)

// Here is the address of this machine at the Door for the runs that come through a Local.
var Here = netip.AddrFrom4([4]byte{127, 0, 0, 1})

// Local is a net.Listener without a port: only who has it can call.
type Local struct {
	calls chan net.Conn
	over  chan struct{}
	once  sync.Once
}

func NewLocal() *Local { return &Local{calls: make(chan net.Conn), over: make(chan struct{})} }

type here struct{ net.Conn }

func (here) RemoteAddr() net.Addr { return net.TCPAddrFromAddrPort(netip.AddrPortFrom(Here, 1)) }

func (l *Local) Dial(ctx context.Context, _ string) (net.Conn, error) {
	a, b := net.Pipe()
	select {
	case l.calls <- here{b}:
		return a, nil
	case <-l.over:
		return nil, net.ErrClosed
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (l *Local) Accept() (net.Conn, error) {
	select {
	case c := <-l.calls:
		return c, nil
	case <-l.over:
		return nil, net.ErrClosed
	}
}

func (l *Local) Close() error {
	l.once.Do(func() { close(l.over) })
	return nil
}

func (l *Local) Addr() net.Addr { return here{}.RemoteAddr() }
