package soundport

import (
	"context"
	"encoding/binary"
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/pion/ice/v4"
	"github.com/pion/logging"

	"github.com/popcan-app/popcan/internal/voice"
)

const (
	routeQueue = 64
	maxRoutes  = 4 * voice.MaxCalls
	// lateFor is how long packets of an ended call are still told apart from those of a new one.
	lateFor = 30 * time.Second
	maxLate = 256
)

// Port is one UDP socket for the sound of every call: WebRTC legs through ICE, SIP legs through a Route each.
type Port struct {
	conn *net.UDPConn
	mux  *ice.UDPMuxDefault
	now  func() time.Time

	mu     sync.Mutex
	routes []*Route
	late   map[netip.AddrPort]ended
}

func Listen(addr string) (*Port, error) {
	a, err := net.ResolveUDPAddr("udp", addr)
	if err != nil {
		return nil, voice.ErrInvalid
	}
	conn, err := net.ListenUDP("udp", a)
	if err != nil {
		return nil, err
	}
	p := &Port{conn: conn, now: time.Now, late: map[netip.AddrPort]ended{}}
	p.mux = ice.NewUDPMuxDefault(ice.UDPMuxParams{UDPConn: conn, OnUnhandledPacket: p.packet, Logger: quiet()})
	return p, nil
}

func quiet() logging.LeveledLogger {
	f := logging.NewDefaultLoggerFactory()
	f.DefaultLogLevel = logging.LogLevelDisabled
	f.ScopeLevels = map[string]logging.LogLevel{}
	return f.NewLogger("ice")
}

func (p *Port) ICE() ice.UDPMux { return p.mux }

func (p *Port) addr() netip.AddrPort { return p.conn.LocalAddr().(*net.UDPAddr).AddrPort() }

func (p *Port) Number() int { return int(p.addr().Port()) }

func (p *Port) Loopback() bool { return p.addr().Addr().Unmap().IsLoopback() }

func (p *Port) Close() error {
	p.mu.Lock()
	rs := slices.Clone(p.routes)
	p.mu.Unlock()
	for _, r := range rs {
		_ = r.Close()
	}
	return p.mux.Close()
}

type ended struct {
	at   time.Time
	ssrc uint32
}

type datagram struct {
	b   []byte
	src netip.AddrPort
}

// Route is what one SIP leg reads and writes.
type Route struct {
	p    *Port
	in   chan datagram
	done chan struct{}
	once sync.Once

	remote  netip.AddrPort
	allowed []netip.Addr
	latched bool
	ready   bool
	ssrc    uint32
}

func (p *Port) Open() (*Route, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.mux.IsClosed() {
		return nil, voice.ErrClosed
	}
	if len(p.routes) >= maxRoutes {
		return nil, voice.ErrTooMany
	}
	r := &Route{p: p, in: make(chan datagram, routeQueue), done: make(chan struct{})}
	p.routes = append(p.routes, r)
	return r, nil
}

func plain(a netip.AddrPort) netip.AddrPort { return netip.AddrPortFrom(a.Addr().Unmap(), a.Port()) }

// Expect says where the other side announced its sound and from which hosts it may come.
func (r *Route) Expect(remote netip.AddrPort, allowed []netip.Addr) {
	r.p.mu.Lock()
	r.remote, r.allowed, r.ready = plain(remote), slices.Clone(allowed), true
	r.p.mu.Unlock()
}

// Latch keeps the route to the one source its sound turned out to come from.
func (r *Route) Latch(src netip.AddrPort) {
	r.p.mu.Lock()
	r.remote, r.latched = plain(src), true
	r.p.mu.Unlock()
}

func (p *Port) packet(b []byte, src netip.AddrPort) {
	src = plain(src)
	ssrc := ssrcOf(b)
	p.mu.Lock()
	r := p.find(src, ssrc)
	if r != nil {
		r.ssrc = ssrc
	}
	p.mu.Unlock()
	if r == nil {
		return
	}
	select {
	case r.in <- datagram{slices.Clone(b), src}:
	default:
	}
}

func ssrcOf(b []byte) uint32 {
	if len(b) < 12 {
		return 0
	}
	return binary.BigEndian.Uint32(b[8:])
}

// find never guesses: sound that could belong to two calls belongs to none.
func (p *Port) find(src netip.AddrPort, ssrc uint32) *Route {
	var known, exact, host *Route
	knowns, exacts, hosts := 0, 0, 0
	for _, r := range p.routes {
		switch {
		case !r.ready:
		case r.latched:
			if r.remote != src {
				continue
			}
			if r.ssrc == ssrc {
				return r
			}
			known, knowns = r, knowns+1
		case r.remote == src:
			exact, exacts = r, exacts+1
		case slices.Contains(r.allowed, src.Addr()):
			host, hosts = r, hosts+1
		}
	}
	if exacts > 0 {
		if exacts == 1 {
			return exact
		}
		return nil
	}
	if knowns > 0 {
		if knowns == 1 {
			return known
		}
		return nil
	}
	if l, ok := p.late[src]; ok && l.ssrc == ssrc && p.now().Sub(l.at) < lateFor {
		return nil
	}
	if hosts == 1 {
		return host
	}
	return nil
}

func (r *Route) ReadFromUDPAddrPort(b []byte) (int, netip.AddrPort, error) {
	select {
	case <-r.done:
		return 0, netip.AddrPort{}, net.ErrClosed
	default:
	}
	select {
	case d := <-r.in:
		return copy(b, d.b), d.src, nil
	case <-r.done:
		return 0, netip.AddrPort{}, net.ErrClosed
	}
}

func (r *Route) WriteToUDPAddrPort(b []byte, to netip.AddrPort) (int, error) {
	select {
	case <-r.done:
		return 0, net.ErrClosed
	default:
	}
	return r.p.conn.WriteToUDPAddrPort(b, to)
}

func (r *Route) Port() int { return r.p.Number() }

func (r *Route) Close() error {
	r.once.Do(func() {
		close(r.done)
		p := r.p
		p.mu.Lock()
		defer p.mu.Unlock()
		p.routes = slices.DeleteFunc(p.routes, func(x *Route) bool { return x == r })
		if !r.latched {
			return
		}
		now := p.now()
		for a, l := range p.late {
			if now.Sub(l.at) >= lateFor {
				delete(p.late, a)
			}
		}
		if len(p.late) < maxLate {
			p.late[r.remote] = ended{now, r.ssrc}
		}
	})
	return nil
}

// Holder opens the port when a call first needs it, and again when its number changes, which ends the calls on it.
type Holder struct {
	number func(ctx context.Context) int
	host   string
	log    *slog.Logger

	mu     sync.Mutex
	cur    *Port
	asked  int
	closed bool
}

// NewHolder takes the number from the settings; 0 is any free port. Host is empty for every address.
func NewHolder(host string, number func(ctx context.Context) int, log *slog.Logger) *Holder {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Holder{host: host, number: number, log: log}
}

func (h *Holder) Get(ctx context.Context) (*Port, error) {
	n := h.number(ctx)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil, voice.ErrClosed
	}
	if h.cur != nil && h.asked == n && !h.cur.mux.IsClosed() {
		return h.cur, nil
	}
	if h.cur != nil {
		_ = h.cur.Close()
		h.cur = nil
	}
	p, err := Listen(net.JoinHostPort(h.host, strconv.Itoa(n)))
	if err != nil {
		h.log.Warn("the port for call sound cannot be opened", "port", n)
		return nil, err
	}
	h.cur, h.asked = p, n
	h.log.Info("call sound listens", "port", p.Number())
	return p, nil
}

func (h *Holder) Close() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	if h.cur == nil {
		return nil
	}
	return h.cur.Close()
}
