package vault

import (
	"errors"
	"testing"
)

func TestASaveOverAnEarlierVersionIsRefused(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, _, _ := newSvc(t)
	v := "first"
	e, err := s.Create(ctx, StashInput{Kind: KindPassword, Name: "Example", Value: &v}, you)
	if err != nil || e.Version != 1 {
		t.Fatalf("version %d err=%v", e.Version, err)
	}
	if _, err := s.Reveal(ctx, e.ID, you); err != nil {
		t.Fatal(err)
	}
	one, err := s.Update(ctx, e.ID, StashInput{Name: "Example", Note: "one", Version: e.Version}, you)
	if err != nil || one.Version != 2 {
		t.Fatalf("version %d err=%v; reading an entry is no change", one.Version, err)
	}
	if _, err := s.Update(ctx, e.ID, StashInput{Name: "Example", Sites: []string{"example.com"}, Version: e.Version}, you); !errors.Is(err, ErrStale) {
		t.Fatalf("a save over an earlier version: %v", err)
	}
	if got, err := s.Get(ctx, e.ID); err != nil || got.Note != "one" || got.Version != 2 {
		t.Fatalf("note %q version %d err=%v", got.Note, got.Version, err)
	}
}
