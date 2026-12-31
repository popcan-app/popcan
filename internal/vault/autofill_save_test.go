package vault_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/vault"
)

func TestSaveATypedLogin(t *testing.T) {
	s := newAutofillStash(t)
	ctx, you := t.Context(), vault.StashActor{Kind: "you"}
	id, err := s.AutofillSave(ctx, vault.AutofillTyped{Name: "Shop", Username: "ada", Password: "env:HOME", App: "com.shop@10", At: "com.shop@10", Cert: "C1"}, you)
	if err != nil {
		t.Fatal(err)
	}
	e, err := s.Get(ctx, id)
	if err != nil || e.Access != vault.AccessAsk || e.Username != "ada" || len(e.Apps) != 1 || e.Apps[0] != "com.shop@10" || len(e.Sites) != 0 || e.IsRef {
		t.Fatalf("%+v %v", e, err)
	}
	if v, err := s.Part(ctx, id, vault.PartPassword); err != nil || v != "env:HOME" {
		t.Fatalf("what is typed is never a reference: %v", err)
	}
	recs, err := s.AutofillRecords(ctx)
	if err != nil || len(recs) != 1 || recs[0].Apps[0].Cert != "C1" || !recs[0].Takes {
		t.Fatalf("%+v %v", recs, err)
	}
	if s.AutofillHolds(ctx, []string{"gone", id}, "env:HOME") != id || s.AutofillHolds(ctx, []string{id}, "other") != "" {
		t.Fatal("a known password is not recognised")
	}

	if _, err := s.AutofillSave(ctx, vault.AutofillTyped{Into: id, Name: "Other", Username: "eve", Password: "fresh-1", App: "com.shop@10", At: "com.shop@10", Cert: "C2", BindTarget: "com.shop@10"}, you); err != nil {
		t.Fatal(err)
	}
	e, _ = s.Get(ctx, id)
	if v, _ := s.Part(ctx, id, vault.PartPassword); v != "fresh-1" || e.Name != "Shop" || e.Username != "ada" || e.Access != vault.AccessAsk {
		t.Fatalf("only the password changes: %+v", e)
	}
	if recs, _ = s.AutofillRecords(ctx); recs[0].Apps[0].Cert != "C1" {
		t.Fatal("a known certificate was replaced")
	}
	if h := e.History; len(h) == 0 || h[0].Change != "read" || h[0].App != "com.shop@10" || !slices.Equal(h[0].Used, []string{vault.PartPassword}) {
		t.Fatalf("the history does not say where it was typed: %+v", h)
	}
	var hidden []string
	if err := s.AutofillFilled(ctx, time.Unix(1700000000, 0).Add(-time.Hour), func(v string, _ time.Time) { hidden = append(hidden, v) }); err != nil || !slices.Equal(hidden, []string{"fresh-1"}) {
		t.Fatalf("a restart does not hide the saved password again: %d %v", len(hidden), err)
	}
	if old, err := s.Earlier(ctx, id); err != nil || len(old) != 1 {
		t.Fatalf("the earlier password is not kept: %d %v", len(old), err)
	}
}

func TestSaveATypedLoginRefuses(t *testing.T) {
	s := newAutofillStash(t)
	ctx, you := t.Context(), vault.StashActor{Kind: "you"}
	pw := "first-1"
	client, err := s.Create(ctx, vault.StashInput{Kind: vault.KindLogin, Name: "Client", Value: &pw, Apps: []string{"com.shop"}}, vault.StashActor{Kind: "mcp", Name: "c"})
	if err != nil {
		t.Fatal(err)
	}
	profile, err := s.Create(ctx, vault.StashInput{Kind: vault.KindLogin, Name: "Work", Value: &pw, Sites: []string{"example.com"}, Apps: []string{"com.shop@10"}}, you)
	if err != nil {
		t.Fatal(err)
	}
	held := mk(t, s, vault.StashInput{Kind: vault.KindLogin, Name: "Held", Value: new("env:SHOP_PASSWORD"), Apps: []string{"com.shop"}})
	for name, in := range map[string]vault.AutofillTyped{
		"no password":          {Name: "x", App: "com.shop", At: "com.shop", Cert: "C1"},
		"no place":             {Name: "x", Password: "p"},
		"two places":           {Name: "x", Password: "p", App: "com.shop", Cert: "C1", Site: "example.com"},
		"no certificate":       {Name: "x", Password: "p", App: "com.shop", At: "com.shop"},
		"a client's login":     {Into: client.ID, Password: "p", App: "com.shop", At: "com.shop", Cert: "C1"},
		"a reference":          {Into: held.ID, Password: "p", App: "com.shop", At: "com.shop", Cert: "C1"},
		"one of other profile": {Into: profile.ID, Password: "p", Site: "example.com", At: "org.chromium.chrome"},
		"a login that is gone": {Into: "stash_none", Password: "p", Site: "example.com", At: "org.chromium.chrome"},
	} {
		if _, err := s.AutofillSave(ctx, in, you); err == nil {
			t.Errorf("%s: saved", name)
		} else if in.Into == client.ID && !errors.Is(err, vault.ErrClosed) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := s.AutofillSave(ctx, vault.AutofillTyped{Into: profile.ID, Password: "p", Site: "example.com", At: "org.chromium.chrome@10"}, you); err != nil {
		t.Errorf("in its own profile: %v", err)
	}
	if n := s.Count(ctx); n != 3 {
		t.Errorf("%d logins", n)
	}
}
