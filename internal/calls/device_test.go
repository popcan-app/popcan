package calls

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	wire "github.com/popcan-app/contracts/calls"

	"github.com/popcan-app/popcan/internal/audio"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/voice"
)

const (
	chrome  = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36"
	deviceA = "kP3xVw9sQ2mZr7tB"
	deviceB = "Yh5nLc8dFj1gRu4e"
	offer   = "v=0\r\no=- 1 1 IN IP4 192.0.2.10\r\n"
)

func yes() *bool { on := true; return &on }

// deviceEnd is a device's end of the connection. It keeps every state but the newest out of the way.
type deviceEnd struct {
	t       *testing.T
	ws      *websocket.Conn
	mu      sync.Mutex
	states  []wire.State
	replies chan wire.Message
	closed  chan struct{}
	code    websocket.StatusCode
}

func (e *env) connect(t *testing.T) *deviceEnd {
	t.Helper()
	url := "ws" + strings.TrimPrefix(e.a.Server.URL, "http") + "/api/v1/calls/device"
	c, _, err := websocket.Dial(t.Context(), url, &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + e.a.Token}, "User-Agent": {chrome}}})
	if err != nil {
		t.Fatal(err)
	}
	c.SetReadLimit(wire.MaxServerMessage)
	t.Cleanup(func() { _ = c.CloseNow() })
	d := &deviceEnd{t: t, ws: c, replies: make(chan wire.Message, 256), closed: make(chan struct{})}
	go func() {
		defer close(d.closed)
		for {
			_, b, err := c.Read(context.Background())
			if err != nil {
				d.code = websocket.CloseStatus(err)
				return
			}
			m, err := wire.DecodeServer(b)
			if err != nil {
				t.Errorf("the server sent %s: %v", b, err)
				continue
			}
			if st, ok := m.(wire.State); ok {
				d.mu.Lock()
				d.states = append(d.states, st)
				d.mu.Unlock()
				continue
			}
			d.replies <- m
		}
	}()
	return d
}

func (e *env) device(t *testing.T, id string) *deviceEnd {
	t.Helper()
	d := e.connect(t)
	d.send(wire.Hello{V: wire.Version, ID: id})
	if m, ok := d.reply().(wire.Welcome); !ok {
		t.Fatalf("%+v", m)
	}
	return d
}

func (d *deviceEnd) send(m wire.Message) {
	d.t.Helper()
	b, err := json.Marshal(m)
	if err != nil {
		d.t.Fatal(err)
	}
	d.raw(`{"type":"` + m.Type() + `",` + string(b[1:]))
}

func (d *deviceEnd) raw(s string) {
	d.t.Helper()
	if err := d.ws.Write(d.t.Context(), websocket.MessageText, []byte(s)); err != nil {
		d.t.Fatal(err)
	}
}

func (d *deviceEnd) reply() wire.Message {
	d.t.Helper()
	select {
	case m := <-d.replies:
		return m
	case <-time.After(5 * time.Second):
		d.t.Fatal("no answer")
		return nil
	}
}

func (d *deviceEnd) wants(want wire.Message) {
	d.t.Helper()
	if got := d.reply(); got != want {
		d.t.Fatalf("got %#v, want %#v", got, want)
	}
}

// sees waits for a state that fits and forgets the ones before it.
func (d *deviceEnd) sees(what string, fits func(wire.State) bool) wire.State {
	d.t.Helper()
	var found wire.State
	waitFor(d.t, "a state with "+what, func() bool {
		d.mu.Lock()
		defer d.mu.Unlock()
		i := slices.IndexFunc(d.states, fits)
		if i < 0 {
			return false
		}
		found, d.states = d.states[i], d.states[i:]
		return true
	})
	return found
}

func (d *deviceEnd) seesCall(state wire.CallState) wire.Call {
	d.t.Helper()
	return d.sees("a call that is "+string(state), func(s wire.State) bool { return len(s.Calls) == 1 && s.Calls[0].State == state }).Calls[0]
}

func (d *deviceEnd) closes(code int) {
	d.t.Helper()
	select {
	case <-d.closed:
		if int(d.code) != code {
			d.t.Fatalf("closed with %d, want %d", d.code, code)
		}
	case <-time.After(5 * time.Second):
		d.t.Fatalf("still open, want %d", code)
	}
}

func (e *env) steady() { e.svc.ringFor.Store(int64(10 * time.Second)) }

func (e *env) ring(t *testing.T) (*fakeOffer, SipTrunk) {
	t.Helper()
	tr := e.trunk(t, SipTrunkInput{})
	o := newOffer(tr.ID, caller("+15550142"), "x")
	e.phone.in <- o
	return o, tr
}

// talking is a call that a device answered.
func talking(t *testing.T) (e *env, d *deviceEnd, id string, far, near *pipeLeg) {
	t.Helper()
	e = setupHTTP(t)
	e.steady()
	d = e.device(t, deviceA)
	o, _ := e.ring(t)
	id = d.seesCall(wire.Ringing).ID
	d.send(wire.Answer{Req: 1, Call: id, SDP: offer})
	d.wants(wire.Sound{Req: 1, Call: id, SDP: offer + "a=answer\r\n"})
	d.wants(wire.OK{Req: 1})
	d.seesCall(wire.Active)
	return e, d, id, <-o.answered, <-e.soft.legs
}

func (e *env) reasonOf(t *testing.T, id string) string {
	t.Helper()
	r, err := e.st.Q.CallLogGet(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return r.Reason
}

func TestADeviceThatDoesNotComeBackLosesTheCall(t *testing.T) {
	t.Parallel()
	e, d, id, far, near := talking(t)
	e.svc.returnWait = 150 * time.Millisecond
	_ = near.Hangup(t.Context())
	d.seesCall(wire.Reconnecting)
	if _, err := far.ReadFrame(t.Context()); err != nil {
		t.Fatal("the other side hears nothing at all while the device is away")
	}
	if c := d.seesCall(wire.Ended); c.Reason != wire.EndLost {
		t.Fatalf("%+v", c)
	}
	ended(t, "the caller's leg", far)
	if r := e.reasonOf(t, id); r != "lost" {
		t.Fatalf("the history says %q", r)
	}
}

func TestADeviceComesBackToItsCall(t *testing.T) {
	t.Parallel()
	e, d, id, far, near := talking(t)
	_ = d.ws.CloseNow()
	_ = near.Hangup(t.Context())
	back := e.device(t, deviceA)
	if c := back.seesCall(wire.Reconnecting); !c.By.You || c.Until == 0 {
		t.Fatalf("%+v", c)
	}
	back.send(wire.Media{Req: 1, Call: id, SDP: offer})
	back.wants(wire.Sound{Req: 1, Call: id, SDP: offer + "a=answer\r\n"})
	back.wants(wire.OK{Req: 1})
	back.seesCall(wire.Active)
	browser := <-e.soft.legs
	f := frame(voice.PCMU, 0)
	waitFor(t, "sound from the new leg", func() bool {
		_ = browser.WriteFrame(f)
		for {
			select {
			case g := <-far.in:
				if loudSamples(decoded(g)) > 0 {
					return true
				}
			default:
				return false
			}
		}
	})
}

func TestNewSoundThatFailsChangesNothing(t *testing.T) {
	t.Parallel()
	e, d, id, far, near := talking(t)
	e.svc.soundWait = 100 * time.Millisecond
	e.soft.mu.Lock()
	e.soft.slow = true
	e.soft.mu.Unlock()
	d.send(wire.Media{Req: 2, Call: id, SDP: offer})
	d.wants(wire.Sound{Req: 2, Call: id, SDP: offer + "a=answer\r\n"})
	d.wants(wire.Error{Req: 2, Code: wire.CodeSound})
	if isDone(near.Done()) || isDone(far.Done()) {
		t.Fatal("the old sound ended")
	}
	e.only(t, wire.Active)
}

func TestMuteCountsOnTheServer(t *testing.T) {
	t.Parallel()
	_, d, id, far, near := talking(t)
	d.send(wire.Mute{Req: 2, Call: id, On: yes()})
	d.wants(wire.OK{Req: 2})
	d.sees("a muted call", func(s wire.State) bool { return len(s.Calls) == 1 && s.Calls[0].Muted })
	for len(far.in) > 0 {
		<-far.in
	}
	for range 10 {
		_ = near.WriteFrame(frame(voice.PCMU, 0))
	}
	for range 10 {
		f, err := far.ReadFrame(t.Context())
		if err != nil || loudSamples(decoded(f)) != 0 {
			t.Fatal("a muted device was heard", err)
		}
	}
}

func TestKeysReachTheOtherSide(t *testing.T) {
	t.Parallel()
	_, d, id, far, _ := talking(t)
	d.send(wire.Keys{Req: 2, Call: id, Keys: "12#"})
	d.wants(wire.OK{Req: 2})
	for _, want := range "12#" {
		select {
		case got := <-far.dtmf:
			if got != want {
				t.Fatalf("%q, want %q", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("a key is missing")
		}
	}
}

func TestSigningOutEndsTheCall(t *testing.T) {
	t.Parallel()
	e, d, id, far, _ := talking(t)
	if err := e.st.Q.DeleteSession(t.Context(), auth.HashToken(e.a.Token)); err != nil {
		t.Fatal(err)
	}
	d.closes(wire.CloseSignedOut)
	ended(t, "the caller's leg", far)
	waitFor(t, "the reason", func() bool { return e.reasonOf(t, id) == "signedout" })
}

func TestDecliningGoesToVoicemailOrIsBusy(t *testing.T) {
	t.Parallel()
	for _, voicemail := range []string{"true", "false"} {
		t.Run(voicemail, func(t *testing.T) {
			t.Parallel()
			e := setupHTTP(t)
			e.steady()
			tr := e.trunk(t, SipTrunkInput{})
			if voicemail == "false" {
				e.silent(t, tr.Line)
			}
			d := e.device(t, deviceA)
			o := newOffer(tr.ID, caller("+15550142"), "x")
			e.phone.in <- o
			id := d.seesCall(wire.Ringing).ID
			d.send(wire.Decline{Req: 1, Call: id})
			d.wants(wire.OK{Req: 1})
			if voicemail == "true" {
				if c := d.seesCall(wire.Active); c.By.Kind != wire.ByVoicemail {
					t.Fatalf("%+v", c.By)
				}
				_ = (<-o.answered).Hangup(t.Context())
			}
			if c := d.seesCall(wire.Ended); c.Reason != wire.EndDeclined {
				t.Fatalf("%+v", c)
			}
			if voicemail == "false" && o.rejection() != voice.RejectBusy {
				t.Fatal("the caller was not told busy")
			}
			waitFor(t, "end of the call", func() bool { return e.svc.find(id) == nil })
			if n := len(e.notices); n != 0 {
				t.Fatal("notices about a declined call", n)
			}
		})
	}
}

func TestTheOtherSideEndsADialledCall(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		err  error
		want wire.EndReason
		kept string
	}{
		"busy": {voice.ErrBusy, wire.EndBusy, "busy"}, "declined": {voice.ErrDeclined, wire.EndRejected, "rejected"},
		"no answer": {voice.ErrNoAnswer, wire.EndUnanswered, "unanswered"}, "broken": {voice.ErrFailed, wire.EndFailed, "failed"},
		"certificate": {voice.ErrCertificate, wire.EndFailed, "certificate"}, "no encryption": {voice.ErrInsecure, wire.EndFailed, "encryption"},
		"not allowed": {voice.ErrAuth, wire.EndFailed, "forbidden"}, "no such number": {voice.ErrNotFound, wire.EndFailed, "notfound"},
		"no server": {voice.ErrUnreachable, wire.EndFailed, "unreachable"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := setupHTTP(t)
			tr := e.trunk(t, SipTrunkInput{})
			e.phone.onDial = func(context.Context, voice.DialRequest) (voice.Leg, error) { return nil, c.err }
			d := e.device(t, deviceA)
			d.send(wire.Dial{Req: 1, Key: "Zt6bNq0wXs2vKy9p", Line: tr.Line, To: "+1 415 555 0123", SDP: offer})
			d.reply()
			d.wants(wire.OK{Req: 1})
			got := d.seesCall(wire.Ended)
			if got.Reason != c.want || e.reasonOf(t, got.ID) != c.kept {
				t.Fatalf("%+v", got)
			}
		})
	}
}

func TestADialIsKnownForAnHourUnlessItWasRefused(t *testing.T) {
	t.Parallel()
	e := setupHTTP(t)
	tr := e.trunk(t, SipTrunkInput{})
	e.svc.soundWait = 100 * time.Millisecond
	d := e.device(t, deviceA)
	dial := wire.Dial{Req: 1, Key: "Zt6bNq0wXs2vKy9p", Line: tr.Line, To: "+1 415 555 0123", SDP: offer}

	e.soft.mu.Lock()
	e.soft.slow = true
	e.soft.mu.Unlock()
	d.send(dial)
	d.reply()
	d.wants(wire.Error{Req: 1, Code: wire.CodeSound})
	if n := len(e.phone.dialed()); n != 0 {
		t.Fatalf("%d numbers dialled without sound", n)
	}
	e.soft.mu.Lock()
	e.soft.slow = false
	e.soft.mu.Unlock()

	dial.Req = 2
	d.send(dial)
	id := d.reply().(wire.Sound).Call
	d.wants(wire.OK{Req: 2})
	waitFor(t, "the dial", func() bool { return len(e.phone.dialed()) == 1 })
	d.send(wire.Hangup{Req: 3, Call: id})
	d.wants(wire.OK{Req: 3})
	if c := d.seesCall(wire.Ended); c.Reason != wire.EndCancelled {
		t.Fatalf("%+v", c)
	}

	restarted := New(Options{Store: e.st, Phone: e.phone, Softphone: e.soft, Settings: e.set, Now: e.svc.now})
	for name, svc := range map[string]*Service{"same server": e.svc, "after a restart": restarted} {
		var got []string
		k := &deviceConn{s: svc, key: "x/" + deviceA, out: make(chan []byte, 8), dirty: make(chan struct{}, 1), shut: func(int) {}}
		svc.dialFrom(t.Context(), k, dial)
		for len(k.out) > 0 {
			got = append(got, string(<-k.out))
		}
		if len(got) != 1 || !strings.Contains(got[0], `"gone"`) {
			t.Fatalf("%s: %v", name, got)
		}
	}
	e.clock.Add(int64((wire.DialMemory + time.Minute) / time.Second))
	dial.Req = 4
	d.send(dial)
	if _, ok := d.reply().(wire.Sound); !ok {
		t.Fatal("the key is still known after more than an hour")
	}
}

func TestDialRefusals(t *testing.T) {
	t.Parallel()
	e := setupHTTP(t)
	tr := e.trunk(t, SipTrunkInput{})
	own := e.trunk(t, SipTrunkInput{Name: "Office", Host: "pbx.example.com", Username: "1001", Password: "pw"})
	d := e.device(t, deviceA)
	for i, c := range []struct {
		line, to string
		sure     wire.ConfirmReason
		want     wire.Error
	}{
		{tr.Line, "9-1-1", "", wire.Error{Code: wire.CodeEmergency}},
		{"tl_none", "+1 911", wire.ConfirmShort, wire.Error{Code: wire.CodeEmergency}},
		{"tl_none", "+1 415 555 0123", "", wire.Error{Code: wire.CodeNoVoice}},
		{tr.Line, "62266", "", wire.Error{Code: wire.CodeConfirm, Reason: wire.ConfirmShort}},
		{tr.Line, "+1 900 555 0100", wire.ConfirmShort, wire.Error{Code: wire.CodeConfirm, Reason: wire.ConfirmPremium}},
		{own.Line, "112", "", wire.Error{Code: wire.CodeEmergency}},
		{e.smsLine(t), "+1 415 555 0123", "", wire.Error{Code: wire.CodeNoVoice}},
		{tr.Line, "*21#", "", wire.Error{Code: wire.CodeConfirm, Reason: wire.ConfirmShort}},
	} {
		c.want.Req = int64(i + 1)
		d.send(wire.Dial{Req: c.want.Req, Key: "Zt6bNq0wXs2vKy9p", Line: c.line, To: c.to, SDP: offer, Confirmed: c.sure})
		d.wants(c.want)
	}
	if len(e.phone.dialed()) != 0 {
		t.Fatal("a refused number was dialled")
	}
}

func TestNoMoreCallsThanTheLinesCarry(t *testing.T) {
	t.Parallel()
	e := setupHTTP(t)
	tr := e.trunk(t, SipTrunkInput{})
	d := e.device(t, deviceA)
	for range wire.MaxCalls {
		e.svc.add(e.svc.newCall(tr.Line, "+15550142", "in", "ringing"))
	}
	d.send(wire.Dial{Req: 1, Key: "Zt6bNq0wXs2vKy9p", Line: tr.Line, To: "+1 415 555 0123", SDP: offer})
	d.wants(wire.Error{Req: 1, Code: wire.CodeFull})
	o := newOffer(tr.ID, caller("+15550143"), "x")
	e.phone.in <- o
	waitFor(t, "a refusal", func() bool { return o.rejection() == voice.RejectBusy })
}

func TestABadConversationIsClosed(t *testing.T) {
	t.Parallel()
	e := setupHTTP(t)
	for name, c := range map[string]struct {
		say  []string
		code int
	}{
		"another version":     {[]string{`{"type":"hello","v":2,"id":"` + deviceA + `"}`}, wire.CloseVersion},
		"no hello":            {[]string{`{"type":"hangup","req":1,"call":"tc_1"}`}, wire.CloseInvalid},
		"a second hello":      {[]string{`{"type":"hello","v":1,"id":"` + deviceA + `"}`, `{"type":"hello","v":1,"id":"` + deviceA + `"}`}, wire.CloseInvalid},
		"no request":          {[]string{`{"type":"hello","v":1,"id":"` + deviceB + `"}`, `{"type":"hangup","call":"tc_1"}`}, wire.CloseInvalid},
		"a message too large": {[]string{`{"type":"hello","v":1,"id":"Aaaaaaaaaaaaaaaaaaaa"}`, `{"type":"say","req":1,"text":"` + strings.Repeat("a", wire.MaxDeviceMessage) + `"}`}, wire.CloseInvalid},
	} {
		d := e.connect(t)
		for _, s := range c.say {
			d.raw(s)
		}
		t.Log(name)
		d.closes(c.code)
	}
	d := e.device(t, deviceA)
	d.raw(`{"type":"dance","req":7}`)
	d.wants(wire.Error{Req: 7, Code: wire.CodeInvalid})
	d.send(wire.Hangup{Req: 8, Call: "tc_none"})
	d.wants(wire.Error{Req: 8, Code: wire.CodeGone})
}

func TestTooManyDevicesAreTurnedAway(t *testing.T) {
	t.Parallel()
	e := setupHTTP(t)
	for i := range maxDevices {
		e.device(t, deviceA+string(rune('a'+i)))
	}
	d := e.connect(t)
	d.send(wire.Hello{V: wire.Version, ID: deviceB})
	d.closes(wire.CloseFull)
	e.device(t, deviceA+"a")
}

func TestADeviceThatDoesNotReadIsClosed(t *testing.T) {
	t.Parallel()
	var code int
	k := &deviceConn{s: New(Options{}), out: make(chan []byte, 2), dirty: make(chan struct{}, 1), shut: func(c int) { code = c }}
	for i := range int64(3) {
		k.ok(i + 1)
	}
	if code != wire.CloseSlow {
		t.Fatalf("closed with %d", code)
	}
}

func TestOnlyTheOwnersSessionTakesCalls(t *testing.T) {
	t.Parallel()
	e := setupHTTP(t)
	url := "ws" + strings.TrimPrefix(e.a.Server.URL, "http") + "/api/v1/calls/device"
	for _, token := range []string{"", "nobody"} {
		_, res, err := websocket.Dial(t.Context(), url, &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + token}}})
		if err == nil || res == nil || res.StatusCode != http.StatusUnauthorized {
			t.Fatalf("%v %v", res, err)
		}
	}
}

func TestDeviceNames(t *testing.T) {
	t.Parallel()
	for agent, want := range map[string]string{
		chrome: "Chrome on macOS",
		"Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0":                                                                  "Firefox on Linux",
		"Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1": "Safari on iPhone",
		"curl/8": "",
	} {
		if got := deviceName(agent); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

func decoded(f []byte) []int16 { return audio.Decode(audio.PCMU, f, nil) }

func TestSigningOutWhileAnsweringLetsTheCallRingOn(t *testing.T) {
	t.Parallel()
	e := setupHTTP(t)
	e.steady()
	e.soft.slow = true
	d := e.device(t, deviceA)
	o, _ := e.ring(t)
	id := d.seesCall(wire.Ringing).ID
	d.send(wire.Answer{Req: 1, Call: id, SDP: offer})
	d.reply()
	d.seesCall(wire.Connecting)
	if err := e.st.Q.DeleteSession(t.Context(), auth.HashToken(e.a.Token)); err != nil {
		t.Fatal(err)
	}
	d.closes(wire.CloseSignedOut)
	e.only(t, wire.Ringing)
	unanswered(t, o)
}

func TestRecordingIsTurnedOnDuringACall(t *testing.T) {
	t.Parallel()
	e, d, id, far, near := talking(t)
	d.send(wire.Record{Req: 2, Call: id, On: yes()})
	d.wants(wire.OK{Req: 2})
	d.sees("a recording", func(s wire.State) bool { return len(s.Calls) == 1 && s.Calls[0].Recording == wire.RecordingOn })
	d.send(wire.Hold{Req: 3, Call: id, On: yes()})
	d.wants(wire.OK{Req: 3})
	d.sees("a paused recording", func(s wire.State) bool { return len(s.Calls) == 1 && s.Calls[0].Recording == wire.RecordingPaused })
	off := false
	d.send(wire.Hold{Req: 4, Call: id, On: &off})
	d.wants(wire.OK{Req: 4})
	for i := range 20 {
		_ = far.WriteFrame(frame(voice.PCMA, i))
		_ = near.WriteFrame(frame(voice.PCMU, i))
	}
	waitFor(t, "the frames", func() bool { return len(near.in) >= 20 && e.svc.find(id).recorder().samples() > 0 })
	d.send(wire.Hangup{Req: 5, Call: id})
	d.wants(wire.OK{Req: 5})
	waitFor(t, "the recording", func() bool {
		r, _ := e.st.Q.CallLogGet(context.Background(), id)
		return r.Media == "recording"
	})
}

func TestEndAllWaitsUntilTheRecordingIsInTheLog(t *testing.T) {
	t.Parallel()
	e, d, id, _, _ := talking(t)
	d.send(wire.Record{Req: 2, Call: id, On: yes()})
	d.wants(wire.OK{Req: 2})
	if err := e.svc.EndAll(t.Context()); err != nil || e.svc.find(id) != nil {
		t.Fatal(err)
	}
	if _, err := e.st.Q.CallLogGet(t.Context(), id); err != nil {
		t.Fatal("the call is written down after the end", err)
	}
}

func TestHangingUpWhileAnsweringDeclines(t *testing.T) {
	t.Parallel()
	e := setupHTTP(t)
	e.steady()
	e.soft.slow = true
	d := e.device(t, deviceA)
	o, _ := e.ring(t)
	id := d.seesCall(wire.Ringing).ID
	d.send(wire.Answer{Req: 1, Call: id, SDP: offer})
	d.reply()
	browser := <-e.soft.legs
	d.send(wire.Hangup{Req: 2, Call: id})
	ok, gone := wire.Message(wire.OK{Req: 2}), wire.Message(wire.Error{Req: 1, Code: wire.CodeGone})
	if a, b := d.reply(), d.reply(); (a != ok || b != gone) && (a != gone || b != ok) {
		t.Fatalf("got %#v and %#v", a, b)
	}
	ended(t, "the device's leg", browser)
	select {
	case <-o.answered:
	case <-time.After(5 * time.Second):
		t.Fatal("voicemail did not answer")
	}
}

func TestTheDevicesHearThatACallRingsAndThatItEnded(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]func(e *env, d *deviceEnd, o *fakeOffer, id string){
		"cancelled":  func(_ *env, _ *deviceEnd, o *fakeOffer, _ string) { o.cancel() },
		"declined":   func(_ *env, d *deviceEnd, _ *fakeOffer, id string) { d.send(wire.Decline{Req: 1, Call: id}) },
		"unanswered": func(e *env, _ *deviceEnd, _ *fakeOffer, _ string) { e.svc.ringFor.Store(int64(time.Millisecond)) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := setupHTTP(t)
			tr := e.trunk(t, SipTrunkInput{})
			e.silent(t, tr.Line)
			if name != "unanswered" {
				e.steady()
			}
			rung, over := make(chan Notice, 2), make(chan string, 2)
			e.svc.rings = func(_ context.Context, n Notice) { rung <- n }
			e.svc.ringOver = func(_ context.Context, call string) { over <- call }
			d := e.device(t, deviceA)
			o := newOffer(tr.ID, caller("+15550142"), "x")
			e.phone.in <- o
			n := <-rung
			if n.Name != "Mira Okafor" || n.Call == "" {
				t.Fatalf("%+v", n)
			}
			end(e, d, o, n.Call)
			if got := <-over; got != n.Call {
				t.Fatal(got)
			}
			waitFor(t, "end of the call", func() bool { return len(e.svc.calls()) == 0 })
			if len(over) != 0 || len(rung) != 0 {
				t.Fatal("told twice")
			}
		})
	}
}
