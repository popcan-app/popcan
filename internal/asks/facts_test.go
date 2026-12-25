package asks

import (
	"errors"
	"testing"

	"github.com/popcan-app/popcan/internal/inbox"
)

func TestARequestTellsWhatItWouldDo(t *testing.T) {
	e := setup(t)
	item := func(a Ask) inbox.InboxItem {
		it, err := e.in.Get(t.Context(), a.Item)
		if err != nil {
			t.Fatal(err)
		}
		return it
	}
	del := e.req(t, runOf("run_1", ""), Request{Kind: KindConfirm, Action: "x", Title: "Delete it", Acts: []Act{Send, Delete}, Effect: "It is gone for good."})
	if it := item(del); it.Warning != inbox.WarnDeletes || it.Effect != "It is gone for good." || it.Asker != (inbox.InboxAsker{Kind: "skill", ID: "shop"}) {
		t.Fatalf("%+v", it)
	}
	p := item(e.req(t, runOf("run_2", ""), pay("12.50", "EUR", "Shop")))
	if p.Warning != inbox.WarnPays || p.To != "Shop" || p.Payment == nil || p.Payment.Limit != "" || p.Payment.Unknown {
		t.Fatalf("%+v %+v", p, p.Payment)
	}
	*e.policy = pays(alone(), 10, 50)
	if a := e.req(t, runOf("run_3", ""), pay("8", "EUR", "Shop")); a.Status != StatusAllowed {
		t.Fatal(a)
	}
	over := item(e.req(t, runOf("run_4", ""), pay("12.50", "EUR", "Shop"))).Payment
	if over.Limit != "10" || over.DayLimit != "50" || over.LimitCurrency != "EUR" || over.Spent != "8" && over.Spent != "8.00" {
		t.Fatalf("%+v", over)
	}
	if u := item(e.req(t, runOf("run_5", ""), pay("", "", "Shop"))).Payment; !u.Unknown {
		t.Fatalf("%+v", u)
	}
}

func TestAQuestionIsDeclinedOnItsCard(t *testing.T) {
	e := setup(t)
	c := Caller{Key: "token:1", Label: "Claude"}
	a := e.req(t, c, Request{Kind: KindQuestion, Title: "Which size?", Options: []string{"S", "L"}})
	code := e.Code(t.Context(), c.Key, a.ID)
	got, err := e.Answer(t.Context(), c.Key, a.ID, code, Reply{Deny: true})
	if err != nil || got.Status != StatusDenied {
		t.Fatalf("%+v %v", got, err)
	}
	if it, _ := e.in.Get(t.Context(), a.Item); it.Status != inbox.StatusDenied || it.AnsweredIn != inbox.InClient {
		t.Fatalf("%+v", it)
	}
}

func TestAnAnswerToAClosedRequestSaysSo(t *testing.T) {
	e := setup(t)
	a := e.req(t, Caller{Key: "token:1", Label: "Claude"}, Request{Kind: KindConfirm, Action: "x", Title: "Send it", Acts: []Act{Send}})
	if err := e.settle(t.Context(), a.ID, StatusExpired, ""); err != nil {
		t.Fatal(err)
	}
	it, _ := e.in.Get(t.Context(), a.Item)
	if err := e.in.Decide(t.Context(), a.Item, it.Nonce, inbox.AllowOnce); !errors.Is(err, inbox.ErrNoEffect) {
		t.Fatal(err)
	}
}
