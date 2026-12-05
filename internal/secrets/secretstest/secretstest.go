package secretstest

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/popcan-app/popcan/internal/secrets"
)

func Run(t *testing.T, factory func(t *testing.T) secrets.Store) {
	ctx := context.Background()
	t.Run("RoundTrip", func(t *testing.T) {
		s := factory(t)
		id, err := s.Put(ctx, "", secrets.Secret{Kind: secrets.KindPassword, Name: "Mail personal", Username: "alex", Value: "hunter2"})
		if err != nil || id == "" {
			t.Fatalf("put: %q %v", id, err)
		}
		if v, err := s.Value(ctx, id, "Mail"); err != nil || v != "hunter2" {
			t.Fatalf("value: %v", err)
		}
		same, err := s.Put(ctx, id, secrets.Secret{Kind: secrets.KindPassword, Name: "Mail personal", Value: "n3w"})
		if err != nil || same != id {
			t.Fatalf("replace: %q %v", same, err)
		}
		if v, _ := s.Value(ctx, id, "Mail"); v != "n3w" {
			t.Fatal("value not replaced")
		}
		if _, err := s.Put(ctx, id, secrets.Secret{Kind: secrets.KindPassword, Name: "Renamed"}); err != nil {
			t.Fatal(err)
		}
		if v, _ := s.Value(ctx, id, "Mail"); v != "n3w" {
			t.Fatal("empty value changed the secret")
		}
		if err := s.Delete(ctx, id); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Value(ctx, id, "Mail"); !errors.Is(err, secrets.ErrNotFound) {
			t.Fatalf("after delete: %v", err)
		}
		if err := s.Delete(ctx, id); err != nil {
			t.Fatalf("second delete: %v", err)
		}
	})
	t.Run("Invalid", func(t *testing.T) {
		s := factory(t)
		if _, err := s.Put(ctx, "", secrets.Secret{Kind: secrets.KindKey, Name: "x"}); !errors.Is(err, secrets.ErrInvalid) {
			t.Fatalf("empty value: %v", err)
		}
		if _, err := s.Put(ctx, "", secrets.Secret{Kind: secrets.KindKey, Value: "v"}); !errors.Is(err, secrets.ErrInvalid) {
			t.Fatalf("empty name: %v", err)
		}
		if _, err := s.Put(ctx, "missing", secrets.Secret{Kind: secrets.KindKey, Name: "x", Value: "v"}); !errors.Is(err, secrets.ErrNotFound) {
			t.Fatalf("missing id: %v", err)
		}
		if _, err := s.Put(ctx, "", secrets.Secret{Kind: secrets.KindKey, Name: "x", Value: "v", By: secrets.Actor{Kind: "admin"}}); !errors.Is(err, secrets.ErrInvalid) {
			t.Fatalf("unknown actor: %v", err)
		}
		if _, err := s.Put(ctx, "", secrets.Secret{Kind: secrets.KindKey, Name: "x", Value: "v", By: secrets.Actor{Kind: "mcp", Name: "tok_1"}}); err != nil {
			t.Fatalf("named actor: %v", err)
		}
	})
	t.Run("ErrorsCarryNoValue", func(t *testing.T) {
		s := factory(t)
		_, err := s.Put(ctx, "missing", secrets.Secret{Kind: secrets.KindKey, Name: "x", Value: "s3cr3t-value"})
		if err == nil || strings.Contains(err.Error(), "s3cr3t-value") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("Concurrent", func(t *testing.T) {
		s := factory(t)
		var wg sync.WaitGroup
		for range 8 {
			wg.Go(func() {
				id, err := s.Put(ctx, "", secrets.Secret{Kind: secrets.KindKey, Name: "k", Value: "v"})
				if err == nil {
					_, _ = s.Value(ctx, id, "t")
				}
			})
		}
		wg.Wait()
	})
}
