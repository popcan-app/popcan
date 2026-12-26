package vault

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/declare"
)

const otherSeed = "JBSWY3DPEHPK3PXP"

func addLogin(t *testing.T, s *Service, in StashInput) StashEntry {
	t.Helper()
	in.Kind = KindLogin
	e, err := s.Create(t.Context(), in, you)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func sign(t *testing.T, s *Service, rp string) error {
	t.Helper()
	_, err := s.SignPasskey(t.Context(), "", rp, 0, make([]byte, 32), you)
	return err
}

func TestJoinAndTakeOut(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, _, _ := newSvc(t)
	skill := StashActor{Kind: "skill", Name: "x"}
	base := addLogin(t, s, StashInput{Name: "Shop", Username: "ada", Value: new("pw-secret"), Sites: []string{"shop.example"}, Access: AccessAll, Note: "mine"})
	part := addLogin(t, s, StashInput{Name: "Shop code", Slug: "shop-code", Username: "Ada", Email: "ada@example.com", Seed: new(testSeed), Sites: []string{"login.shop.example"}, Apps: []string{"com.example.shop"}, Note: "codes"})
	if _, err := s.CreatePasskey(ctx, createReq("shop.example", algES256), part.ID, you); err != nil {
		t.Fatal(err)
	}
	if err := s.AutofillBindCert(ctx, part.ID, "com.example.shop", "C1"); err != nil {
		t.Fatal(err)
	}
	if err := s.SyncSlots(ctx, map[string]declare.Declared{"x": {Slots: []declare.DeclaredSlot{{Key: "shop", Kind: declare.KindSecret, Title: "Shop", Fields: []string{"password"}}}}}); err != nil {
		t.Fatal(err)
	}
	if err := s.LinkSlot(ctx, "shop", 0, part.ID); err != nil {
		t.Fatal(err)
	}
	got, err := s.Join(ctx, base.ID, part.ID, false, "", you)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Password || !got.Code || got.Passkeys != 1 || got.Email != "ada@example.com" || got.Username != "ada" || got.Note != "mine\ncodes" || got.Access != AccessAsk ||
		!slices.Equal(got.Sites, []string{"login.shop.example", "shop.example"}) || len(got.Apps) != 1 || len(got.Parts) != 1 || got.Parts[0].ID != part.ID {
		t.Fatalf("%+v", got)
	}
	if slots, _ := s.Slots(ctx); slots[0].Entry == nil || slots[0].Entry.ID != base.ID {
		t.Fatalf("%+v", slots)
	}
	if recs, _ := s.AutofillRecords(ctx); len(recs) != 1 || recs[0].Apps[0].Cert != "C1" {
		t.Fatalf("%+v", recs)
	}
	for name, f := range map[string]func() error{
		"get":     func() error { _, err := s.Get(ctx, part.ID); return err },
		"reveal":  func() error { _, err := s.Reveal(ctx, part.ID, you); return err },
		"part":    func() error { _, err := s.Part(ctx, part.ID, PartCode); return err },
		"resolve": func() error { _, err := s.Resolve(ctx, "shop-code", skill); return err },
		"update":  func() error { _, err := s.Update(ctx, part.ID, StashInput{Name: "x"}, you); return err },
		"delete":  func() error { return s.Delete(ctx, part.ID, you) },
		"twice":   func() error { _, err := s.Join(ctx, base.ID, part.ID, true, "", you); return err },
		"purge":   func() error { return s.Purge(ctx, part.ID) },
	} {
		if err := f(); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s of a joined login: %v", name, err)
		}
	}
	if c, err := s.OTPBySlug(ctx, "shop-code", 0, skill); err != nil || c.Code != "081804" {
		t.Fatalf("the skill that may use the code: %+v %v", c, err)
	}
	if err := sign(t, s, "shop.example"); err != nil {
		t.Fatal(err)
	}

	out, err := s.TakeOut(ctx, base.ID, part.ID, you)
	if err != nil {
		t.Fatal(err)
	}
	if out.Password || !out.Code || out.Passkeys != 1 || out.Slug != "shop-code" || len(out.Sites) != 1 || out.Access != AccessAsk {
		t.Fatalf("%+v", out)
	}
	left, err := s.Get(ctx, base.ID)
	if err != nil || !left.Password || left.Code || left.Passkeys != 0 || left.Email != "" || left.Note != "mine" || len(left.Sites) != 1 || len(left.Apps) != 0 || len(left.Parts) != 0 {
		t.Fatalf("%+v %v", left, err)
	}
	if v, err := s.Part(ctx, base.ID, PartPassword); err != nil || v != "pw-secret" {
		t.Fatal(v, err)
	}
	if slots, _ := s.Slots(ctx); slots[0].Entry == nil || slots[0].Entry.ID != part.ID {
		t.Fatalf("%+v", slots)
	}
	if l, err := s.Alike(ctx); err != nil || len(l) != 0 {
		t.Fatalf("suggested again: %+v %v", l, err)
	}
}

func TestDifferentPasswordsAreTheOwnersChoice(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, _, _ := newSvc(t)
	skill := StashActor{Kind: "skill", Name: "x"}
	a := addLogin(t, s, StashInput{Name: "A", Username: "ada", Value: new("first-secret"), Sites: []string{"shop.example"}, Seed: new(testSeed)})
	b := addLogin(t, s, StashInput{Name: "B", Slug: "b", Username: "ada", Value: new("second-secret"), Sites: []string{"www.shop.example"}})
	addLogin(t, s, StashInput{Name: "C", Username: "bob", Value: new("third"), Sites: []string{"shop.example"}})
	l, err := s.Alike(ctx)
	if err != nil || len(l) != 1 || !slices.Equal(l[0].Differs, []string{PartPassword}) || l[0].Place != "shop.example" || pairOf(l[0].Into.ID, l[0].From.ID) != pairOf(a.ID, b.ID) {
		t.Fatalf("%+v %v", l, err)
	}
	if raw, _ := json.Marshal(l); strings.Contains(string(raw), "secret") {
		t.Fatalf("%s", raw)
	}
	if _, err := s.Join(ctx, a.ID, b.ID, false, "", you); !errors.Is(err, ErrDiffers) || strings.Contains(err.Error(), "-secret") {
		t.Fatal(err)
	}
	if _, err := s.Join(ctx, a.ID, b.ID, true, "", you); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.Part(ctx, a.ID, PartPassword); v != "first-secret" {
		t.Fatal(v)
	}
	if v, _ := s.PartToHide(ctx, b.ID, PartPassword); v != "second-secret" {
		t.Fatal("a value typed lately is not known any more")
	}
	if _, err := s.OTPBySlug(ctx, "b", 0, skill); err == nil {
		t.Fatal("a slug that never had a code got one by a join")
	}
	if _, err := s.TakeOut(ctx, a.ID, b.ID, you); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.Part(ctx, b.ID, PartPassword); v != "second-secret" {
		t.Fatal(v)
	}
}

func TestTidyJoinsOnlyWhatIsCertain(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, _, _ := newSvc(t)
	base := addLogin(t, s, StashInput{Name: "Shop", Username: "ada@example.com", Value: new("pw"), Sites: []string{"accounts.shop.example"}})
	code := addLogin(t, s, StashInput{Name: "Shop code", Username: "Ada@example.com", Seed: new(testSeed), Sites: []string{"accounts.shop.example"}})
	if _, err := s.CreatePasskey(ctx, createReq("shop.example", algES256), "", you); err != nil {
		t.Fatal(err)
	}
	two := map[string]bool{}
	for _, n := range []string{"One", "Two"} {
		two[addLogin(t, s, StashInput{Name: n, Username: "twin", Value: new("pw"), Sites: []string{"twin.example"}}).ID] = true
	}
	for name, in := range map[string]StashInput{
		"two candidates": {Username: "twin", Seed: new(testSeed), Sites: []string{"twin.example"}},
		"other name":     {Username: "bob", Seed: new(testSeed), Sites: []string{"accounts.shop.example"}},
		"no name":        {Seed: new(otherSeed), Sites: []string{"accounts.shop.example"}},
		"other host":     {Username: "ada@example.com", Seed: new(testSeed), Sites: []string{"blog.shop.example"}},
		"open wider":     {Username: "ada@example.com", Seed: new(testSeed), Sites: []string{"accounts.shop.example"}, Access: AccessAll},
	} {
		in.Name = name
		addLogin(t, s, in)
	}
	client := StashInput{Kind: KindLogin, Name: "made by a client", Username: "ada@example.com", Seed: new(otherSeed), Sites: []string{"accounts.shop.example"}}
	if _, err := s.Create(ctx, client, StashActor{Kind: byClient, Name: "tok"}); err != nil {
		t.Fatal(err)
	}
	broken := errors.New("no disk")
	if n, err := s.Tidy(ctx, func(context.Context) error { return broken }); n != 0 || !errors.Is(err, broken) {
		t.Fatal(n, err)
	}
	if e, _ := s.Get(ctx, base.ID); e.Code || e.Passkeys != 0 {
		t.Fatal("joined without a backup")
	}
	backups := 0
	n, err := s.Tidy(ctx, func(context.Context) error { backups++; return nil })
	if err != nil || n != 2 || backups != 1 {
		t.Fatal(n, backups, err)
	}
	e, err := s.Get(ctx, base.ID)
	if err != nil || !e.Password || !e.Code || e.Passkeys != 1 || len(e.Parts) != 2 {
		t.Fatalf("%+v %v", e, err)
	}
	if _, err := s.TakeOut(ctx, base.ID, code.ID, you); err != nil {
		t.Fatal(err)
	}
	if n, err := s.Tidy(ctx, func(context.Context) error { backups++; return nil }); n != 0 || backups != 1 || err != nil {
		t.Fatal("tidied twice", n, backups, err)
	}
}

func TestAPublicSuffixIsNoParentSite(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		host, rp string
		want     bool
	}{
		{"accounts.example.com", "example.com", true},
		{"example.com", "example.com", true},
		{"example.com", "accounts.example.com", false},
		{"badexample.com", "example.com", false},
		{"shop.co.uk", "co.uk", false},
		{"kim.github.io", "github.io", false},
	} {
		if got := under(c.host, c.rp); got != c.want {
			t.Errorf("%s under %s: %v", c.host, c.rp, got)
		}
	}
}

func TestRecentlyDeleted(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, _, _ := newSvc(t)
	at := s.now()
	s.now = func() time.Time { return at }
	synced := 0
	s.OnPasskeyChange(func() { synced++ })
	skill := StashActor{Kind: "skill", Name: "x"}
	e := addLogin(t, s, StashInput{Name: "Shop", Slug: "shop", Username: "ada", Value: new("pw-secret"), Seed: new(testSeed), Sites: []string{"shop.example"}, Access: AccessAll})
	if _, err := s.CreatePasskey(ctx, createReq("shop.example", algES256), e.ID, you); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, e.ID, you); err != nil || synced != 1 {
		t.Fatal(err, synced)
	}
	if l, _ := s.List(ctx, "", "", "", "", "", 0); l.Total != 0 || len(l.Items) != 0 || l.Counts["password"] != 0 {
		t.Fatalf("%+v", l)
	}
	if b, _ := s.Bound(ctx, "", "shop.example"); len(b) != 0 {
		t.Fatalf("%+v", b)
	}
	if r, _ := s.AutofillRecords(ctx); len(r) != 0 {
		t.Fatalf("%+v", r)
	}
	if p, _ := s.Passkeys(ctx); len(p) != 0 {
		t.Fatalf("%+v", p)
	}
	for name, err := range map[string]error{
		"sign":  sign(t, s, "shop.example"),
		"code":  func() error { _, err := s.OTPBySlug(ctx, "shop", 0, skill); return err }(),
		"value": func() error { _, err := s.Resolve(ctx, "shop", skill); return err }(),
		"part":  func() error { _, err := s.Part(ctx, e.ID, PartPassword); return err }(),
		"fill": func() error {
			_, err := s.AutofillReveal(ctx, e.ID, AutofillWant{Login: true, Password: true}, Place{}, []StashActor{you})
			return err
		}(),
		"reveal": func() error { _, err := s.Reveal(ctx, e.ID, you); return err }(),
		"again":  s.Delete(ctx, e.ID, you),
	} {
		if !errors.Is(err, ErrNotFound) {
			t.Errorf("%s of a deleted entry: %v", name, err)
		}
	}
	d, err := s.Deleted(ctx)
	if err != nil || len(d) != 1 || d[0].ID != e.ID || d[0].GoneAt-d[0].DeletedAt != 30*24*3600 {
		t.Fatalf("%+v %v", d, err)
	}
	if back, err := s.Restore(ctx, e.ID, you); err != nil || back.Slug != "shop" || back.Passkeys != 1 || synced != 2 {
		t.Fatalf("%+v %v", back, err)
	}
	if err := sign(t, s, "shop.example"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Restore(ctx, e.ID, you); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if err := s.Purge(ctx, e.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("an entry in use was deleted for good:", err)
	}

	key, _ := s.Passkeys(ctx)
	if err := s.RemovePasskey(ctx, e.ID, key[0].ID, you); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get(ctx, e.ID); got.Passkeys != 0 || !got.Password {
		t.Fatalf("%+v", got)
	}
	d, _ = s.Deleted(ctx)
	if len(d) != 1 || d[0].Passkeys != 1 || d[0].Password {
		t.Fatalf("%+v", d)
	}
	if err := s.Delete(ctx, e.ID, you); err != nil {
		t.Fatal(err)
	}
	at = at.Add(KeepDeleted - time.Hour)
	if err := s.PurgeOld(ctx); err != nil {
		t.Fatal(err)
	}
	if d, _ := s.Deleted(ctx); len(d) != 2 {
		t.Fatalf("%+v", d)
	}
	at = at.Add(2 * time.Hour)
	if err := s.PurgeOld(ctx); err != nil {
		t.Fatal(err)
	}
	if d, _ := s.Deleted(ctx); len(d) != 0 {
		t.Fatalf("%+v", d)
	}
}

func TestTidyingIsForTheOwner(t *testing.T) {
	t.Parallel()
	e := apitest.New(t)
	svc := New(e.Store, NewKeyring(KeyPath(t.TempDir())), time.Now, func(string) string { return "" })
	Register(e.API, svc, e.Auth, func(context.Context) time.Duration { return time.Hour }, time.Now)
	e.Start()
	e.Owner()
	_, tok, _ := e.Auth.CreateAPIToken(t.Context(), "mcp", []string{"stash.*"})
	e.Token = tok
	a := addLogin(t, svc, StashInput{Name: "A", Value: new("pw")})
	for _, c := range [][3]string{
		{http.MethodGet, "/api/v1/stash-deleted", ""},
		{http.MethodPost, "/api/v1/stash-deleted/" + a.ID + "/restore", ""},
		{http.MethodDelete, "/api/v1/stash-deleted/" + a.ID, ""},
		{http.MethodDelete, "/api/v1/stash/" + a.ID + "/passkeys/k", ""},
		{http.MethodGet, "/api/v1/stash-alike", ""},
		{http.MethodPost, "/api/v1/stash-alike/apart", `{"a":"x","b":"y"}`},
		{http.MethodPost, "/api/v1/stash/" + a.ID + "/join", `{"from":"x"}`},
		{http.MethodPost, "/api/v1/stash/" + a.ID + "/take-out", `{"part":"x"}`},
	} {
		if code, _ := e.Do(c[0], c[1], c[2]); code != http.StatusForbidden {
			t.Errorf("%s %s: %d", c[0], c[1], code)
		}
	}
}

func TestADamagedLoginDoesNotHoldUpTheOthers(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, st, _ := newSvc(t)
	var bad StashEntry
	for _, site := range []string{"one.example", "two.example"} {
		addLogin(t, s, StashInput{Name: site, Username: "ada", Value: new("pw"), Sites: []string{site}})
		bad = addLogin(t, s, StashInput{Name: site + " code", Username: "ada", Seed: new(testSeed), Sites: []string{site}})
	}
	if _, err := st.DB.ExecContext(ctx, "UPDATE stash_entries SET sealed = x'00' WHERE id = ?", bad.ID); err != nil {
		t.Fatal(err)
	}
	backups := 0
	for range 2 {
		if _, err := s.Tidy(ctx, func(context.Context) error { backups++; return nil }); err != nil {
			t.Fatal(err)
		}
	}
	if l, err := s.List(ctx, "", "", "", "", "", 0); err != nil || l.Total != 3 || backups != 1 {
		t.Fatalf("%+v, %d backups, %v", l, backups, err)
	}
}
