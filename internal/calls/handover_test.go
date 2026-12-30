package calls

import (
	"context"
	"testing"

	wire "github.com/popcan-app/contracts/calls"

	"github.com/popcan-app/popcan/internal/voice"
)

type slowOffer struct {
	*fakeOffer
	asked, let chan struct{}
}

func (o slowOffer) Answer(ctx context.Context) (voice.Leg, error) {
	close(o.asked)
	<-o.let
	return o.fakeOffer.Answer(ctx)
}

func TestHangingUpWhileTheCallerIsBeingAnsweredEndsTheCall(t *testing.T) {
	t.Parallel()
	e := setupHTTP(t)
	e.steady()
	d := e.device(t, deviceA)
	tr := e.trunk(t, SipTrunkInput{})
	o := slowOffer{newOffer(tr.ID, caller("+15550142"), "x"), make(chan struct{}), make(chan struct{})}
	e.phone.in <- o
	id := d.seesCall(wire.Ringing).ID
	d.send(wire.Answer{Req: 1, Call: id, SDP: offer})
	d.reply()
	d.wants(wire.OK{Req: 1})
	<-o.asked
	d.send(wire.Hangup{Req: 2, Call: id})
	d.wants(wire.OK{Req: 2})
	close(o.let)
	ended(t, "the caller's leg", <-o.answered)
	if c := d.seesCall(wire.Ended); c.Reason != wire.EndHangup {
		t.Fatalf("%+v", c)
	}
}

type slowSpeaker struct{ asked, let chan struct{} }

func (s slowSpeaker) SpeakPCM(context.Context, string, int) ([]int16, error) {
	close(s.asked)
	<-s.let
	return make([]int16, 8000), nil
}

func TestTypedTextIsNotSpokenAfterAnotherDeviceTookTheCall(t *testing.T) {
	t.Parallel()
	e, d, id, _, _ := talking(t)
	sp := slowSpeaker{make(chan struct{}), make(chan struct{})}
	e.svc.SetSpeaker(sp)
	d.send(wire.Say{Req: 2, Call: id, Text: "Hello"})
	<-sp.asked
	other := e.device(t, deviceB)
	other.send(wire.Take{Req: 1, Call: id, SDP: offer})
	other.reply()
	other.wants(wire.OK{Req: 1})
	close(sp.let)
	d.wants(wire.Error{Req: 2, Code: wire.CodeTaken})
}

func TestReplacedSoundDoesNotGetTheCall(t *testing.T) {
	t.Parallel()
	e, _, id, _, near := talking(t)
	c := e.svc.find(id)
	e.svc.mu.Lock()
	key := c.holder.device
	e.svc.mu.Unlock()
	k := &deviceConn{s: e.svc, key: key, out: make(chan []byte, 8), dirty: make(chan struct{}, 1), shut: func(int) {}}
	old := e.svc.beginSound(key)
	e.svc.beginSound(key)
	ours, _ := pair(voice.PCMU, voice.PCMU)
	if code := e.svc.connected(t.Context(), k, 5, c, fakePanelLeg{ours, ours.ready}, wire.DoMedia, old, ""); code != wire.CodeSound {
		t.Fatalf("code %q", code)
	}
	if len(k.out) != 0 || isDone(near.Done()) {
		t.Fatal("replaced sound took the call")
	}
}

func TestACallThatIsOverStartsNoRecording(t *testing.T) {
	t.Parallel()
	e := setupHTTP(t)
	c := e.svc.newCall("tl_1", "+15550142", "in", "active")
	c.closing = true
	_ = e.svc.startRecording(t.Context(), c)
	if c.rec != nil || c.recording.Load() {
		t.Fatal("a file nobody closes was opened")
	}
}
