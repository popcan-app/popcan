package vault_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/vault"
)

func newAutofillStash(t *testing.T) *vault.Service {
	t.Helper()
	st, err := store.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return vault.New(st, vault.NewKeyring(vault.KeyPath(t.TempDir())), func() time.Time { return time.Unix(1700000000, 0) }, func(string) string { return "" })
}

func mk(t *testing.T, s *vault.Service, in vault.StashInput) vault.StashEntry {
	t.Helper()
	e, err := s.Create(context.Background(), in, vault.StashActor{Kind: "you"})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestAutofillRecords(t *testing.T) {
	s := newAutofillStash(t)
	pw := mk(t, s, vault.StashInput{Kind: vault.KindLogin, Name: "Example", Username: "ada", Value: new("pw"), Sites: []string{"example.com"}, Apps: []string{"com.example", "com.example@2"}})
	mk(t, s, vault.StashInput{Kind: vault.KindKey, Name: "Key", Value: new("k")})

	recs, err := s.AutofillRecords(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 1 {
		t.Fatalf("want 1 autofillable record (no key), got %d", len(recs))
	}
	r := recs[0]
	if r.ID != pw.ID || r.Username != "ada" || !slices.Contains(r.Sites, "example.com") {
		t.Fatalf("record %+v", r)
	}
	if len(r.Apps) != 2 {
		t.Fatalf("apps %+v", r.Apps)
	}
	for _, b := range r.Apps {
		if b.Cert != "" {
			t.Fatalf("a fresh binding must have no cert: %+v", b)
		}
	}
}

func TestAutofillRecordsCertsScopedPerEntry(t *testing.T) {
	s := newAutofillStash(t)
	ctx := context.Background()
	a := mk(t, s, vault.StashInput{Kind: vault.KindLogin, Name: "A", Value: new("pa"), Apps: []string{"com.a"}})
	b := mk(t, s, vault.StashInput{Kind: vault.KindLogin, Name: "B", Value: new("pb"), Apps: []string{"com.b"}})
	c := mk(t, s, vault.StashInput{Kind: vault.KindLogin, Name: "C", Value: new("pc"), Apps: []string{"com.c"}})
	if err := s.AutofillBindCert(ctx, a.ID, "com.a", "CA"); err != nil {
		t.Fatal(err)
	}
	if err := s.AutofillBindCert(ctx, b.ID, "com.b", "CB"); err != nil {
		t.Fatal(err)
	}
	if err := s.AutofillBindCert(ctx, c.ID, "com.c", "CC"); err != nil {
		t.Fatal(err)
	}
	recs, err := s.AutofillRecords(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{a.ID: "CA", b.ID: "CB", c.ID: "CC"}
	for _, r := range recs {
		if len(r.Apps) != 1 {
			t.Fatalf("record %s apps %+v", r.ID, r.Apps)
		}
		if got := r.Apps[0].Cert; got != want[r.ID] {
			t.Fatalf("record %s carried cert %q, want %q (certs must be scoped to each listed entry)", r.ID, got, want[r.ID])
		}
	}
}

func TestAutofillBindCertIsOnceOnly(t *testing.T) {
	s := newAutofillStash(t)
	e := mk(t, s, vault.StashInput{Kind: vault.KindLogin, Name: "Example", Value: new("pw"), Apps: []string{"com.example"}})
	ctx := context.Background()
	if err := s.AutofillBindCert(ctx, e.ID, "com.example", "CERT1"); err != nil {
		t.Fatal(err)
	}
	// A second bind must never rebind to a different cert (repackaged-app defence).
	if err := s.AutofillBindCert(ctx, e.ID, "com.example", "CERT2"); err != nil {
		t.Fatal(err)
	}
	recs, _ := s.AutofillRecords(ctx)
	if recs[0].Apps[0].Cert != "CERT1" {
		t.Fatalf("cert was silently rebound: %q", recs[0].Apps[0].Cert)
	}
	if err := s.AutofillBindCert(ctx, e.ID, "not a package", "x"); err == nil {
		t.Fatal("binding an invalid target must be rejected")
	}
	if err := s.AutofillBindCert(ctx, e.ID, "com.example", ""); err == nil {
		t.Fatal("binding an empty cert must be rejected")
	}
}

func TestAutofillRevealPasswordAndOTP(t *testing.T) {
	s := newAutofillStash(t)
	ctx := context.Background()
	pw := mk(t, s, vault.StashInput{Kind: vault.KindLogin, Name: "Example", Username: "ada", Value: new("s3cret")})
	got, err := s.AutofillReveal(ctx, pw.ID, vault.AutofillWant{Login: true, Password: true, Code: true}, vault.Place{}, []vault.StashActor{{Kind: "you"}})
	if err != nil || got.Password != "s3cret" || got.Username != "ada" || got.OTP != "" {
		t.Fatalf("password reveal %+v err=%v", got, err)
	}
	otp := mk(t, s, vault.StashInput{Kind: vault.KindLogin, Name: "2FA", Seed: new("JBSWY3DPEHPK3PXP")})
	got, err = s.AutofillReveal(ctx, otp.ID, vault.AutofillWant{Login: true, Password: true, Code: true}, vault.Place{}, []vault.StashActor{{Kind: "you"}})
	if err != nil || got.OTP == "" || got.Password != "" {
		t.Fatalf("otp reveal %+v err=%v", got, err)
	}

	key := mk(t, s, vault.StashInput{Kind: vault.KindKey, Name: "Key", Value: new("k")})
	if _, err := s.AutofillReveal(ctx, key.ID, vault.AutofillWant{}, vault.Place{}, []vault.StashActor{{Kind: "you"}}); err == nil {
		t.Fatal("only password and otp entries are fillable")
	}
}
