package push_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/push/pushtest"
)

type trip func(*http.Request) (*http.Response, error)

func (f trip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func (e *env) through(f func(r *http.Request) error) {
	far := e.far.Client().Transport
	e.svc = e.open(&http.Client{Transport: trip(func(r *http.Request) (*http.Response, error) {
		if err := f(r); err != nil {
			return nil, err
		}
		return far.RoundTrip(r)
	})})
}

func TestACallTakenWhileItsNoticeIsOnTheWayStopsRinging(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	b, _ := e.browser("phone", false)
	taken := false
	e.through(func(r *http.Request) error {
		if !taken {
			taken = true
			e.svc.RingOver(r.Context(), "tc_1")
		}
		return nil
	})
	e.svc.Ring(t.Context(), "tc_1", "Anna")
	e.after(0)
	e.after(4 * time.Second)
	if got := e.got(b); len(got) != 2 || !got[1].Quiet || got[1].Tag != got[0].Tag {
		t.Errorf("the phone rings on: %+v", got)
	}
}

func TestAPushServiceThatDoesNotAnswerHoldsUpNoOtherDevice(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	silent, _ := e.browser("silent", false)
	b, _ := e.browser("phone", false)
	stuck := make(chan struct{}, 1)
	e.through(func(r *http.Request) error {
		if !strings.HasSuffix(silent.Endpoint, r.URL.Path) {
			return nil
		}
		stuck <- struct{}{}
		<-r.Context().Done()
		return r.Context().Err()
	})
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { e.svc.Run(ctx); close(done) }()
	defer func() { stop(); <-done }()
	e.svc.Ring(ctx, "tc_1", "Anna")
	<-stuck
	e.waitFor(b)
	e.svc.Ring(ctx, "tc_2", "Ben")
	e.waitFor(b)
}

func (e *env) waitFor(b *pushtest.Browser) {
	e.t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if len(e.got(b)) > 0 {
			return
		}
	}
	e.t.Fatal("nothing came")
}

func TestASignInThatEndedWhilePopcanWasOffEndsTheDevice(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	b, _ := e.browser("lost", true)
	if err := e.st.Q.DeleteSession(t.Context(), auth.HashToken("lost")); err != nil {
		t.Fatal(err)
	}
	e.ask("Go on?", "")
	e.after(settle)
	if got := e.got(b); len(got) != 0 {
		t.Errorf("%+v", got)
	}
}
