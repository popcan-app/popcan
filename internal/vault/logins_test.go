package vault

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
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
	for want, c := range map[AutofillWant][2]bool{
		{}: {true, true}, {Password: true}: {true, false}, {Code: true}: {false, true}, {Password: true, Code: true}: {true, true},
	} {
		a, err := s.AutofillReveal(ctx, e.ID, want, Place{}, []StashActor{you})
		if err != nil || (a.Password != "") != c[0] || (a.OTP != "") != c[1] {
			t.Errorf("%+v: password %v code %v err %v", want, a.Password != "", a.OTP != "", err)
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
	o, err := s.OTPBySlug(ctx, e.Slug, skill)
	if err != nil || o.Code != "081804" {
		t.Fatalf("%+v %v", o, err)
	}
	if b, _ := json.Marshal(o); strings.Contains(string(b), "pw-secret") || strings.Contains(string(b), testSeed) {
		t.Fatal("more than the code left")
	}
	if _, err := s.Update(ctx, e.ID, StashInput{Name: "Shop", Access: AccessMe}, you); err != nil {
		t.Fatal(err)
	}
	if o, err := s.OTPBySlug(ctx, e.Slug, skill); !errors.Is(err, ErrClosed) || o.Code != "" {
		t.Fatalf("a login for the owner alone: %v", err)
	}
	plain, err := s.Create(ctx, StashInput{Kind: KindLogin, Name: "Plain", Value: new("pw-secret")}, you)
	if err != nil {
		t.Fatal(err)
	}
	if o, err := s.OTPBySlug(ctx, plain.Slug, skill); !errors.Is(err, ErrInvalid) || o.Code != "" {
		t.Fatalf("a login without a code: %v", err)
	}
}

func TestSeparateEntriesBecomeLogins(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, st, _ := newSvc(t)
	res, err := s.CreatePasskey(ctx, createReq("example.com", algES256), "", you)
	if err != nil {
		t.Fatal(err)
	}
	held, err := s.passkeysAt(ctx, "")
	if err != nil || len(held) != 1 {
		t.Fatal(err)
	}
	if _, err := st.Q.StashDelete(ctx, held[0].row.EntryID); err != nil {
		t.Fatal(err)
	}
	old := func(id, kind, ref string, v any) {
		t.Helper()
		key, _ := s.keys.Load()
		sealed, err := seal(key, id, []byte(jsonOf(v)))
		if err != nil {
			t.Fatal(err)
		}
		if err := st.Q.StashInsert(ctx, db.StashInsertParams{ID: id, Kind: kind, Name: id, Slug: id, Sealed: sealed, Ref: ref, Meta: "{}", Access: "ask", Sites: "[]", Apps: "[]", Devices: "[]", ByKind: "you", CreatedAt: 7}); err != nil {
			t.Fatal(err)
		}
	}
	old("pw", "password", "", map[string]any{"value": "pw-secret", "fields": []StashField{{Label: "PIN", Value: "4711", Secret: true}}})
	old("code", "otp", "", map[string]any{"value": testSeed})
	old("coderef", "otp", "env:POPCAN_TEST_TOKEN", map[string]any{})
	old("key", "passkey", "", map[string]any{"passkey": held[0].key})
	old("alien", "password", "", map[string]any{"value": "x"})
	if _, err := st.DB.ExecContext(ctx, "UPDATE stash_entries SET sealed = x'00' WHERE id = 'alien'"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if left, err := s.Upgrade(ctx); err != nil || left != 1 {
			t.Fatalf("%d left, %v", left, err)
		}
	}
	if v, err := s.Part(ctx, "pw", PartPassword); err != nil || v != "pw-secret" {
		t.Fatal(v, err)
	}
	if v, err := s.Part(ctx, "pw", PartField+"PIN"); err != nil || v != "4711" {
		t.Fatal(v, err)
	}
	if v, err := s.Part(ctx, "code", PartCode); err != nil || v != "081804" {
		t.Fatal(v, err)
	}
	if v, err := s.Reveal(ctx, "code", you); err != nil || v.Value != "" {
		t.Fatalf("the seed is a password now: %v", err)
	}
	if e, err := s.Get(ctx, "coderef"); err != nil || e.CodeRef != "env:POPCAN_TEST_TOKEN" || e.Ref != "" || !e.Code || e.Password {
		t.Fatalf("%+v %v", e, err)
	}
	if e, err := s.Get(ctx, "key"); err != nil || e.Passkeys != 1 || e.Password || e.Keys[0].CreatedAt != 7 {
		t.Fatalf("%+v %v", e, err)
	}
	if _, err := s.SignPasskey(ctx, res.CredentialID, "example.com", 0, make([]byte, 32), you); err != nil {
		t.Fatalf("the passkey does not sign any more: %v", err)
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
	if _, err := svc.OTPBySlug(t.Context(), own.Slug, StashActor{Kind: "skill"}); !errors.Is(err, ErrNotFound) {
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
	if _, err := svc.AutofillReveal(ctx, b.ID, AutofillWant{}, Place{}, client); !errors.Is(err, ErrClosed) {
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
	if _, err := svc.AutofillReveal(ctx, b.ID, AutofillWant{}, Place{}, client); err != nil {
		t.Fatal("the owner opened it:", err)
	}
	if c := save(SignIn{Name: "Bank", Username: "kim", Password: "pw", Site: "bank.example", ByClient: true}); !Open(c.Access, c.NoClients, client) {
		t.Fatalf("%+v", c)
	}
}

func TestACopyOfAPasskeyDoesNotStopTheStart(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, st, _ := newSvc(t)
	res, err := s.CreatePasskey(ctx, createReq("example.com", algES256), "", you)
	if err != nil {
		t.Fatal(err)
	}
	held, err := s.passkeysAt(ctx, "")
	if err != nil || len(held) != 1 {
		t.Fatal(err)
	}
	if _, err := st.Q.StashDelete(ctx, held[0].row.EntryID); err != nil {
		t.Fatal(err)
	}
	key, _ := s.keys.Load()
	for id, at := range map[string]int64{"z-first": 1, "a-copy": 2} {
		sealed, err := seal(key, id, []byte(jsonOf(map[string]any{"passkey": held[0].key})))
		if err != nil {
			t.Fatal(err)
		}
		if err := st.Q.StashInsert(ctx, db.StashInsertParams{ID: id, Kind: "passkey", Name: id, Slug: id, Sealed: sealed, Meta: "{}", Access: "ask", Sites: "[]", Apps: "[]", Devices: "[]", ByKind: "you", CreatedAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	if left, err := s.Upgrade(ctx); err != nil || left != 0 {
		t.Fatal(left, err)
	}
	for id, want := range map[string]int{"z-first": 1, "a-copy": 0} {
		if e, err := s.Get(ctx, id); err != nil || e.Kind != KindLogin || e.Passkeys != want {
			t.Fatalf("%s: %+v %v", id, e, err)
		}
	}
	if _, err := s.SignPasskey(ctx, res.CredentialID, "example.com", 0, make([]byte, 32), you); err != nil {
		t.Fatal(err)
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
