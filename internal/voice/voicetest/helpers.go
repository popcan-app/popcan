package voicetest

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/voice"
)

const (
	wait    = 5 * time.Second
	quiet   = 400 * time.Millisecond
	pollGap = 10 * time.Millisecond
)

func timeout(t *testing.T, d time.Duration) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), d)
	t.Cleanup(cancel)
	return ctx
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(wait)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(pollGap)
	}
}

func registration(p voice.Phone, account string) (voice.Registration, bool) {
	for _, r := range p.Registrations() {
		if r.Account == account {
			return r, true
		}
	}
	return voice.Registration{}, false
}

func waitState(t *testing.T, p voice.Phone, account string, s voice.RegState) voice.Registration {
	t.Helper()
	var got voice.Registration
	eventually(t, "registration "+string(s), func() bool {
		r, ok := registration(p, account)
		got = r
		return ok && r.State == s
	})
	return got
}

func configure(t *testing.T, e Env, c voice.Config) {
	t.Helper()
	if err := e.Phone.Configure(timeout(t, wait), c); err != nil {
		t.Fatalf("configure: %v", err)
	}
	if _, ok := e.Far.(Registrar); ok {
		for _, tr := range c.Trunks {
			waitState(t, e.Phone, tr.ID, voice.RegRegistered)
		}
	}
}

func nextOffer(t *testing.T, p voice.Phone) voice.Offer {
	t.Helper()
	select {
	case o, ok := <-p.Incoming():
		if !ok {
			t.Fatal("incoming closed")
		}
		return o
	case <-time.After(wait):
		t.Fatal("no offer arrived")
	}
	return nil
}

func noOffer(t *testing.T, p voice.Phone, what string) {
	t.Helper()
	select {
	case o, ok := <-p.Incoming():
		if ok {
			_ = o.Reject(context.Background(), voice.RejectDecline)
			t.Fatalf("%s: an offer arrived that must have been refused", what)
		}
	case <-time.After(quiet):
	}
}

func place(t *testing.T, e Env, c Call) (voice.Offer, Outbound) {
	t.Helper()
	out, err := e.Far.Call(timeout(t, wait), c)
	if err != nil {
		t.Fatalf("far call: %v", err)
	}
	return nextOffer(t, e.Phone), out
}

func result(t *testing.T, out Outbound) (Leg, int) {
	t.Helper()
	leg, code, err := out.Result(timeout(t, wait))
	if err != nil {
		t.Fatalf("far result: %v", err)
	}
	return leg, code
}

func answered(t *testing.T, e Env) (voice.Leg, Leg) {
	t.Helper()
	offer, out := place(t, e, Call{From: "+15550100", Name: "Alex Example", To: "+15550199"})
	leg, err := offer.Answer(timeout(t, wait))
	if err != nil {
		t.Fatalf("answer: %v", err)
	}
	far, code := result(t, out)
	if code != CodeAnswered || far == nil {
		t.Fatalf("far result code %d", code)
	}
	t.Cleanup(func() {
		_ = leg.Hangup(context.Background())
		_ = far.Hangup(context.Background())
	})
	return leg, far
}

type dialResult struct {
	leg voice.Leg
	err error
}

func dialAsync(ctx context.Context, p voice.Phone, r voice.DialRequest) <-chan dialResult {
	ch := make(chan dialResult, 1)
	go func() {
		leg, err := p.Dial(ctx, r)
		ch <- dialResult{leg, err}
	}()
	return ch
}

func await(t *testing.T, ch <-chan dialResult) dialResult {
	t.Helper()
	select {
	case r := <-ch:
		return r
	case <-time.After(wait):
		t.Fatal("dial did not return")
	}
	return dialResult{}
}

func nextDial(t *testing.T, e Env) Inbound {
	t.Helper()
	in, err := e.Far.NextDial(timeout(t, wait))
	if err != nil {
		t.Fatalf("far next dial: %v", err)
	}
	return in
}

func dialed(t *testing.T, e Env) (voice.Leg, Leg) {
	t.Helper()
	ch := dialAsync(timeout(t, wait), e.Phone, voice.DialRequest{Account: e.Account, To: "+15550142"})
	in := nextDial(t, e)
	far, err := in.Answer(timeout(t, wait))
	if err != nil {
		t.Fatalf("far answer: %v", err)
	}
	r := await(t, ch)
	if r.err != nil {
		t.Fatalf("dial: %v", r.err)
	}
	t.Cleanup(func() {
		_ = r.leg.Hangup(context.Background())
		_ = far.Hangup(context.Background())
	})
	return r.leg, far
}

func frame(b byte) []byte {
	return bytes.Repeat([]byte{b}, voice.FrameSamples)
}

type reader interface {
	ReadFrame(ctx context.Context) ([]byte, error)
}

type writer interface {
	WriteFrame(frame []byte) error
}

func carries(ctx context.Context, w writer, r reader, b byte) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		tick := time.NewTicker(voice.FrameDuration)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				_ = w.WriteFrame(frame(b))
			}
		}
	}()
	want := frame(b)
	for {
		got, err := r.ReadFrame(ctx)
		if err != nil {
			return err
		}
		if bytes.Equal(got, want) {
			return nil
		}
	}
}

func exchange(t *testing.T, leg voice.Leg, far Leg) {
	t.Helper()
	ctx := timeout(t, wait)
	var wg sync.WaitGroup
	var errOut, errIn error
	wg.Go(func() { errOut = carries(ctx, leg, far, 0x2a) })
	wg.Go(func() { errIn = carries(ctx, far, leg, 0x55) })
	wg.Wait()
	if errOut != nil {
		t.Fatalf("frames phone to far: %v", errOut)
	}
	if errIn != nil {
		t.Fatalf("frames far to phone: %v", errIn)
	}
}

func digitOnce(t *testing.T, ch <-chan rune, want rune) {
	t.Helper()
	if ch == nil {
		t.Fatal("no DTMF channel")
	}
	select {
	case got := <-ch:
		if got != want {
			t.Fatalf("digit %q, want %q", got, want)
		}
	case <-time.After(wait):
		t.Fatalf("digit %q never arrived", want)
	}
	select {
	case got, ok := <-ch:
		if ok {
			t.Fatalf("digit %q arrived twice or extra %q", want, got)
		}
	case <-time.After(quiet):
	}
}

func dtmf(t *testing.T, leg voice.Leg, far Leg) {
	t.Helper()
	if err := leg.SendDTMF(timeout(t, wait), '7'); err != nil {
		t.Fatalf("phone send dtmf: %v", err)
	}
	digitOnce(t, far.DTMF(), '7')
	if err := far.SendDTMF(timeout(t, wait), '#'); err != nil {
		t.Fatalf("far send dtmf: %v", err)
	}
	digitOnce(t, leg.DTMF(), '#')
}

func done(t *testing.T, what string, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(wait):
		t.Fatalf("%s not done", what)
	}
}

func ended(t *testing.T, leg voice.Leg) {
	t.Helper()
	done(t, "leg", leg.Done())
	if _, err := leg.ReadFrame(timeout(t, wait)); !errors.Is(err, voice.ErrClosed) {
		t.Fatalf("read after end: %v", err)
	}
	if ch := leg.DTMF(); ch != nil {
		select {
		case _, ok := <-ch:
			if ok {
				for range ch {
				}
			}
		case <-time.After(wait):
			t.Fatal("dtmf channel not closed")
		}
	}
	if err := leg.Hangup(timeout(t, wait)); err != nil {
		t.Fatalf("second hangup: %v", err)
	}
}

func accounts(rs []voice.Registration) []string {
	out := make([]string, 0, len(rs))
	for _, r := range rs {
		out = append(out, r.Account)
	}
	return out
}

func sameAccounts(a, b []voice.Registration) bool {
	return slices.Equal(accounts(a), accounts(b))
}
