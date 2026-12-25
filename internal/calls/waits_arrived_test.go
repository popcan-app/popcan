package calls

import (
	"testing"

	"github.com/popcan-app/popcan/internal/voice"
)

func (e *env) rings(t *testing.T, trunk string, from voice.Party) {
	t.Helper()
	o := newOffer(trunk, from, "x")
	e.phone.in <- o
	waitFor(t, "reject", func() bool { return o.rejection() != 0 })
	unanswered(t, o)
	if n := <-e.notices; n.Kind != "missed" {
		t.Fatalf("%+v", n)
	}
	waitFor(t, "the call to go", func() bool { return len(e.svc.calls()) == 0 })
}

func (e *env) waitHas(t *testing.T, calls int) {
	t.Helper()
	if l := e.svc.Waits(); len(l.Items) != 1 || len(l.Items[0].Calls) != calls {
		t.Fatalf("%+v", l)
	}
}

func TestAfterTheCodeOthersRing(t *testing.T) {
	t.Parallel()
	for _, who := range []ForTask{{}, trainTask} {
		e, tr, _, _ := waiting(t, WaitInput{Mode: "number"}, who)
		e.silent(t, tr.Line)
		first := newOffer(tr.ID, caller("+15550199"), "x")
		e.phone.in <- first
		waitFor(t, "reject", func() bool { return first.rejection() != 0 })
		waitFor(t, "the call to go", func() bool { return len(e.svc.calls()) == 0 })
		e.waitHas(t, 1)
		e.rings(t, tr.ID, caller("+15550198"))
		e.waitHas(t, 1)
		again := newOffer(tr.ID, caller("+15550199"), "x")
		e.phone.in <- again
		waitFor(t, "reject", func() bool { return again.rejection() != 0 })
		e.waitHas(t, 2)
	}
}

func TestAfterAHeardCodeOthersRing(t *testing.T) {
	t.Parallel()
	e, tr, w, codes := waiting(t, WaitInput{Mode: "voice"}, trainTask)
	e.silent(t, tr.Line)
	hear := func() {
		o := newOffer(tr.ID, caller("+15550199"), "x")
		e.phone.in <- o
		far := <-o.answered
		_ = far.Hangup(t.Context())
		waitFor(t, "the call to go", func() bool { return len(e.svc.calls()) == 0 })
	}
	hear()
	hear()
	if err := e.svc.GiveCode(t.Context(), w.ID, "", "482913"); err != nil {
		t.Fatal(err)
	}
	<-codes
	e.rings(t, tr.ID, caller("+15550198"))
	e.waitHas(t, 2)
	hear()
	e.waitHas(t, 3)
}
