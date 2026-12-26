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
	"github.com/popcan-app/popcan/internal/store/db"
)

const testSeed = "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"

func TestOneLoginHoldsEverything(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, _, _ := newSvc(t)
	e, err := s.Create(ctx, StashInput{Kind: KindLogin, Name: "Shop", Email: "ada@example.com", Value: new("pw-secret"), Seed: new(testSeed), Sites: []string{"example.com"}}, you)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := s.CreatePasskey(ctx, createReq("example.com", algES256), e.ID, you); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.Get(ctx, e.ID)
	if err != nil || !got.Password || !got.Code || got.Passkeys != 2 || len(got.Keys) != 2 || got.Access != AccessAsk {
		t.Fatalf("%+v %v", got, err)
	}
	if l, err := s.List(ctx, "", "", "", "", "", 0); err != nil || len(l.Items) != 1 || l.Counts["password"] != 1 || l.Counts["code"] != 1 || l.Counts["passkey"] != 1 || l.Total != 1 {
		t.Fatalf("%+v %v", l, err)
	}
	for part, want := range map[string]string{PartLogin: "ada@example.com", PartPassword: "pw-secret", PartCode: "081804"} {
		if v, err := s.Part(ctx, e.ID, part); err != nil || v != want {
			t.Errorf("%s: %q %v", part, v, err)
		}
	}
	for want, given := range map[AutofillWant][]string{
		{}: nil, {Login: true}: {PartLogin}, {Password: true}: {PartPassword}, {Code: true}: {PartCode},
		{Login: true, Password: true}: {PartLogin, PartPassword}, {Login: true, Password: true, Code: true}: {PartLogin, PartPassword, PartCode},
	} {
		a, err := s.AutofillReveal(ctx, e.ID, want, Place{}, []StashActor{you})
		if err != nil || (a.Username != "") != want.Login || (a.Password != "") != want.Password || (a.OTP != "") != want.Code {
			t.Errorf("%+v: login %v password %v code %v err %v", want, a.Username != "", a.Password != "", a.OTP != "", err)
		}
		now, err := s.Get(ctx, e.ID)
		if err != nil || (len(a.Notes) > 0) != (given != nil) || given != nil && !slices.Equal(now.History[0].Used, given) {
			t.Errorf("%+v: %d notes, history %+v, %v", want, len(a.Notes), now.History[0], err)
		}
	}
	in := StashInput{Name: "Shop", Seed: new("")}
	if got, err = s.Update(ctx, e.ID, in, you); err != nil || got.Code || !got.Password || got.Passkeys != 2 {
		t.Fatalf("taking the code off: %+v %v", got, err)
	}
	if _, err := s.Create(ctx, StashInput{Kind: KindLogin, Name: "x", Seed: new("nope")}, you); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
}

func TestACodeIsAllASkillWithTheCodeGets(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, _, _ := newSvc(t)
	skill := StashActor{Kind: "skill", Name: "bills"}
	e, err := s.Create(ctx, StashInput{Kind: KindLogin, Name: "Shop", Username: "ada", Value: new("pw-secret"), Seed: new(testSeed)}, you)
	if err != nil {
		t.Fatal(err)
	}
	o, err := s.OTPBySlug(ctx, e.Slug, 0, skill)
	if err != nil || o.Code != "081804" {
		t.Fatalf("%+v %v", o, err)
	}
	if b, _ := json.Marshal(o); strings.Contains(string(b), "pw-secret") || strings.Contains(string(b), testSeed) {
		t.Fatal("more than the code left")
	}
	if _, err := s.Update(ctx, e.ID, StashInput{Name: "Shop", Access: AccessMe}, you); err != nil {
		t.Fatal(err)
	}
	if o, err := s.OTPBySlug(ctx, e.Slug, 0, skill); !errors.Is(err, ErrClosed) || o.Code != "" {
		t.Fatalf("a login for the owner alone: %v", err)
	}
	plain, err := s.Create(ctx, StashInput{Kind: KindLogin, Name: "Plain", Value: new("pw-secret")}, you)
	if err != nil {
		t.Fatal(err)
	}
	if o, err := s.OTPBySlug(ctx, plain.Slug, 0, skill); !errors.Is(err, ErrInvalid) || o.Code != "" {
		t.Fatalf("a login without a code: %v", err)
	}
}

func TestOlderPasskeysOfAnAccountStayMarked(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, _, _ := newSvc(t)
	first, err := s.CreatePasskey(ctx, createReq("example.com", algES256), "", you)
	if err != nil {
		t.Fatal(err)
	}
	other := createReq("example.com", algES256)
	other.User.ID = "c29tZWJvZHktZWxzZQ"
	if _, err := s.CreatePasskey(ctx, other, "", you); err != nil {
		t.Fatal(err)
	}
	second, err := s.CreatePasskey(ctx, createReq("example.com", algES256), "", you)
	if err != nil {
		t.Fatal(err)
	}
	marks := func() map[string]string {
		rows, err := s.passkeysAt(ctx, "")
		if err != nil || len(rows) != 3 {
			t.Fatal(len(rows), err)
		}
		out := map[string]string{}
		for _, r := range rows {
			if r.row.Mark != "" {
				out[r.key.CredentialID] = r.row.Mark
			}
		}
		return out
	}
	hash := make([]byte, 32)
	if m := marks(); len(m) != 1 || m[first.CredentialID] != markOlder {
		t.Fatalf("%v", m)
	}
	if _, err := s.SignPasskey(ctx, first.CredentialID, "example.com", 0, hash, you); err != nil || marks()[first.CredentialID] != markOlder {
		t.Fatalf("the older one signed: %v %v", marks(), err)
	}
	if _, err := s.SignPasskey(ctx, second.CredentialID, "example.com", 0, hash, you); err != nil || marks()[first.CredentialID] != markReplaced {
		t.Fatalf("the newer one signed: %v %v", marks(), err)
	}
}

func TestEntriesOfPopcanStayOut(t *testing.T) {
	t.Parallel()
	e := apitest.New(t)
	svc := New(e.Store, NewKeyring(KeyPath(t.TempDir())), time.Now, func(string) string { return "" })
	Register(e.API, svc, signIns{time.Now()}, func(context.Context) time.Duration { return time.Hour }, time.Now)
	e.Start()
	e.Owner()
	own, err := svc.Create(t.Context(), StashInput{Kind: KindLogin, Name: "Mail", Username: "me", Value: new("pw-secret"), Seed: new(testSeed), Sites: []string{"example.com"}, Access: AccessAll, Own: true}, you)
	if err != nil {
		t.Fatal(err)
	}
	if _, body := e.Do(http.MethodGet, "/api/v1/stash", ""); strings.Contains(body, own.ID) {
		t.Fatal("it is in the list")
	}
	at := "/api/v1/stash/" + own.ID
	for _, c := range [][3]string{
		{http.MethodGet, at, ""},
		{http.MethodPut, at, `{"kind":"login","version":1,"name":"x"}`},
		{http.MethodDelete, at, ""},
		{http.MethodPost, at + "/reveal", ""},
		{http.MethodPost, at + "/otp", ""},
		{http.MethodPost, at + "/duplicate", ""},
	} {
		if code, body := e.Do(c[0], c[1], c[2]); code != http.StatusNotFound || strings.Contains(body, "pw-secret") {
			t.Errorf("%s %s: %d", c[0], c[1], code)
		}
	}
	if b, err := svc.Bound(t.Context(), "", "example.com"); err != nil || len(b) != 0 {
		t.Fatalf("offered for a sign-in: %+v %v", b, err)
	}
	if r, err := svc.AutofillRecords(t.Context()); err != nil || len(r) != 0 {
		t.Fatalf("offered to autofill: %+v %v", r, err)
	}
	if _, err := svc.OTPBySlug(t.Context(), own.Slug, 0, StashActor{Kind: "skill"}); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if v, err := svc.ReadFor(t.Context(), own.ID, "mail"); err != nil || v != "pw-secret" {
		t.Fatal("its feature cannot read it", err)
	}
}

func TestALoginSavedForAnAgentIsClosedToClients(t *testing.T) {
	t.Parallel()
	svc, _, _ := newSvc(t)
	ctx := t.Context()
	save := func(in SignIn) BoundLogin {
		err := svc.SaveSignIn(ctx, in, StashActor{Kind: byOwner}, func(*db.Queries) error { return nil }, func(*db.Queries, string, string) error { return nil })
		if err != nil {
			t.Fatal(err)
		}
		b, err := svc.Bound(ctx, "", in.Site)
		if err != nil || len(b) != 1 {
			t.Fatal(b, err)
		}
		return b[0]
	}
	agent, client := []StashActor{{Kind: "agent"}}, []StashActor{{Kind: byClient}}
	b := save(SignIn{Name: "Shop", Username: "kim", Password: "pw", Site: "shop.example"})
	if !Open(b.Access, b.NoClients, agent) || Open(b.Access, b.NoClients, client) {
		t.Fatalf("%+v", b)
	}
	if _, err := svc.AutofillReveal(ctx, b.ID, AutofillWant{Login: true, Password: true}, Place{}, client); !errors.Is(err, ErrClosed) {
		t.Fatal(err)
	}
	for _, a := range []Access{AccessMe, AccessAll} {
		e, err := svc.Get(ctx, b.ID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.Update(ctx, b.ID, StashInput{Kind: KindLogin, Name: e.Name, Username: e.Username, Sites: e.Sites, Access: a}, StashActor{Kind: byOwner}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.AutofillReveal(ctx, b.ID, AutofillWant{Login: true, Password: true}, Place{}, client); err != nil {
		t.Fatal("the owner opened it:", err)
	}
	if c := save(SignIn{Name: "Bank", Username: "kim", Password: "pw", Site: "bank.example", ByClient: true}); !Open(c.Access, c.NoClients, client) {
		t.Fatalf("%+v", c)
	}
}

func TestAValueForTheOwnerAloneIsNotResolved(t *testing.T) {
	t.Parallel()
	s, _, _ := newSvc(t)
	e := addLogin(t, s, StashInput{Name: "Mine", Value: new("pw-secret"), Access: AccessMe})
	if v, err := s.Resolve(t.Context(), e.Slug, StashActor{Kind: "skill", Name: "x"}); !errors.Is(err, ErrClosed) || v != "" {
		t.Fatal(err)
	}
	if v, err := s.Resolve(t.Context(), e.Slug, you); err != nil || v != "pw-secret" {
		t.Fatal(err)
	}
}
