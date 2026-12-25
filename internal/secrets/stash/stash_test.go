package stash_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/secrets/secretstest"
	"github.com/popcan-app/popcan/internal/secrets/stash"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/vault"
)

func TestConformance(t *testing.T) {
	secretstest.Run(t, func(t *testing.T) secrets.Store {
		st, err := store.Open(context.Background(), ":memory:")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = st.Close() })
		kr := vault.NewKeyring(filepath.Join(t.TempDir(), "stash.key"))
		return stash.New(vault.New(st, kr, time.Now, func(string) string { return "" }))
	})
}

func TestAFeatureSyncingAllDayLeavesOneRead(t *testing.T) {
	st, err := store.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	v := vault.New(st, vault.NewKeyring(filepath.Join(t.TempDir(), "stash.key")), time.Now, func(string) string { return "" })
	s := stash.New(v)
	id, err := s.Put(t.Context(), "", secrets.Secret{Name: "n", Value: "v"})
	if err != nil {
		t.Fatal(err)
	}
	for range 120 {
		if got, err := s.Value(t.Context(), id, "Mail"); err != nil || got != "v" {
			t.Fatal("wrong value", err)
		}
	}
	e, err := v.Get(t.Context(), id)
	if err != nil || e.Changes != 2 || e.History[1].Change != "create" {
		t.Fatalf("%d changes in the history: %v", e.Changes, err)
	}
}

func TestEveryShownValueIsNoted(t *testing.T) {
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	v := vault.New(st, vault.NewKeyring(filepath.Join(t.TempDir(), "stash.key")), time.Now, func(string) string { return "" })
	s := stash.NewShown(v)
	id, err := s.Put(t.Context(), "", secrets.Secret{Name: "n", Value: "v"})
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if got, err := s.Value(t.Context(), id, "wallet"); err != nil || got != "v" {
			t.Fatal("wrong value", err)
		}
	}
	if e, err := v.Get(t.Context(), id); err != nil || e.Changes != 4 {
		t.Fatalf("%d changes in the history: %v", e.Changes, err)
	}
}

func TestPrivateEntryHasNoReaders(t *testing.T) {
	st, err := store.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	v := vault.New(st, vault.NewKeyring(filepath.Join(t.TempDir(), "stash.key")), time.Now, func(string) string { return "" })
	s := stash.New(v)
	for _, private := range []bool{false, true} {
		id, err := s.Put(t.Context(), "", secrets.Secret{Name: "n", Value: "v", Private: private})
		if err != nil {
			t.Fatal(err)
		}
		e, err := v.Get(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		if e.Access != vault.AccessMe {
			t.Fatalf("private=%v access %s", private, e.Access)
		}
		if l, err := v.List(t.Context(), "", "", "", "", "", 0); err != nil || len(l.Items) != 0 || l.Total != 0 || v.Count(t.Context()) != 0 {
			t.Fatalf("Popcan's own entry is in the list: %+v %v", l, err)
		}
	}
}

func TestActorAndInPlaceUpdate(t *testing.T) {
	st, err := store.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	v := vault.New(st, vault.NewKeyring(filepath.Join(t.TempDir(), "stash.key")), time.Now, func(string) string { return "" })
	s := stash.New(v)
	ctx := t.Context()
	id, err := s.Put(ctx, "", secrets.Secret{Name: "n", Value: "v1", Private: true, By: secrets.Actor{Kind: "mcp", Name: "tok_1"}})
	if err != nil {
		t.Fatal(err)
	}
	e, _ := v.Get(ctx, id)
	if e.By.Kind != "mcp" || e.By.Name != "tok_1" || len(e.History) == 0 || e.History[0].StashActor.Kind != "mcp" {
		t.Fatalf("create recorded %+v %+v", e.By, e.History)
	}
	if _, err := s.Put(ctx, id, secrets.Secret{Name: "n", Value: "v2", By: secrets.Actor{Kind: "skill", Name: "parkly"}}); err != nil {
		t.Fatal(err)
	}
	e, _ = v.Get(ctx, id)
	if e.By.Kind != "skill" || e.Access != vault.AccessMe {
		t.Fatalf("update in place %+v %+v", e.By, e.Access)
	}
	if got, _ := s.Value(ctx, id, "wallet"); got != "v2" {
		t.Fatal("not overwritten")
	}
	if _, err := s.Put(ctx, id, secrets.Secret{Name: "n"}); err != nil {
		t.Fatal(err)
	}
	if e, _ = v.Get(ctx, id); e.By.Kind != "you" {
		t.Fatalf("no actor is the owner, got %+v", e.By)
	}
	for _, bad := range []string{"admin", "You", "x"} {
		if _, err := s.Put(ctx, "", secrets.Secret{Name: "n", Value: "v", By: secrets.Actor{Kind: bad}}); !errors.Is(err, secrets.ErrInvalid) {
			t.Errorf("actor %q: %v", bad, err)
		}
	}
}

func TestAValueIsNeverTakenForAReference(t *testing.T) {
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	s := stash.New(vault.New(st, vault.NewKeyring(filepath.Join(t.TempDir(), "stash.key")), time.Now, func(string) string { return "from the environment" }))
	for _, by := range []secrets.Actor{{}, {Kind: "mcp", Name: "tok_1"}} {
		for _, v := range []string{"env:HOME", "file:/etc/hostname"} {
			id, err := s.Put(t.Context(), "", secrets.Secret{Name: "n", Value: v, By: by})
			if err != nil {
				t.Fatal(err)
			}
			if got, err := s.Value(t.Context(), id, "mail"); err != nil || got != v {
				t.Errorf("%q became %q: %v", v, got, err)
			}
			if _, err := s.Put(t.Context(), id, secrets.Secret{Name: "n", Value: v + "x", By: by}); err != nil {
				t.Fatal(err)
			}
			if got, err := s.Value(t.Context(), id, "mail"); err != nil || got != v+"x" {
				t.Errorf("%q became %q: %v", v, got, err)
			}
		}
	}
}
