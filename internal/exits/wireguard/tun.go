package wireguard

import (
	"context"
	"net"
	"net/netip"
	"sync/atomic"

	"gvisor.dev/gvisor/pkg/tcpip/stack"

	"github.com/popcan-app/popcan/internal/wgnet"
)

const nicID = wgnet.NIC

type netTun struct {
	*wgnet.Tun
	stack *stack.Stack
	sent  atomic.Bool
}

func newTun(addrs []netip.Addr, mtu int) (*netTun, error) {
	t, err := wgnet.New(addrs, mtu)
	if err != nil {
		return nil, err
	}
	return &netTun{Tun: t, stack: t.Stack()}, nil
}

func (t *netTun) Read(bufs [][]byte, sizes []int, offset int) (int, error) {
	n, err := t.Tun.Read(bufs, sizes, offset)
	if n > 0 {
		t.sent.Store(true)
	}
	return n, err
}

func (t *netTun) dial(ctx context.Context, to netip.AddrPort) (net.Conn, error) {
	return t.Dial(ctx, to)
}
