package signin

import (
	"errors"
	"testing"

	"github.com/popcan-app/popcan/internal/declare"
	"github.com/popcan-app/popcan/internal/vault"
)

func TestALoginOfTheMainProfileStaysThere(t *testing.T) {
	for name, other := range map[string]string{"the same app": shop + "@0", "another app": "com.example.accounts@0"} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			ctx := t.Context()
			fields := []string{"login", "password"}
			sl := e.slot(t, declare.DeclaredSlot{Kind: declare.KindAccount, Key: "shop", Title: "Shop account", Fields: fields})
			in, err := e.stash.Create(ctx, vault.StashInput{Kind: vault.KindLogin, Name: "Mine", Username: "kim", Value: new(marked), Apps: []string{other}, Access: vault.AccessAll}, vault.StashActor{Kind: "you"})
			if err != nil {
				t.Fatal(err)
			}
			if err := e.stash.LinkSlot(ctx, "shop", 0, in.ID); err != nil {
				t.Fatal(err)
			}
			skill := Caller{Key: "skill:shop", Reader: "skills", Run: "run_1"}
			ask := func(app string) Ticket {
				tk, err := e.Request(ctx, skill, Request{App: app, Fields: fields, Reason: "To read", Slot: sl})
				if err != nil {
					t.Fatal(err)
				}
				return tk
			}
			if tk := ask(shop); tk.Status != StatusAnswered || tk.sources["password"].Entry != in.ID {
				t.Fatalf("the main profile: %+v", tk)
			}
			tk := ask(shop + "@10")
			if tk.Status != StatusPending {
				t.Fatalf("the login came to another profile: %+v", tk)
			}
			if _, saved := e.Private(ctx, tk); len(saved) != 0 {
				t.Fatalf("offered %+v", saved)
			}
			if _, err := e.Answer(ctx, tk.ID, tk.nonce, Answer{Saved: in.ID}); !errors.Is(err, ErrInvalid) {
				t.Fatalf("picked: %v", err)
			}
			if _, err := e.Answer(ctx, tk.ID, tk.nonce, Answer{Values: both, Save: true}); err != nil {
				t.Fatal(err)
			}
			if b, ok, err := e.stash.SlotEntry(ctx, "shop", 0); err != nil || !ok || b.ID != in.ID {
				t.Fatalf("the slot lost its login: %+v %v", b, err)
			}
			if again := ask(shop + "@10"); again.Status != StatusAnswered || again.sources["password"].Entry == in.ID {
				t.Fatalf("the login of the copy is not found: %+v", again)
			}
		})
	}
}

func TestALoginMovedToAnotherProfileIsNotTyped(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	you := vault.StashActor{Kind: "you"}
	in := vault.StashInput{Kind: vault.KindLogin, Name: "Mine", Username: "kim", Value: new(marked), Apps: []string{shop + "@10"}, Access: vault.AccessAll}
	made, err := e.stash.Create(ctx, in, you)
	if err != nil {
		t.Fatal(err)
	}
	tk, err := e.Request(ctx, agentA, Request{App: shop + "@10", Fields: []string{"password"}, Reason: "To read"})
	if err != nil || tk.Status != StatusAnswered {
		t.Fatalf("%+v %v", tk, err)
	}
	in.Apps = []string{shop + "@0"}
	if _, err := e.stash.Update(ctx, made.ID, in, you); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Fill(ctx, agentA, tk.Reference, "password", nil, nil); !errors.Is(err, ErrReference) || len(e.phone.typed) != 0 {
		t.Fatalf("typed %d values: %v", len(e.phone.typed), err)
	}
}

func TestWhatWasGivenForARemovedProfileEnds(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	if _, err := e.stash.Create(ctx, vault.StashInput{Kind: vault.KindLogin, Name: "Mine", Username: "kim", Value: new(marked), Apps: []string{shop, shop + "@10"}, Access: vault.AccessAll}, vault.StashActor{Kind: "you"}); err != nil {
		t.Fatal(err)
	}
	given := map[string]Ticket{}
	for _, app := range []string{shop, shop + "@10"} {
		tk, err := e.Request(ctx, agentA, Request{App: app, Fields: []string{"password"}, Reason: "To read"})
		if err != nil || tk.Status != StatusAnswered {
			t.Fatalf("%+v %v", tk, err)
		}
		given[app] = tk
	}
	if err := e.ForgetProfile(ctx, 10); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Own(ctx, agentA, given[shop+"@10"].ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("the copy: %v", err)
	}
	if _, err := e.Own(ctx, agentA, given[shop].ID); err != nil {
		t.Errorf("the main app: %v", err)
	}
}
