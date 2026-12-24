package calls

import (
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/voice"
)

func (e *env) attach(t *testing.T) *Panel {
	t.Helper()
	p, err := e.svc.Attach()
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			select {
			case <-p.closed:
				return
			case <-t.Context().Done():
				return
			case <-p.Out():
			}
		}
	}()
	return p
}

func (e *env) only(t *testing.T, status string) LiveCall {
	t.Helper()
	var c LiveCall
	waitFor(t, "a call that is "+status, func() bool {
		l := e.svc.Live(nil)
		if len(l) != 1 {
			return false
		}
		c = l[0]
		return c.Status == status
	})
	return c
}

func unanswered(t *testing.T, o *fakeOffer) {
	t.Helper()
	select {
	case <-o.answered:
		t.Fatal("the caller was answered before the panel's sound worked")
	case <-time.After(50 * time.Millisecond):
	}
}

func joining(t *testing.T) (*env, *fakeOffer, *Panel, *pipeLeg, string) {
	t.Helper()
	e := setup(t)
	e.svc.ringFor.Store(int64(10 * time.Second))
	e.soft.slow = true
	tr := e.trunk(t, SipTrunkInput{})
	p := e.attach(t)
	o := newOffer(tr.ID, caller("+15550142"), "x")
	e.phone.in <- o
	c := e.only(t, "ringing")
	if err := e.svc.Claim(t.Context(), p, c.ID, "offer"); err != nil {
		t.Fatal(err)
	}
	browser := <-e.soft.legs
	e.only(t, "connecting")
	unanswered(t, o)
	return e, o, p, browser, c.ID
}

func TestACallIsAnsweredOnceThePanelsSoundWorks(t *testing.T) {
	t.Parallel()
	e, o, p, browser, id := joining(t)
	other := e.attach(t)
	if err := e.svc.Claim(t.Context(), other, id, "offer"); err == nil {
		t.Fatal("a second panel took a call that is being answered")
	}
	close(browser.ready)
	far := <-o.answered
	e.only(t, "active")
	e.svc.Detach(p)
	ended(t, "the caller's leg", far)
}

func TestACallRingsOnWhenThePanelsSoundFails(t *testing.T) {
	t.Parallel()
	for name, fail := range map[string]func(*env, *Panel, *pipeLeg){
		"no connection": func(_ *env, _ *Panel, b *pipeLeg) { _ = b.Hangup(t.Context()) },
		"panel closed":  func(e *env, p *Panel, _ *pipeLeg) { e.svc.Detach(p) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e, o, p, browser, id := joining(t)
			fail(e, p, browser)
			e.only(t, "ringing")
			unanswered(t, o)
			second := e.attach(t)
			if err := e.svc.Claim(t.Context(), second, id, "offer"); err != nil {
				t.Fatal(err)
			}
			close((<-e.soft.legs).ready)
			<-o.answered
			e.only(t, "active")
		})
	}
}

func TestDecliningWhileTheSoundIsSetUpRefusesTheCall(t *testing.T) {
	t.Parallel()
	e, o, p, browser, id := joining(t)
	if err := e.svc.Hangup(p, id); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "a refusal", func() bool { return o.rejection() == voice.RejectBusy })
	ended(t, "the panel's leg", browser.peer)
}

func TestTheCallerWhoGivesUpEndsThePanelsLeg(t *testing.T) {
	t.Parallel()
	_, o, _, browser, _ := joining(t)
	o.cancel()
	ended(t, "the panel's leg", browser.peer)
}

func TestNobodyIsDialledBeforeThePanelsSoundWorks(t *testing.T) {
	t.Parallel()
	for _, works := range []bool{true, false} {
		e := setup(t)
		e.soft.slow = true
		tr := e.trunk(t, SipTrunkInput{})
		p := e.attach(t)
		if _, err := e.svc.Dial(t.Context(), p, tr.Line, "+15550142", "offer"); err != nil {
			t.Fatal(err)
		}
		browser := <-e.soft.legs
		time.Sleep(50 * time.Millisecond)
		if n := len(e.phone.dialed()); n != 0 {
			t.Fatalf("%d numbers dialled before the sound worked", n)
		}
		if works {
			close(browser.ready)
			waitFor(t, "the dial", func() bool { return len(e.phone.dialed()) == 1 })
			continue
		}
		_ = browser.Hangup(t.Context())
		e.waitStatus(t, "failed")
		if n := len(e.phone.dialed()); n != 0 {
			t.Fatalf("%d numbers dialled without sound", n)
		}
	}
}
