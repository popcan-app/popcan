package calls

import (
	"strings"
	"testing"
	"time"

	wire "github.com/popcan-app/contracts/calls"

	"github.com/popcan-app/popcan/internal/audio"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/voice"
)

// hand is a device without a connection.
type hand struct{ k *deviceConn }

func (s *Service) hand(t *testing.T) hand {
	t.Helper()
	session := ids.New("s_")
	if err := s.st.Q.CreateSession(t.Context(), db.CreateSessionParams{TokenHash: session, CreatedAt: s.now().Unix(), ExpiresAt: s.now().Add(24 * time.Hour).Unix()}); err != nil {
		t.Fatal(err)
	}
	return hand{&deviceConn{s: s, key: session + "/" + deviceA, out: make(chan []byte, deviceQueue), dirty: make(chan struct{}, 1), shut: func(int) {}}}
}

func (h hand) reply(t *testing.T) wire.Message {
	t.Helper()
	select {
	case b := <-h.k.out:
		m, err := wire.DecodeServer(b)
		if err != nil {
			t.Fatal(err)
		}
		return m
	case <-time.After(5 * time.Second):
		t.Fatal("no answer")
		return nil
	}
}

func (h hand) wants(t *testing.T, m wire.Message) {
	t.Helper()
	h.k.s.handleDevice(t.Context(), h.k, m)
	if got, ok := h.reply(t).(wire.OK); !ok {
		t.Fatalf("%s: %+v", m.Type(), got)
	}
}

func (h hand) sounds(t *testing.T, m wire.Message) string {
	t.Helper()
	h.k.s.handleDevice(t.Context(), h.k, m)
	got, ok := h.reply(t).(wire.Sound)
	if !ok {
		t.Fatalf("%s: no sound", m.Type())
	}
	if ok, fine := h.reply(t).(wire.OK); !fine {
		t.Fatalf("%s: %+v", m.Type(), ok)
	}
	return got.Call
}

func (h hand) answer(t *testing.T, call string) {
	t.Helper()
	h.sounds(t, wire.Answer{Req: 1, Call: call, SDP: offer})
}

func (h hand) dial(t *testing.T, line, to string) string {
	t.Helper()
	return h.sounds(t, wire.Dial{Req: 1, Key: ids.New("key_0123456789"), Line: line, To: to, SDP: offer})
}

// calls are the calls that go on.
func (s *Service) calls() []wire.Call {
	var out []wire.Call
	for _, c := range s.stateFor("").Calls {
		if c.State != wire.Ended {
			out = append(out, c)
		}
	}
	return out
}

func (e *env) only(t *testing.T, state wire.CallState) wire.Call {
	t.Helper()
	var c wire.Call
	waitFor(t, "a call that is "+string(state), func() bool {
		l := e.svc.calls()
		if len(l) != 1 {
			return false
		}
		c = l[0]
		return c.State == state
	})
	return c
}

func unanswered(t *testing.T, o *fakeOffer) {
	t.Helper()
	select {
	case <-o.answered:
		t.Fatal("the caller was answered before the device's sound worked")
	case <-time.After(50 * time.Millisecond):
	}
}

func TestAnAnsweredCallBelongsToOneDevice(t *testing.T) {
	t.Parallel()
	e, _, id, far, near := talking(t)
	other := e.device(t, deviceB)
	other.send(wire.Answer{Req: 1, Call: id, SDP: offer})
	other.wants(wire.Error{Req: 1, Code: wire.CodeTaken})
	other.send(wire.Hangup{Req: 2, Call: id})
	other.wants(wire.Error{Req: 2, Code: wire.CodeTaken})
	_ = far.WriteFrame(frame(voice.PCMA, 0))
	if f, err := near.ReadFrame(t.Context()); err != nil || string(f) != string(audio.Convert(audio.PCMA, audio.PCMU, frame(voice.PCMA, 0))) {
		t.Fatal("the caller's sound was not converted for the device", err)
	}
	e.clock.Add(42)
	_ = far.Hangup(t.Context())
	if c := e.waitStatus(t, "completed"); c.Duration != 42 || c.HandledBy != "panel" {
		t.Fatalf("%+v", c)
	}
}

func TestNoStateFromBeforeAnAnswerFollowsIt(t *testing.T) {
	t.Parallel()
	e := setup(t)
	h := e.svc.hand(t)
	h.k.ok(1)
	state, err, ok := h.k.newest(func([]byte) bool {
		e.svc.add(e.svc.newCall("tl_1", "+15550142", "in", "ringing"))
		return true
	})
	if err != nil || !ok || !strings.Contains(string(state), `"ringing"`) {
		t.Fatalf("%s %v", state, err)
	}
}
