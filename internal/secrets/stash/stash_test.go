package stash_test

import (
	"context"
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
		r := e.Meta.Readers
		never := r.Skills == "never" && r.Agents == "never" && r.MCP == "never"
		if never != private {
			t.Fatalf("private=%v readers %+v", private, r)
		}
	}
}
