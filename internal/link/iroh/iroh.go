package iroh

import (
	"context"
	"crypto/ed25519"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/contracts/id"
	"github.com/popcan-app/contracts/relay"
)

var (
	ErrOff         = errors.New("iroh: the relay is switched off")
	ErrDown        = errors.New("iroh: popcan-link is not running")
	ErrBusy        = errors.New("iroh: too many streams")
	ErrUnreachable = errors.New("iroh: peer not reached")
	ErrProtocol    = errors.New("iroh: unexpected answer from popcan-link")
	ErrInput       = errors.New("iroh: invalid route")
	ErrInUse       = errors.New("iroh: already listening")

	errALPN = errors.New("iroh: ALPN not allowed")
)

const (
	dialLimit    = 35 * time.Second
	controlLimit = 5 * time.Second
	defaultPoll  = 5 * time.Second
	acceptors    = 4
)

type Portal interface {
	RelayOn(ctx context.Context) bool
	Relays(ctx context.Context) []string
	RelayTicket(ctx context.Context, key ed25519.PrivateKey) (relay.TicketResponse, error)
}

type Options struct {
	Dir    string
	Binary string
	Bind   string
	Key    ed25519.PrivateKey
	Portal Portal
	Probe  func(ctx context.Context, url string) bool
	Now    func() time.Time
	Log    *slog.Logger
	Poll   time.Duration
}

type Link struct {
	opt    Options
	id     relay.EndpointID
	socket string
	sup    supervisor

	allowMu sync.Mutex

	mu        sync.Mutex
	up        bool
	ready     chan struct{}
	status    Status
	listeners map[string]*Listener
	found     map[relay.EndpointID]string
	next      ed25519.PrivateKey
}

func New(opt Options) (*Link, error) {
	if len(opt.Key) != ed25519.PrivateKeySize || opt.Portal == nil || opt.Dir == "" || opt.Binary == "" {
		return nil, ErrInput
	}
	dir, err := filepath.Abs(opt.Dir)
	if err != nil {
		return nil, ErrInput
	}
	opt.Dir = dir
	if opt.Bind == "" {
		opt.Bind = "0.0.0.0:0"
	}
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if opt.Log == nil {
		opt.Log = slog.New(slog.DiscardHandler)
	}
	if opt.Poll <= 0 {
		opt.Poll = defaultPoll
	}
	if opt.Probe == nil {
		opt.Probe = probe
	}
	return &Link{
		opt: opt, id: relay.EndpointID(opt.Key.Public().(ed25519.PublicKey)),
		socket: filepath.Join(opt.Dir, "s"), ready: make(chan struct{}), listeners: map[string]*Listener{}, found: map[relay.EndpointID]string{},
	}, nil
}

func (l *Link) ID() relay.EndpointID {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.id
}

func (l *Link) SetKey(key ed25519.PrivateKey) error {
	if len(key) != ed25519.PrivateKeySize {
		return ErrInput
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.next = slices.Clone(key)
	return nil
}

func (l *Link) takeKey() ed25519.PrivateKey {
	l.mu.Lock()
	defer l.mu.Unlock()
	k := l.next
	l.next = nil
	return k
}

func (l *Link) Status() (Status, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return Status{Relay: l.status.Relay, Addrs: slices.Clone(l.status.Addrs)}, l.up
}

func (l *Link) setUp(st Status) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.status = st
	if !l.up {
		l.up = true
		close(l.ready)
	}
}

func (l *Link) setDown() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.status = Status{}
	if l.up {
		l.up = false
		l.ready = make(chan struct{})
	}
}

func (l *Link) awaitUp(ctx context.Context) bool {
	l.mu.Lock()
	ch := l.ready
	l.mu.Unlock()
	select {
	case <-ch:
		return true
	case <-ctx.Done():
		return false
	}
}

type Addr struct {
	ID   relay.EndpointID
	ALPN string
}

func (Addr) Network() string  { return "iroh" }
func (a Addr) String() string { return a.ID.String() }

type Conn struct {
	*net.UnixConn
	local, remote Addr
}

func (c *Conn) LocalAddr() net.Addr        { return c.local }
func (c *Conn) RemoteAddr() net.Addr       { return c.remote }
func (c *Conn) RemoteID() relay.EndpointID { return c.remote.ID }

type Route struct {
	Relay string
	Addrs []netip.AddrPort
}

func (l *Link) ask(ctx context.Context, request string) (*net.UnixConn, []byte, error) {
	var d net.Dialer
	raw, err := d.DialContext(ctx, "unix", l.socket)
	if err != nil {
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		return nil, nil, ErrDown
	}
	c := raw.(*net.UnixConn)
	stop := context.AfterFunc(ctx, func() { _ = c.SetDeadline(time.Unix(1, 0)) })
	var line []byte
	if _, err = c.Write([]byte(request + "\n")); err == nil {
		line, err = readLine(c)
	} else {
		err = ErrDown
	}
	if !stop() {
		err = ctx.Err()
	}
	if err != nil {
		_ = c.Close()
		return nil, nil, err
	}
	return c, line, nil
}

func (l *Link) control(ctx context.Context, request string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, controlLimit)
	defer cancel()
	c, line, err := l.ask(ctx, request)
	if err != nil {
		return nil, err
	}
	_ = c.Close()
	return line, nil
}

func (l *Link) stream(ctx context.Context, request, alpn string, want *relay.EndpointID) (*Conn, error) {
	c, line, err := l.ask(ctx, request)
	if err != nil {
		return nil, err
	}
	remote, err := parseHeader(line, alpn)
	if err == nil && (remote == l.ID() || want != nil && remote != *want) {
		err = ErrProtocol
	}
	if err != nil {
		_ = c.Close()
		return nil, err
	}
	return &Conn{UnixConn: c, local: Addr{ID: l.ID(), ALPN: alpn}, remote: Addr{ID: remote, ALPN: alpn}}, nil
}

func (l *Link) Dial(ctx context.Context, peer relay.EndpointID, alpn string, route Route) (*Conn, error) {
	if !l.opt.Portal.RelayOn(ctx) {
		return nil, ErrOff
	}
	st, up := l.Status()
	if !up {
		return nil, ErrDown
	}
	if id.WeakKey(peer[:]) || peer == l.ID() || !knownALPN(alpn) || len(route.Addrs) > MaxAddrs {
		return nil, ErrInput
	}
	if route.Relay != "" && !slices.Contains(l.opt.Portal.Relays(ctx), route.Relay) {
		return nil, ErrInput
	}
	if route.Relay == "" {
		route.Relay = st.Relay
	}
	words := []string{"DIAL", peer.String(), alpn}
	if route.Relay != "" {
		words = append(words, route.Relay)
	}
	for _, a := range route.Addrs {
		ip := a.Addr()
		if !ip.IsValid() || a.Port() == 0 || ip.IsUnspecified() || ip.IsMulticast() || ip.Zone() != "" || ip.Is4In6() || slices.Contains(words, a.String()) {
			return nil, ErrInput
		}
		words = append(words, a.String())
	}
	request := strings.Join(words, " ")
	if len(request) >= MaxLine {
		return nil, ErrInput
	}
	ctx, cancel := context.WithTimeout(ctx, dialLimit)
	defer cancel()
	return l.stream(ctx, request, alpn, &peer)
}

func (l *Link) syncAllowed(ctx context.Context) error {
	l.allowMu.Lock()
	defer l.allowMu.Unlock()
	l.mu.Lock()
	set := make([]string, 0, len(l.listeners))
	for a, ln := range l.listeners {
		set = append(set, allowItem(a, ln.peers))
	}
	l.mu.Unlock()
	slices.Sort(set)
	line, err := l.control(ctx, strings.Join(append([]string{"ALLOW"}, set...), " "))
	if err != nil {
		return err
	}
	return parseAllow(line, set)
}

type Listener struct {
	l      *Link
	alpn   string
	peers  []relay.EndpointID
	conns  chan *Conn
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
	once   sync.Once
}

func (l *Link) Listen(alpn string, peers ...relay.EndpointID) (*Listener, error) {
	if !knownALPN(alpn) || len(peers) > MaxPeers {
		return nil, ErrInput
	}
	for _, p := range peers {
		if id.WeakKey(p[:]) {
			return nil, ErrInput
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	ln := &Listener{l: l, alpn: alpn, peers: slices.Clone(peers), conns: make(chan *Conn), ctx: ctx, cancel: cancel}
	l.mu.Lock()
	_, taken := l.listeners[alpn]
	if !taken {
		l.listeners[alpn] = ln
	}
	up := l.up
	l.mu.Unlock()
	if taken {
		cancel()
		return nil, ErrInUse
	}
	if up {
		_ = l.syncAllowed(ctx)
	}
	for range acceptors {
		ln.wg.Go(ln.work)
	}
	return ln, nil
}

func (ln *Listener) work() {
	for ln.l.awaitUp(ln.ctx) {
		c, err := ln.l.stream(ln.ctx, "ACCEPT "+ln.alpn, ln.alpn, nil)
		if err != nil {
			if errors.Is(err, errALPN) {
				_ = ln.l.syncAllowed(ln.ctx)
			}
			if !sleep(ln.ctx, ln.l.opt.Poll/5) {
				return
			}
			continue
		}
		select {
		case ln.conns <- c:
		case <-ln.ctx.Done():
			_ = c.Close()
		}
	}
}

func (ln *Listener) Accept() (net.Conn, error) {
	select {
	case c := <-ln.conns:
		return c, nil
	case <-ln.ctx.Done():
		return nil, net.ErrClosed
	}
}

func (ln *Listener) Close() error {
	ln.once.Do(func() {
		ln.cancel()
		ln.wg.Wait()
		ln.l.mu.Lock()
		delete(ln.l.listeners, ln.alpn)
		up := ln.l.up
		ln.l.mu.Unlock()
		if up {
			_ = ln.l.syncAllowed(context.Background())
		}
	})
	return nil
}

func (ln *Listener) Addr() net.Addr { return Addr{ID: ln.l.ID(), ALPN: ln.alpn} }

func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}

var probeClient = &http.Client{
	Timeout:       5 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func probe(ctx context.Context, url string) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(url, "/")+"/ping", nil)
	if err != nil {
		return false
	}
	res, err := probeClient.Do(req)
	if err != nil {
		return false
	}
	_ = res.Body.Close()
	return res.StatusCode == http.StatusOK
}
