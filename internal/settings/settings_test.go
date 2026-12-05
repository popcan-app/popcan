package settings

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/store"
)

func TestSettings(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	s := New(st.Q, time.Now, Builtin)
	if s.Get(ctx, "appearance.theme") != "system" {
		t.Fatal("default")
	}
	var seen string
	s.Subscribe(func(k, v string) { seen = k + "=" + v })
	if err := s.Set(ctx, "appearance.theme", "dark"); err != nil || seen != "appearance.theme=dark" {
		t.Fatalf("set: %v %q", err, seen)
	}
	tests := []struct{ key, val string }{
		{"appearance.theme", "pink"}, {"link.news", "yes"}, {"backups.keep", "0"}, {"backups.keep", "x"},
	}
	for _, tt := range tests {
		if err := s.Set(ctx, tt.key, tt.val); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s=%s: %v", tt.key, tt.val, err)
		}
	}
	if err := s.Set(ctx, "nope", "1"); !errors.Is(err, ErrUnknown) {
		t.Fatal(err)
	}
	s2 := New(st.Q, time.Now, Builtin)
	if s2.Get(ctx, "appearance.theme") != "dark" {
		t.Fatal("not persisted")
	}
	_ = s2.Reset(ctx, "appearance.theme")
	if s2.Get(ctx, "appearance.theme") != "system" {
		t.Fatal("reset")
	}
}
