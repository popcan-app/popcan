package calls

import (
	"context"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/audio"
	"github.com/popcan-app/popcan/internal/calls/notice"
	"github.com/popcan-app/popcan/internal/voice"
)

type pipeLeg struct {
	id    string
	codec voice.Codec
	in    chan []byte
	peer  *pipeLeg
	dtmf  chan rune
	sent  chan rune
	done  chan struct{}
	once  sync.Once
	ready chan struct{}
}

func pair(a, b voice.Codec) (*pipeLeg, *pipeLeg) {
	x := &pipeLeg{id: "x", codec: a, in: make(chan []byte, 512), dtmf: make(chan rune, 8), sent: make(chan rune, 8), done: make(chan struct{})}
	y := &pipeLeg{id: "y", codec: b, in: make(chan []byte, 512), dtmf: make(chan rune, 8), sent: make(chan rune, 8), done: make(chan struct{})}
	x.ready, y.ready = make(chan struct{}), make(chan struct{})
	x.peer, y.peer = y, x
	return x, y
}

func (l *pipeLeg) ID() string            { return l.id }
func (l *pipeLeg) Codec() voice.Codec    { return l.codec }
func (l *pipeLeg) DTMF() <-chan rune     { return l.dtmf }
func (l *pipeLeg) Done() <-chan struct{} { return l.done }

func (l *pipeLeg) ReadFrame(ctx context.Context) ([]byte, error) {
	select {
	case f := <-l.in:
		return f, nil
	case <-l.done:
		return nil, voice.ErrClosed
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (l *pipeLeg) WriteFrame(f []byte) error {
	if len(f) != voice.FrameSamples {
		return voice.ErrInvalid
	}
	select {
	case <-l.done:
		return voice.ErrClosed
	default:
	}
	select {
	case l.peer.in <- append([]byte(nil), f...):
	default:
	}
	return nil
}

func (l *pipeLeg) SendDTMF(_ context.Context, d rune) error {
	select {
	case l.sent <- d:
	default:
	}
	select {
	case l.peer.dtmf <- d:
	default:
	}
	return nil
}

func (l *pipeLeg) Hangup(context.Context) error {
	l.end()
	l.peer.end()
	return nil
}

func (l *pipeLeg) end() { l.once.Do(func() { close(l.done) }) }

type fakeOffer struct {
	id, account, to string
	from            voice.Party
	codec           voice.Codec
	rang            chan struct{}
	ringOnce        sync.Once
	gone            chan struct{}
	goneOnce        sync.Once
	mu              sync.Mutex
	rejected        voice.Rejection
	far             *pipeLeg
	answered        chan *pipeLeg
}

func newOffer(account string, from voice.Party, to string) *fakeOffer {
	return &fakeOffer{id: "o1", account: account, from: from, to: to, codec: voice.PCMA, rang: make(chan struct{}), gone: make(chan struct{}), answered: make(chan *pipeLeg, 1)}
}

func (o *fakeOffer) ID() string            { return o.id }
func (o *fakeOffer) Account() string       { return o.account }
func (o *fakeOffer) From() voice.Party     { return o.from }
func (o *fakeOffer) To() string            { return o.to }
func (o *fakeOffer) Gone() <-chan struct{} { return o.gone }
func (o *fakeOffer) Ring(context.Context) error {
	o.ringOnce.Do(func() { close(o.rang) })
	return nil
}

func (o *fakeOffer) Answer(context.Context) (voice.Leg, error) {
	select {
	case <-o.gone:
		return nil, voice.ErrClosed
	default:
	}
	ours, theirs := pair(o.codec, o.codec)
	o.mu.Lock()
	o.far = theirs
	o.mu.Unlock()
	o.answered <- theirs
	return ours, nil
}

func (o *fakeOffer) Reject(_ context.Context, r voice.Rejection) error {
	o.mu.Lock()
	o.rejected = r
	o.mu.Unlock()
	o.cancel()
	return nil
}

func (o *fakeOffer) cancel() { o.goneOnce.Do(func() { close(o.gone) }) }

func (o *fakeOffer) rejection() voice.Rejection {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.rejected
}

type fakePhone struct {
	mu      sync.Mutex
	cfg     voice.Config
	applied int
	in      chan voice.Offer
	dials   []voice.DialRequest
	refused *voice.Registration
	onDial  func(ctx context.Context, r voice.DialRequest) (voice.Leg, error)
}

func newPhone() *fakePhone { return &fakePhone{in: make(chan voice.Offer, 4)} }

func (p *fakePhone) Configure(_ context.Context, c voice.Config) error {
	if err := c.Validate(); err != nil {
		return err
	}
	p.mu.Lock()
	p.cfg = c
	p.applied++
	p.mu.Unlock()
	return nil
}

func (p *fakePhone) config() voice.Config {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cfg
}

func (p *fakePhone) Registrations() []voice.Registration {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := []voice.Registration{}
	for _, t := range p.cfg.Trunks {
		if p.refused != nil {
			r := *p.refused
			r.Account = t.ID
			out = append(out, r)
			continue
		}
		out = append(out, voice.Registration{Account: t.ID, State: voice.RegRegistered, At: time.Unix(1_800_000_000, 0)})
	}
	return out
}

func (p *fakePhone) Dial(ctx context.Context, r voice.DialRequest) (voice.Leg, error) {
	p.mu.Lock()
	p.dials = append(p.dials, r)
	f := p.onDial
	p.mu.Unlock()
	if f == nil {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return f(ctx, r)
}

func (p *fakePhone) dialed() []voice.DialRequest {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]voice.DialRequest(nil), p.dials...)
}

func (p *fakePhone) Incoming() <-chan voice.Offer { return p.in }
func (p *fakePhone) Close() error                 { return nil }

type fakeSoft struct {
	mu   sync.Mutex
	legs chan *pipeLeg
	fail error
	sdps []string
	slow bool
	at   []netip.Addr
}

type fakePanelLeg struct {
	*pipeLeg
	ready chan struct{}
}

func (l fakePanelLeg) Ready() <-chan struct{} { return l.ready }

func newSoft() *fakeSoft { return &fakeSoft{legs: make(chan *pipeLeg, 4)} }

func (f *fakeSoft) Accept(_ context.Context, sdp string, prefer voice.Codec, at []netip.Addr) (string, voice.PanelLeg, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil {
		return "", nil, f.fail
	}
	f.sdps = append(f.sdps, sdp)
	f.at = at
	ours, browser := pair(prefer, prefer)
	leg := fakePanelLeg{ours, browser.ready}
	if !f.slow {
		close(leg.ready)
	}
	f.legs <- browser
	if sdp, ok := strings.CutPrefix(sdp, "v=0"); ok {
		return "v=0" + sdp + "a=answer\r\n", leg, nil
	}
	return "answer-for-" + sdp, leg, nil
}

// shortPhrases is a loud notice of five frames.
func shortPhrases(string, notice.Kind) []int16 {
	return audio.Tone(300, 5*voice.FrameSamples, 0.5, 0)
}

type settingsFake struct {
	mu sync.Mutex
	m  map[string]string
}

func (s *settingsFake) Get(_ context.Context, k string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if v, ok := s.m[k]; ok {
		return v
	}
	switch k {
	case KeyVoicemail, KeyBlockSpam:
		return "true"
	}
	return ""
}

func (s *settingsFake) set(k, v string) {
	s.mu.Lock()
	s.m[k] = v
	s.mu.Unlock()
}
