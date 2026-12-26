// Package machinetest is a main machine and its helpers in one process: real WireGuard, a network in memory, a clock of its own.
package machinetest

import (
	"errors"
	"math/rand/v2"
	"net"
	"net/netip"
	"sync"
	"time"

	"golang.zx2c4.com/wireguard/conn"
)

const (
	waiting = 16384
	queued  = 100 * time.Millisecond
)

// Net carries packets between binds and loses them on demand. Like the internet it tells nobody what it lost.
type Net struct {
	mu     sync.Mutex
	random *rand.Rand
	binds  map[netip.AddrPort]*bind
	cut    map[netip.AddrPort]bool
	lose   int
	delay  time.Duration
	rate   int
	most   int
	lost   int
	passed int
}

func NewNet(seed uint64) *Net {
	return &Net{random: rand.New(rand.NewPCG(seed, seed)), binds: map[netip.AddrPort]*bind{}, cut: map[netip.AddrPort]bool{}}
}

// Cut takes the machine at an address off the network, or puts it back.
func (n *Net) Cut(at netip.AddrPort, off bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.cut[at] = off
}

// Lose drops this many of a hundred packets.
func (n *Net) Lose(percent int) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.lose = percent
}

// Delay holds every packet back for d on the real clock.
func (n *Net) Delay(d time.Duration) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.delay = d
}

// Rate lets this many bytes a second out of every machine. What waits longer than queued is lost. Zero is no limit.
func (n *Net) Rate(bytes int) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.rate = bytes
}

// Move gives the machine at an address another one, as a router does that forgot it.
func (n *Net) Move(from, to netip.AddrPort) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if b := n.binds[from]; b != nil && n.binds[to] == nil {
		delete(n.binds, from)
		b.at = to
		n.binds[to] = b
	}
}

// Largest loses every packet with more bytes than this in UDP. Zero is no limit.
func (n *Net) Largest(bytes int) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.most = bytes
}

func (n *Net) Count() (passed, lost int) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.passed, n.lost
}

// Bind is the network card of the machine at an address.
func (n *Net) Bind(at netip.AddrPort) conn.Bind { return &bind{net: n, at: at} }

func (n *Net) send(b *bind, to netip.AddrPort, packet []byte) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.binds[b.at] != b || n.cut[b.at] || n.cut[to] || n.most > 0 && len(packet) > n.most || n.random.IntN(100) < n.lose {
		n.lost++
		return
	}
	now := time.Now()
	p := received{from: b.at, bytes: append([]byte(nil), packet...), due: now}
	if n.rate > 0 {
		if b.free.Before(now) {
			b.free = now
		}
		if b.free.Sub(now) > queued {
			n.lost++
			return
		}
		b.free = b.free.Add(time.Duration(len(packet)) * time.Second / time.Duration(n.rate))
		p.due = b.free
	}
	p.due = p.due.Add(n.delay)
	other := n.binds[to]
	if other == nil {
		n.lost++
		return
	}
	select {
	case other.in <- p:
		n.passed++
	default:
		n.lost++
	}
}

type received struct {
	from  netip.AddrPort
	bytes []byte
	due   time.Time
}

type bind struct {
	net  *Net
	at   netip.AddrPort
	in   chan received
	done chan struct{}
	free time.Time
}

func (b *bind) Open(uint16) ([]conn.ReceiveFunc, uint16, error) {
	b.net.mu.Lock()
	defer b.net.mu.Unlock()
	if b.net.binds[b.at] != nil {
		return nil, 0, conn.ErrBindAlreadyOpen
	}
	in, done := make(chan received, waiting), make(chan struct{})
	b.in, b.done = in, done
	b.net.binds[b.at] = b
	return []conn.ReceiveFunc{func(bufs [][]byte, sizes []int, eps []conn.Endpoint) (int, error) {
		select {
		case <-done:
			return 0, net.ErrClosed
		case p := <-in:
			if early := time.Until(p.due); early > 0 {
				select {
				case <-done:
					return 0, net.ErrClosed
				case <-time.After(early):
				}
			}
			sizes[0], eps[0] = copy(bufs[0], p.bytes), endpoint(p.from)
			return 1, nil
		}
	}}, b.at.Port(), nil
}

func (b *bind) Close() error {
	b.net.mu.Lock()
	defer b.net.mu.Unlock()
	if b.net.binds[b.at] == b {
		delete(b.net.binds, b.at)
		close(b.done)
	}
	return nil
}

func (b *bind) Send(bufs [][]byte, to conn.Endpoint) error {
	e, ok := to.(endpoint)
	if !ok {
		return conn.ErrWrongEndpointType
	}
	for _, p := range bufs {
		b.net.send(b, netip.AddrPort(e), p)
	}
	return nil
}

func (b *bind) ParseEndpoint(s string) (conn.Endpoint, error) {
	a, err := netip.ParseAddrPort(s)
	if err != nil {
		return nil, errors.New("machinetest: not an address")
	}
	return endpoint(a), nil
}

func (b *bind) SetMark(uint32) error { return nil }
func (b *bind) BatchSize() int       { return 1 }

type endpoint netip.AddrPort

func (e endpoint) ClearSrc()           {}
func (e endpoint) SrcToString() string { return "" }
func (e endpoint) DstToString() string { return netip.AddrPort(e).String() }
func (e endpoint) DstToBytes() []byte  { b, _ := netip.AddrPort(e).MarshalBinary(); return b }
func (e endpoint) DstIP() netip.Addr   { return netip.AddrPort(e).Addr() }
func (e endpoint) SrcIP() netip.Addr   { return netip.Addr{} }
