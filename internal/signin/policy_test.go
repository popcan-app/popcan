package signin

import (
	"context"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/vault"
)

func TestTheAnswerAboutSigningIn(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	saved, err := e.stash.Create(ctx, vault.StashInput{Kind: vault.KindLogin, Access: vault.AccessAll, Name: "Shop", Username: "kim", Value: new(marked), Apps: []string{shop}}, vault.StashActor{Kind: "you"})
	if err != nil {
		t.Fatal(err)
	}
	c := Caller{Key: "agent:builtin", Reader: "agents", Chat: "chat_1", Code: func(context.Context, string, string) string { return "482913" }}

	e.policy.SignIn = agentpolicy.Ask
	tk := e.ask(t, c, "login", "password")
	if tk.Status != StatusPending {
		t.Fatalf("what is saved was used without asking: %+v", tk)
	}
	if code := e.ask(t, c, "code"); code.Status != StatusPending {
		t.Fatalf("a code before any answer: %+v", code)
	}
	if tk, err = e.Answer(ctx, tk.ID, tk.nonce, Answer{Saved: saved.ID}); err != nil || tk.Reference == "" {
		t.Fatalf("%+v %v", tk, err)
	}
	if code := e.ask(t, c, "code"); code.Status != StatusAnswered {
		t.Fatalf("the code of the same sign-in asked again: %+v", code)
	}
	other := c
	other.Chat = "chat_2"
	if code := e.ask(t, other, "code"); code.Status != StatusPending {
		t.Fatalf("the answer covered another chat: %+v", code)
	}

	e.policy.SignIn = agentpolicy.Never
	if _, err := e.Request(ctx, c, Request{App: shop, Fields: []string{"password"}, Reason: "r"}); err == nil {
		t.Fatal("never still asks")
	}
	if _, err := e.Fill(ctx, c, tk.Reference, "password", nil, nil); err == nil || len(e.phone.typed) != 0 {
		t.Fatal("never still types what was agreed to before", err)
	}

	e.policy.SignIn = agentpolicy.Ask
	e.clock.add(ApprovedTTL + time.Second)
	if code := e.ask(t, c, "code"); code.Status != StatusPending {
		t.Fatalf("the answer does not run out: %+v", code)
	}
}
