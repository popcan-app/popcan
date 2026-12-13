package netdata

import (
	"context"
	"crypto/x509"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/traffic"
)

var (
	ErrNoOrigDst = errors.New("netdata: original destination unavailable")
	ErrClosed    = errors.New("netdata: closed")
)

type Options struct {
	Now        func() time.Time
	Emit       func(traffic.Event)
	Log        *slog.Logger
	Loopback   []netip.Addr
	Owners     Owners
	OrigDst    func(net.Conn) (netip.AddrPort, error)
	Dial       func(ctx context.Context, network, addr string) (net.Conn, error)
	Self       func(netip.Addr) bool
	ResolvConf string
	Proc       string
	HTTP       *http.Client
	Roots      *x509.CertPool
	Sniff      time.Duration
	Timeout    time.Duration
	Listen     netplan.Listeners
	MaxConns   int
	MaxPerUID  int
}

type Plane struct {
	o   Options
	ctx context.Context

	stop     context.CancelFunc
	mu       sync.Mutex
	cur      atomic.Pointer[state]
	lists    map[string]*Blocklist
	running  *listeners
	names    *lru[nameKey, string]
	pinning  *traffic.Pinning
	misses   misses
	healthMu sync.Mutex
	health   map[string]string
	selfMu   sync.Mutex
	selfAt   time.Time
	selfSet  map[netip.Addr]bool
	egressUp atomic.Int32
	conns    chan struct{}
	decrypts chan struct{}
	uids     uidSlots
	live     liveSet
	queries  chan struct{}
	replays  chan struct{}
}

type state struct {
	cfg     *netplan.Sidecar
	ix      *netplan.Index
	egress  netip.AddrPort
	lists   []*Blocklist
	missing []string
	allow   *Blocklist
	ca      *traffic.CA
	decrypt map[string]traffic.Mode
	never   map[string]bool
	all     bool
	windows map[string]time.Time
	pins    map[[2]string]bool
	exitDNS map[string][]netip.Addr
	system  []netip.Addr
	policy  string
	uids    string
}

const (
	maxConns   = 768
	maxPerUID  = 256
	maxDecrypt = 48
	maxQueries = 256
	nameCache  = 65536
)

func New(o Options) *Plane {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.Emit == nil {
		o.Emit = func(traffic.Event) {}
	}
	if len(o.Loopback) == 0 {
		o.Loopback = []netip.Addr{netip.MustParseAddr("127.0.0.1"), netip.MustParseAddr("::1")}
	}
	if o.Owners == nil {
		o.Owners = newSysOwners(o.Proc)
	}
	if o.OrigDst == nil {
		o.OrigDst = OriginalDst
	}
	if o.Dial == nil {
		d := &net.Dialer{Timeout: 10 * time.Second}
		o.Dial = d.DialContext
	}
	if o.ResolvConf == "" {
		o.ResolvConf = "/etc/resolv.conf"
	}
	if o.HTTP == nil {
		o.HTTP = &http.Client{Timeout: 5 * time.Second}
	}
	if o.Sniff <= 0 {
		o.Sniff = 256 * time.Millisecond
	}
	if o.Timeout <= 0 {
		o.Timeout = 5 * time.Second
	}
	if o.MaxConns <= 0 {
		o.MaxConns = maxConns
	}
	if o.MaxPerUID <= 0 {
		o.MaxPerUID = maxPerUID
	}
	ctx, cancel := context.WithCancel(context.Background())
	p := &Plane{
		o: o, ctx: ctx, stop: cancel, lists: map[string]*Blocklist{},
		names: newLRU[nameKey, string](nameCache), pinning: traffic.NewPinning(o.Now),
		health: map[string]string{}, conns: make(chan struct{}, o.MaxConns), queries: make(chan struct{}, maxQueries), replays: make(chan struct{}, maxReplays),
		decrypts: make(chan struct{}, maxDecrypt), uids: uidSlots{n: map[int]int{}}, live: liveSet{m: map[*liveConn]struct{}{}},
	}
	p.misses.init()
	if o.Listen != (netplan.Listeners{}) {
		p.running = p.listen(o.Listen)
	}
	go p.flushLoop()
	return p
}

func (p *Plane) now() time.Time { return p.o.Now() }

func (p *Plane) Apply(s netplan.Sidecar) (netplan.Applied, error) {
	if err := s.Validate(); err != nil {
		return netplan.Applied{}, netplan.ErrConfig
	}
	var old *listeners
	defer func() {
		if old != nil {
			old.wait()
		}
	}()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ctx.Err() != nil {
		return netplan.Applied{}, ErrClosed
	}
	if cur := p.cur.Load(); cur != nil && s.Generation < cur.cfg.Generation {
		return netplan.Applied{}, netplan.ErrStale
	}
	st, err := p.build(&s)
	if err != nil {
		return netplan.Applied{}, err
	}
	prev := p.cur.Swap(st)
	if prev == nil || prev.cfg.Device != s.Device {
		p.names.clear()
	}
	p.dropPins(prev, st)
	if p.running == nil || p.running.ports != s.Listeners {
		if old = p.running; old != nil {
			old.shutdown()
		}
		p.running = p.listen(s.Listeners)
	} else {
		p.retry(p.running)
	}
	p.recheck()
	for _, name := range listenParts {
		p.emitPart(name)
	}
	p.emitHealth("config", true, missingErr(st.missing), s.Generation)
	return netplan.Applied{Generation: s.Generation}, nil
}

const pinConfirm = time.Minute

func (p *Plane) dropPins(prev, st *state) {
	for _, pin := range p.pinning.List(st.cfg.Device) {
		k := [2]string{pin.Package, pin.Host}
		if st.pins[k] {
			continue
		}
		dropped := prev != nil && prev.cfg.Device == st.cfg.Device && prev.pins[k]
		if dropped || p.now().Sub(pin.Since) >= pinConfirm {
			p.pinning.Forget(st.cfg.Device, pin.Package, pin.Host)
		}
	}
}

func missingErr(m []string) string {
	if len(m) > 0 {
		return "blocklist-missing"
	}
	return ""
}

func (p *Plane) build(s *netplan.Sidecar) (*state, error) {
	st := &state{
		cfg: s, ix: netplan.NewIndex(s), allow: newSuffixSet(s.DNS.Allow),
		decrypt: map[string]traffic.Mode{}, never: map[string]bool{}, windows: map[string]time.Time{}, pins: map[[2]string]bool{},
		exitDNS: map[string][]netip.Addr{}, system: readResolvConf(p.o.ResolvConf),
	}
	st.egress, _ = netip.ParseAddrPort(s.Egress.Addr)
	st.policy, st.uids = s.Prints()
	for _, ref := range s.DNS.Blocklists {
		if b := p.lists[ref.ID]; b != nil && b.SHA256 == ref.SHA256 {
			st.lists = append(st.lists, b)
		} else {
			st.missing = append(st.missing, ref.ID)
		}
	}
	if len(s.Mitm.CertPEM) > 0 {
		ca, err := traffic.LoadCA(s.Mitm.CertPEM, s.Mitm.KeyPEM, p.o.Now, 1024)
		if err != nil {
			return nil, netplan.ErrConfig
		}
		st.ca = ca
	}
	for _, a := range s.Mitm.Apps {
		st.decrypt[a.Package] = a.Mode
	}
	st.all = s.Mitm.Default == traffic.Always
	for _, pkg := range s.Mitm.Never {
		st.never[pkg] = true
	}
	for _, w := range s.Mitm.Windows {
		st.windows[w.Package] = w.Until
	}
	for _, pin := range s.Mitm.Pins {
		st.pins[[2]string{pin.Package, pin.Host}] = true
	}
	for _, e := range s.DNS.ExitDNS {
		for _, sv := range e.Servers {
			if a, err := netip.ParseAddr(sv); err == nil {
				st.exitDNS[e.Exit] = append(st.exitDNS[e.Exit], a)
			}
		}
	}
	return st, nil
}

func (p *Plane) PutBlocklist(ref netplan.BlocklistRef, body []byte) error {
	b, err := ParseBlocklist(ref.ID, body)
	if err != nil || b.SHA256 != ref.SHA256 {
		return ErrBlocklist
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.lists[ref.ID] = b
	if cur := p.cur.Load(); cur != nil && slices.Contains(cur.missing, ref.ID) {
		if st, err := p.build(cur.cfg); err == nil {
			p.cur.Store(st)
		}
	}
	return nil
}

func (p *Plane) State() netplan.State {
	p.mu.Lock()
	defer p.mu.Unlock()
	s := netplan.State{Blocklists: []netplan.BlocklistRef{}}
	if cur := p.cur.Load(); cur != nil {
		s.Generation, s.Listeners = cur.cfg.Generation, cur.cfg.Listeners
		s.Egress, s.Guard, s.Policy, s.UIDs = cur.cfg.Egress.Addr, slices.Clone(cur.cfg.Guard), cur.policy, cur.uids
	}
	for _, id := range netplan.Blocklists {
		if b := p.lists[id]; b != nil {
			s.Blocklists = append(s.Blocklists, netplan.BlocklistRef{ID: id, SHA256: b.SHA256})
		}
	}
	return s
}

func (p *Plane) Close() error {
	p.mu.Lock()
	p.stop()
	old := p.running
	p.running = nil
	if old != nil {
		old.shutdown()
	}
	p.mu.Unlock()
	if old != nil {
		old.wait()
	}
	return nil
}

func (p *Plane) retryListeners() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.running != nil && p.ctx.Err() == nil {
		p.retry(p.running)
	}
}

func (p *Plane) self(a netip.Addr) bool {
	a = a.Unmap()
	if p.o.Self != nil {
		return p.o.Self(a)
	}
	p.selfMu.Lock()
	defer p.selfMu.Unlock()
	if p.selfSet == nil || p.now().Sub(p.selfAt) > 30*time.Second {
		set := map[netip.Addr]bool{}
		if addrs, err := net.InterfaceAddrs(); err == nil {
			for _, ad := range addrs {
				if n, ok := ad.(*net.IPNet); ok {
					if ip, ok := netip.AddrFromSlice(n.IP); ok {
						set[ip.Unmap()] = true
					}
				}
			}
		}
		p.selfSet, p.selfAt = set, p.now()
	}
	return p.selfSet[a]
}

func (p *Plane) acquire(sem chan struct{}) bool {
	select {
	case sem <- struct{}{}:
		return true
	default:
		return false
	}
}
