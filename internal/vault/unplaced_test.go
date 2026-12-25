package vault

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/declare"
)

const (
	shopApp  = "com.example.shop"
	shopSeed = "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"
)

func shopLogin(apps ...string) StashInput {
	return StashInput{Kind: KindLogin, Name: "Shop", Slug: "shop", Username: "kim", Value: new("x1"), Seed: new(shopSeed), Access: AccessAll, Apps: apps, Sites: []string{"shop.example"}}
}

// usedIn are the ways a login is used in a profile. Every one of them has to give the same answer.
func usedIn(t *testing.T, s *Service, id string, profile int) []string {
	t.Helper()
	ctx, skill := t.Context(), StashActor{Kind: "skill", Name: "shop"}
	out := []string{}
	add := func(way string, used bool) {
		if used {
			out = append(out, way)
		}
	}
	e, err := s.Get(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	app := shopApp
	if profile == 10 {
		app += "@10"
	}
	o, _ := s.OTPBySlug(ctx, e.Slug, profile, skill)
	add("code", o.Code != "")
	f, _ := s.AutofillReveal(ctx, id, AutofillWant{Password: true, Code: true}, Place{App: app}, []StashActor{skill})
	add("autofill", f.Password != "" || f.OTP != "")
	_, err = s.SignPasskey(ctx, "", "shop.example", profile, make([]byte, 32), you)
	add("passkey", err == nil)
	keys, err := s.Passkeys(ctx)
	if err != nil {
		t.Fatal(err)
	}
	add("offered", len(keys) == 1 && (len(keys[0].Users) == 0 || slices.Contains(keys[0].Users, profile)))
	b, err := s.BoundEntry(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	add("sign-in", b.For(app))
	recs, err := s.AutofillRecords(ctx)
	if err != nil || len(recs) != 1 {
		t.Fatal(recs, err)
	}
	add("suggestion", recs[0].For("com.example.browser", profile))
	places, err := s.PasskeyPlaces(ctx, "shop.example", "kim", profile)
	if err != nil {
		t.Fatal(err)
	}
	add("place", len(places) == 1)
	return out
}

func TestALoginThatLostItsPlaceIsUsedNowhere(t *testing.T) {
	t.Parallel()
	all := []string{"code", "autofill", "passkey", "offered", "sign-in", "suggestion", "place"}
	for name, lose := range map[string]func(s *Service, id string) error{
		"profile removed": func(s *Service, _ string) error { return s.ForgetProfile(t.Context(), 10) },
		"app removed": func(s *Service, id string) error {
			_, err := s.Update(t.Context(), id, shopLogin(), you)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			s, _, _ := newSvc(t)
			e := addLogin(t, s, shopLogin(shopApp+"@10"))
			req := createReq("shop.example", algES256)
			req.AndroidUser = 10
			if _, err := s.CreatePasskey(ctx, req, e.ID, you); err != nil {
				t.Fatal(err)
			}
			check := func(when string, main, other []string) {
				t.Helper()
				for profile, want := range map[int][]string{0: main, 10: other} {
					if got := usedIn(t, s, e.ID, profile); !slices.Equal(got, want) {
						t.Errorf("%s, profile %d: %v, want %v", when, profile, got, want)
					}
				}
			}
			check("before", []string{}, all)
			if err := lose(s, e.ID); err != nil {
				t.Fatal(err)
			}
			check("after", []string{}, []string{})
			if _, err := s.EnsureSlot(ctx, declare.DeclaredSlot{Kind: declare.KindAccount, Key: "shop", Title: "Shop", Fields: []string{"login"}, Sites: []string{"shop.example"}}, 0, "shop"); err != nil {
				t.Fatal(err)
			}
			if sl, err := s.Slots(ctx); err != nil || len(sl) != 1 || sl[0].Entry != nil {
				t.Errorf("slots %+v %v", sl, err)
			}
			if err := s.LinkSlot(ctx, "shop", 0, e.ID); !errors.Is(err, ErrInvalid) {
				t.Errorf("linked: %v", err)
			}

			renamed := shopLogin()
			renamed.Name = "My shop"
			if x, err := s.Update(ctx, e.ID, renamed, you); err != nil || !x.Unplaced {
				t.Fatalf("a new name chose a place: %v", err)
			}
			l, err := s.List(ctx, "", "", "", "", "", 0)
			if err != nil || len(l.Items) != 1 || !l.Items[0].Unplaced {
				t.Errorf("the owner's list %+v %v", l, err)
			}
			if o, err := s.OTP(ctx, e.ID); err != nil || o.Code == "" {
				t.Errorf("the owner's code: %v", err)
			}
			if r, err := s.Reveal(ctx, e.ID, you); err != nil || r.Value != "x1" {
				t.Errorf("the owner's password: %v", err)
			}

			if x, err := s.Update(ctx, e.ID, shopLogin(shopApp+"@0"), you); err != nil || x.Unplaced {
				t.Fatal(err)
			}
			check("chosen again", all, []string{})
		})
	}
}

func TestOnlyTheOwnerGivesALoginAPlaceAgain(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, _, _ := newSvc(t)
	client := StashActor{Kind: byClient, Name: "tok_1"}
	e, err := s.Create(ctx, shopLogin(shopApp+"@10"), client)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ForgetProfile(ctx, 10); err != nil {
		t.Fatal(err)
	}
	in := shopLogin(shopApp)
	in.Seed = nil
	if _, err := s.Update(ctx, e.ID, in, client); !errors.Is(err, ErrOwner) {
		t.Errorf("a client: %v", err)
	}
	if _, err := s.Update(ctx, e.ID, in, you); err != nil {
		t.Errorf("the owner: %v", err)
	}
}

func TestALoginThatWasForEveryProfileStaysSo(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, _, _ := newSvc(t)
	e := addLogin(t, s, shopLogin(shopApp))
	if x, err := s.Update(ctx, e.ID, shopLogin(), you); err != nil || x.Unplaced {
		t.Fatalf("a login that still has its site: %v %v", x.Unplaced, err)
	}
	in := shopLogin(shopApp)
	in.Sites = nil
	if _, err := s.Update(ctx, e.ID, in, you); err != nil {
		t.Fatal(err)
	}
	in.Apps = nil
	if x, err := s.Update(ctx, e.ID, in, you); err != nil || !x.Unplaced {
		t.Fatalf("a login with nothing left: %v %v", x.Unplaced, err)
	}
}

func TestACopyAndABroughtBackLoginStayWithoutAPlace(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, _, _ := newSvc(t)
	e := addLogin(t, s, shopLogin(shopApp+"@10"))
	if err := s.Delete(ctx, e.ID, you); err != nil {
		t.Fatal(err)
	}
	if err := s.ForgetProfile(ctx, 10); err != nil {
		t.Fatal(err)
	}
	if l, err := s.Deleted(ctx); err != nil || len(l) != 1 || !l[0].Unplaced {
		t.Errorf("%+v %v", l, err)
	}
	if x, err := s.Restore(ctx, e.ID, you); err != nil || !x.Unplaced {
		t.Errorf("brought back: %v %v", x.Unplaced, err)
	}
	if x, err := s.Duplicate(ctx, e.ID, you); err != nil || !x.Unplaced {
		t.Errorf("copied: %v %v", x.Unplaced, err)
	}
}

func TestAPasskeyTakenOffKeepsToTheProfile(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, _, _ := newSvc(t)
	e := addLogin(t, s, shopLogin(shopApp+"@10"))
	req := createReq("shop.example", algES256)
	req.AndroidUser = 10
	made, err := s.CreatePasskey(ctx, req, e.ID, you)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RemovePasskey(ctx, e.ID, made.CredentialID, you); err != nil {
		t.Fatal(err)
	}
	gone, err := s.Deleted(ctx)
	if err != nil || len(gone) != 1 {
		t.Fatal(gone, err)
	}
	if _, err := s.Restore(ctx, gone[0].ID, you); err != nil {
		t.Fatal(err)
	}
	for profile, want := range map[int]bool{0: false, 10: true} {
		if _, err := s.SignPasskey(ctx, made.CredentialID, "shop.example", profile, make([]byte, 32), you); (err == nil) != want {
			t.Errorf("profile %d: %v", profile, err)
		}
	}
}

func TestLoginsOfDifferentProfilesAreNotJoinedByThemselves(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, _, _ := newSvc(t)
	base := shopLogin(shopApp + "@0")
	base.Seed = nil
	part := shopLogin(shopApp + "@10")
	part.Slug, part.Value = "codes", nil
	addLogin(t, s, base)
	addLogin(t, s, part)
	if n, err := s.Tidy(ctx, func(context.Context) error { return nil }); err != nil || n != 0 {
		t.Errorf("joined %d: %v", n, err)
	}
	if _, err := s.OTPBySlug(ctx, "codes", 0, StashActor{Kind: "skill"}); !errors.Is(err, ErrClosed) {
		t.Errorf("the main profile: %v", err)
	}
}

func TestTakingALoginOutKeepsItsPlace(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		apps, part []string
		waits      bool
		forget     bool
		want       bool
	}{
		"it was for every profile":       {part: []string{"com.example.other@0"}},
		"it was for the lost profile":    {apps: []string{shopApp + "@10"}, part: []string{"com.example.other@0"}, forget: true, want: true},
		"it is still for the main one":   {apps: []string{shopApp + "@0"}, part: []string{"com.example.other@0"}, forget: true},
		"the joined one waits":           {part: []string{"com.example.other@10"}, forget: true, want: true},
		"it waited before it was joined": {apps: []string{shopApp + "@10"}, part: []string{"com.example.other"}, waits: true, want: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			s, _, _ := newSvc(t)
			into, part := shopLogin(c.apps...), shopLogin(c.part...)
			part.Slug = "part"
			a, b := addLogin(t, s, into), addLogin(t, s, part)
			if c.waits {
				if err := s.ForgetProfile(ctx, 10); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := s.Join(ctx, a.ID, b.ID, true, "", you); err != nil {
				t.Fatal(err)
			}
			if c.forget {
				if err := s.ForgetProfile(ctx, 10); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := s.TakeOut(ctx, a.ID, b.ID, you); err != nil {
				t.Fatal(err)
			}
			if x, err := s.Get(ctx, a.ID); err != nil || x.Unplaced != c.want {
				t.Errorf("unplaced %v %v", x.Unplaced, err)
			}
		})
	}
}
