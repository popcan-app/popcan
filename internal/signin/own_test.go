package signin

import (
	"errors"
	"testing"

	"github.com/popcan-app/popcan/internal/declare"
	"github.com/popcan-app/popcan/internal/vault"
)

func TestALoginOfTheOwnerAloneIsNotOfferedToAnAgent(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	you := vault.StashActor{Kind: "you"}
	add := func(name string, a vault.Access) string {
		x, err := e.stash.Create(ctx, vault.StashInput{Kind: vault.KindLogin, Name: name, Username: name, Value: new(marked), Apps: []string{shop}, Access: a}, you)
		if err != nil {
			t.Fatal(err)
		}
		return x.ID
	}
	mine, shared := add("mine", vault.AccessMe), add("shared", vault.AccessAsk)
	sl := e.slot(t, declare.DeclaredSlot{Kind: declare.KindAccount, Key: "shop", Title: "Shop account", Fields: []string{"login", "password"}})
	if err := e.stash.LinkSlot(ctx, "shop", 0, ""); err != nil {
		t.Fatal(err)
	}
	for _, slot := range []*Slot{nil, sl} {
		tk, err := e.Request(ctx, Caller{Key: "skill:shop", Label: "Skill shop", Reader: "skills", Run: "run_1"}, Request{App: shop, Fields: []string{"login", "password"}, Reason: "To read", Slot: slot})
		if err != nil || tk.Status != StatusPending {
			t.Fatalf("%+v %v", tk, err)
		}
		if _, saved := e.Private(ctx, tk); len(saved) != 1 || saved[0].ID != shared {
			t.Errorf("slot %v offers %+v", slot != nil, saved)
		}
		if _, err := e.Answer(ctx, tk.ID, tk.nonce, Answer{Saved: mine}); !errors.Is(err, ErrInvalid) {
			t.Errorf("slot %v took it: %v", slot != nil, err)
		}
	}
}
