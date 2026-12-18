package calls

import (
	"context"
	"crypto/tls"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/audio"
	"github.com/popcan-app/popcan/internal/secrets/memory"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/voice"
	"github.com/popcan-app/popcan/internal/voice/sipua"
	"github.com/popcan-app/popcan/internal/voice/sipua/siptest"
	"github.com/popcan-app/popcan/internal/voice/voicetest"
)

const (
	e2eWait   = 15 * time.Second
	ourNumber = "+15550101"
	callerNum = "+15550142"
)

type e2e struct {
	svc   *Service
	st    *store.Store
	soft  *fakeSoft
	set   *settingsFake
	prov  *siptest.Provider
	trunk SipTrunk
}

func within(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), e2eWait)
	t.Cleanup(cancel)
	return ctx
}

func eventuallyE2E(t *testing.T, what string, f func() bool) {
	t.Helper()
	deadline := time.Now().Add(e2eWait)
	for !f() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func newE2E(t *testing.T, secure bool) *e2e {
	t.Helper()
	st, err := store.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	prov := siptest.New(t, siptest.Options{Challenge: true})
	phone := sipua.New(sipua.Options{
		TLS:      &tls.Config{RootCAs: prov.RootCAs(), MinVersion: tls.VersionTLS12},
		RetryMin: 100 * time.Millisecond, RetryMax: time.Second,
	})
	t.Cleanup(func() { _ = phone.Close() })
	e := &e2e{st: st, soft: newSoft(), set: &settingsFake{m: map[string]string{KeyRTPPorts: ""}}, prov: prov}
	if secure {
		e.set.set(KeyEncryption, "true")
	}
	e.svc = New(Options{
		Store: st, Secrets: memory.New(), Phone: phone, Softphone: e.soft, Settings: e.set, Dir: t.TempDir(),
		Names: func(context.Context) map[string]string { return map[string]string{callerNum: "Mira Okafor"} },
	})
	e.svc.ringFor.Store(int64(10 * time.Second))
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go e.svc.serve(ctx)
	in := SipTrunkInput{Name: "Far SIP", Host: "127.0.0.1", Port: prov.UDPPort(), Transport: "udp", Domain: siptest.Domain, Username: siptest.User, Password: siptest.Password, Number: "+1 555 0101"}
	if secure {
		in.Port, in.Transport = prov.TLSPort(), "tls"
	}
	if e.trunk, err = e.svc.CreateTrunk(within(t), in); err != nil {
		t.Fatal(err)
	}
	eventuallyE2E(t, "registration", func() bool {
		tr, err := e.svc.SipTrunk(context.Background(), e.trunk.ID)
		return err == nil && tr.State == string(voice.RegRegistered) && prov.Bindings() == 1
	})
	return e
}

func (e *e2e) row(t *testing.T, id, status string) db.TelCall {
	t.Helper()
	var r db.TelCall
	eventuallyE2E(t, "call "+status, func() bool {
		var err error
		r, err = e.st.Q.CallLogGet(context.Background(), id)
		return err == nil && r.Status == status
	})
	return r
}

func (e *e2e) blockedRow(t *testing.T, reason string) db.TelCall {
	t.Helper()
	var r db.TelCall
	eventuallyE2E(t, "blocked row "+reason, func() bool {
		rows, _ := e.st.Q.CallLogPage(context.Background(), db.CallLogPageParams{Lim: 50})
		i := slices.IndexFunc(rows, func(c db.TelCall) bool { return c.Status == "blocked" && c.BlockedReason == reason })
		if i < 0 {
			return false
		}
		r = rows[i]
		return true
	})
	return r
}

func (e *e2e) ringing(t *testing.T) string {
	t.Helper()
	var id string
	eventuallyE2E(t, "ringing call", func() bool {
		for _, c := range e.svc.Live(nil) {
			if c.Direction == "in" && c.Status == "ringing" {
				id = c.ID
				return true
			}
		}
		return false
	})
	return id
}

func (e *e2e) call(t *testing.T, c voicetest.Call) voicetest.Outbound {
	t.Helper()
	out, err := e.prov.Call(within(t), c)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

type frameWriter interface{ WriteFrame([]byte) error }

type frameReader interface {
	ReadFrame(context.Context) ([]byte, error)
}

func carriesE2E(t *testing.T, what string, w frameWriter, from voice.Codec, r frameReader, to voice.Codec) {
	t.Helper()
	sent := frame(from, 3)
	want := audio.Convert(audio.Codec(from), audio.Codec(to), sent)
	ctx := within(t)
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		tick := time.NewTicker(voice.FrameDuration)
		defer tick.Stop()
		for {
			select {
			case <-stop:
				return
			case <-tick.C:
				_ = w.WriteFrame(sent)
			}
		}
	}()
	for {
		f, err := r.ReadFrame(ctx)
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		if string(f) == string(want) {
			return
		}
	}
}

func digit(t *testing.T, ch <-chan rune, want rune) {
	t.Helper()
	select {
	case d := <-ch:
		if d != want {
			t.Fatalf("digit %q, want %q", d, want)
		}
	case <-time.After(e2eWait):
		t.Fatalf("digit %q never arrived", want)
	}
}

func closed(t *testing.T, what string, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(e2eWait):
		t.Fatalf("%s did not end", what)
	}
}

func loud(pcm []int16) bool {
	peak := 0
	for _, s := range pcm {
		peak = max(peak, abs(int(s)))
	}
	return peak > 2000
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func TestE2EVoicemail(t *testing.T) {
	t.Parallel()
	e := newE2E(t, false)
	e.svc.ringFor.Store(int64(300 * time.Millisecond))
	out := e.call(t, voicetest.Call{From: callerNum, Name: "Mira", To: ourNumber})
	id := e.ringing(t)
	far, code, err := out.Result(within(t))
	if err != nil || code != 200 {
		t.Fatalf("voicemail did not answer: %d %v", code, err)
	}
	ctx := within(t)
	heard := 0
	greeted := false
	for heard < len(greeting(audio.PCMA)) {
		f, err := far.ReadFrame(ctx)
		if err != nil {
			t.Fatalf("greeting: %v", err)
		}
		heard++
		greeted = greeted || loud(audio.Decode(audio.PCMA, f, nil))
	}
	if !greeted {
		t.Fatal("greeting carried no tone")
	}
	tick := time.NewTicker(voice.FrameDuration)
	for i := range 110 {
		<-tick.C
		_ = far.WriteFrame(frame(voice.PCMA, i))
	}
	tick.Stop()
	if err := far.Hangup(within(t)); err != nil {
		t.Fatal(err)
	}
	r := e.row(t, id, "voicemail")
	eventuallyE2E(t, "voicemail media", func() bool {
		r, _ = e.st.Q.CallLogGet(context.Background(), id)
		return r.Media == "voicemail"
	})
	if r.MediaSeconds < 1 || r.Peer != callerNum || r.HandledBy != "voicemail" {
		t.Fatalf("%+v", r)
	}
	f, _, err := e.svc.Audio(within(t), id)
	if err != nil {
		t.Fatal(err)
	}
	pcm, err := audio.ReadWAV(f, 1<<22)
	_ = f.Close()
	if err != nil || len(pcm) < voice.SampleRate || !loud(pcm) {
		t.Fatalf("voicemail audio: %d samples, loud %v, %v", len(pcm), loud(pcm), err)
	}
}

func TestE2EPanelAnswers(t *testing.T) {
	t.Parallel()
	e := newE2E(t, false)
	panelAnswers(t, e)
}

func panelAnswers(t *testing.T, e *e2e) {
	t.Helper()
	p, err := e.svc.Attach()
	if err != nil {
		t.Fatal(err)
	}
	defer e.svc.Detach(p)
	out := e.call(t, voicetest.Call{From: callerNum, To: ourNumber})
	id := e.ringing(t)
	if err := e.svc.Claim(within(t), p, id, "offer"); err != nil {
		t.Fatal(err)
	}
	var browser *pipeLeg
	select {
	case browser = <-e.soft.legs:
	case <-time.After(e2eWait):
		t.Fatal("no browser leg")
	}
	far, code, err := out.Result(within(t))
	if err != nil || code != 200 {
		t.Fatalf("answer: %d %v", code, err)
	}
	carriesE2E(t, "provider to browser", far, voice.PCMA, browser, voice.PCMU)
	carriesE2E(t, "browser to provider", browser, voice.PCMU, far, voice.PCMA)
	if err := e.svc.Digit(p, id, '5'); err != nil {
		t.Fatal(err)
	}
	digit(t, far.DTMF(), '5')
	if err := far.Hangup(within(t)); err != nil {
		t.Fatal(err)
	}
	closed(t, "browser leg", browser.Done())
	if r := e.row(t, id, "completed"); r.HandledBy != "panel" || r.Direction != "in" {
		t.Fatalf("%+v", r)
	}
}

func TestE2EPanelDials(t *testing.T) {
	t.Parallel()
	e := newE2E(t, false)
	panelDials(t, e)

	p, err := e.svc.Attach()
	if err != nil {
		t.Fatal(err)
	}
	defer e.svc.Detach(p)
	id, err := e.svc.Dial(within(t), p, e.trunk.Line, "+15550100", "offer")
	if err != nil {
		t.Fatal(err)
	}
	in, err := e.prov.NextDial(within(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := in.Reject(within(t), voicetest.CodeBusy); err != nil {
		t.Fatal(err)
	}
	e.row(t, id, "busy")
}

func panelDials(t *testing.T, e *e2e) {
	t.Helper()
	p, err := e.svc.Attach()
	if err != nil {
		t.Fatal(err)
	}
	defer e.svc.Detach(p)
	id, err := e.svc.Dial(within(t), p, e.trunk.Line, "+1 555 0142", "offer")
	if err != nil {
		t.Fatal(err)
	}
	var browser *pipeLeg
	select {
	case browser = <-e.soft.legs:
	case <-time.After(e2eWait):
		t.Fatal("no browser leg")
	}
	in, err := e.prov.NextDial(within(t))
	if err != nil {
		t.Fatal(err)
	}
	if in.To() != callerNum || in.From() != ourNumber {
		t.Fatalf("provider saw to %q from %q", in.To(), in.From())
	}
	far, err := in.Answer(within(t))
	if err != nil {
		t.Fatal(err)
	}
	eventuallyE2E(t, "active call", func() bool {
		ls := e.svc.Live(p)
		return len(ls) == 1 && ls[0].Status == "active"
	})
	carriesE2E(t, "provider to browser", far, voice.PCMU, browser, voice.PCMU)
	carriesE2E(t, "browser to provider", browser, voice.PCMU, far, voice.PCMU)
	if err := e.svc.Hangup(p, id); err != nil {
		t.Fatal(err)
	}
	closed(t, "provider leg", far.Done())
	if r := e.row(t, id, "completed"); r.Direction != "out" || r.Peer != callerNum {
		t.Fatalf("%+v", r)
	}
}

func TestE2EBlocked(t *testing.T) {
	t.Parallel()
	e := newE2E(t, false)
	if err := e.st.Q.TelBlock(within(t), db.TelBlockParams{Number: "+15550666", CreatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name   string
		call   voicetest.Call
		reason string
		peer   string
	}{
		{"blocked number", voicetest.Call{From: "+15550666", To: ourNumber}, "blocked", "+15550666"},
		{"anonymous", voicetest.Call{Anonymous: true, To: ourNumber}, "spam", "anonymous"},
	}
	for _, c := range cases {
		out := e.call(t, c.call)
		if _, code, err := out.Result(within(t)); err != nil || code != voicetest.CodeDeclined {
			t.Errorf("%s: code %d %v, want 603", c.name, code, err)
		}
		if r := e.blockedRow(t, c.reason); r.Peer != c.peer || r.Direction != "in" {
			t.Errorf("%s: %+v", c.name, r)
		}
	}
	if live := e.svc.Live(nil); len(live) != 0 {
		t.Fatalf("blocked calls rang: %+v", live)
	}
}

func TestE2EEncrypted(t *testing.T) {
	t.Parallel()
	e := newE2E(t, true)
	cfg, err := e.svc.Config(within(t))
	if err != nil || len(cfg.Trunks) != 1 || !cfg.Trunks[0].Secure || cfg.Trunks[0].Transport != voice.TLS {
		t.Fatalf("config %+v %v", cfg.Trunks, err)
	}
	panelAnswers(t, e)
	panelDials(t, e)
}
