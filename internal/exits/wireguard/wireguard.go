package wireguard

import (
	"bufio"
	"context"
	"encoding/hex"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"

	"github.com/popcan-app/popcan/internal/exits"
)

const (
	DownAfter = 180 * time.Second
	// SilentAfter is how long a peer may leave packets unanswered. A live one answers within 10 s, with a keepalive if
	// nothing else, and the device tries a new handshake after 15 s.
	SilentAfter    = 25 * time.Second
	defaultTick    = 5 * time.Second
	resolveTimeout = 10 * time.Second
	probeTimeout   = 5 * time.Second
	statsMaxAge    = time.Second
	retryMax       = 5 * time.Minute
)

var (
	ErrNetwork = errors.New("wireguard: only tcp to an IP literal")
	ErrNoRoute = errors.New("wireguard: target outside the exit's allowed IPs")
	ErrNoProbe = exits.ErrNoProbe
)

type Options struct {
	Log       *slog.Logger
	Now       func() time.Time
	Resolve   func(ctx context.Context, host string) ([]netip.Addr, error)
	DownAfter time.Duration
	Tick      time.Duration
}

type Pool struct {
	o Options

	mu      sync.Mutex
	tunnels map[string]*tunnel
	closed  bool
	wg      sync.WaitGroup
	stop    chan struct{}
}

type tunnel struct {
	cfg config
	fp  string

	mu       sync.Mutex
	spec     exits.Spec
	dev      *device.Device
	tnet     *netTun
	endpoint netip.AddrPort
	started  time.Time
	downAt   time.Time
	latency  time.Duration
	err      string
	setupErr bool
	cancel   context.CancelFunc
	restarts int
	failures int
	retryAt  time.Time
	cached   stats
	statsAt  time.Time
	heard    uint64
	asked    time.Time
}

func New(o Options) *Pool {
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Resolve == nil {
		o.Resolve = func(ctx context.Context, host string) ([]netip.Addr, error) {
			return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		}
	}
	if o.DownAfter <= 0 {
		o.DownAfter = DownAfter
	}
	if o.Tick <= 0 {
		o.Tick = defaultTick
	}
	p := &Pool{o: o, tunnels: map[string]*tunnel{}, stop: make(chan struct{})}
	p.wg.Go(p.loop)
	return p
}

func (p *Pool) loop() {
	t := time.NewTicker(p.o.Tick)
	defer t.Stop()
	for {
		select {
		case <-p.stop:
			return
		case <-t.C:
			p.tick()
		}
	}
}

func (p *Pool) Validate(specs []exits.Spec) error {
	_, err := parseAll(specs)
	return err
}

func parseAll(specs []exits.Spec) ([]config, error) {
	if err := exits.Check(specs); err != nil {
		return nil, err
	}
	cfgs := make([]config, len(specs))
	for i, s := range specs {
		c, err := parse(s)
		if err != nil {
			return nil, exits.ErrSpec
		}
		cfgs[i] = c
	}
	return cfgs, nil
}

func (p *Pool) Apply(_ context.Context, specs []exits.Spec) error {
	cfgs, err := parseAll(specs)
	if err != nil {
		return err
	}
	var stale []func()
	defer func() { closeAll(stale) }()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return exits.ErrClosed
	}
	want := map[string]bool{}
	for i, s := range specs {
		want[s.ID] = true
		fp := cfgs[i].fingerprint()
		if t, ok := p.tunnels[s.ID]; ok && t.fp == fp {
			t.mu.Lock()
			t.spec = s
			t.mu.Unlock()
			continue
		} else if ok {
			stale = append(stale, t.detach())
		}
		t := &tunnel{cfg: cfgs[i], fp: fp, spec: s}
		p.tunnels[s.ID] = t
		p.start(t)
	}
	for id, t := range p.tunnels {
		if !want[id] {
			stale = append(stale, t.detach())
			delete(p.tunnels, id)
		}
	}
	return nil
}

func (p *Pool) start(t *tunnel) {
	ctx, cancel := context.WithCancel(context.Background())
	t.mu.Lock()
	t.cancel = cancel
	t.started = p.o.Now()
	t.downAt, t.retryAt = time.Time{}, time.Time{}
	t.err, t.setupErr = "", false
	t.cached, t.statsAt = stats{}, time.Time{}
	t.heard, t.asked = 0, time.Time{}
	t.mu.Unlock()
	p.wg.Go(func() { p.connect(ctx, t) })
}

func (p *Pool) connect(ctx context.Context, t *tunnel) {
	ep, err := p.resolve(ctx, t.cfg)
	if err != nil {
		t.fail(ctx, "resolve", false)
		return
	}
	tnet, err := newTun(t.cfg.addrs, t.cfg.mtu)
	if err != nil {
		t.fail(ctx, "setup", true)
		return
	}
	dev := device.NewDevice(tnet, conn.NewDefaultBind(), device.NewLogger(device.LogLevelSilent, ""))
	if err := dev.IpcSet(t.cfg.uapi(ep)); err != nil {
		dev.Close()
		t.fail(ctx, "setup", true)
		return
	}
	if err := dev.Up(); err != nil {
		dev.Close()
		t.fail(ctx, "bind", false)
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if ctx.Err() != nil {
		dev.Close()
		return
	}
	t.dev, t.tnet, t.endpoint = dev, tnet, ep
	t.statsAt = time.Time{}
}

func (t *tunnel) fail(ctx context.Context, code string, setup bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if ctx.Err() == nil {
		t.err, t.setupErr = code, setup
	}
}

func (p *Pool) resolve(ctx context.Context, c config) (netip.AddrPort, error) {
	if a, err := netip.ParseAddr(c.host); err == nil {
		return netip.AddrPortFrom(a, c.port), nil
	}
	ctx, cancel := context.WithTimeout(ctx, resolveTimeout)
	defer cancel()
	addrs, err := p.o.Resolve(ctx, c.host)
	if err != nil {
		return netip.AddrPort{}, err
	}
	var v6 netip.Addr
	for _, a := range addrs {
		a = a.Unmap()
		if !a.IsValid() || a.IsUnspecified() || a.IsMulticast() {
			continue
		}
		if a.Is4() {
			return netip.AddrPortFrom(a, c.port), nil
		}
		if !v6.IsValid() {
			v6 = a
		}
	}
	if !v6.IsValid() {
		return netip.AddrPort{}, ErrNoRoute
	}
	return netip.AddrPortFrom(v6, c.port), nil
}

func (t *tunnel) detach() func() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.cancel != nil {
		t.cancel()
	}
	dev := t.dev
	t.dev, t.tnet = nil, nil
	t.cached, t.statsAt = stats{}, time.Time{}
	return func() {
		if dev != nil {
			dev.Close()
		}
	}
}

func closeAll(fs []func()) {
	for _, f := range fs {
		f()
	}
}

type stats struct {
	handshake time.Time
	rx, tx    uint64
}

func (t *tunnel) stats(maxAge time.Duration) stats {
	if t.dev == nil {
		return stats{}
	}
	if !t.statsAt.IsZero() && time.Since(t.statsAt) < maxAge {
		return t.cached
	}
	t.cached, t.statsAt = t.readStats(), time.Now()
	return t.cached
}

func (t *tunnel) readStats() stats {
	var s stats
	text, err := t.dev.IpcGet()
	if err != nil {
		return s
	}
	var sec, nsec int64
	sc := bufio.NewScanner(strings.NewReader(text))
	for sc.Scan() {
		k, v, _ := strings.Cut(sc.Text(), "=")
		switch k {
		case "last_handshake_time_sec":
			sec, _ = strconv.ParseInt(v, 10, 64)
		case "last_handshake_time_nsec":
			nsec, _ = strconv.ParseInt(v, 10, 64)
		case "rx_bytes":
			s.rx, _ = strconv.ParseUint(v, 10, 64)
		case "tx_bytes":
			s.tx, _ = strconv.ParseUint(v, 10, 64)
		}
	}
	if sec > 0 {
		s.handshake = time.Unix(sec, nsec)
	}
	return s
}

// listen notes since when packets of the apps get no answer. The device's own keepalives do not count: nobody answers them.
func (t *tunnel) listen(now time.Time, rx uint64) {
	switch {
	case t.tnet == nil:
	case rx != t.heard:
		t.heard, t.asked = rx, time.Time{}
		t.tnet.sent.Store(false)
	case t.asked.IsZero() && t.tnet.sent.Load():
		t.asked = now
	}
}

func (t *tunnel) silent(now time.Time) bool {
	return !t.asked.IsZero() && now.Sub(t.asked) >= SilentAfter
}

// call asks a silent peer for a handshake, at most every 5 s. The device itself gives up after 90 s, until its key is old.
func (t *tunnel) call() {
	key, err := hex.DecodeString(t.cfg.peer)
	if err != nil || t.dev == nil {
		return
	}
	if peer := t.dev.LookupPeer(device.NoisePublicKey(key)); peer != nil {
		_ = peer.SendHandshakeInitiation(true)
	}
}

func (p *Pool) healthLocked(id string, t *tunnel, now time.Time, maxAge time.Duration) exits.Health {
	st := t.stats(maxAge)
	t.listen(now, st.rx)
	h := exits.Health{ID: id, LastHandshake: st.handshake, RX: st.rx, TX: st.tx, Latency: t.latency, Error: t.err}
	switch {
	case t.setupErr:
		h.State = exits.Off
	case !st.handshake.IsZero() && now.Sub(st.handshake) < p.o.DownAfter && !t.silent(now):
		h.State, h.Error = exits.Up, ""
	case st.handshake.IsZero() && t.err == "" && now.Sub(t.started) < p.o.DownAfter:
		h.State = exits.Connecting
	default:
		h.State = exits.Down
		if h.Error == "" {
			h.Error = "handshake"
		}
	}
	return h
}

func (p *Pool) Health() []exits.Health {
	p.mu.Lock()
	ids := slices.Sorted(func(yield func(string) bool) {
		for id := range p.tunnels {
			if !yield(id) {
				return
			}
		}
	})
	tunnels := make([]*tunnel, len(ids))
	for i, id := range ids {
		tunnels[i] = p.tunnels[id]
	}
	p.mu.Unlock()
	now := p.o.Now()
	out := make([]exits.Health, 0, len(ids))
	for i, t := range tunnels {
		t.mu.Lock()
		out = append(out, p.healthLocked(ids[i], t, now, 0))
		t.mu.Unlock()
	}
	return out
}

func (p *Pool) tick() {
	var stale []func()
	defer func() { closeAll(stale) }()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return
	}
	now := p.o.Now()
	for id, t := range p.tunnels {
		t.mu.Lock()
		h := p.healthLocked(id, t, now, 0)
		restart := false
		switch {
		case h.State != exits.Down:
			t.downAt = time.Time{}
			if h.State == exits.Up {
				t.failures = 0
			}
		case t.downAt.IsZero():
			t.downAt = now
		default:
			restart = t.spec.Reconnect > 0 && now.Sub(t.downAt) >= t.spec.Reconnect
		}
		if !restart && !t.setupErr && (t.err == "resolve" || t.err == "bind") {
			if t.retryAt.IsZero() {
				t.retryAt = now.Add(min(p.o.Tick<<min(t.failures, 16), retryMax))
			} else if !now.Before(t.retryAt) {
				restart = true
				t.failures++
			}
		}
		if restart {
			t.restarts++
		} else if t.silent(now) {
			t.call()
		}
		t.mu.Unlock()
		if restart {
			p.o.Log.Info("exit reconnecting", "exit", id)
			stale = append(stale, t.detach())
			p.start(t)
		}
	}
}

func (p *Pool) lookup(exit string) (*tunnel, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil, exits.ErrClosed
	}
	t, ok := p.tunnels[exit]
	if !ok {
		return nil, exits.ErrUnknown
	}
	return t, nil
}

func (p *Pool) ready(exit string) (*tunnel, *netTun, error) {
	t, err := p.lookup(exit)
	if err != nil {
		return nil, nil, err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if p.healthLocked(exit, t, p.o.Now(), statsMaxAge).State != exits.Up || t.tnet == nil {
		return nil, nil, exits.ErrDown
	}
	return t, t.tnet, nil
}

func (p *Pool) Dial(ctx context.Context, exit, network, addr string) (net.Conn, error) {
	t, tnet, err := p.ready(exit)
	if err != nil {
		return nil, err
	}
	ap, err := netip.ParseAddrPort(addr)
	if err != nil || ap.Port() == 0 || ap.Addr().Zone() != "" || (network != "tcp" && network != "tcp4" && network != "tcp6") {
		return nil, ErrNetwork
	}
	ap = netip.AddrPortFrom(ap.Addr().Unmap(), ap.Port())
	if !t.cfg.routes(ap.Addr()) {
		return nil, ErrNoRoute
	}
	c, err := tnet.dial(ctx, ap)
	if err != nil {
		return nil, errors.New("wireguard: dial failed")
	}
	return c, nil
}

func (p *Pool) Probe(ctx context.Context, exit string) (time.Duration, error) {
	t, tnet, err := p.ready(exit)
	if err != nil {
		return 0, err
	}
	t.mu.Lock()
	target, ok := t.probeTarget()
	t.mu.Unlock()
	if !ok {
		return 0, ErrNoProbe
	}
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	begin := time.Now()
	c, err := tnet.dial(ctx, target)
	d := max(time.Since(begin), time.Microsecond)
	if err == nil {
		_ = c.Close()
	} else if !strings.Contains(err.Error(), "refused") {
		t.mu.Lock()
		t.err = "probe"
		t.mu.Unlock()
		return 0, exits.ErrDown
	}
	t.mu.Lock()
	t.latency, t.err = d, ""
	t.mu.Unlock()
	return d, nil
}

func (t *tunnel) probeTarget() (netip.AddrPort, bool) {
	usable := func(a netip.Addr) bool {
		return a.IsValid() && t.cfg.routes(a) && slices.ContainsFunc(t.cfg.addrs, func(own netip.Addr) bool { return own.Is4() == a.Is4() })
	}
	for _, d := range t.cfg.dns {
		if usable(d) {
			return netip.AddrPortFrom(d, 53), true
		}
	}
	if usable(t.endpoint.Addr()) {
		return t.endpoint, true
	}
	return netip.AddrPort{}, false
}

func (p *Pool) Close() error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	p.closed = true
	close(p.stop)
	var stale []func()
	for id, t := range p.tunnels {
		stale = append(stale, t.detach())
		delete(p.tunnels, id)
	}
	p.mu.Unlock()
	closeAll(stale)
	p.wg.Wait()
	return nil
}
