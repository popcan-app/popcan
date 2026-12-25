package calls

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	wire "github.com/popcan-app/contracts/calls"

	"github.com/popcan-app/popcan/internal/audio"
	"github.com/popcan-app/popcan/internal/speech/hear"
	"github.com/popcan-app/popcan/internal/voice"
)

type speakerFunc func(ctx context.Context, text string, rate int) ([]int16, error)

func (f speakerFunc) SpeakPCM(ctx context.Context, text string, rate int) ([]int16, error) {
	return f(ctx, text, rate)
}

type countingSpeaker struct {
	speakerFunc
	samples atomic.Int64
}

func (c *countingSpeaker) CountCaption(samples int) { c.samples.Add(int64(samples)) }

func TestTheOwnerReadsCaptionsAndTypesIntoACall(t *testing.T) {
	t.Parallel()
	e := setupHTTP(t)
	e.svc.ringFor.Store(int64(5 * time.Second))
	e.set.set(KeyCaptions, "true")
	e.set.set(KeyTranscribe, TranscribeAny)
	e.untold(t, NoticeOff)
	e.svc.SetListener(listenerFunc(func(context.Context) (string, error) { return "please hold the line", nil }))
	sp := &countingSpeaker{speakerFunc: func(_ context.Context, text string, rate int) ([]int16, error) {
		if text == "fail" {
			return nil, hear.ErrCloud
		}
		out := make([]int16, rate/10)
		for i := range out {
			out[i] = 8000
		}
		return out, nil
	}}
	e.svc.SetSpeaker(sp)
	d := e.device(t, deviceA)
	o, _ := e.ring(t)
	id := d.seesCall(wire.Ringing).ID
	d.send(wire.Say{Req: 1, Call: id, Text: "too early"})
	d.wants(wire.Error{Req: 1, Code: wire.CodeRefused})
	d.send(wire.Answer{Req: 2, Call: id, SDP: offer})
	d.reply()
	d.wants(wire.OK{Req: 2})
	d.seesCall(wire.Active)
	browser := <-e.soft.legs
	far := <-o.answered
	quiet := audio.Silence(audio.PCMA, voice.FrameSamples)
	go func() {
		for i := range 120 {
			f := quiet
			if i >= 20 && i < 70 {
				f = frame(voice.PCMA, i)
			}
			_ = far.WriteFrame(f)
			time.Sleep(2 * time.Millisecond)
		}
	}()
	d.wants(wire.Caption{Call: id, Text: "please hold the line"})
	if sp.samples.Load() == 0 {
		t.Fatal("the call's captions were not counted")
	}
	d.send(wire.Say{Req: 3, Call: id, Text: "I cannot hear, I will type"})
	d.wants(wire.OK{Req: 3})
	silent := audio.Silence(audio.PCMU, voice.FrameSamples)
	loud := false
	deadline := time.Now().Add(5 * time.Second)
	for !loud && time.Now().Before(deadline) {
		_ = browser.WriteFrame(silent)
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		f, err := far.ReadFrame(ctx)
		cancel()
		if err == nil && audio.Decode(audio.PCMA, f, nil)[0] > 4000 {
			loud = true
		}
	}
	if !loud {
		t.Fatal("the typed words never reached the other side")
	}
	d.send(wire.Say{Req: 4, Call: id, Text: "fail"})
	d.wants(wire.Error{Req: 4, Code: wire.CodeConsent})
	_ = far.Hangup(t.Context())
}

func TestCaptionsWaitForTheConsent(t *testing.T) {
	t.Parallel()
	e := setupHTTP(t)
	e.set.set(KeyCaptions, "true")
	e.svc.SetListener(listenerFunc(func(context.Context) (string, error) { return "", errors.New("never asked") }))
	d := e.device(t, deviceA)
	c := &liveCall{id: "tc_1", holder: holder{kind: wire.ByDevice}}
	e.svc.mu.Lock()
	for key := range e.svc.devices {
		c.holder.device = key
	}
	e.svc.mu.Unlock()
	done := make(chan struct{})
	close(done)
	e.svc.captions(t.Context(), c, nil, done)
	d.wants(wire.Caption{Call: "tc_1", Code: wire.CaptionConsent})
}
