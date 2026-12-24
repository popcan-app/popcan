package calls

import (
	"context"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/voice"
)

func TestAForwardedPhoneThatAnswersTooLateIsHungUp(t *testing.T) {
	t.Parallel()
	for _, voicemail := range []bool{false, true} {
		e := setup(t)
		e.svc.ringFor.Store(int64(100 * time.Millisecond))
		tr := e.trunk(t, SipTrunkInput{})
		if _, err := e.svc.SetRoute(t.Context(), tr.Line, CallRouteInput{Forwarding: true, ForwardTo: "number:+15550199", Voicemail: voicemail}); err != nil {
			t.Fatal(err)
		}
		dialled := make(chan *pipeLeg, 1)
		e.phone.onDial = func(ctx context.Context, _ voice.DialRequest) (voice.Leg, error) {
			<-ctx.Done()
			ours, theirs := pair(voice.PCMU, voice.PCMU)
			dialled <- theirs
			return ours, nil
		}
		o := newOffer(tr.ID, caller("+15550142"), "x")
		e.phone.in <- o
		late := <-dialled
		if voicemail {
			<-o.answered
		}
		ended(t, "the forwarded leg", late)
	}
}
