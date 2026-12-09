package sipua

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/emiago/sipgo/sip"

	"github.com/popcan-app/popcan/internal/voice"
	"github.com/popcan-app/popcan/internal/voice/sipua/siptest"
	"github.com/popcan-app/popcan/internal/voice/voicetest"
)

const (
	deskPass  = "desk-secret-pw"
	lobbyPass = "lobby-secret-pw"
	waitLong  = 5 * time.Second
)

func ctxFor(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), waitLong)
	t.Cleanup(cancel)
	return ctx
}

func endpointConfig(secure bool) voice.Config {
	return voice.Config{Endpoint: voice.Endpoint{
		Listen: "127.0.0.1:0",
		Secure: secure,
		Realm:  "popcan.test",
		Users:  []voice.User{{Name: "desk", Password: deskPass}, {Name: "lobby", Password: lobbyPass}},
	}}
}

func transportOf(secure bool) string {
	if secure {
		return "TLS"
	}
	return "UDP"
}

func register(t *testing.T, dev *siptest.Provider, port int, aor, user, pass, transport string) (siptest.Registered, error) {
	t.Helper()
	return dev.Register(ctxFor(t), siptest.Registration{Port: port, AOR: aor, User: user, Password: pass, Transport: transport, Agent: "Desk\u202e Phone\x01 9"})
}

func endpointPhone(t *testing.T, secure bool, o Options) (*Phone, *siptest.Provider) {
	t.Helper()
	cert, pool := siptest.Cert(t)
	o.Certificate = &cert
	dev := siptest.New(t, siptest.Options{ClientTLS: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}})
	p := newPhone(t, o, nil)
	if err := p.Configure(ctxFor(t), endpointConfig(secure)); err != nil {
		t.Fatal(err)
	}
	if p.EndpointPort() == 0 {
		t.Fatal("endpoint not listening")
	}
	return p, dev
}

func TestEndpointDigest(t *testing.T) {
	p, dev := endpointPhone(t, false, Options{})
	cases := []struct {
		name, aor, user, pass string
		code                  int
	}{
		{"good", "desk", "desk", deskPass, 200},
		{"wrong password", "desk", "desk", "nope", 403},
		{"unknown user", "ghost", "ghost", deskPass, 403},
		{"credentials of another user", "desk", "lobby", lobbyPass, 403},
		{"empty password", "lobby", "lobby", "", 403},
	}
	for _, c := range cases {
		r, err := register(t, dev, p.EndpointPort(), c.aor, c.user, c.pass, "UDP")
		if err != nil || r.Code != c.code {
			t.Errorf("%s: code %d err %v, want %d", c.name, r.Code, err, c.code)
		}
	}
	cs := p.Contacts()
	if len(cs) != 1 || cs[0].User != "desk" || cs[0].Transport != voice.UDP || cs[0].Secure {
		t.Fatalf("contacts %+v", cs)
	}
	if strings.ContainsAny(cs[0].Agent, "\u202e\x01") || cs[0].Agent == "" {
		t.Fatalf("agent not cleaned: %q", cs[0].Agent)
	}
}

func TestEndpointReplayedNonce(t *testing.T) {
	p, dev := endpointPhone(t, false, Options{})
	r, err := register(t, dev, p.EndpointPort(), "desk", "desk", deskPass, "UDP")
	if err != nil || r.Code != 200 || r.Authorization == "" {
		t.Fatalf("register: %+v %v", r, err)
	}
	replay, err := dev.Register(ctxFor(t), siptest.Registration{Port: p.EndpointPort(), AOR: "desk", Authorization: r.Authorization})
	if err != nil {
		t.Fatal(err)
	}
	if replay.Code != sip.StatusUnauthorized {
		t.Fatalf("replayed credentials: %d, want 401", replay.Code)
	}
	if !strings.Contains(replay.Challenge, "stale=true") {
		t.Fatal("replay not answered with a stale challenge")
	}
}

func TestEndpointUnregisterAndUsers(t *testing.T) {
	p, dev := endpointPhone(t, false, Options{})
	if r, err := register(t, dev, p.EndpointPort(), "lobby", "lobby", lobbyPass, "UDP"); r.Code != 200 {
		t.Fatalf("register %d %v", r.Code, err)
	}
	c := endpointConfig(false)
	c.Endpoint.Users[1].Password = "rotated-pw"
	if err := p.Configure(ctxFor(t), c); err != nil {
		t.Fatal(err)
	}
	if cs := p.Contacts(); len(cs) != 0 {
		t.Fatalf("contacts kept after password change: %+v", cs)
	}
	if _, err := p.Dial(ctxFor(t), voice.DialRequest{Account: voice.EndpointAccount, To: "lobby"}); !errors.Is(err, voice.ErrUnreachable) {
		t.Fatalf("dial without contacts: %v", err)
	}
	if _, err := p.Dial(ctxFor(t), voice.DialRequest{Account: voice.EndpointAccount, To: "ghost"}); !errors.Is(err, voice.ErrUnknown) {
		t.Fatalf("dial unknown user: %v", err)
	}
}

func TestEndpointContactExpiry(t *testing.T) {
	var mu sync.Mutex
	now := time.Now()
	clock := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	}
	p, dev := endpointPhone(t, false, Options{Now: clock})
	if r, err := register(t, dev, p.EndpointPort(), "desk", "desk", deskPass, "UDP"); r.Code != 200 {
		t.Fatalf("register %d %v", r.Code, err)
	}
	if len(p.Contacts()) != 1 {
		t.Fatal("no contact")
	}
	mu.Lock()
	now = now.Add(time.Hour)
	mu.Unlock()
	if cs := p.Contacts(); len(cs) != 0 {
		t.Fatalf("expired contact listed: %+v", cs)
	}
}

func flows(t *testing.T, w interface{ WriteFrame([]byte) error }, r interface {
	ReadFrame(context.Context) ([]byte, error)
}, b byte,
) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), waitLong)
	defer cancel()
	go func() {
		tick := time.NewTicker(voice.FrameDuration)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				_ = w.WriteFrame(bytes.Repeat([]byte{b}, voice.FrameSamples))
			}
		}
	}()
	for {
		f, err := r.ReadFrame(ctx)
		if err != nil {
			t.Fatalf("frames: %v", err)
		}
		if f[0] == b && f[voice.FrameSamples-1] == b {
			return
		}
	}
}

func TestEndpointForking(t *testing.T) {
	p, a := endpointPhone(t, false, Options{})
	b := siptest.New(t, siptest.Options{})
	for _, d := range []*siptest.Provider{a, b} {
		if r, err := register(t, d, p.EndpointPort(), "desk", "desk", deskPass, "UDP"); r.Code != 200 {
			t.Fatalf("register %d %v", r.Code, err)
		}
	}
	if len(p.Contacts()) != 2 {
		t.Fatalf("contacts %+v", p.Contacts())
	}
	type res struct {
		leg voice.Leg
		err error
	}
	ch := make(chan res, 1)
	go func() {
		l, err := p.Dial(ctxFor(t), voice.DialRequest{Account: voice.EndpointAccount, To: "desk"})
		ch <- res{l, err}
	}()
	ia, err := a.NextDial(ctxFor(t))
	if err != nil {
		t.Fatal(err)
	}
	ib, err := b.NextDial(ctxFor(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := ia.Ring(ctxFor(t)); err != nil {
		t.Fatal(err)
	}
	fb, err := ib.Answer(ctxFor(t))
	if err != nil {
		t.Fatal(err)
	}
	r := <-ch
	if r.err != nil {
		t.Fatal(r.err)
	}
	select {
	case <-ia.Cancelled():
	case <-time.After(waitLong):
		t.Fatal("losing fork not cancelled")
	}
	flows(t, r.leg, fb, 0x31)
	flows(t, fb, r.leg, 0x32)
	_ = fb.Hangup(ctxFor(t))
	select {
	case <-r.leg.Done():
	case <-time.After(waitLong):
		t.Fatal("leg not ended")
	}
	l, code, err := callEndpoint(t, p, b, "+15550142", "desk", deskPass, false, true)
	if err != nil || code != 200 || l == nil {
		t.Fatalf("slot not released after fork: %d %v", code, err)
	}
	_ = l.Hangup(ctxFor(t))
}

func callEndpoint(t *testing.T, p *Phone, dev *siptest.Provider, number, user, pass string, secure, answer bool) (voicetest.Leg, int, error) {
	t.Helper()
	out, err := dev.Invite(ctxFor(t), siptest.Target{Port: p.EndpointPort(), User: number, Transport: transportOf(secure), AuthUser: user, Password: pass}, voicetest.Call{From: user, To: number})
	if err != nil {
		return nil, 0, err
	}
	if !answer {
		return out.Result(ctxFor(t))
	}
	go func() {
		select {
		case o, ok := <-p.Incoming():
			if ok {
				if _, err := o.Answer(context.Background()); err != nil {
					_ = o.Reject(context.Background(), voice.RejectBusy)
				}
			}
		case <-time.After(waitLong):
		}
	}()
	return out.Result(ctxFor(t))
}

func TestEndpointOutgoingCall(t *testing.T) {
	p, dev := endpointPhone(t, false, Options{})
	out, err := dev.Invite(ctxFor(t), siptest.Target{Port: p.EndpointPort(), User: "+15550142", Transport: "UDP", AuthUser: "desk", Password: deskPass}, voicetest.Call{From: "desk", To: "+15550142"})
	if err != nil {
		t.Fatal(err)
	}
	var o voice.Offer
	select {
	case o = <-p.Incoming():
	case <-time.After(waitLong):
		t.Fatal("no offer")
	}
	if o.Account() != voice.EndpointAccount || o.From().Number != "desk" || o.To() != "+15550142" {
		t.Fatalf("offer %q %+v %q", o.Account(), o.From(), o.To())
	}
	leg, err := o.Answer(ctxFor(t))
	if err != nil {
		t.Fatal(err)
	}
	far, code, err := out.Result(ctxFor(t))
	if err != nil || code != 200 {
		t.Fatalf("result %d %v", code, err)
	}
	flows(t, leg, far, 0x41)
	flows(t, far, leg, 0x42)
	if err := leg.SendDTMF(ctxFor(t), '9'); err != nil {
		t.Fatal(err)
	}
	select {
	case d := <-far.DTMF():
		if d != '9' {
			t.Fatalf("digit %q", d)
		}
	case <-time.After(waitLong):
		t.Fatal("no digit")
	}
	_ = leg.Hangup(ctxFor(t))
	select {
	case <-far.Done():
	case <-time.After(waitLong):
		t.Fatal("device leg not ended")
	}
}

func TestEndpointRefusesBadCaller(t *testing.T) {
	p, dev := endpointPhone(t, false, Options{})
	cases := []struct {
		name, number, user, pass string
		code                     int
	}{
		{"wrong password", "+15550142", "desk", "nope", 403},
		{"unknown user", "+15550142", "ghost", "x", 403},
		{"no credentials", "+15550142", "desk", "", 401},
		{"no number", "", "desk", deskPass, 484},
	}
	for _, c := range cases {
		_, code, err := callEndpoint(t, p, dev, c.number, c.user, c.pass, false, false)
		if err != nil || code != c.code {
			t.Errorf("%s: code %d err %v, want %d", c.name, code, err, c.code)
		}
	}
	select {
	case o := <-p.Incoming():
		t.Fatalf("offer from refused caller %q", o.From().Number)
	case <-time.After(300 * time.Millisecond):
	}
}

func TestSecureEndpoint(t *testing.T) {
	p, dev := endpointPhone(t, true, Options{})
	if r, err := register(t, dev, p.EndpointPort(), "desk", "desk", deskPass, "TLS"); err != nil || r.Code != 200 {
		t.Fatalf("register over tls: %d %v", r.Code, err)
	}
	cs := p.Contacts()
	if len(cs) != 1 || !cs[0].Secure || cs[0].Transport != voice.TLS {
		t.Fatalf("contacts %+v", cs)
	}
	out, err := dev.Invite(ctxFor(t), siptest.Target{Port: p.EndpointPort(), User: "+15550142", Transport: "TLS", AuthUser: "desk", Password: deskPass}, voicetest.Call{From: "desk", To: "+15550142", Plain: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, code, _ := out.Result(ctxFor(t)); code != 488 {
		t.Fatalf("plain offer on secure endpoint: %d", code)
	}
	leg, code, err := callEndpoint(t, p, dev, "+15550142", "desk", deskPass, true, true)
	if err != nil || code != 200 {
		t.Fatalf("secure call: %d %v", code, err)
	}
	ch := make(chan voice.Leg, 1)
	go func() {
		l, err := p.Dial(ctxFor(t), voice.DialRequest{Account: voice.EndpointAccount, To: "desk"})
		if err == nil {
			ch <- l
		}
	}()
	in, err := dev.NextDial(ctxFor(t))
	if err != nil {
		t.Fatal(err)
	}
	far, err := in.Answer(ctxFor(t))
	if err != nil {
		t.Fatal(err)
	}
	var phoneLeg voice.Leg
	select {
	case phoneLeg = <-ch:
	case <-time.After(waitLong):
		t.Fatal("secure dial did not connect")
	}
	flows(t, phoneLeg, far, 0x51)
	flows(t, far, phoneLeg, 0x52)
	_ = leg.Hangup(ctxFor(t))
	_ = far.Hangup(ctxFor(t))
}

func TestRingLimit(t *testing.T) {
	f := siptest.New(t, siptest.Options{Challenge: true})
	p := newPhone(t, Options{RingLimit: 300 * time.Millisecond}, f)
	if err := p.Configure(ctxFor(t), voice.Config{Trunks: []voice.Account{f.Account(siptest.ID, false)}}); err != nil {
		t.Fatal(err)
	}
	out, err := f.Call(ctxFor(t), voicetest.Call{From: "+15550100", To: "+15550199"})
	if err != nil {
		t.Fatal(err)
	}
	o := <-p.Incoming()
	select {
	case <-o.Gone():
	case <-time.After(waitLong):
		t.Fatal("offer outlived the ring limit")
	}
	if _, code, _ := out.Result(ctxFor(t)); code != 480 {
		t.Fatalf("code %d, want 480", code)
	}
	if _, err := o.Answer(ctxFor(t)); !errors.Is(err, voice.ErrClosed) {
		t.Fatalf("answer after ring limit: %v", err)
	}
}

func TestRegistrationRefresh(t *testing.T) {
	f := siptest.New(t, siptest.Options{Challenge: true})
	f.Grant(1)
	p := newPhone(t, Options{}, f)
	if err := p.Configure(ctxFor(t), voice.Config{Trunks: []voice.Account{f.Account(siptest.ID, false)}}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(waitLong)
	for f.Registers() < 3 {
		if time.Now().After(deadline) {
			t.Fatalf("registrations refreshed %d times", f.Registers())
		}
		time.Sleep(20 * time.Millisecond)
	}
	if r := p.Registrations(); len(r) != 1 || r[0].State != voice.RegRegistered {
		t.Fatalf("registrations %+v", r)
	}
}

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func TestLogsCarryNoContent(t *testing.T) {
	var buf lockedBuffer
	f := siptest.New(t, siptest.Options{Challenge: true})
	p := newPhone(t, Options{Log: slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))}, f)
	if err := p.Configure(ctxFor(t), voice.Config{Trunks: []voice.Account{f.Account(siptest.ID, false)}}); err != nil {
		t.Fatal(err)
	}
	out, err := f.Call(ctxFor(t), voicetest.Call{From: "+15550177", Name: "Secret Caller", To: "+15550188"})
	if err != nil {
		t.Fatal(err)
	}
	o := <-p.Incoming()
	leg, err := o.Answer(ctxFor(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := out.Result(ctxFor(t)); err != nil {
		t.Fatal(err)
	}
	_ = leg.Hangup(ctxFor(t))
	_ = f.Stranger(ctxFor(t))
	_ = f.Malformed(ctxFor(t))
	time.Sleep(200 * time.Millisecond)
	tok := f.Token()
	_ = p.Close()
	logs := buf.String()
	if logs == "" {
		t.Fatal("nothing logged")
	}
	for _, secret := range []string{"+15550177", "+15550188", "Secret", siptest.User, siptest.Password, tok, "far.example", "intruder"} {
		if secret != "" && strings.Contains(logs, secret) {
			t.Errorf("log carries %q", secret)
		}
	}
}
