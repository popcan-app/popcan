package signin

import (
	"errors"
	"testing"
	"time"
)

func TestApprovedIsTheOwnersFreshAnswerToTheSameCaller(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	tk := e.ask(t, agentA, "login", "password")
	if _, err := e.Approved(ctx, agentA, tk.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("before the answer: %v", err)
	}
	nonce, _ := e.Private(ctx, tk)
	if _, err := e.Answer(ctx, tk.ID, nonce, Answer{Sealed: sealFor(t, tk, both), Save: true}); err != nil {
		t.Fatal(err)
	}
	if got, err := e.Approved(ctx, agentA, tk.ID); err != nil || got.ID != tk.ID {
		t.Fatalf("%+v %v", got, err)
	}
	for _, c := range []Caller{{Key: "token:b"}, {Key: agentA.Key, Chat: "chat_2"}} {
		if _, err := e.Approved(ctx, c, tk.ID); !errors.Is(err, ErrNotFound) {
			t.Errorf("%+v: %v", c, err)
		}
	}
	saved := e.ask(t, agentA, "login", "password")
	if saved.Status != StatusAnswered {
		t.Fatalf("%+v", saved)
	}
	if _, err := e.Approved(ctx, agentA, saved.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Stash answered, not the owner: %v", err)
	}
	e.clock.add(ApprovedTTL + time.Second)
	if _, err := e.Approved(ctx, agentA, tk.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("an old answer: %v", err)
	}
}

func TestACodeAloneIsNoApproval(t *testing.T) {
	e := newEnv(t)
	tk := e.ask(t, agentA, "code")
	nonce, _ := e.Private(t.Context(), tk)
	if _, err := e.Answer(t.Context(), tk.ID, nonce, Answer{Sealed: sealFor(t, tk, map[string]string{"code": "482913"})}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Approved(t.Context(), agentA, tk.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	denied := e.ask(t, agentA, "password")
	nonce, _ = e.Private(t.Context(), denied)
	if _, err := e.Answer(t.Context(), denied.ID, nonce, Answer{Deny: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Approved(t.Context(), agentA, denied.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}
