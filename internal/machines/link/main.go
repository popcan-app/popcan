package link

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"

	"github.com/popcan-app/popcan/internal/machines/wire"
)

const (
	greeting  = time.Second
	again     = 5 * time.Second
	reopening = 30 * time.Second
	// A machine that was not heard for this many greetings gets nothing before a new handshake. When only its own packets
	// are lost, it would never look for another way as long as it hears this end.
	deaf = 5

	// A line is asked this often whether it still carries packets of the full size. After so many questions without an
	// answer it carries only small ones.
	measureEvery = 20 * time.Second
	unanswered   = 5

	// A machine that lies cannot fill the memory with connections.
	maxConns   = 1024
	maxJoining = 16
)

type MainOptions struct {
	Key  wire.PrivateKey
	Desk wire.Desk
	// Port is the UDP port. Bind is another network card than the machine's own, for tests.
	Port uint16
	Bind conn.Bind
	// Allow says who may call a port besides wire.PortOrders. Without it nobody may. It is
	// asked for every connection and must answer at once.
	Allow func(machine string, port uint16) bool
	// From is the address a request came from, when a proxy stands before the server.
	From func(*http.Request) netip.Addr
	Now  func() time.Time
	Log  *slog.Logger

	tick, hello, reopen time.Duration
}

// Main is the main machine's end. It is a wire.Net and the handler for wire.LinkPath.
type Main struct {
	o      MainOptions
	line   *line
	ways   *ways
	macs   device.CookieChecker
	door   door
	share  *share
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu    sync.Mutex
	peers map[wire.Key]*peer
	ids   uint16
	up    bool
	ended bool
}

type peer struct {
	wire.Peer
	seen  heard
	heard time.Time
	conns map[*shared]struct{}
	came  int
	lost  bool
	// id is that of the questions to this peer, asked how many of them in a row had no answer.
	id    uint16
	asked int
	on    bool
	// renewed is closed with every new handshake.
	renewed chan struct{}
}

var _ wire.Net = (*Main)(nil)

// Serve opens the main machine's end. It listens only while Desk has peers.
func Serve(o MainOptions) (*Main, error) {
	if o.Key.IsZero() || o.Desk == nil {
		return nil, ErrOptions
	}
	if o.Bind == nil {
		o.Bind = conn.NewDefaultBind()
	}
	if o.From == nil {
		o.From = remote
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.tick == 0 {
		o.tick, o.hello = greeting, hello
	}
	if o.reopen == 0 {
		o.reopen = reopening
	}
	m := &Main{o: o, ways: newWays(o.Bind), share: newShare(time.Now), peers: map[wire.Key]*peer{}}
	m.macs.Init(device.NoisePublicKey(o.Key.Public()))
	var err error
	if m.line, err = newLine(o.Key, wire.Main, m.ways, o.Port); err != nil {
		return nil, err
	}
	m.ctx, m.cancel = context.WithCancel(context.Background())
	m.wg.Go(m.run)
	return m, nil
}

func (m *Main) run() {
	tick := time.NewTicker(m.o.tick)
	defer tick.Stop()
	retry, reopen := time.Time{}, time.Now().Add(m.o.reopen)
	last, total := time.Now(), uint64(0)
	changed := m.o.Desk.Changed()
	failed := m.sync() != nil
	for {
		select {
		case <-m.ctx.Done():
			return
		case <-changed:
			changed = m.o.Desk.Changed()
			failed = m.sync() != nil
			retry = time.Now().Add(again)
		case now := <-tick.C:
			sum := m.look(now)
			if sum >= total {
				m.share.measured(float64(sum-total) / now.Sub(last).Seconds())
			}
			last, total = now, sum
			if m.busy() && m.ways.closedUDP() != nil && !now.Before(reopen) {
				reopen = now.Add(m.o.reopen)
				if m.line.dev.BindUpdate() == nil && m.ways.closedUDP() == nil {
					m.o.Log.Info("machines can connect over UDP again", "port", m.o.Port)
				}
			}
			if failed && !now.Before(retry) || m.expired() {
				failed = m.sync() != nil
				retry = now.Add(again)
			}
		}
	}
}

// look notes who was heard, and says hello to them so that they hear this end.
func (m *Main) look(now time.Time) (total uint64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.up {
		return 0
	}
	for k, h := range m.line.peers() {
		p := m.peers[k]
		if p == nil {
			continue
		}
		if h.in != p.seen.in {
			p.heard = now
		}
		if !h.handshake.Equal(p.seen.handshake) {
			close(p.renewed)
			p.renewed = make(chan struct{})
		}
		p.seen = h
		total += h.in + h.out
		if wg := m.line.peer(k); wg != nil && !p.heard.IsZero() {
			lost := now.Sub(p.heard) >= deaf*m.o.tick
			if !lost {
				wg.SendKeepalive()
			} else if !p.lost {
				wg.ExpireCurrentKeypairs()
			}
			p.lost = lost
			m.measure(p, now)
		}
	}
	return total
}

func (m *Main) measure(p *peer, now time.Time) {
	if on := now.Sub(m.whole(p)) < Away; on != p.on {
		if p.on = on; on {
			m.o.Log.Info("a machine is connected", "machine", p.Machine, "way", p.seen.way)
		}
	}
	if now.Sub(m.line.tun.Measured(p.Address)) < measureEvery || p.lost {
		p.asked = 0
		return
	}
	if p.seen.way == Web {
		p.asked = 0
	} else if p.asked++; p.asked == unanswered+1 {
		m.o.Log.Warn("the line to a machine loses large packets", "machine", p.Machine, "way", p.seen.way)
	}
	m.line.tun.Measure(p.Address, p.id)
}

// whole is when a machine was heard, as long as packets of the full size come back from it. A WebSocket carries every size.
func (m *Main) whole(p *peer) time.Time {
	if fit := m.line.tun.Measured(p.Address); p.seen.way != Web && p.heard.Sub(fit) >= Away {
		return fit
	}
	return p.heard
}

func (m *Main) expired() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, p := range m.peers {
		if m.over(p) {
			return true
		}
	}
	return false
}

func (m *Main) over(p *peer) bool { return p.Machine == "" && !m.o.Now().Before(p.Until) }

// sync lets in exactly those of Desk. When it cannot say, everybody stays.
func (m *Main) sync() error {
	list, err := m.o.Desk.Peers(m.ctx)
	if err != nil {
		if m.ctx.Err() == nil {
			m.o.Log.Warn("the machines cannot be read", "error", err)
		}
		return err
	}
	m.mu.Lock()
	var gone []*shared
	defer func() {
		for _, c := range gone {
			_ = c.Close()
		}
	}()
	defer m.mu.Unlock()
	if m.ended {
		return nil
	}
	next, text := map[wire.Key]*peer{}, strings.Builder{}
	for _, w := range list {
		if p := m.peers[w.Key]; p != nil && p.Address == w.Address && p.Machine == w.Machine {
			p.Until = w.Until
			next[w.Key] = p
		} else if w.Machine != "" || m.o.Now().Before(w.Until) {
			m.ids++
			next[w.Key] = &peer{Peer: w, id: m.ids, conns: map[*shared]struct{}{}, renewed: make(chan struct{})}
		}
	}
	for k, p := range m.peers {
		if next[k] == p && !m.over(p) {
			continue
		}
		if next[k] == p {
			delete(next, k)
		}
		fmt.Fprintf(&text, "public_key=%s\nremove=true\n", k.Hex())
		for c := range p.conns {
			gone = append(gone, c)
		}
	}
	for k, p := range next {
		if m.peers[k] != p {
			fmt.Fprintf(&text, "public_key=%s\nreplace_allowed_ips=true\nallowed_ip=%s/32\n", k.Hex(), p.Address)
		}
	}
	if err := m.line.dev.IpcSet(text.String()); err != nil {
		return err
	}
	m.peers = next
	if up := len(next) > 0; up != m.up {
		m.up = up
		if !up {
			return m.line.dev.Down()
		}
		if err := m.line.dev.Up(); err != nil {
			return err
		}
		if err := m.ways.closedUDP(); err != nil {
			m.o.Log.Warn("machines cannot connect over UDP, only through the panel's address", "port", m.o.Port, "error", err)
		}
	}
	return nil
}

func (m *Main) busy() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.up && !m.ended
}

func (m *Main) at(a netip.Addr) *peer {
	for _, p := range m.peers {
		if p.Address == a && !m.over(p) {
			return p
		}
	}
	return nil
}

// Dial is ErrAway for a machine that was silent for Away, and ErrRefused when nobody listens there.
func (m *Main) Dial(ctx context.Context, to netip.AddrPort) (net.Conn, error) {
	m.mu.Lock()
	p := m.at(to.Addr())
	away := p == nil || p.Machine == "" || time.Since(m.whole(p)) >= Away
	m.mu.Unlock()
	if away {
		return nil, wire.ErrAway
	}
	c, err := m.line.dial(ctx, to, func() <-chan struct{} {
		m.mu.Lock()
		defer m.mu.Unlock()
		return p.renewed
	})
	if err != nil {
		return nil, err
	}
	return m.keep(c, p, to.Port(), false)
}

// keep ends the connection with its peer.
func (m *Main) keep(c net.Conn, p *peer, port uint16, came bool) (net.Conn, error) {
	s := &shared{duplex: c.(duplex), share: m.share, copy: copies(port), live: port == wire.PortPhone}
	s.ctx, s.cancel = context.WithCancel(m.ctx)
	s.gone = func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if _, ok := p.conns[s]; ok && came {
			p.came--
		}
		delete(p.conns, s)
	}
	m.mu.Lock()
	most := maxConns
	if p.Machine == "" {
		most = maxJoining
	}
	ok := m.peers[p.Key] == p && !m.ended && (!came || p.came < most)
	if ok {
		if came {
			p.came++
		}
		p.conns[s] = struct{}{}
	}
	m.mu.Unlock()
	if !ok {
		_ = s.Close()
		return nil, wire.ErrAway
	}
	return s, nil
}

// Listen answers only those who may call the port, before the first byte.
func (m *Main) Listen(at netip.AddrPort) (net.Listener, error) {
	l, err := m.line.tun.Listen(at)
	if err != nil {
		return nil, err
	}
	return &gate{Listener: l, main: m, port: at.Port()}, nil
}

type gate struct {
	net.Listener
	main *Main
	port uint16
}

func (g *gate) Accept() (net.Conn, error) {
	for {
		c, err := g.Listener.Accept()
		if err != nil {
			return nil, err
		}
		if p, _ := g.main.let(c.RemoteAddr().String(), g.port); p != nil {
			if s, err := g.main.keep(c, p, g.port, true); err == nil {
				return s, nil
			}
			continue
		}
		_ = c.Close()
	}
}

func (m *Main) let(from string, port uint16) (*peer, wire.Peer) {
	a, err := netip.ParseAddrPort(from)
	if err != nil {
		return nil, wire.Peer{}
	}
	m.mu.Lock()
	p, who := m.at(a.Addr()), wire.Peer{}
	if p != nil {
		who = p.Peer
	}
	m.mu.Unlock()
	if p == nil || port != wire.PortOrders && (who.Machine == "" || m.o.Allow == nil || !m.o.Allow(who.Machine, port)) {
		return nil, wire.Peer{}
	}
	return p, who
}

type callerKey struct{}

// Caller is who sent a request that came through Orders.
func Caller(ctx context.Context) (wire.Peer, bool) {
	p, ok := ctx.Value(callerKey{}).(wire.Peer)
	return p, ok
}

// Orders is for the server at wire.PortOrders. Whoever has only a code reaches wire.JoinPath and nothing else.
func (m *Main) Orders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, who := m.let(r.RemoteAddr, wire.PortOrders)
		if p == nil || who.Machine == "" && (r.Method != http.MethodPost || r.URL.Path != wire.JoinPath) {
			http.NotFound(w, r)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), callerKey{}, who)))
	})
}

// State is what is known of the line to a machine. Heard is zero when it never came since the start.
type State struct {
	Machine string
	Heard   time.Time
	Way     Way
	In, Out uint64
	// Small says that the line loses packets of the full size. It does not count as a line then.
	Small bool
}

func (s State) Away(now time.Time) bool { return s.Heard.IsZero() || now.Sub(s.Heard) >= Away }

// State is false for a machine that is not let in.
func (m *Main) State(machine string) (State, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, p := range m.peers {
		if p.Machine == machine && machine != "" {
			return State{Machine: machine, Heard: m.whole(p), Way: p.seen.way, In: p.seen.in, Out: p.seen.out, Small: p.asked > unanswered}, true
		}
	}
	return State{}, false
}

// From is the address a key was heard from, or none.
func (m *Main) From(k wire.Key) netip.Addr { return m.line.peers()[k].from }

// Close ends the tunnel with every connection and listener in it.
func (m *Main) Close() error {
	m.mu.Lock()
	if m.ended {
		m.mu.Unlock()
		return nil
	}
	m.ended = true
	m.mu.Unlock()
	m.cancel()
	m.line.dev.Close()
	m.wg.Wait()
	return nil
}
