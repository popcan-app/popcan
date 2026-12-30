package calls

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	wire "github.com/popcan-app/contracts/calls"

	"github.com/popcan-app/popcan/internal/audio"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/speech/hear"
	"github.com/popcan-app/popcan/internal/voice"
)

func speaks(far *pipeLeg) {
	quiet := audio.Silence(audio.PCMA, voice.FrameSamples)
	for i := range 120 {
		f := quiet
		if i >= 20 && i < 70 {
			f = frame(voice.PCMA, i)
		}
		_ = far.WriteFrame(f)
		time.Sleep(2 * time.Millisecond)
	}
}

func TestADeviceWritesTheCaptionsItself(t *testing.T) {
	t.Parallel()
	e := setupHTTP(t)
	e.svc.ringFor.Store(int64(5 * time.Second))
	e.set.set(KeyCaptions, "true")
	e.set.set(KeyTranscribe, TranscribeAny)
	e.untold(t, NoticeOff)
	var asked atomic.Int64
	e.svc.SetListener(listenerFunc(func(context.Context) (string, error) { asked.Add(1); return "hello there", nil }))
	d := e.device(t, deviceA)
	o, _ := e.ring(t)
	id := d.seesCall(wire.Ringing).ID
	d.send(wire.Answer{Req: 1, Call: id, SDP: offer, Captions: wire.CaptionsDevice})
	d.reply()
	d.wants(wire.OK{Req: 1})
	d.seesCall(wire.Active)
	<-e.soft.legs
	far := <-o.answered
	speaks(far)
	if _, err := e.svc.CallEars(t.Context(), "somebody else"); !errors.Is(err, hear.ErrConsent) {
		t.Fatal("another session hears the call", err)
	}
	ears, err := e.svc.CallEars(t.Context(), e.a.Token)
	if err != nil {
		t.Fatal(err)
	}
	if n := asked.Load(); n != 0 || len(d.replies) != 0 {
		t.Fatalf("the server listened too: %d, %d messages", n, len(d.replies))
	}
	loud := audio.Tone(300, 2*hear.Rate, 0.5, 0)
	if _, err := ears.Transcribe(t.Context(), loud); err != nil || asked.Load() != 1 {
		t.Fatal(err, asked.Load())
	}
	e.set.set(KeyTranscribe, "off")
	if _, err := ears.Transcribe(t.Context(), loud); !errors.Is(err, hear.ErrConsent) || asked.Load() != 1 {
		t.Fatal("the consent of the start still counts", err)
	}
	e.set.set(KeyTranscribe, TranscribeAny)

	d.send(wire.Media{Req: 2, Call: id, SDP: offer})
	d.reply()
	d.wants(wire.OK{Req: 2})
	<-e.soft.legs
	speaks(far)
	d.wants(wire.Caption{Call: id, Text: "hello there"})
	_ = far.Hangup(t.Context())
	d.seesCall(wire.Ended)
	if _, err := e.svc.CallEars(t.Context(), e.a.Token); !errors.Is(err, hear.ErrConsent) {
		t.Fatal("a call that is over is still written down", err)
	}
}

func TestAWishForCaptionsIsNoConsent(t *testing.T) {
	t.Parallel()
	e := setupHTTP(t)
	e.svc.ringFor.Store(int64(5 * time.Second))
	e.set.set(KeyCaptions, "true")
	d := e.device(t, deviceA)
	o, _ := e.ring(t)
	id := d.seesCall(wire.Ringing).ID
	d.send(wire.Answer{Req: 1, Call: id, SDP: offer, Captions: wire.CaptionsDevice})
	var got []wire.Message
	for range 3 {
		got = append(got, d.reply())
	}
	if !slices.Contains(got, wire.Message(wire.Caption{Call: id, Code: wire.CaptionConsent})) {
		t.Fatalf("%+v", got)
	}
	far := <-o.answered
	e.set.set(KeyTranscribe, TranscribeAny)
	if _, err := e.svc.CallEars(t.Context(), e.a.Token); !errors.Is(err, hear.ErrConsent) {
		t.Fatal("a call that began without the notice is written down", err)
	}
	_ = far.Hangup(t.Context())
}

func TestTheNoticeComesBeforeAnyWord(t *testing.T) {
	t.Parallel()
	e := setup(t)
	e.set.set(KeyCaptions, "true")
	e.set.set(KeyTranscribe, TranscribeLocal)
	e.svc.SetListener(listenerFunc(func(context.Context) (string, error) { return "", nil }))
	c := e.svc.newCall("l", "+15550142", "in", "active")
	c.holder = holder{kind: wire.ByDevice, device: auth.HashToken("pcs_mine") + "/" + deviceA}
	c.captioned.Store(true)
	c.unheard.Store(true)
	e.svc.add(c)
	may := func() bool { _, err := e.svc.CallEars(t.Context(), "pcs_mine"); return err == nil }
	if may() {
		t.Fatal("before the notice")
	}
	c.unheard.Store(false)
	if !may() {
		t.Fatal("after the notice")
	}
	if e.svc.setHolder(c, holder{kind: wire.ByWait}); may() {
		t.Fatal("a call nobody of the owner has")
	}
	if _, err := e.svc.CallEars(t.Context(), ""); err == nil {
		t.Fatal("no session")
	}
}

func (s *Service) setHolder(c *liveCall, h holder) {
	s.mu.Lock()
	c.holder = h
	s.mu.Unlock()
}

func TestADeviceStopsWhereNobodyWasAsked(t *testing.T) {
	t.Parallel()
	e := setupHTTP(t)
	e.svc.ringFor.Store(int64(5 * time.Second))
	d := e.device(t, deviceA)
	o, _ := e.ring(t)
	id := d.seesCall(wire.Ringing).ID
	d.send(wire.Answer{Req: 1, Call: id, SDP: offer})
	d.reply()
	d.wants(wire.OK{Req: 1})
	d.seesCall(wire.Active)
	<-e.soft.legs
	far := <-o.answered
	e.set.set(KeyCaptions, "true")
	e.set.set(KeyTranscribe, TranscribeAny)
	d.send(wire.Media{Req: 2, Call: id, SDP: offer, Captions: wire.CaptionsDevice})
	d.reply()
	d.wants(wire.OK{Req: 2})
	d.wants(wire.Caption{Call: id, Code: wire.CaptionConsent})
	_ = far.Hangup(t.Context())
}

func TestConsentTakenBackStopsTheDevice(t *testing.T) {
	t.Parallel()
	e := setupHTTP(t)
	e.svc.ringFor.Store(int64(5 * time.Second))
	e.set.set(KeyCaptions, "true")
	e.set.set(KeyTranscribe, TranscribeAny)
	e.untold(t, NoticeOff)
	d := e.device(t, deviceA)
	o, _ := e.ring(t)
	id := d.seesCall(wire.Ringing).ID
	d.send(wire.Answer{Req: 1, Call: id, SDP: offer, Captions: wire.CaptionsDevice})
	d.reply()
	d.wants(wire.OK{Req: 1})
	d.seesCall(wire.Active)
	far := <-o.answered
	e.set.set(KeyTranscribe, "off")
	d.wants(wire.Caption{Call: id, Code: wire.CaptionConsent})
	_ = far.Hangup(t.Context())
}
