package signin

import (
	"testing"

	"github.com/popcan-app/popcan/internal/vault"
)

func TestTheAddressOfTheSavedLoginIsNamed(t *testing.T) {
	for username, want := range map[string]string{"kim": "kim@mail.example", "@kim": "kim@mail.example", "kim@shop.example": ""} {
		e := newEnv(t)
		ctx := t.Context()
		if _, err := e.stash.Create(ctx, vault.StashInput{Kind: vault.KindLogin, Name: "Mine", Username: username, Email: "kim@mail.example", Value: new(marked), Apps: []string{shop}, Access: vault.AccessAll}, vault.StashActor{Kind: "you"}); err != nil {
			t.Fatal(err)
		}
		tk := e.ask(t, agentA, "login", "password")
		for _, f := range []string{"login", "password"} {
			if _, err := e.Fill(ctx, agentA, tk.Reference, f, nil, nil); err != nil {
				t.Fatal(err)
			}
			if got := e.phone.address; got != want {
				t.Errorf("%s of %s: address %q, want %q", f, username, got, want)
			}
		}
	}
}
