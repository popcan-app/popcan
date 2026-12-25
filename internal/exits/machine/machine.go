// Package machine is the exits that are other machines of the owner.
package machine

import (
	"cmp"
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/popcan-app/popcan/internal/exits"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

var errNetwork = errors.New("machine: only tcp to an IP literal")

// Lines is the part of machines.Lines an exit needs.
type Lines interface {
	Exits(ctx context.Context) ([]machines.Exit, error)
	DialExit(ctx context.Context, machine string, to netip.AddrPort) (net.Conn, error)
}

type Pool struct {
	lines Lines

	mu     sync.Mutex
	exits  map[string]*exit
	closed bool
}

type exit struct {
	spec    exits.Spec
	rx, tx  atomic.Uint64
	latency atomic.Int64
	conns   map[net.Conn]struct{}
}

func New(l Lines) *Pool { return &Pool{lines: l, exits: map[string]*exit{}} }

func (p *Pool) Apply(_ context.Context, specs []exits.Spec) error {
	if err := exits.Check(specs); err != nil {
		return err
	}
	for _, s := range specs {
		if s.Kind != exits.KindMachine {
			return exits.ErrSpec
		}
	}
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return exits.ErrClosed
	}
	next := map[string]*exit{}
	for _, s := range specs {
		if e := p.exits[s.ID]; e != nil && e.spec.Machine == s.Machine {
			next[s.ID] = e
			continue
		}
		next[s.ID] = &exit{spec: s, conns: map[net.Conn]struct{}{}}
	}
	gone := p.replace(next)
	p.mu.Unlock()
	for _, c := range gone {
		_ = c.Close()
	}
	return nil
}

func (p *Pool) replace(next map[string]*exit) []net.Conn {
	var gone []net.Conn
	for id, e := range p.exits {
		if next[id] == e {
			continue
		}
		for c := range e.conns {
			gone = append(gone, c)
		}
	}
	p.exits = next
	return gone
}

func (p *Pool) find(id string) (*exit, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil, exits.ErrClosed
	}
	e := p.exits[id]
	if e == nil {
		return nil, exits.ErrUnknown
	}
	return e, nil
}

func (p *Pool) Dial(ctx context.Context, id, network, addr string) (net.Conn, error) {
	e, err := p.find(id)
	if err != nil {
		return nil, err
	}
	to, err := netip.ParseAddrPort(addr)
	if err != nil || network != "tcp" {
		return nil, errNetwork
	}
	return p.dial(ctx, e, to)
}

func (p *Pool) dial(ctx context.Context, e *exit, to netip.AddrPort) (net.Conn, error) {
	c, err := p.lines.DialExit(ctx, e.spec.Machine, to)
	if errors.Is(err, wire.ErrAway) || errors.Is(err, machines.ErrNotFound) {
		return nil, exits.ErrDown
	}
	if err != nil {
		return nil, err
	}
	out := &conn{Conn: c, exit: e, gone: func(c net.Conn) {
		p.mu.Lock()
		defer p.mu.Unlock()
		delete(e.conns, c)
	}}
	p.mu.Lock()
	open := p.exits[e.spec.ID] == e
	if open {
		e.conns[out] = struct{}{}
	}
	p.mu.Unlock()
	if !open {
		_ = c.Close()
		return nil, exits.ErrDown
	}
	return out, nil
}

// Probe measures how long it takes until the machine has opened a connection.
func (p *Pool) Probe(ctx context.Context, id string) (time.Duration, error) {
	e, err := p.find(id)
	if err != nil {
		return 0, err
	}
	began := time.Now()
	c, err := p.dial(ctx, e, wire.Names)
	if err != nil {
		return 0, err
	}
	_ = c.Close()
	d := max(time.Since(began), 1)
	e.latency.Store(int64(d))
	return d, nil
}

func (p *Pool) Health() []exits.Health {
	up := map[string]bool{}
	list, _ := p.lines.Exits(context.Background())
	for _, m := range list {
		up[m.Machine] = !m.Away
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	out := []exits.Health{}
	for id, e := range p.exits {
		h := exits.Health{ID: id, State: exits.Down, RX: e.rx.Load(), TX: e.tx.Load(), Latency: time.Duration(e.latency.Load())}
		if up[e.spec.Machine] {
			h.State = exits.Up
		}
		out = append(out, h)
	}
	slices.SortFunc(out, func(a, b exits.Health) int { return cmp.Compare(a.ID, b.ID) })
	return out
}

func (p *Pool) Close() error {
	p.mu.Lock()
	p.closed = true
	gone := p.replace(map[string]*exit{})
	p.mu.Unlock()
	for _, c := range gone {
		_ = c.Close()
	}
	return nil
}

type conn struct {
	net.Conn
	exit *exit
	gone func(net.Conn)
}

func (c *conn) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	c.exit.rx.Add(uint64(n)) //nolint:gosec // n is a read count
	return n, err
}

func (c *conn) Write(b []byte) (int, error) {
	n, err := c.Conn.Write(b)
	c.exit.tx.Add(uint64(n)) //nolint:gosec // n is a write count
	return n, err
}

func (c *conn) CloseWrite() error {
	if w, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return w.CloseWrite()
	}
	return c.Close()
}

func (c *conn) Close() error {
	c.gone(c)
	return c.Conn.Close()
}
