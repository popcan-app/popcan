package asks

import (
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/inbox"
)

func TestANoToADeleteHoldsForTheSameCall(t *testing.T) {
	t.Parallel()
	e := setup(t)
	del := func(what string) Request {
		return Request{Kind: KindConfirm, Action: "files_delete\n" + what, Title: "Delete " + what, Acts: []Act{Delete}, Once: true}
	}
	token := Caller{Key: "token:t1", Label: "Claude"}
	first := e.req(t, token, del("a.txt"))
	e.decide(t, first, inbox.Deny)
	inChat := token
	inChat.Chat = "chat_2"
	for _, c := range []Caller{token, inChat, {Key: token.Key, Run: "run_1"}} {
		if got := e.req(t, c, del("a.txt")); got.Status != StatusDenied || got.ID != first.ID {
			t.Fatalf("asked again after a no: %+v", got)
		}
	}
	if got := e.req(t, token, del("b.txt")); got.Status != StatusPending {
		t.Fatalf("another file: %+v", got)
	}
	if got := e.req(t, Caller{Key: "token:t2", Label: "Other"}, del("a.txt")); got.Status != StatusPending {
		t.Fatalf("another caller: %+v", got)
	}
	send := Request{Kind: KindConfirm, Action: "send", Title: "Send", Acts: []Act{Send}, Once: true}
	e.decide(t, e.req(t, token, send), inbox.Deny)
	if got := e.req(t, token, send); got.Status != StatusPending {
		t.Fatalf("a message: %+v", got)
	}
	*e.now = e.now.Add(NoHolds + time.Second)
	again := e.req(t, token, del("a.txt"))
	if again.Status != StatusPending {
		t.Fatalf("after a while: %+v", again)
	}
	e.decide(t, again, inbox.AllowOnce)
	if got := e.req(t, token, del("a.txt")); got.Status != StatusAllowed {
		t.Fatalf("a yes after an old no: %+v", got)
	}
}

func TestANoToDeletingTheDataOfAnAppHolds(t *testing.T) {
	t.Parallel()
	e := setup(t)
	token := Caller{Key: "token:t1", Label: "Claude"}
	clear := func(chat string) Ask {
		t.Helper()
		c := token
		c.Chat = chat
		a, err := e.Enter(t.Context(), c, "com.shop.example", "Shop", Delete)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	e.decide(t, clear("chat_1"), inbox.Deny)
	if got := clear("chat_2"); got.Status != StatusDenied {
		t.Fatalf("asked again after a no: %+v", got)
	}
}

func TestANewAnswerOfTheOwnerBeatsAnOlderNo(t *testing.T) {
	t.Parallel()
	e := setup(t)
	token := Caller{Key: "token:t1", Label: "Claude"}
	del := Request{Kind: KindConfirm, Action: "files_delete\na.txt", Title: "Delete a.txt", Acts: []Act{Delete}, Once: true}
	e.decide(t, e.req(t, token, del), inbox.Deny)
	e.policy.Delete = agentpolicy.Yes
	if got := e.req(t, token, del); got.Status != StatusAllowed {
		t.Fatalf("%+v", got)
	}
}
