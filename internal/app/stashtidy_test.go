package app

import (
	"context"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/vault"
)

func TestLoginsAreJoinedAfterABackup(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	ctx := t.Context()
	st, you := e.a.Surfaces.Stash, vault.StashActor{Kind: "you"}
	pw, seed := "pw-secret", "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"
	base, err := st.Create(ctx, vault.StashInput{Kind: vault.KindLogin, Name: "Shop", Username: "ada", Value: &pw, Sites: []string{"shop.example"}}, you)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Create(ctx, vault.StashInput{Kind: vault.KindLogin, Name: "Shop code", Username: "ada", Seed: &seed, Sites: []string{"shop.example"}}, you); err != nil {
		t.Fatal(err)
	}
	run, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); e.a.tidyStash(run) }()
	defer func() { stop(); <-done }()
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		got, err := st.Get(ctx, base.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Code && len(got.Parts) == 1 {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("not joined: %+v\n%s", got, e.log)
		}
	}
	l, err := e.a.Surfaces.Own.List(ctx, "", 10)
	if err != nil || len(l.Items) != 1 || l.Items[0].Status != "done" {
		t.Fatalf("%+v %v", l, err)
	}
}
