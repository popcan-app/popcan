package wireguard

import (
	"bufio"
	"context"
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
	"golang.zx2c4.com/wireguard/tun/netstack"

	"github.com/popcan-app/popcan/internal/exits"
)

const (
	DownAfter      = 180 * time.Second
	defaultTick    = 5 * time.Second
	resolveTimeout = 10 * time.Second
	probeTimeout   = 5 * time.Second
)

var (
	ErrNetwork = errors.New("wireguard: only tcp to an IP literal")
	ErrNoRoute = errors.New("wireguard: target outside the exit's allowed IPs")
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
	tnet     *netstack.Net
	endpoint netip.AddrPort
	started  time.Time
	downAt   time.Time
	latency  time.Duration
	err      string
	setupErr bool
	cancel   context.CancelFunc
	restarts int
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

func (p *Pool) Apply(_ context.Context, specs []exits.Spec) error {
	if err := exits.Check(specs); err != nil {
		return err
	}
	cfgs := make([]config, len(specs))
	for i, s := range specs {
		c, err := parse(s)
		if err != nil {
			return exits.ErrSpec
		}
		cfgs[i] = c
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
	t.downAt = time.Time{}
	t.err, t.setupErr = "", false
	t.mu.Unlock()
	p.wg.Go(func() { p.connect(ctx, t) })
}

func (p *Pool) connect(ctx context.Context, t *tunnel) {
	ep, err := p.resolve(ctx, t.cfg)
	if err != nil {
		t.fail(ctx, "resolve", false)
		return
	}
	tunDev, tnet, err := netstack.CreateNetTUN(t.cfg.addrs, t.cfg.dns, t.cfg.mtu)
	if err != nil {
		t.fail(ctx, "setup", true)
		return
	}
	dev := device.NewDevice(tunDev, conn.NewDefaultBind(), device.NewLogger(device.LogLevelSilent, ""))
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

func (t *tunnel) stats() stats {
	var s stats
	if t.dev == nil {
		return s
	}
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

func (p *Pool) healthLocked(id string, t *tunnel, now time.Time) exits.Health {
	st := t.stats()
	h := exits.Health{ID: id, LastHandshake: st.handshake, RX: st.rx, TX: st.tx, Latency: t.latency, Error: t.err}
	switch {
	case t.setupErr:
		h.State = exits.Off
	case !st.handshake.IsZero() && now.Sub(st.handshake) < p.o.DownAfter:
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
		out = append(out, p.healthLocked(ids[i], t, now))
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
		h := p.healthLocked(id, t, now)
		restart := false
		switch {
		case h.State != exits.Down:
			t.downAt = time.Time{}
		case t.downAt.IsZero():
			t.downAt = now
		default:
			restart = t.spec.Reconnect > 0 && now.Sub(t.downAt) >= t.spec.Reconnect
		}
		if restart {
			t.restarts++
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

func (p *Pool) ready(exit string) (*tunnel, *netstack.Net, error) {
	t, err := p.lookup(exit)
	if err != nil {
		return nil, nil, err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if p.healthLocked(exit, t, p.o.Now()).State != exits.Up || t.tnet == nil {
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
	c, err := tnet.DialContextTCPAddrPort(ctx, ap)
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
	target := t.endpoint
	if len(t.cfg.dns) > 0 {
		target = netip.AddrPortFrom(t.cfg.dns[0], 53)
	}
	t.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	begin := time.Now()
	c, err := tnet.DialContextTCPAddrPort(ctx, target)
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
