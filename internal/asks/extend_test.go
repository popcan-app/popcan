package asks

import (
	"errors"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/inbox"
)

func TestTheOwnerMayTakeMoreTime(t *testing.T) {
	e := setup(t)
	ctx := t.Context()
	e.in.OnResolved(Asker, e.Service)
	a := e.req(t, Caller{Key: "agent:chat", Label: "Agent", Chat: "cht_1"}, pay("10", "EUR", "Shop"))
	until, err := e.in.Extend(ctx, a.Item)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := e.Get(ctx, a.ID); got.ExpiresAt != until || until <= a.ExpiresAt {
		t.Fatalf("ask waits until %d, inbox until %d", got.ExpiresAt, until)
	}
	*e.now = e.now.Add(TTL + time.Minute)
	e.Sweep(ctx)
	if got, _ := e.Get(ctx, a.ID); got.Status != StatusPending {
		t.Fatalf("swept although the owner took more time: %s", got.Status)
	}
	e.decide(t, a, inbox.AllowOnce)
	if got, _ := e.Get(ctx, a.ID); got.Status != StatusAllowed {
		t.Fatal(got.Status)
	}
	if err := e.Extend(ctx, a.ID, e.now.Add(time.Hour)); !errors.Is(err, ErrClosed) {
		t.Fatalf("an answered request was extended: %v", err)
	}
	if err := e.Extend(ctx, "ask_missing", e.now.Add(time.Hour)); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}
