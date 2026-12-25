package asks

import (
	"context"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/askform"
	"github.com/popcan-app/popcan/internal/inbox"
)

func del(action string) Request {
	return Request{Kind: KindConfirm, Action: action, Title: "Delete " + action, Acts: []Act{Delete}, Once: true}
}

func (e env) status(t *testing.T, a Ask) (string, string) {
	t.Helper()
	got, err := e.Get(t.Context(), a.ID)
	if err != nil {
		t.Fatal(err)
	}
	it, err := e.in.Get(t.Context(), a.Item)
	if err != nil {
		t.Fatal(err)
	}
	return got.Status, it.Status
}

func TestAChangedAnswerSettlesOpenRequests(t *testing.T) {
	token := Caller{Key: "token:1", Label: "Claude"}
	client := Caller{Key: "agent:2", Label: "Claude", Chat: "chat_1", OnlyOwner: true}
	never := *asksFirst()
	never.Delete = agentpolicy.Never
	paused := alone()
	paused.Working = false
	limited := del("limited")
	limited.Limit = &askform.AskLimit{Channel: "sms", Period: "day", Limit: 1}
	own := token
	own.Own = true
	for name, tc := range map[string]struct {
		c    Caller
		r    Request
		p    agentpolicy.Policy
		want string
	}{
		"yes":                      {token, del("a"), alone(), StatusAllowed},
		"never":                    {token, del("a"), never, StatusDenied},
		"nothing changed":          {token, del("a"), *asksFirst(), StatusPending},
		"agents paused":            {token, del("a"), paused, StatusPending},
		"only the owner allows":    {client, del("a"), alone(), StatusPending},
		"a client is refused too":  {client, del("a"), never, StatusDenied},
		"the owner's own":          {own, del("a"), never, StatusPending},
		"a question":               {token, Request{Kind: KindQuestion, Title: "Which one?"}, alone(), StatusPending},
		"above a limit":            {token, limited, alone(), StatusPending},
		"a payment in the limit":   {runOf("run_1", ""), pay("5", "EUR", "S"), pays(alone(), 10, 10), StatusAllowed},
		"a payment above it":       {runOf("run_1", ""), pay("50", "EUR", "S"), pays(alone(), 10, 10), StatusPending},
		"a payment without amount": {runOf("run_1", ""), Request{Kind: KindPay, Title: "Pay"}, pays(alone(), 10, 10), StatusPending},
		"payments never":           {runOf("run_1", ""), pay("5", "EUR", "S"), neverPays(), StatusDenied},
	} {
		t.Run(name, func(t *testing.T) {
			e := setup(t)
			a := e.req(t, tc.c, tc.r)
			if a.Status != StatusPending {
				t.Fatal(a)
			}
			*e.policy = tc.p
			e.Follow(t.Context())
			if ask, item := e.status(t, a); ask != tc.want || item != tc.want {
				t.Fatalf("%s, in the Inbox %s, want %s", ask, item, tc.want)
			}
			if told := len(*e.closed); (told == 1) != (tc.want != StatusPending) {
				t.Fatal(told)
			}
		})
	}
}

func TestARepeatedCallMeetsTheNewAnswer(t *testing.T) {
	e := setup(t)
	token := Caller{Key: "token:1", Label: "Claude"}
	first := e.req(t, token, del("a"))
	*e.policy = alone()
	if a := e.req(t, token, del("a")); a.Status != StatusAllowed || a.ID == first.ID {
		t.Fatal(a)
	}
	if ask, item := e.status(t, first); ask != StatusAllowed || item != inbox.StatusAllowed {
		t.Fatal(ask, item)
	}
	*e.policy = *asksFirst()
	if a := e.req(t, token, del("a")); a.Status != StatusPending {
		t.Fatal("a closed question counted as the owner's yes", a)
	}
}

func TestASettledRequestIsNoYesForLater(t *testing.T) {
	e := setup(t)
	a := e.req(t, runOf("run_1", ""), pay("5", "EUR", "S"))
	*e.policy = pays(alone(), 10, 10)
	e.Follow(t.Context())
	if got := e.req(t, runOf("run_2", "run_1"), pay("5", "EUR", "S")); got.Status != StatusAllowed || got.ID == a.ID || !got.Auto {
		t.Fatal(got)
	}
	if got := e.req(t, runOf("run_3", ""), pay("6", "EUR", "S")); got.Status != StatusPending {
		t.Fatal("the settled payment did not count towards the day", got)
	}
	if got := e.req(t, runOf("run_4", ""), pay("5", "EUR", "S")); got.Status != StatusAllowed {
		t.Fatal("it counted twice", got)
	}
}

type slowClose struct {
	Inbox
	then func()
}

func (s slowClose) Close(ctx context.Context, id, status string) error {
	err := s.Inbox.Close(ctx, id, status)
	s.then()
	return err
}

func TestASweepDoesNotTakeAChangedAnswerForTheOwners(t *testing.T) {
	e := setup(t)
	token := Caller{Key: "token:1", Label: "Claude"}
	a := e.req(t, token, del("a"))
	swept := make(chan struct{})
	e.d.Inbox = slowClose{e.d.Inbox, func() {
		go func() { e.Sweep(t.Context()); close(swept) }()
		select {
		case <-swept:
		case <-time.After(100 * time.Millisecond):
		}
	}}
	*e.policy = alone()
	e.Follow(t.Context())
	<-swept
	if ask, _ := e.status(t, a); ask != StatusAllowed {
		t.Fatal(ask)
	}
	*e.policy = *asksFirst()
	if got := e.req(t, token, del("a")); got.Status != StatusPending {
		t.Fatal("a closed question counted as the owner's yes", got)
	}
}

func TestAStopWhileARequestClosesIsNoYesOfTheOwner(t *testing.T) {
	for _, status := range []string{StatusAllowed, StatusDenied} {
		e := setup(t)
		token := Caller{Key: "token:1", Label: "Claude"}
		a := e.req(t, token, del("a"))
		if err := e.in.Close(t.Context(), a.Item, status); err != nil {
			t.Fatal(err)
		}
		e.Sweep(t.Context())
		if ask, _ := e.status(t, a); ask != status || len(*e.closed) != 1 {
			t.Fatal(ask, *e.closed)
		}
		if got := e.req(t, token, del("a")); got.Status != StatusPending {
			t.Fatalf("a request closed as %s by a changed answer counted as the owner's word: %+v", status, got)
		}
	}
}

func TestAStopRightAfterTheOwnersTapKeepsTheirYes(t *testing.T) {
	e := setup(t)
	token := Caller{Key: "token:1", Label: "Claude"}
	a := e.req(t, token, del("a"))
	e.in.OnResolved(Asker, inbox.CallbackFunc(func(context.Context, inbox.Resolution) error { return ErrStorage }))
	e.decide(t, a, inbox.AllowOnce)
	e.Sweep(t.Context())
	if got := e.req(t, token, del("a")); got.Status != StatusAllowed || got.ID != a.ID {
		t.Fatal(got)
	}
}
