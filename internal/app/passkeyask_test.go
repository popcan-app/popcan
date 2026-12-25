package app

import (
	"context"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/inbox"
)

func TestAWithdrawnRequestLeavesTheInbox(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	a, err := e.a.Surfaces.Asks.Request(t.Context(), asks.Caller{Key: "passkeys", Label: "Passkeys", OnlyOwner: true, Own: true}, asks.Request{Kind: asks.KindConfirm, Action: "x", Title: "Sign in", TTL: time.Minute, Once: true})
	if err != nil || a.Status != asks.StatusPending {
		t.Fatal(a.Status, err)
	}
	e.a.Surfaces.Asks.Withdraw(context.Background(), a.ID)
	it, err := e.a.Surfaces.Inbox.Get(t.Context(), a.Item)
	if err != nil || it.Status != inbox.StatusExpired {
		t.Fatal(it.Status, err)
	}
	if a, _ = e.a.Surfaces.Asks.Get(t.Context(), a.ID); a.Status != asks.StatusExpired {
		t.Fatal(a.Status)
	}
}
