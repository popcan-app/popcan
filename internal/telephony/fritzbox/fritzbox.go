package fritzbox

import (
	"context"
	"crypto/sha256"
	"errors"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/telephony"
)

// Kind is the provider's name.
const Kind = "fritzbox"

const maxBoxes = 32

type Options struct {
	// Confirmer gives the confirmations of a box; without one nothing that needs one is started.
	Confirmer func(cred telephony.Credentials) Confirmer
	// Keeper keeps failed confirmations; in memory when nil.
	Keeper Keeper
	// Dial replaces the guarded dialer, for tests.
	Dial func(ctx context.Context, network, address string) (net.Conn, error)
	Now  func() time.Time
	Wait func(ctx context.Context, d time.Duration) error
}

// Provider keeps one Box for each box and user, so that polls, sends and the setup share a session and one lock.
type Provider struct {
	o     Options
	mu    sync.Mutex
	boxes map[[sha256.Size]byte]*Box
	order [][sha256.Size]byte
	// turns hold one confirmation at a time for each address, whoever is signed in.
	turns map[string]chan struct{}
	holds map[[sha256.Size]byte]hold
}

func New(o Options) *Provider {
	if o.Dial == nil {
		o.Dial = guarded()
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Wait == nil {
		o.Wait = wait
	}
	if o.Keeper == nil {
		o.Keeper = &memory{tries: map[string]Tries{}}
	}
	return &Provider{o: o, boxes: map[[sha256.Size]byte]*Box{}, turns: map[string]chan struct{}{}, holds: map[[sha256.Size]byte]hold{}}
}

func wait(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

type memory struct {
	mu    sync.Mutex
	tries map[string]Tries
}

func (m *memory) Tries(_ context.Context, host string) Tries {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.tries[host]
}

func (m *memory) SetTries(_ context.Context, host string, t Tries) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.tries) >= maxBoxes {
		clear(m.tries)
	}
	m.tries[host] = t
}

func keyOf(cred telephony.Credentials) [sha256.Size]byte {
	return sha256.Sum256([]byte(strings.Join([]string{cred.Host, cred.Account, cred.Secret, cred.Key, strconv.FormatBool(cred.Plain)}, "\x00")))
}

// turn needs p.mu.
func (p *Provider) turn(host string) chan struct{} {
	c := p.turns[host]
	if c == nil {
		c = make(chan struct{}, 1)
		p.turns[host] = c
	}
	return c
}

// Once is a box for credentials that nothing keeps: whoever asks for it ends it with Done.
func (p *Provider) Once(cred telephony.Credentials) *Box {
	p.mu.Lock()
	defer p.mu.Unlock()
	b := newBox(cred, p.o, p.turn(cred.Host))
	if h, ok := p.holds[keyOf(cred)]; ok {
		b.held, b.heldUntil, b.refused = h.err, h.until, h.refused
	}
	return b
}

// Done signs a box of Once out. That its password was refused is remembered, the password is not.
func (p *Provider) Done(ctx context.Context, b *Box) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	defer cancel()
	b.SignOut(ctx)
	b.mu.Lock()
	h, key := hold{b.held, b.heldUntil, b.refused}, keyOf(b.cred)
	b.mu.Unlock()
	p.mu.Lock()
	defer p.mu.Unlock()
	if h.err == nil {
		delete(p.holds, key)
		return
	}
	if len(p.holds) >= maxBoxes {
		clear(p.holds)
	}
	p.holds[key] = h
}

// Box is the one box for these credentials.
func (p *Provider) Box(cred telephony.Credentials) *Box {
	key := keyOf(cred)
	p.mu.Lock()
	defer p.mu.Unlock()
	if b, ok := p.boxes[key]; ok {
		return b
	}
	if len(p.order) == maxBoxes {
		delete(p.boxes, p.order[0])
		p.order = p.order[1:]
	}
	b := newBox(cred, p.o, p.turn(cred.Host))
	p.boxes[key] = b
	p.order = append(p.order, key)
	return b
}

func (p *Provider) Kind() string { return Kind }

// Numbers leaves out a number the box does not name in full; the owner types it in the setup.
func (p *Provider) Numbers(ctx context.Context, cred telephony.Credentials) ([]telephony.Number, error) {
	b := p.Box(cred)
	if _, err := b.Rights(ctx); err != nil {
		return nil, err
	}
	nums, err := b.Numbers(ctx)
	if err != nil {
		return nil, err
	}
	sms := false
	if len(nums) > 0 && nums[0].SIM() {
		if sms, _, err = b.SMS(ctx); err != nil {
			return nil, err
		}
	}
	out := make([]telephony.Number, 0, len(nums))
	for _, n := range nums {
		if n.Full != "" {
			out = append(out, telephony.Number{Number: n.Full, RemoteID: n.Raw, Caps: Caps(n, sms)})
		}
	}
	return out, nil
}

// Caps are what a number can do: every one calls, and that of the SIM card has the SMS of the box.
func Caps(n Number, sms bool) []telephony.Capability {
	c := []telephony.Capability{telephony.CapVoice}
	if sms && n.SIM() {
		c = append(c, telephony.CapSMS)
	}
	return c
}

// SMS says whether the box has SMS and whether its second confirmation is on, without which it sends none.
func (b *Box) SMS(ctx context.Context) (has, confirms bool, err error) {
	l, err := b.smsList(ctx)
	if f, _ := FaultOf(err); err != nil && f == FaultNoSMS {
		return false, false, nil
	}
	return err == nil, bool(l.Confirms), err
}

// Send sends a longer text as several SMS, each with a confirmation of its own.
func (p *Provider) Send(ctx context.Context, cred telephony.Credentials, from, to, text string) (telephony.Message, error) {
	to = telephony.Normalize(to)
	parts := Parts(text)
	if !strings.HasPrefix(to, "+") || len(parts) == 0 || len(parts) > MaxParts {
		return telephony.Message{}, fault(FaultInput, telephony.ErrInvalid)
	}
	m := telephony.Message{From: from, To: to, Text: text, At: p.o.Now(), Direction: telephony.Out}
	if len(parts) > 1 {
		m.Parts = slices.Repeat([]telephony.PartState{telephony.PartStayed}, len(parts))
	}
	asker := ctx
	for i, part := range parts {
		if i > 0 {
			// The rest goes even when the asker is gone, as half a text is worse than none, but nobody presses for it then.
			if ctx = context.WithoutCancel(asker); asker.Err() != nil {
				ctx = telephony.WithoutPerson(ctx)
			}
		}
		uid, err := p.Box(cred).SendSMS(ctx, to, part)
		if err != nil {
			if m.Parts != nil && errors.Is(err, telephony.ErrUnsure) {
				m.Parts[i] = telephony.PartUnsure
			}
			if i > 0 {
				err = errors.Join(telephony.ErrPartial, err)
			}
			return m, err
		}
		if m.Parts != nil {
			m.Parts[i] = telephony.PartSent
		}
		if i == 0 && uid != "" {
			m.RemoteID = remoteID(uid, m.At)
		}
	}
	return m, nil
}

// Pieces is how many SMS a text becomes, 0 when it is too long.
func (p *Provider) Pieces(text string) int {
	if n := len(Parts(text)); n <= MaxParts {
		return n
	}
	return 0
}

func (p *Provider) Poll(ctx context.Context, cred telephony.Credentials, number string, since time.Time) ([]telephony.Message, error) {
	msgs, err := p.Box(cred).Received(ctx, since)
	for i := range msgs {
		msgs[i].To = number
	}
	return msgs, err
}

// Webhook takes nothing: a box calls nobody.
func (p *Provider) Webhook(context.Context, telephony.Credentials, telephony.Request, time.Time) ([]telephony.Event, telephony.Reply, error) {
	return nil, telephony.Reply{}, telephony.ErrSignature
}
