package vault

import (
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/declare"
)

func TestARemovedProfileLeavesTheLogins(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, _, _ := newSvc(t)
	make := func(name string, apps ...string) StashEntry {
		e, err := s.Create(ctx, StashInput{Kind: KindLogin, Name: name, Username: name, Value: new("x1"), Access: AccessAll, Apps: apps}, you)
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	alone, both, other := make("alone", "com.example.shop@10"), make("both", "com.example.shop", "com.example.shop@10"), make("other", "com.example.shop@110")
	binned, keyed := make("binned", "com.example.shop@10"), make("keyed", "com.example.keys@10")
	sited, err := s.Create(ctx, StashInput{Kind: KindLogin, Name: "sited", Username: "sited", Value: new("x1"), Access: AccessAll, Apps: []string{"com.example.site@10"}, Sites: []string{"site.example"}}, you)
	if err != nil {
		t.Fatal(err)
	}
	req := createReq("keys.example", algES256)
	req.AndroidUser = 10
	if _, err := s.CreatePasskey(ctx, req, keyed.ID, you); err != nil {
		t.Fatal(err)
	}
	if err := s.AutofillBindCert(ctx, alone.ID, "com.example.shop@10", "C1"); err != nil {
		t.Fatal(err)
	}
	d := declare.DeclaredSlot{Kind: declare.KindAccount, Key: "shop", Title: "Shop", Fields: []string{"login"}, Apps: []string{"com.example.shop"}}
	for _, profile := range []int{0, 10} {
		if _, err := s.EnsureSlot(ctx, d, profile, "shop"); err != nil {
			t.Fatal(err)
		}
		if err := s.LinkSlot(ctx, "shop", profile, alone.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Delete(ctx, binned.ID, you); err != nil {
		t.Fatal(err)
	}
	synced := 0
	s.OnPasskeyChange(func() { synced++ })
	if err := s.ForgetProfile(ctx, 0); err != nil || synced != 0 {
		t.Fatal(err)
	}
	if err := s.ForgetProfile(ctx, 10); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{alone.ID: `[]`, both.ID: `["com.example.shop"]`, other.ID: `["com.example.shop@110"]`, binned.ID: `[]`, keyed.ID: `["com.example.keys@0"]`, sited.ID: `["com.example.site@0"]`} {
		if r, err := s.any(ctx, s.st.Q, id); err != nil || r.Apps != want {
			t.Errorf("%s: %s %v, want %s", r.Name, r.Apps, err, want)
		}
	}
	if e, err := s.Get(ctx, alone.ID); err != nil || e.Version == alone.Version {
		t.Errorf("an older edit would bring the profile back: version %d %v", e.Version, err)
	}
	if b, err := s.Bound(ctx, "com.example.shop@10", ""); err != nil || len(b) != 0 {
		t.Errorf("the new profile gets %+v %v", b, err)
	}
	if keys, err := s.Passkeys(ctx); err != nil || len(keys) != 1 || !slices.Equal(keys[0].Users, []int{0}) || synced != 1 {
		t.Errorf("%+v %v, synced %d", keys, err, synced)
	}
	if slots, err := s.Slots(ctx); err != nil || len(slots) != 1 || slots[0].Profile != 0 || slots[0].Entry != nil {
		t.Errorf("slots %+v %v", slots, err)
	}
	if n, err := s.st.Q.StashAppCerts(ctx, []string{alone.ID}); err != nil || len(n) != 0 {
		t.Errorf("certificates %+v %v", n, err)
	}
}
