package fake

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/popcan-app/popcan/internal/exits"
)

var ErrNetwork = errors.New("fake: only tcp to an IP literal")

type DialFunc func(ctx context.Context, exit, network, addr string) (net.Conn, error)

type Pool struct {
	mu      sync.Mutex
	specs   map[string]exits.Spec
	down    map[string]bool
	latency map[string]time.Duration
	stats   map[string]*counters
	applies int
	dial    DialFunc
	closed  bool
	now     func() time.Time
}

type counters struct{ rx, tx atomic.Uint64 }

func New() *Pool {
	return &Pool{specs: map[string]exits.Spec{}, down: map[string]bool{}, latency: map[string]time.Duration{}, stats: map[string]*counters{}, now: time.Now}
}

func (p *Pool) SetDown(id string, down bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.down[id] = down
}

func (p *Pool) SetDialer(f DialFunc) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.dial = f
}

func (p *Pool) SetLatency(id string, d time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.latency[id] = d
}

func (p *Pool) Applied() []exits.Spec {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]exits.Spec, 0, len(p.specs))
	for _, id := range p.ids() {
		out = append(out, p.specs[id])
	}
	return out
}

func (p *Pool) Applies() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.applies
}

func (p *Pool) ids() []string {
	ids := make([]string, 0, len(p.specs))
	for id := range p.specs {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

func (p *Pool) Apply(_ context.Context, specs []exits.Spec) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return exits.ErrClosed
	}
	if err := exits.Check(specs); err != nil {
		return err
	}
	next := map[string]exits.Spec{}
	for _, s := range specs {
		next[s.ID] = s
		if old, ok := p.specs[s.ID]; !ok || !same(old, s) {
			p.stats[s.ID] = &counters{}
		}
	}
	for id := range p.stats {
		if _, ok := next[id]; !ok {
			delete(p.stats, id)
		}
	}
	p.specs = next
	p.applies++
	return nil
}

func same(a, b exits.Spec) bool {
	wa, wb := a.WireGuard, b.WireGuard
	return a.Kind == b.Kind && a.Reconnect == b.Reconnect && wa.PrivateKey == wb.PrivateKey && wa.PeerKey == wb.PeerKey &&
		wa.PresharedKey == wb.PresharedKey && wa.Endpoint == wb.Endpoint && wa.MTU == wb.MTU && wa.Keepalive == wb.Keepalive &&
		slices.Equal(wa.Addresses, wb.Addresses) && slices.Equal(wa.AllowedIPs, wb.AllowedIPs) && slices.Equal(wa.DNS, wb.DNS)
}

func (p *Pool) check(exit string) (*counters, error) {
	if p.closed {
		return nil, exits.ErrClosed
	}
	if _, ok := p.specs[exit]; !ok {
		return nil, exits.ErrUnknown
	}
	if p.down[exit] {
		return nil, exits.ErrDown
	}
	return p.stats[exit], nil
}

func (p *Pool) Dial(ctx context.Context, exit, network, addr string) (net.Conn, error) {
	p.mu.Lock()
	st, err := p.check(exit)
	dial := p.dial
	p.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if _, perr := netip.ParseAddrPort(addr); perr != nil || (network != "tcp" && network != "tcp4" && network != "tcp6") {
		return nil, ErrNetwork
	}
	var c net.Conn
	if dial != nil {
		c, err = dial(ctx, exit, network, addr)
	} else {
		c, err = (&net.Dialer{}).DialContext(ctx, network, addr)
	}
	if err != nil {
		return nil, err
	}
	return &countConn{Conn: c, st: st}, nil
}

type countConn struct {
	net.Conn
	st *counters
}

func (c *countConn) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	c.st.rx.Add(uint64(n)) //nolint:gosec // n is a read count
	return n, err
}

func (c *countConn) Write(b []byte) (int, error) {
	n, err := c.Conn.Write(b)
	c.st.tx.Add(uint64(n)) //nolint:gosec // n is a write count
	return n, err
}

func (c *countConn) CloseWrite() error {
	if cw, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return cw.CloseWrite()
	}
	return c.Close()
}

func (p *Pool) Health() []exits.Health {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := []exits.Health{}
	for _, id := range p.ids() {
		h := exits.Health{ID: id, State: exits.Up, LastHandshake: p.now(), Latency: p.latency[id]}
		if p.down[id] {
			h.State, h.LastHandshake, h.Error = exits.Down, time.Time{}, "handshake"
		}
		if st := p.stats[id]; st != nil {
			h.RX, h.TX = st.rx.Load(), st.tx.Load()
		}
		out = append(out, h)
	}
	return out
}

func (p *Pool) Probe(_ context.Context, exit string) (time.Duration, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, err := p.check(exit); err != nil {
		return 0, err
	}
	if p.latency[exit] == 0 {
		p.latency[exit] = time.Millisecond
	}
	return p.latency[exit], nil
}

func (p *Pool) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closed = true
	p.specs = map[string]exits.Spec{}
	return nil
}
