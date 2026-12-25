package asks

import (
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/inbox"
)

func TestAnAnswerBeforeTheRequestIsStoredCounts(t *testing.T) {
	t.Parallel()
	e := setup(t)
	ctx := t.Context()
	r := Request{Kind: KindQuestion, Title: "Which size?", Options: []string{"M", "L"}}
	row := e.row(Caller{Key: "agent:builtin", Label: "Agent", Chat: "c_1"}, r, bind(r), *e.now)

	e.Service.policy.Lock()
	item, err := e.in.Ask(ctx, inbox.QuestionRequest{Asker: Asker, Ref: row.ID, Sender: row.Who, SenderKey: "agent:builtin", Title: r.Title, Options: r.Options, TTL: time.Hour, Chat: row.Chat})
	if err != nil {
		t.Fatal(err)
	}
	it, err := e.in.Get(ctx, item)
	if err != nil {
		t.Fatal(err)
	}
	answered := make(chan error, 1)
	go func() { answered <- e.in.Answer(ctx, item, it.Nonce, "M") }()
	select {
	case err := <-answered:
		t.Errorf("the answer did not wait for its request: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	row.Item = item
	err = e.d.Q.AskInsert(ctx, row)
	e.Service.policy.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if t.Failed() {
		return
	}
	if err := <-answered; err != nil {
		t.Fatal(err)
	}
	if a, err := e.Get(ctx, row.ID); err != nil || a.Status != StatusAnswered || a.Answer != "M" {
		t.Fatalf("%+v %v", a, err)
	}
}
