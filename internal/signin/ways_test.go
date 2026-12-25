package signin

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/vault"
)

func TestATypedSignInIsUsedOnceAndNotKept(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	tk := e.ask(t, agentA, "login", "password")
	done, err := e.Answer(ctx, tk.ID, tk.nonce, Answer{Values: map[string]string{"login": "kim@example.com", "password": marked}})
	if err != nil || done.Reference != "once:"+tk.ID {
		t.Fatalf("%+v %v", done, err)
	}
	if e.stash.Count(ctx) != 0 {
		t.Fatal("it was kept in Stash")
	}
	if where := e.leaks(t, marked); where != "" {
		t.Fatalf("the password is in %s", where)
	}
	if _, err := e.Fill(ctx, Caller{Key: "token:b", Reader: "mcp"}, done.Reference, "password", nil, nil); !errors.Is(err, ErrReference) {
		t.Fatalf("another caller typed it: %v", err)
	}
	e.phone.refuse = true
	if _, err := e.Fill(ctx, agentA, done.Reference, "password", nil, nil); !errors.Is(err, ErrRefused) {
		t.Fatal(err)
	}
	e.phone.refuse = false
	for _, f := range []string{"login", "password"} {
		if _, err := e.Fill(ctx, agentA, done.Reference, f, nil, nil); err != nil {
			t.Fatal(f, err)
		}
	}
	if len(e.phone.typed) != 2 || e.phone.typed[1] != marked {
		t.Fatal("not what the owner typed")
	}
	if _, err := e.Fill(ctx, agentA, done.Reference, "password", nil, nil); !errors.Is(err, ErrUsed) {
		t.Fatalf("typed twice: %v", err)
	}
	if again := e.ask(t, agentA, "login", "password"); again.Status != StatusPending {
		t.Fatalf("the next sign-in did not ask: %+v", again)
	}
}

func TestATypedSignInDoesNotWaitForever(t *testing.T) {
	e := newEnv(t)
	tk := e.ask(t, agentA, "password")
	done, err := e.Answer(t.Context(), tk.ID, tk.nonce, Answer{Values: map[string]string{"password": marked}})
	if err != nil {
		t.Fatal(err)
	}
	e.clock.add(OnceTTL)
	if _, err := e.Fill(t.Context(), agentA, done.Reference, "password", nil, nil); !errors.Is(err, ErrUsed) {
		t.Fatal(err)
	}
}

func TestTheOwnerSignsInOnThePhone(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	tk := e.ask(t, agentA, "login", "password")
	open, err := e.Answer(ctx, tk.ID, tk.nonce, Answer{OnPhone: true})
	if err != nil || open.Status != StatusPending || !open.ByOwner || open.ExpiresAt < e.clock.now().Add(OwnTTL).Unix() {
		t.Fatalf("%+v %v", open, err)
	}
	it, err := e.inbox.Get(ctx, tk.item)
	if err != nil || it.Status != inbox.StatusPending || it.ExpiresAt != open.ExpiresAt {
		t.Fatalf("%+v %v", it, err)
	}
	e.clock.add(OwnTTL - time.Minute)
	done, err := e.Answer(inbox.In(ctx, "app"), tk.ID, tk.nonce, Answer{SignedIn: true})
	if err != nil || done.Status != StatusAnswered || !done.ByOwner || done.Reference != "phone:"+tk.ID {
		t.Fatalf("%+v %v", done, err)
	}
	if it, _ = e.inbox.Get(ctx, tk.item); it.Status != inbox.StatusAnswered || it.AnsweredIn != "app" {
		t.Fatalf("%+v", it)
	}
	if _, err := e.Fill(ctx, agentA, done.Reference, "password", nil, nil); !errors.Is(err, ErrByOwner) || len(e.phone.typed) != 0 {
		t.Fatalf("%v %v", err, e.phone.typed)
	}
	if _, err := e.Answer(ctx, tk.ID, tk.nonce, Answer{OnPhone: true}); !errors.Is(err, ErrClosed) {
		t.Fatalf("opened again: %v", err)
	}
	if e.stash.Count(ctx) != 0 {
		t.Fatal("something was kept")
	}
}

func TestASignInIsDeclinedInTheInbox(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	tk := e.ask(t, agentA, "password")
	it, _ := e.inbox.Get(ctx, tk.item)
	if err := e.inbox.Decide(inbox.In(ctx, "bell"), it.ID, it.Nonce, inbox.Deny); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.Get(ctx, tk.ID); got.Status != StatusDenied {
		t.Fatal(got.Status)
	}
	if it, _ = e.inbox.Get(ctx, it.ID); it.Status != inbox.StatusDenied || it.AnsweredIn != "bell" {
		t.Fatalf("%+v", it)
	}
}

func TestTheOwnerTypesItAfterAll(t *testing.T) {
	for name, save := range map[string]bool{"once": false, "kept": true} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			ctx := t.Context()
			tk := e.ask(t, agentA, "password")
			if _, err := e.Answer(ctx, tk.ID, tk.nonce, Answer{OnPhone: true}); err != nil {
				t.Fatal(err)
			}
			done, err := e.Answer(ctx, tk.ID, tk.nonce, Answer{Values: map[string]string{"password": marked}, Save: save})
			if err != nil || done.ByOwner || (e.stash.Count(ctx) == 1) != save {
				t.Fatalf("%+v %v", done, err)
			}
			if _, err := e.Fill(ctx, agentA, done.Reference, "password", nil, nil); err != nil || len(e.phone.typed) != 1 {
				t.Fatal(err)
			}
		})
	}
}

func TestSigningInOnThePhoneLetsTheAgentUseNothingElse(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	tk := e.ask(t, agentA, "password")
	if _, err := e.Answer(ctx, tk.ID, tk.nonce, Answer{SignedIn: true}); err != nil {
		t.Fatal(err)
	}
	if e.agreed(ctx, tk, e.clock.now()) {
		t.Error("it counts as a yes to the saved sign-in")
	}
	if _, err := e.Approved(ctx, agentA, tk.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("it lets the agent wait for a call: %v", err)
	}
}

func TestAnUnusedTypedSignInLeavesTheMemory(t *testing.T) {
	e := newEnv(t)
	tk := e.ask(t, agentA, "password")
	if _, err := e.Answer(t.Context(), tk.ID, tk.nonce, Answer{Values: map[string]string{"password": marked}}); err != nil {
		t.Fatal(err)
	}
	e.clock.add(OnceTTL)
	e.Sweep(t.Context())
	if len(e.codes) != 0 {
		t.Fatal("it is still there")
	}
}

func TestWhatIsTypedOnceOpensNothingSaved(t *testing.T) {
	for name, sealed := range map[string]bool{"in the panel": false, "on a card": true} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			ctx := t.Context()
			e.policy.SignIn = agentpolicy.Ask
			if _, err := e.stash.Create(ctx, vault.StashInput{Kind: vault.KindLogin, Access: vault.AccessAll, Name: "Shop", Username: "kim", Value: new("the-saved-one"), Apps: []string{shop}}, vault.StashActor{Kind: "you"}); err != nil {
				t.Fatal(err)
			}
			tk := e.ask(t, agentA, "login", "password")
			a := Answer{Values: both}
			if sealed {
				a = Answer{Sealed: sealFor(t, tk, both)}
			}
			done, err := e.Answer(ctx, tk.ID, tk.nonce, a)
			if err != nil || done.Reference != "once:"+tk.ID || e.stash.Count(ctx) != 1 {
				t.Fatalf("%+v %v, %d saved", done, err, e.stash.Count(ctx))
			}
			if _, err := e.Fill(ctx, agentA, done.Reference, "password", nil, nil); err != nil || len(e.phone.typed) != 1 || e.phone.typed[0] != marked {
				t.Fatalf("%v %v", e.phone.typed, err)
			}
			if again := e.ask(t, agentA, "login", "password"); again.Status != StatusPending {
				t.Fatalf("the saved sign-in was used without asking: %+v", again)
			}
			code := e.ask(t, agentA, "code")
			if _, err := e.Answer(ctx, code.ID, code.nonce, Answer{Values: map[string]string{"code": "482913"}}); err != nil {
				t.Fatal(err)
			}
			if again := e.ask(t, agentA, "password"); again.Status != StatusPending {
				t.Fatalf("a typed code opened the saved sign-in: %+v", again)
			}
		})
	}
}

func TestACardKeepsWhatIsTypedOnlyWhenChosen(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	tk := e.ask(t, agentA, "login", "password")
	done, err := e.Answer(ctx, tk.ID, tk.nonce, Answer{Sealed: sealFor(t, tk, both), Save: true})
	if err != nil || !strings.HasPrefix(done.Reference, "stash:") || e.stash.Count(ctx) != 1 {
		t.Fatalf("%+v %v", done, err)
	}
}
