package link

import (
	"bytes"
	"errors"
	"testing"

	"github.com/popcan-app/contracts/contractstest"
	"github.com/popcan-app/contracts/tickets"

	"github.com/popcan-app/popcan/internal/secrets/memory"
)

func TestTheTicketKeyFollowsTheID(t *testing.T) {
	ctx, st := t.Context(), openStore(t)
	k := NewKeeper(st.Q, memory.New(), nil, contractstest.Epoch)
	if _, _, err := k.TicketKey(ctx); !errors.Is(err, ErrNoIdentity) {
		t.Fatalf("a key without an ID: %v", err)
	}
	var last []byte
	for n := 1; n < 3; n++ {
		phrase, want := fixturePhrase(t, n)
		if _, err := k.Restore(ctx, phrase, true); err != nil {
			t.Fatal(err)
		}
		popID, key, err := k.TicketKey(ctx)
		if err != nil || popID != want {
			t.Fatalf("%s %v", popID, err)
		}
		same, err := tickets.ServerKey(phrase)
		if err != nil {
			t.Fatal(err)
		}
		public := key.PublicKey().Bytes()
		if !bytes.Equal(public, same.PublicKey().Bytes()) || bytes.Equal(public, last) {
			t.Fatal("not the key of these words")
		}
		last = public
	}
	if err := k.Forget(ctx); err != nil {
		t.Fatal(err)
	}
	if _, _, err := k.TicketKey(ctx); !errors.Is(err, ErrNoIdentity) {
		t.Fatalf("the key outlived the ID: %v", err)
	}
}

func TestNothingIsSignedForAnotherID(t *testing.T) {
	r := setup(t, true)
	x := r.svc.Tickets()
	if _, err := x.Send(t.Context(), "pop1other", tickets.Letter{}); !errors.Is(err, ErrNoIdentity) {
		t.Fatal(err)
	}
	if _, _, _, err := x.Box(t.Context(), "pop1other"); !errors.Is(err, ErrNoIdentity) {
		t.Fatal(err)
	}
}
