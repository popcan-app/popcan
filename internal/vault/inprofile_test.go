package vault

import (
	"errors"
	"testing"

	"github.com/popcan-app/popcan/internal/declare"
)

func TestASlotOfAProfileTakesNoLoginOfAnother(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, _, _ := newSvc(t)
	const code = "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"
	main, err := s.Create(ctx, StashInput{Kind: KindLogin, Name: "Shop", Username: "kim", Value: new("x1"), Seed: new(code), Access: AccessAll, Apps: []string{"com.example.shop@0"}, Sites: []string{"shop.example"}}, you)
	if err != nil {
		t.Fatal(err)
	}
	d := declare.DeclaredSlot{Kind: declare.KindAccount, Key: "shop", Title: "Shop", Fields: []string{"login", "password"}, Apps: []string{"com.example.shop"}, Sites: []string{"shop.example"}}
	for profile, want := range map[int]bool{0: true, 10: false} {
		if _, err := s.EnsureSlot(ctx, d, profile, "shop"); err != nil {
			t.Fatal(err)
		}
		if _, ok, err := s.SlotEntry(ctx, "shop", profile); err != nil || ok != want {
			t.Errorf("profile %d: filled %v %v", profile, ok, err)
		}
		if o, err := s.OTPBySlug(ctx, main.Slug, profile, StashActor{Kind: "skill"}); (o.Code != "") != want || !want && !errors.Is(err, ErrClosed) {
			t.Errorf("profile %d: %v", profile, err)
		}
	}
	if err := s.LinkSlot(ctx, "shop", 10, main.ID); !errors.Is(err, ErrInvalid) {
		t.Errorf("linked: %v", err)
	}
}
