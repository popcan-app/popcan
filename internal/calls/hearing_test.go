package calls

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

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
	tr := e.trunk(t, SipTrunkInput{})
	ws := dialWS(t, e)
	readUntil(t, ws, func(m PanelOut) bool { return m.Type == "state" })
	o := newOffer(tr.ID, caller("+15550142"), "x")
	e.phone.in <- o
	call := readUntil(t, ws, ringing).Calls[0]
	send(t, ws, PanelIn{Type: "say", Call: call.ID, Text: "too early"})
	if m := readUntil(t, ws, func(m PanelOut) bool { return m.Type == "error" }); m.Code != "gone" {
		t.Fatalf("said into a ringing call: %+v", m)
	}
	send(t, ws, PanelIn{Type: "answer", Call: call.ID, SDP: "offer-1"})
	readUntil(t, ws, func(m PanelOut) bool {
		return m.Type == "state" && len(m.Calls) == 1 && m.Calls[0].Status == "active"
	})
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
	if m := readUntil(t, ws, func(m PanelOut) bool { return m.Type == "caption" }); m.Text != "please hold the line" || m.Call != call.ID {
		t.Fatalf("%+v", m)
	}
	if sp.samples.Load() == 0 {
		t.Fatal("the call's captions were not counted")
	}
	send(t, ws, PanelIn{Type: "say", Call: call.ID, Text: "I cannot hear, I will type"})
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
	send(t, ws, PanelIn{Type: "say", Call: call.ID, Text: "fail"})
	if m := readUntil(t, ws, func(m PanelOut) bool { return m.Type == "error" }); m.Code != "speakCloud" {
		t.Fatalf("%+v", m)
	}
	_ = far.Hangup(t.Context())
}

func TestCaptionsWaitForTheConsent(t *testing.T) {
	t.Parallel()
	e := setupHTTP(t)
	e.set.set(KeyCaptions, "true")
	e.svc.SetListener(listenerFunc(func(context.Context) (string, error) { return "", errors.New("never asked") }))
	ws := dialWS(t, e)
	readUntil(t, ws, func(m PanelOut) bool { return m.Type == "state" })
	c := &liveCall{id: "tc_1"}
	done := make(chan struct{})
	close(done)
	e.svc.captions(t.Context(), c, nil, done)
	if m := readUntil(t, ws, func(m PanelOut) bool { return m.Type == "caption" }); m.Code != "consent" {
		t.Fatalf("%+v", m)
	}
}
