package calls

import (
	"context"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/audio"
	"github.com/popcan-app/popcan/internal/voice"
)

type brokenLeg struct{ *pipeLeg }

func (brokenLeg) ReadFrame(context.Context) ([]byte, error) { panic("broken frame") }

type brokenOffer struct {
	*fakeOffer
	broken voice.Leg
}

func (o brokenOffer) Answer(context.Context) (voice.Leg, error) { return o.broken, nil }

type panickingOffer struct{ *fakeOffer }

func (panickingOffer) Answer(context.Context) (voice.Leg, error) { panic("broken answer") }

func TestACrashOnAnsweringEndsTheForwardedCall(t *testing.T) {
	t.Parallel()
	e := setup(t)
	e.svc.ringFor.Store(int64(5 * time.Second))
	tr := e.trunk(t, SipTrunkInput{})
	if _, err := e.svc.SetRoute(t.Context(), tr.Line, CallRouteInput{Forwarding: true, ForwardTo: "number:+15550199"}); err != nil {
		t.Fatal(err)
	}
	dialled := make(chan *pipeLeg, 1)
	e.phone.onDial = func(context.Context, voice.DialRequest) (voice.Leg, error) {
		ours, theirs := pair(voice.PCMU, voice.PCMU)
		dialled <- theirs
		return ours, nil
	}
	e.phone.in <- panickingOffer{newOffer(tr.ID, caller("+15550142"), "x")}
	ended(t, "the forwarded leg", <-dialled)
}

func ended(t *testing.T, what string, l *pipeLeg) {
	t.Helper()
	select {
	case <-l.Done():
	case <-time.After(5 * time.Second):
		t.Fatalf("%s is still open", what)
	}
}

func TestACrashEndsAnAnsweredCall(t *testing.T) {
	t.Parallel()
	for _, voicemail := range []string{"true", "false"} {
		t.Run("voicemail "+voicemail, func(t *testing.T) {
			t.Parallel()
			e := setup(t)
			tr := e.trunk(t, SipTrunkInput{})
			if voicemail == "false" {
				e.svc.ringFor.Store(int64(5 * time.Second))
				if _, err := e.svc.SetRoute(t.Context(), tr.Line, CallRouteInput{Forwarding: true, ForwardTo: "number:+15550199"}); err != nil {
					t.Fatal(err)
				}
				e.phone.onDial = func(context.Context, voice.DialRequest) (voice.Leg, error) {
					ours, _ := pair(voice.PCMU, voice.PCMU)
					return ours, nil
				}
			}
			ours, theirs := pair(voice.PCMA, voice.PCMA)
			e.phone.in <- brokenOffer{newOffer(tr.ID, caller("+15550142"), "x"), brokenLeg{ours}}
			ended(t, "the caller's leg", theirs)
			waitFor(t, "no live call", func() bool { return len(e.svc.Live(nil)) == 0 })
			if rows, err := e.svc.List(t.Context(), ListInput{}); err != nil || len(rows.Items) != 1 || rows.Items[0].Status == "ringing" {
				t.Fatalf("%+v %v", rows, err)
			}
		})
	}
}

func (e *env) bridged(t *testing.T, set func(*Service)) (far, near *pipeLeg, c *liveCall) {
	t.Helper()
	set(e.svc)
	tr := e.trunk(t, SipTrunkInput{})
	oursFar, far := pair(voice.PCMU, voice.PCMU)
	oursNear, near := pair(voice.PCMU, voice.PCMU)
	c = &liveCall{id: "tc_bridge", line: tr.Line, peer: "+15550142", dir: "out", status: "active", started: e.svc.now(), answered: e.svc.now(), hangup: make(chan struct{}), dtmf: make(chan rune, 8)}
	e.svc.logCall(t.Context(), c.id, c.line, c.peer, "out", "ringing", "panel", "")
	e.svc.add(c)
	t.Cleanup(c.end)
	go e.svc.bridge(context.Background(), c, oursFar, oursNear)
	return far, near, c
}

func TestACallHasAMaximumLength(t *testing.T) {
	t.Parallel()
	e := setup(t)
	far, near, _ := e.bridged(t, func(s *Service) { s.maxCall = 100 * time.Millisecond })
	ended(t, "the far leg", far)
	ended(t, "the near leg", near)
	e.waitStatus(t, "completed")
}

func TestACallEndsWhenASideFallsSilentForGood(t *testing.T) {
	t.Parallel()
	for _, side := range []string{"far", "near"} {
		t.Run(side, func(t *testing.T) {
			t.Parallel()
			e := setup(t)
			far, near, _ := e.bridged(t, func(s *Service) { s.idleCall = 300 * time.Millisecond })
			talker, other := near, far
			if side == "near" {
				talker, other = far, near
			}
			stop := time.After(5 * time.Second)
			for i := 0; ; i++ {
				select {
				case <-other.Done():
					e.waitStatus(t, "completed")
					return
				case <-stop:
					t.Fatal("still open")
				case <-time.After(10 * time.Millisecond):
					_ = talker.WriteFrame(frame(voice.PCMU, i))
				}
			}
		})
	}
}

func loudSamples(pcm []int16) int {
	n := 0
	for _, v := range pcm {
		if v > 1000 || v < -1000 {
			n++
		}
	}
	return n
}

func TestTheRecordingPausesOnHoldAndHoldsWhatWasTyped(t *testing.T) {
	t.Parallel()
	e := setup(t)
	e.set.set(KeyRecord, "true")
	far, near, c := e.bridged(t, func(*Service) {})
	quiet := audio.Silence(audio.PCMU, voice.FrameSamples)
	both := func(n int, f []byte) {
		for range n {
			_ = far.WriteFrame(f)
			_ = near.WriteFrame(quiet)
			for _, l := range []*pipeLeg{far, near} {
				if _, err := l.ReadFrame(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	both(20, quiet)
	c.held.Store(true)
	typed := make([]int16, 10*voice.FrameSamples)
	for i := range typed {
		typed[i] = 8000
	}
	c.said.add(typed)
	both(50, frame(voice.PCMU, 0))
	c.held.Store(false)
	both(30, quiet)
	_ = far.Hangup(t.Context())
	waitFor(t, "recording", func() bool {
		r, _ := e.st.Q.CallLogGet(context.Background(), c.id)
		return r.Media == "recording"
	})
	f, _, err := e.svc.Audio(t.Context(), c.id)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	pcm, err := audio.ReadWAV(f, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(pcm) / voice.FrameSamples; got < 45 || got > 50 {
		t.Errorf("%d frames recorded, want the 50 that were not on hold", got)
	}
	if got := loudSamples(pcm); got != len(typed) {
		t.Errorf("%d loud samples recorded, want the %d typed ones", got, len(typed))
	}
}
