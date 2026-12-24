package sipua

import (
	"context"
	"crypto/tls"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/emiago/sipgo"
	"github.com/emiago/sipgo/sip"

	"github.com/popcan-app/popcan/internal/voice"
	"github.com/popcan-app/popcan/internal/voice/soundport"
)

const (
	maxRingLimit = 3 * time.Minute
	maxSeen      = 512
	closeTimeout = 3 * time.Second
)

type Options struct {
	Log *slog.Logger
	// Sound is the port of all call sound; nil is a free port of its own.
	Sound       *soundport.Holder
	Now         func() time.Time
	TLS         *tls.Config
	Certificate *tls.Certificate
	RingLimit   time.Duration
	DialLimit   time.Duration
	RetryMin    time.Duration
	RetryMax    time.Duration
}

type Phone struct {
	log      *slog.Logger
	now      func() time.Time
	opts     Options
	incoming chan voice.Offer

	mu       sync.Mutex
	closed   bool
	cfg      voice.Config
	trunks   map[string]*trunk
	ep       *endpoint
	calls    int
	dialogs  map[string]*dialog
	offers   map[*offer]struct{}
	seen     map[string]struct{}
	seenRing []string
	cert     *tls.Certificate
}

var _ voice.Phone = (*Phone)(nil)

func New(o Options) *Phone {
	if o.Log == nil {
		o.Log = quiet
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.RingLimit <= 0 || o.RingLimit > maxRingLimit {
		o.RingLimit = maxRingLimit
	}
	if o.DialLimit <= 0 || o.DialLimit > maxRingLimit {
		o.DialLimit = maxRingLimit
	}
	if o.RetryMin <= 0 {
		o.RetryMin = 2 * time.Second
	}
	if o.RetryMax < o.RetryMin {
		o.RetryMax = max(5*time.Minute, o.RetryMin)
	}
	if o.Sound == nil {
		o.Sound = soundport.NewHolder("", func(context.Context) int { return 0 }, o.Log)
	}
	return &Phone{
		log:      o.Log,
		now:      o.Now,
		opts:     o,
		incoming: make(chan voice.Offer, voice.MaxOffers),
		trunks:   map[string]*trunk{},
		dialogs:  map[string]*dialog{},
		offers:   map[*offer]struct{}{},
		seen:     map[string]struct{}{},
	}
}

func (p *Phone) Incoming() <-chan voice.Offer { return p.incoming }

func (p *Phone) Configure(_ context.Context, c voice.Config) error {
	if c.Validate() != nil {
		return voice.ErrInvalid
	}
	c.Trunks = slices.Clone(c.Trunks)
	c.Endpoint.Users = slices.Clone(c.Endpoint.Users)
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return voice.ErrClosed
	}
	old := p.ep
	p.mu.Unlock()

	var fresh *endpoint
	if c.Endpoint.Listen != "" && (old == nil || !old.sameListener(c.Endpoint)) {
		cert, err := p.certificate()
		if err != nil {
			return voice.ErrFailed
		}
		if fresh, err = startEndpoint(p, c.Endpoint, cert); err != nil {
			return err
		}
	}

	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		if fresh != nil {
			fresh.close()
		}
		return voice.ErrClosed
	}
	var stop []*trunk
	want := map[string]voice.Account{}
	for _, a := range c.Trunks {
		want[a.ID] = a
	}
	for id, t := range p.trunks {
		if a, ok := want[id]; !ok || a != t.acc {
			stop = append(stop, t)
			delete(p.trunks, id)
		}
	}
	for _, a := range c.Trunks {
		if _, ok := p.trunks[a.ID]; !ok {
			p.trunks[a.ID] = startTrunk(p, a)
		}
	}
	var stopEP *endpoint
	switch {
	case c.Endpoint.Listen == "":
		stopEP, p.ep = p.ep, nil
	case fresh != nil:
		stopEP, p.ep = p.ep, fresh
	}
	if p.ep != nil {
		p.ep.setUsers(c.Endpoint)
	}
	p.cfg = c
	p.mu.Unlock()

	for _, t := range stop {
		go t.stop()
	}
	if stopEP != nil {
		go stopEP.close()
	}
	return nil
}

func (p *Phone) certificate() (*tls.Certificate, error) {
	if p.opts.Certificate != nil {
		return p.opts.Certificate, nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cert == nil {
		c, err := selfSigned(p.now())
		if err != nil {
			return nil, err
		}
		p.cert = &c
	}
	return p.cert, nil
}

func (p *Phone) Registrations() []voice.Registration {
	p.mu.Lock()
	ts := make([]*trunk, 0, len(p.trunks))
	for _, t := range p.trunks {
		ts = append(ts, t)
	}
	p.mu.Unlock()
	out := make([]voice.Registration, 0, len(ts))
	for _, t := range ts {
		out = append(out, t.registration())
	}
	slices.SortFunc(out, func(a, b voice.Registration) int { return strings.Compare(a.Account, b.Account) })
	return out
}

func (p *Phone) Contacts() []voice.Contact {
	p.mu.Lock()
	ep := p.ep
	p.mu.Unlock()
	if ep == nil {
		return []voice.Contact{}
	}
	return ep.contacts()
}

func (p *Phone) EndpointPort() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ep == nil {
		return 0
	}
	return p.ep.port
}

func (p *Phone) Dial(ctx context.Context, r voice.DialRequest) (voice.Leg, error) {
	if !voice.ValidToken(r.To, maxNumber) || (r.From != "" && !voice.ValidToken(r.From, maxNumber)) {
		return nil, voice.ErrInvalid
	}
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil, voice.ErrClosed
	}
	t, ep := p.trunks[r.Account], p.ep
	p.mu.Unlock()
	if r.Account == voice.EndpointAccount {
		if ep == nil || !ep.hasUser(r.To) {
			return nil, voice.ErrUnknown
		}
	} else if t == nil {
		return nil, voice.ErrUnknown
	}
	if err := p.acquire(); err != nil {
		return nil, err
	}
	var l *leg
	var err error
	if r.Account == voice.EndpointAccount {
		l, err = ep.dial(ctx, r.To)
	} else {
		l, err = t.dial(ctx, r)
	}
	if err != nil {
		p.release()
		return nil, err
	}
	p.log.Info("sipua: call connected", "leg", l.id, "direction", "out", "endpoint", r.Account == voice.EndpointAccount)
	return l, nil
}

func (p *Phone) acquire() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return voice.ErrClosed
	}
	limit := p.cfg.MaxCalls
	if limit == 0 {
		limit = voice.MaxCalls
	}
	if p.calls >= limit {
		return voice.ErrTooMany
	}
	p.calls++
	return nil
}

func (p *Phone) release() {
	p.mu.Lock()
	p.calls--
	p.mu.Unlock()
}

func (p *Phone) firstSight(req *sip.Request) bool {
	key := string(*req.CallID()) + "\x00" + fromTag(req)
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.seen[key]; ok {
		return false
	}
	if len(p.seenRing) >= maxSeen {
		delete(p.seen, p.seenRing[0])
		p.seenRing = p.seenRing[1:]
	}
	p.seen[key] = struct{}{}
	p.seenRing = append(p.seenRing, key)
	return true
}

func (p *Phone) route() (*soundport.Route, error) {
	port, err := p.opts.Sound.Get(context.Background())
	if err != nil {
		return nil, err
	}
	return port.Open()
}

func (p *Phone) media() voice.Media {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cfg.Media
}

func (p *Phone) guard(h sipgo.RequestHandler) sipgo.RequestHandler {
	return func(req *sip.Request, tx sip.ServerTransaction) {
		defer func() {
			if recover() != nil {
				p.log.Warn("sipua: request handler recovered")
				if !req.IsAck() {
					reply(tx, req, sip.StatusInternalServerError, "Server Error")
				}
			}
		}()
		if !withinCaps(req) {
			if !req.IsAck() {
				reply(tx, req, sip.StatusBadRequest, "Bad Request")
			}
			return
		}
		h(req, tx)
	}
}

func (p *Phone) Close() error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	p.closed = true
	close(p.incoming)
	offers := make([]*offer, 0, len(p.offers))
	for o := range p.offers {
		offers = append(offers, o)
	}
	legs := make([]*leg, 0, len(p.dialogs))
	for _, d := range p.dialogs {
		if d.leg != nil {
			legs = append(legs, d.leg)
		}
	}
	trunks := make([]*trunk, 0, len(p.trunks))
	for _, t := range p.trunks {
		trunks = append(trunks, t)
	}
	p.trunks = map[string]*trunk{}
	ep := p.ep
	p.ep = nil
	p.mu.Unlock()

	for _, o := range offers {
		o.finish(voice.RejectUnavailable)
	}
	ctx, cancel := context.WithTimeout(context.Background(), closeTimeout)
	defer cancel()
	var wg sync.WaitGroup
	for _, l := range legs {
		wg.Go(func() { l.end(ctx, true) })
	}
	wg.Wait()
	for _, t := range trunks {
		wg.Go(t.stop)
	}
	wg.Wait()
	if ep != nil {
		ep.close()
	}
	p.log.Info("sipua: closed", "offers", len(offers), "legs", len(legs), "trunks", len(trunks))
	return nil
}
