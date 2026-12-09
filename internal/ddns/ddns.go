package ddns

import (
	"context"
	"crypto/ed25519"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/popcan-app/contracts/dns"

	"github.com/popcan-app/popcan/internal/store/db"
)

var (
	ErrOff         = errors.New("ddns: switched off")
	ErrNoIdentity  = errors.New("ddns: no popcan.app identity")
	ErrUnreachable = errors.New("ddns: popcan.app unreachable")
	ErrRefused     = errors.New("ddns: popcan.app refused the request")
	ErrReplay      = errors.New("ddns: a newer update exists")
	ErrFrozen      = errors.New("ddns: the name is frozen")
	ErrAddress     = errors.New("ddns: not a public address")
	ErrDocument    = errors.New("ddns: answer refused")
	ErrInput       = errors.New("ddns: invalid input")
)

type Busy struct{ After time.Duration }

func (b *Busy) Error() string { return "ddns: popcan.app asks to retry later" }

const (
	refreshEvery   = 5 * time.Minute
	leaseTTL       = 20 * time.Minute
	keepaliveEvery = 24 * time.Hour
	idle           = 24 * time.Hour
	quickEvery     = time.Minute
	quickRounds    = 5
	refusedRounds  = 3
	sendSpacing    = 30 * time.Second
	withdrawFor    = 24 * time.Hour
	issueTimeout   = 4 * time.Minute
	settleTime     = 45 * time.Second
)

var claimWaits = []time.Duration{time.Minute, 2 * time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour, 6 * time.Hour}

type Config struct {
	Enabled   bool
	DDNS      bool
	Portal    string
	Mode      string
	Name      string
	Listen    string
	Addresses string
	ACME      string
}

func (c Config) on() bool { return c.Enabled && c.DDNS }

type Options struct {
	Q         *db.Queries
	Root      ed25519.PublicKey
	Key       func(context.Context) (ed25519.PrivateKey, error)
	Config    func(context.Context) Config
	SetName   func(context.Context, string) error
	Dir       string
	Transport http.RoundTripper
	Listen    func(ctx context.Context, network, addr string) (net.Listener, error)
	Settle    func(context.Context, time.Duration) error
	Now       func() time.Time
	Log       *slog.Logger
}

type Service struct {
	opt    Options
	client *http.Client
	certs  certs
	kick   chan struct{}

	step sync.Mutex
	run  struct {
		claimKey    string
		forced      bool
		fails       int
		refused     int
		busy        bool
		notBefore   time.Time
		claims      int
		claimAt     time.Time
		quick       int
		certFails   int
		certAt      time.Time
		certLimited bool
	}

	mu       sync.Mutex
	cancel   context.CancelFunc
	force    bool
	handler  http.Handler
	server   *server
	serving  serving
	bindErr  bool
	declared map[netip.Addr]time.Time
}

type serving struct {
	name string
	key  ed25519.PrivateKey
	ddns bool
}

func New(opt Options) *Service {
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if opt.Log == nil {
		opt.Log = slog.New(slog.DiscardHandler)
	}
	if opt.Listen == nil {
		opt.Listen = (&net.ListenConfig{}).Listen
	}
	if opt.Settle == nil {
		opt.Settle = sleep
	}
	if opt.Transport == nil {
		opt.Transport = defaultTransport()
	}
	s := &Service{opt: opt, certs: certs{dir: opt.Dir}, kick: make(chan struct{}, 1), declared: map[netip.Addr]time.Time{}}
	s.client = &http.Client{Transport: gate{s}, Timeout: 30 * time.Second, CheckRedirect: noRedirect}
	return s
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (s *Service) Kick() {
	s.mu.Lock()
	s.force = true
	if s.cancel != nil {
		s.cancel()
	}
	s.mu.Unlock()
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

func (s *Service) Run(ctx context.Context, handler http.Handler) {
	s.mu.Lock()
	s.handler = handler
	s.mu.Unlock()
	defer s.stop()
	for {
		sctx, cancel := context.WithCancel(ctx)
		s.mu.Lock()
		s.cancel = cancel
		s.mu.Unlock()
		next := s.Step(sctx)
		cancel()
		t := time.NewTimer(max(next, time.Second))
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-s.kick:
			t.Stop()
		case <-t.C:
		}
	}
}

func (s *Service) takeForce() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.force
	s.force = false
	return f
}

func (s *Service) Step(ctx context.Context) time.Duration {
	s.step.Lock()
	defer s.step.Unlock()
	s.run.forced = s.takeForce()
	cfg := s.opt.Config(ctx)
	if !cfg.on() {
		s.stop()
		s.undeclare()
		if !cfg.Enabled {
			return idle
		}
	}
	if wait := s.run.notBefore.Sub(s.opt.Now()); wait > 0 && (s.run.busy || !s.run.forced) {
		return wait
	}
	key, err := s.opt.Key(ctx)
	if err != nil {
		s.stop()
		s.undeclare()
		if !cfg.on() {
			return idle
		}
		return quickEvery
	}
	var next time.Duration
	if cfg.on() {
		next, err = s.keep(ctx, cfg, key)
	} else {
		next, err = idle, s.withdraw(ctx, cfg, key, "")
	}
	if err == nil {
		s.run.fails, s.run.refused = 0, 0
		s.note(ctx, nil)
		return next
	}
	if ctx.Err() != nil || errors.Is(err, ErrOff) {
		return quickEvery
	}
	s.run.fails++
	s.note(ctx, err)
	wait := min(time.Minute<<min(s.run.fails-1, 5), refreshEvery)
	var busy *Busy
	switch {
	case errors.As(err, &busy):
		wait = min(max(busy.After, wait), idle)
	case errors.Is(err, ErrFrozen), errors.Is(err, ErrRefused):
		wait = time.Hour
	}
	s.run.busy = busy != nil
	s.run.notBefore = s.opt.Now().Add(wait)
	return wait
}

func (s *Service) note(ctx context.Context, err error) {
	code := codeOf(err)
	if ev, gerr := s.opt.Q.DDNSEvents(ctx); gerr == nil && ev.LastError == code && code == "" {
		return
	}
	if code != "" {
		s.opt.Log.Info("ddns update failed", "code", code)
	}
	_ = s.opt.Q.DDNSError(ctx, db.DDNSErrorParams{LastError: code, ErrorAt: s.opt.Now().Unix()})
}

func codeOf(err error) string {
	var busy *Busy
	switch {
	case err == nil:
		return ""
	case errors.As(err, &busy):
		return "busy"
	case errors.Is(err, ErrFrozen):
		return "frozen"
	case errors.Is(err, ErrRefused):
		return "refused"
	case errors.Is(err, ErrReplay):
		return "replay"
	case errors.Is(err, ErrAddress):
		return "address"
	case errors.Is(err, ErrDocument):
		return "document"
	case errors.Is(err, ErrUnreachable):
		return "unreachable"
	}
	return "failed"
}

func (s *Service) keep(ctx context.Context, cfg Config, key ed25519.PrivateKey) (time.Duration, error) {
	text := keyText(key)
	if err := s.opt.Q.DDNSOtherKeysDelete(ctx, text); err != nil {
		return 0, err
	}
	names, err := s.names(ctx, cfg, key)
	if err != nil {
		return 0, err
	}
	s.certs.retain(names)
	n, ok := pick(names, cfg.Name)
	if !ok {
		s.stop()
		return s.untilClaim(), nil
	}
	if err := s.withdraw(ctx, cfg, key, n.Name); err != nil && (errors.As(err, new(*Busy)) || errors.Is(err, ErrOff)) {
		return 0, err
	}
	if err := s.certificate(ctx, cfg, key, &n); err != nil {
		return 0, err
	}
	cert, err := s.certs.load(n.Name, s.opt.Now())
	mode := dns.ModeCert
	if err == nil {
		up := s.serve(ctx, cfg, key, n.Name, cert)
		if up && cfg.Mode == string(dns.ModeDDNS) {
			mode = dns.ModeDDNS
		}
	} else {
		s.stop()
	}
	s.mu.Lock()
	s.serving = serving{name: n.Name, key: key, ddns: mode == dns.ModeDDNS}
	s.mu.Unlock()
	if err := s.refresh(ctx, cfg, key, &n, mode); err != nil {
		if errors.Is(err, ErrRefused) {
			s.run.refused++
			if s.run.refused >= refusedRounds {
				s.run.refused = 0
				return 0, errors.Join(err, s.opt.Q.DDNSNameDelete(ctx, n.Name))
			}
		}
		return 0, err
	}
	next := refreshEvery
	if s.run.quick > 0 {
		next = quickEvery
	}
	if cfg.Name != "" && cfg.Name != n.Name {
		next = min(next, max(s.untilClaim(), quickEvery))
	}
	return next, nil
}

func (s *Service) untilClaim() time.Duration {
	return min(max(s.run.claimAt.Sub(s.opt.Now()), time.Second), idle)
}

func pick(names []db.DdnsName, want string) (db.DdnsName, bool) {
	if i := slices.IndexFunc(names, func(n db.DdnsName) bool { return n.Name == want }); i >= 0 {
		return names[i], true
	}
	if i := slices.IndexFunc(names, func(n db.DdnsName) bool { return n.Generated != 0 }); i >= 0 {
		return names[i], true
	}
	if len(names) > 0 {
		return names[0], true
	}
	return db.DdnsName{}, false
}

func (s *Service) names(ctx context.Context, cfg Config, key ed25519.PrivateKey) ([]db.DdnsName, error) {
	names, err := s.opt.Q.DDNSNames(ctx, keyText(key))
	if err != nil {
		return nil, err
	}
	wanted := cfg.Name == "" || slices.ContainsFunc(names, func(n db.DdnsName) bool { return n.Name == cfg.Name })
	if len(names) > 0 && wanted {
		s.run.claims, s.run.claimAt = 0, time.Time{}
		return names, nil
	}
	if s.run.claimKey != keyText(key) {
		s.run.claimKey, s.run.claims, s.run.claimAt = keyText(key), 0, time.Time{}
	}
	if s.opt.Now().Before(s.run.claimAt) {
		return names, nil
	}
	wait := claimWaits[min(s.run.claims, len(claimWaits)-1)]
	s.run.claims++
	s.run.claimAt = s.opt.Now().Add(wait)
	if err := s.claim(ctx, cfg, key, dns.Claim{}); err != nil && len(names) == 0 {
		return nil, err
	}
	return s.opt.Q.DDNSNames(ctx, keyText(key))
}

func (s *Service) withdraw(ctx context.Context, cfg Config, key ed25519.PrivateKey, except string) error {
	names, err := s.opt.Q.DDNSNames(ctx, keyText(key))
	if err != nil {
		return err
	}
	for _, n := range names {
		if n.Name == except || n.SentMode == "" || n.SentMode == string(dns.ModeOff) {
			continue
		}
		now := s.opt.Now()
		if now.Sub(time.Unix(n.SentAt, 0)) > withdrawFor {
			if err := s.opt.Q.DDNSNameSent(ctx, db.DDNSNameSentParams{Seq: n.Seq, SentMode: string(dns.ModeOff), SentAt: n.SentAt, UpdatedAt: now.Unix(), Name: n.Name}); err != nil {
				return err
			}
			continue
		}
		if err := s.send(withdrawing(ctx), cfg, key, &n, dns.Update{Mode: dns.ModeOff}); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) refresh(ctx context.Context, cfg Config, key ed25519.PrivateKey, n *db.DdnsName, mode dns.Mode) error {
	since := s.opt.Now().Sub(time.Unix(n.SentAt, 0))
	changed := n.SentMode != string(mode)
	forced := s.run.forced && since >= sendSpacing
	if mode == dns.ModeCert {
		s.undeclare()
		s.run.quick = 0
		if !changed && !forced && since < keepaliveEvery {
			return nil
		}
		return s.send(ctx, cfg, key, n, dns.Update{Mode: mode})
	}
	every := refreshEvery
	if s.run.quick > 0 {
		every = quickEvery
	}
	if !changed && !forced && since < every && s.holds() {
		return nil
	}
	a, aaaa, err := s.addresses(ctx, cfg)
	if err != nil {
		return err
	}
	if s.declare(a, aaaa) || changed {
		s.run.quick = quickRounds
	} else if s.run.quick > 0 {
		s.run.quick--
	}
	return s.send(ctx, cfg, key, n, dns.Update{Mode: mode, A: a, AAAA: aaaa})
}

func (s *Service) holds() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.declared) > 0
}

func (s *Service) undeclare() {
	s.mu.Lock()
	defer s.mu.Unlock()
	clear(s.declared)
	s.serving.ddns = false
}

func (s *Service) declare(a, aaaa *[]netip.Addr) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.opt.Now()
	added := false
	for v4, list := range map[bool]*[]netip.Addr{true: a, false: aaaa} {
		for old, at := range s.declared {
			if old.Is4() == v4 && ((list != nil && !slices.Contains(*list, old)) || now.Sub(at) > leaseTTL) {
				delete(s.declared, old)
			}
		}
		if list == nil {
			continue
		}
		for _, addr := range *list {
			if _, ok := s.declared[addr]; !ok {
				added = true
			}
			s.declared[addr] = now
		}
	}
	return added
}

func (s *Service) Forget(ctx context.Context) error {
	s.stop()
	s.undeclare()
	err := s.opt.Q.DDNSNamesClear(ctx)
	return errors.Join(err, s.certs.clear())
}
