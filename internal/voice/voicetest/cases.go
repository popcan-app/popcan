package voicetest

import (
	"context"
	"errors"
	"testing"

	"github.com/popcan-app/popcan/internal/voice"
)

func registrar(t *testing.T, e Env) Registrar {
	t.Helper()
	r, ok := e.Far.(Registrar)
	if !ok {
		t.Skip("far side does not take registrations")
	}
	return r
}

func testRegister(t *testing.T, e Env) {
	reg := registrar(t, e)
	configure(t, e, e.Config)
	r, _ := registration(e.Phone, e.Account)
	if r.Error != "" || r.At.IsZero() || !r.Expires.After(r.At) {
		t.Fatalf("registration %+v", r)
	}
	eventually(t, "far binding", func() bool { return reg.Bindings() == 1 })
}

func testRegisterAuthFailure(t *testing.T, e Env) {
	registrar(t, e)
	c := e.Config
	c.Trunks = append([]voice.Account(nil), c.Trunks...)
	c.Trunks[0].Password += "-wrong"
	if err := e.Phone.Configure(timeout(t, wait), c); err != nil {
		t.Fatal(err)
	}
	r := waitState(t, e.Phone, e.Account, voice.RegFailed)
	if r.Error != voice.RegAuth {
		t.Fatalf("error %q, want auth", r.Error)
	}
}

func testRegistrationsSorted(t *testing.T, e Env) {
	registrar(t, e)
	c := e.Config
	b, a := c.Trunks[0], c.Trunks[0]
	b.ID, a.ID = "zz-trunk", "aa-trunk"
	c.Trunks = []voice.Account{b, a}
	configure(t, e, c)
	if got := accounts(e.Phone.Registrations()); len(got) != 2 || got[0] != "aa-trunk" || got[1] != "zz-trunk" {
		t.Fatalf("registrations %v", got)
	}
}

func testUnregister(t *testing.T, e Env) {
	reg := registrar(t, e)
	configure(t, e, e.Config)
	eventually(t, "far binding", func() bool { return reg.Bindings() == 1 })
	if err := e.Phone.Configure(timeout(t, wait), voice.Config{Media: e.Config.Media}); err != nil {
		t.Fatal(err)
	}
	if rs := e.Phone.Registrations(); len(rs) != 0 {
		t.Fatalf("registrations after removal %v", accounts(rs))
	}
	eventually(t, "far binding removed", func() bool { return reg.Bindings() == 0 })
}

func testInvalidConfig(t *testing.T, e Env) {
	configure(t, e, e.Config)
	before := e.Phone.Registrations()
	bad := e.Config
	bad.Trunks = append(append([]voice.Account(nil), bad.Trunks...), bad.Trunks[0])
	if err := e.Phone.Configure(timeout(t, wait), bad); !errors.Is(err, voice.ErrInvalid) {
		t.Fatalf("configure invalid: %v", err)
	}
	if !sameAccounts(before, e.Phone.Registrations()) {
		t.Fatal("registrations changed")
	}
	offer, _ := place(t, e, Call{From: "+15550100", To: "+15550199"})
	_ = offer.Reject(timeout(t, wait), voice.RejectBusy)
}

func testIncomingAnswered(t *testing.T, e Env) {
	configure(t, e, e.Config)
	offer, out := place(t, e, Call{From: "+15550100", Name: "Alex Example", To: "+15550199"})
	if offer.Account() != e.Account || offer.ID() == "" {
		t.Fatalf("offer account %q id %q", offer.Account(), offer.ID())
	}
	if f := offer.From(); f.Number != "+15550100" || f.Anonymous {
		t.Fatalf("from %+v", f)
	}
	if offer.To() != "+15550199" {
		t.Fatalf("to %q", offer.To())
	}
	if err := offer.Ring(timeout(t, wait)); err != nil {
		t.Fatal(err)
	}
	done(t, "ringing", out.Ringing())
	leg, err := offer.Answer(timeout(t, wait))
	if err != nil {
		t.Fatal(err)
	}
	far, code := result(t, out)
	if code != CodeAnswered {
		t.Fatalf("code %d", code)
	}
	if leg.ID() == "" || (leg.Codec() != voice.PCMU && leg.Codec() != voice.PCMA) {
		t.Fatalf("leg id %q codec %q", leg.ID(), leg.Codec())
	}
	exchange(t, leg, far)
	dtmf(t, leg, far)
	if err := leg.Hangup(timeout(t, wait)); err != nil {
		t.Fatal(err)
	}
	done(t, "far leg", far.Done())
	ended(t, leg)
}

func testIncomingFarHangup(t *testing.T, e Env) {
	configure(t, e, e.Config)
	leg, far := answered(t, e)
	exchange(t, leg, far)
	if err := far.Hangup(timeout(t, wait)); err != nil {
		t.Fatal(err)
	}
	ended(t, leg)
}

func testCallerCancel(t *testing.T, e Env) {
	configure(t, e, e.Config)
	offer, out := place(t, e, Call{From: "+15550100", To: "+15550199"})
	if err := offer.Ring(timeout(t, wait)); err != nil {
		t.Fatal(err)
	}
	done(t, "ringing", out.Ringing())
	if err := out.Cancel(timeout(t, wait)); err != nil {
		t.Fatal(err)
	}
	done(t, "offer gone", offer.Gone())
	if _, err := offer.Answer(timeout(t, wait)); !errors.Is(err, voice.ErrClosed) {
		t.Fatalf("answer after gone: %v", err)
	}
	if _, code := result(t, out); code != CodeCancelled {
		t.Fatalf("code %d", code)
	}
}

func testRejections(t *testing.T, e Env) {
	configure(t, e, e.Config)
	for _, r := range []voice.Rejection{voice.RejectBusy, voice.RejectDecline, voice.RejectUnavailable} {
		offer, out := place(t, e, Call{From: "+15550100", To: "+15550199"})
		if err := offer.Reject(timeout(t, wait), r); err != nil {
			t.Fatal(err)
		}
		if leg, code := result(t, out); leg != nil || code != int(r) {
			t.Fatalf("rejection %d: code %d", r, code)
		}
		if _, err := offer.Answer(timeout(t, wait)); !errors.Is(err, voice.ErrClosed) {
			t.Fatalf("answer after reject: %v", err)
		}
	}
}

func testAnonymous(t *testing.T, e Env) {
	configure(t, e, e.Config)
	offer, _ := place(t, e, Call{Anonymous: true, To: "+15550199"})
	if !offer.From().Anonymous {
		t.Fatalf("from %+v", offer.From())
	}
	_ = offer.Reject(timeout(t, wait), voice.RejectBusy)
}

func testDialAnswered(t *testing.T, e Env) {
	configure(t, e, e.Config)
	ch := dialAsync(timeout(t, wait), e.Phone, voice.DialRequest{Account: e.Account, To: "+15550142"})
	in := nextDial(t, e)
	if in.To() != "+15550142" {
		t.Fatalf("far sees to %q", in.To())
	}
	if err := in.Ring(timeout(t, wait)); err != nil {
		t.Fatal(err)
	}
	far, err := in.Answer(timeout(t, wait))
	if err != nil {
		t.Fatal(err)
	}
	r := await(t, ch)
	if r.err != nil {
		t.Fatal(r.err)
	}
	exchange(t, r.leg, far)
	dtmf(t, r.leg, far)
	if err := far.Hangup(timeout(t, wait)); err != nil {
		t.Fatal(err)
	}
	ended(t, r.leg)
}

func testDialFailures(t *testing.T, e Env) {
	configure(t, e, e.Config)
	for _, c := range []struct {
		code int
		want error
	}{
		{CodeBusy, voice.ErrBusy},
		{CodeDeclined, voice.ErrDeclined},
		{CodeUnavailable, voice.ErrNoAnswer},
	} {
		ch := dialAsync(timeout(t, wait), e.Phone, voice.DialRequest{Account: e.Account, To: "+15550142"})
		in := nextDial(t, e)
		if err := in.Reject(timeout(t, wait), c.code); err != nil {
			t.Fatal(err)
		}
		if r := await(t, ch); !errors.Is(r.err, c.want) {
			t.Fatalf("far %d: dial error %v, want %v", c.code, r.err, c.want)
		}
	}
}

func testDialCancel(t *testing.T, e Env) {
	configure(t, e, e.Config)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ch := dialAsync(ctx, e.Phone, voice.DialRequest{Account: e.Account, To: "+15550142"})
	in := nextDial(t, e)
	if err := in.Ring(timeout(t, wait)); err != nil {
		t.Fatal(err)
	}
	cancel()
	if r := await(t, ch); !errors.Is(r.err, context.Canceled) {
		t.Fatalf("dial error %v", r.err)
	}
	done(t, "far cancelled", in.Cancelled())
}

func testDialInvalid(t *testing.T, e Env) {
	configure(t, e, e.Config)
	cases := []struct {
		r    voice.DialRequest
		want error
	}{
		{voice.DialRequest{Account: "no-such-trunk", To: "+15550142"}, voice.ErrUnknown},
		{voice.DialRequest{Account: e.Account, To: ""}, voice.ErrInvalid},
		{voice.DialRequest{Account: e.Account, To: "a b"}, voice.ErrInvalid},
		{voice.DialRequest{Account: e.Account, To: "1\r\nVia: x"}, voice.ErrInvalid},
		{voice.DialRequest{Account: e.Account, To: "+15550142", From: "x>y"}, voice.ErrInvalid},
	}
	for _, c := range cases {
		if _, err := e.Phone.Dial(timeout(t, wait), c.r); !errors.Is(err, c.want) {
			t.Fatalf("dial %+v: %v, want %v", c.r, err, c.want)
		}
	}
}

func testLegInput(t *testing.T, e Env) {
	configure(t, e, e.Config)
	leg, _ := dialed(t, e)
	for _, n := range []int{0, 1, voice.FrameSamples - 1, voice.FrameSamples + 1} {
		if err := leg.WriteFrame(make([]byte, n)); !errors.Is(err, voice.ErrInvalid) {
			t.Fatalf("write %d bytes: %v", n, err)
		}
	}
	for _, d := range []rune{'x', 'E', ' ', 0, '\n'} {
		if err := leg.SendDTMF(timeout(t, wait), d); !errors.Is(err, voice.ErrInvalid) {
			t.Fatalf("dtmf %q: %v", d, err)
		}
	}
}

func testMaxCalls(t *testing.T, e Env) {
	c := e.Config
	c.MaxCalls = 1
	configure(t, e, c)
	leg, far := dialed(t, e)
	if _, err := e.Phone.Dial(timeout(t, wait), voice.DialRequest{Account: e.Account, To: "+15550143"}); !errors.Is(err, voice.ErrTooMany) {
		t.Fatalf("second dial: %v", err)
	}
	out, err := e.Far.Call(timeout(t, wait), Call{From: "+15550100", To: "+15550199"})
	if err != nil {
		t.Fatal(err)
	}
	if _, code := result(t, out); code != CodeBusy {
		t.Fatalf("offer beyond max calls: code %d", code)
	}
	noOffer(t, e.Phone, "call beyond MaxCalls")
	if err := leg.Hangup(timeout(t, wait)); err != nil {
		t.Fatal(err)
	}
	done(t, "far leg", far.Done())
	dialed(t, e)
}

func testMaxOffers(t *testing.T, e Env) {
	c := e.Config
	c.MaxCalls = voice.MaxOffers + 4
	configure(t, e, c)
	for range voice.MaxOffers {
		if _, err := e.Far.Call(timeout(t, wait), Call{From: "+15550100", To: "+15550199"}); err != nil {
			t.Fatal(err)
		}
	}
	eventually(t, "offers queued", func() bool { return len(e.Phone.Incoming()) == voice.MaxOffers })
	out, err := e.Far.Call(timeout(t, wait), Call{From: "+15550100", To: "+15550199"})
	if err != nil {
		t.Fatal(err)
	}
	if _, code := result(t, out); code != CodeBusy {
		t.Fatalf("offer beyond queue: code %d", code)
	}
	for range voice.MaxOffers {
		_ = nextOffer(t, e.Phone).Reject(timeout(t, wait), voice.RejectBusy)
	}
	noOffer(t, e.Phone, "offer beyond MaxOffers")
}

func attacker(t *testing.T, e Env) Attacker {
	t.Helper()
	a, ok := e.Far.(Attacker)
	if !ok {
		t.Skip("far side cannot attack")
	}
	return a
}

func testStranger(t *testing.T, e Env) {
	a := attacker(t, e)
	configure(t, e, e.Config)
	if err := a.Stranger(timeout(t, wait)); err != nil {
		t.Fatal(err)
	}
	noOffer(t, e.Phone, "stranger")
}

func testAttacks(t *testing.T, e Env) {
	a := attacker(t, e)
	configure(t, e, e.Config)
	leg, far := answered(t, e)
	_ = far.Hangup(timeout(t, wait))
	done(t, "leg", leg.Done())
	for _, c := range []struct {
		name string
		fn   func(context.Context) error
	}{
		{"replay", a.Replay},
		{"malformed", a.Malformed},
		{"oversized", a.Oversized},
	} {
		if err := c.fn(timeout(t, wait)); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		noOffer(t, e.Phone, c.name)
	}
	offer, _ := place(t, e, Call{From: "+15550100", To: "+15550199"})
	_ = offer.Reject(timeout(t, wait), voice.RejectBusy)
}

func testSecure(t *testing.T, e Env) {
	s, ok := e.Far.(Securer)
	if !ok {
		t.Skip("far side has no secure mode")
	}
	configure(t, e, s.SecureConfig())
	leg, far := answered(t, e)
	exchange(t, leg, far)
	_ = leg.Hangup(timeout(t, wait))

	out, err := e.Far.Call(timeout(t, wait), Call{From: "+15550100", To: "+15550199", Plain: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, code := result(t, out); code != CodeNotAccepted {
		t.Fatalf("plain offer on secure trunk: code %d", code)
	}
	noOffer(t, e.Phone, "plain offer on a secure trunk")

	s.AnswerPlain(true)
	ch := dialAsync(timeout(t, wait), e.Phone, voice.DialRequest{Account: e.Account, To: "+15550142"})
	in := nextDial(t, e)
	if _, err := in.Answer(timeout(t, wait)); err != nil {
		t.Fatal(err)
	}
	if r := await(t, ch); !errors.Is(r.err, voice.ErrInsecure) {
		t.Fatalf("plain answer on secure trunk: %v", r.err)
	}
}

func testClose(t *testing.T, e Env) {
	configure(t, e, e.Config)
	leg, far := answered(t, e)
	if err := e.Phone.Close(); err != nil {
		t.Fatal(err)
	}
	ended(t, leg)
	done(t, "far leg", far.Done())
	select {
	case _, ok := <-e.Phone.Incoming():
		if ok {
			t.Fatal("offer after close")
		}
	case <-timeout(t, wait).Done():
		t.Fatal("incoming not closed")
	}
	if err := e.Phone.Configure(timeout(t, wait), e.Config); err == nil {
		t.Fatal("configure after close succeeded")
	}
	if err := e.Phone.Close(); err != nil {
		t.Fatalf("second close: %v", err)
	}
}
