package vault

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/store"
)

func newSvc(t *testing.T) (*Service, *store.Store, string) {
	t.Helper()
	st, err := store.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	dir := t.TempDir()
	env := map[string]string{"POPCAN_TEST_TOKEN": "from-env"}
	now := func() time.Time { return time.Unix(1111111109, 0) }
	return New(st, NewKeyring(KeyPath(dir)), now, func(k string) string { return env[k] }), st, dir
}

var you = StashActor{Kind: "you"}

func TestEncryptedAtRest(t *testing.T) {
	ctx := context.Background()
	s, st, dir := newSvc(t)
	e, err := s.Create(ctx, StashInput{Kind: KindLogin, Name: "Greenleaf login", Username: "shopper@example.com", Value: new("correct-horse-battery-unique")}, you)
	if err != nil {
		t.Fatal(err)
	}
	if e.Slug != "greenleaf-login" || !e.HasValue {
		t.Fatalf("entry %+v", e)
	}
	fi, err := os.Stat(filepath.Join(dir, "stash.key"))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("key file: %v %v", err, fi)
	}
	var sealed []byte
	if err := st.DB.QueryRowContext(ctx, "SELECT sealed FROM stash_entries WHERE id = ?", e.ID).Scan(&sealed); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, []byte("correct-horse")) {
		t.Fatal("value stored in plain form")
	}
	moved, _ := s.Create(ctx, StashInput{Kind: KindLogin, Name: "Other"}, you)
	if _, err := st.DB.ExecContext(ctx, "UPDATE stash_entries SET sealed = ? WHERE id = ?", sealed, moved.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Reveal(ctx, moved.ID, you); !errors.Is(err, ErrKey) {
		t.Fatalf("a sealed value moved to another id opened: %v", err)
	}
	other := New(st, NewKeyring(filepath.Join(t.TempDir(), "k")), time.Now, nil)
	if _, err := other.Reveal(ctx, e.ID, you); !errors.Is(err, ErrKey) {
		t.Fatal("opened with another key")
	}
}

func TestKindsRefsAndOTP(t *testing.T) {
	ctx := context.Background()
	s, _, _ := newSvc(t)
	cases := []struct {
		name string
		in   StashInput
		err  error
	}{
		{"otp seed", StashInput{Kind: KindLogin, Name: "Parcelo 2FA", Seed: new("GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ")}, nil},
		{"bad otp seed", StashInput{Kind: KindLogin, Name: "x", Seed: new("nope")}, ErrInvalid},
		{"env ref", StashInput{Kind: KindKey, Name: "Weather API key", Value: new("env:POPCAN_TEST_TOKEN")}, nil},
		{"bad env ref", StashInput{Kind: KindKey, Name: "x", Value: new("env:1 bad")}, ErrInvalid},
		{"relative file ref", StashInput{Kind: KindKey, Name: "x", Value: new("file:relative")}, ErrInvalid},
		{"bad slug", StashInput{Kind: KindKey, Name: "x", Slug: "Bad Slug"}, ErrInvalid},
		{"unknown kind", StashInput{Kind: "wallet", Name: "x"}, ErrInvalid},
		{"empty name", StashInput{Kind: KindKey, Name: "  "}, ErrInvalid},
	}
	got := map[string]StashEntry{}
	for _, c := range cases {
		e, err := s.Create(ctx, c.in, you)
		if !errors.Is(err, c.err) {
			t.Fatalf("%s: %v", c.name, err)
		}
		got[c.name] = e
	}
	code, err := s.OTP(ctx, got["otp seed"].ID)
	if err != nil || code.Code != "081804" || code.Period != 30 {
		t.Fatalf("otp %+v %v", code, err)
	}
	v, err := s.Reveal(ctx, got["env ref"].ID, you)
	if err != nil || v.Value != "from-env" || v.Ref != "env:POPCAN_TEST_TOKEN" || !v.Resolved {
		t.Fatalf("env ref %+v %v", v, err)
	}
	f := filepath.Join(t.TempDir(), "secret.txt")
	_ = os.WriteFile(f, []byte("from-file\n"), 0o600)
	e, err := s.Update(ctx, got["env ref"].ID, StashInput{Name: "Weather API key", Value: new("file:" + f)}, you)
	if err != nil {
		t.Fatal(err)
	}
	if r, _ := s.Resolve(ctx, e.Slug, StashActor{Kind: "skill", Name: "weather/run.ts"}); r != "from-file" {
		t.Fatalf("file ref %q", r)
	}
	if r, err := s.Resolve(ctx, got["otp seed"].Slug, StashActor{Kind: "agent"}); err != nil || r != "" {
		t.Fatalf("a login without a password gave %q %v", r, err)
	}
	for _, c := range []struct {
		slug string
		code string
		err  error
	}{{got["otp seed"].Slug, "081804", nil}, {e.Slug, "", ErrInvalid}, {"missing", "", ErrNotFound}} {
		o, err := s.OTPBySlug(ctx, c.slug, StashActor{Kind: "skill", Name: "demo"})
		if o.Code != c.code || !errors.Is(err, c.err) {
			t.Fatalf("otp by slug %s: %+v %v", c.slug, o, err)
		}
	}
	if _, err := s.Create(ctx, StashInput{Kind: KindKey, Name: "dup", Slug: e.Slug}, you); !errors.Is(err, ErrSlugTaken) {
		t.Fatal("duplicate slug")
	}
	e2, _ := s.Create(ctx, StashInput{Kind: KindKey, Name: "Weather API key"}, you)
	if e2.Slug != "weather-api-key-2" {
		t.Fatalf("slug %q", e2.Slug)
	}
	full, _ := s.Get(ctx, e.ID)
	if full.Changes != 4 || full.History[0].Change != "read" {
		t.Fatalf("history %+v", full.History)
	}
}

func TestCardAndPersonaHideSecrets(t *testing.T) {
	ctx := context.Background()
	s, _, _ := newSvc(t)
	c, err := s.Create(ctx, StashInput{
		Kind: KindCard, Name: "Travel card", Value: new("4000000000000002"), CVC: new("123"),
		Meta: &StashMeta{Card: &StashCard{Brand: "Example Pay", Last: "0002", Holder: "A TESTER", Expires: "08/29", AskFirst: true}},
	}, you)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(c)
	if strings.Contains(string(b), "4000000000000002") || strings.Contains(string(b), `"123"`) {
		t.Fatal("card secrets in the entry")
	}
	if !c.Meta.Card.AskFirst || c.Meta.Card.Last != "0002" {
		t.Fatalf("card meta %+v", c.Meta.Card)
	}
	p, _ := s.Create(ctx, StashInput{Kind: KindPersona, Name: "Home", Fields: []StashField{{Label: "Recipient", Value: "A Tester"}, {Label: "Door code", Value: "4711", Secret: true}}}, you)
	if len(p.Meta.Fields) != 2 || p.Meta.Fields[1].Value != "" || p.Meta.Fields[0].Value != "A Tester" {
		t.Fatalf("persona fields %+v", p.Meta.Fields)
	}
	p, _ = s.Update(ctx, p.ID, StashInput{Name: "Home", Fields: []StashField{{Label: "Recipient", Value: "B Tester"}, {Label: "Door code", Secret: true}}}, you)
	v, _ := s.Reveal(ctx, p.ID, you)
	if v.Fields[1].Value != "4711" || v.Fields[0].Value != "B Tester" {
		t.Fatalf("secret field lost on edit: %+v", v.Fields)
	}
}

func TestListAndImport(t *testing.T) {
	ctx := context.Background()
	s, _, _ := newSvc(t)
	csv := "name,url,username,password,totp\nShop,https://shop.example.com,me,pw1,\nMail,https://mail.example.org,me,pw2,GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ\n,,,,\n"
	r, err := s.Import(ctx, []byte(csv), you)
	if err != nil || r.Imported != 2 || r.Skipped != 1 {
		t.Fatalf("import %+v %v", r, err)
	}
	var names []string
	cursor := ""
	for {
		l, err := s.List(ctx, "", "", "", "", cursor, 1)
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range l.Items {
			names = append(names, it.Name)
		}
		if l.Total != 2 || l.Counts["code"] != 1 || l.Counts["password"] != 2 {
			t.Fatalf("counts %+v", l)
		}
		if l.Next == "" {
			break
		}
		cursor = l.Next
	}
	if strings.Join(names, ",") != "Mail,Shop" {
		t.Fatalf("order %v", names)
	}
	l, _ := s.List(ctx, "login", "password", "sho", "", "", 0)
	if len(l.Items) != 1 || l.Items[0].Slug != "shop" {
		t.Fatalf("filter %+v", l.Items)
	}
	if _, err := s.Create(ctx, StashInput{Kind: KindLogin, Name: "Bound", Apps: []string{"com.example.shop", "com.example.shop@10"}}, you); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, StashInput{Kind: KindLogin, Name: "BadApp", Apps: []string{"com.example.shop@0"}}, you); !errors.Is(err, ErrInvalid) {
		t.Fatal("expected invalid app target error")
	}
	if _, err := s.Create(ctx, StashInput{Kind: KindLogin, Name: "BadApp2", Apps: []string{"not-a-package"}}, you); !errors.Is(err, ErrInvalid) {
		t.Fatal("expected invalid package error")
	}
	for app, want := range map[string]int{"com.example.shop": 1, "com.example.shop@10": 1, "com.example": 0, "%": 0, `com.example.shop" OR 1=1`: 0} {
		l, err := s.List(ctx, "", "", "", app, "", 0)
		if err != nil || len(l.Items) != want {
			t.Fatalf("app %q: %+v %v", app, l.Items, err)
		}
	}
	if _, err := s.Import(ctx, []byte("a,b\n1,2\n"), you); !errors.Is(err, ErrInvalid) {
		t.Fatal("bad csv accepted")
	}
	if _, err := s.List(ctx, "", "", "", "", "%%%", 0); !errors.Is(err, ErrInvalid) {
		t.Fatal("bad cursor")
	}
}

type signIns struct{ at time.Time }

func (s signIns) SignedInAt(context.Context, string) (time.Time, error) { return s.at, nil }

func TestAPIRevealNeedsRecentOwnerSession(t *testing.T) {
	e := apitest.New(t)
	svc := New(e.Store, NewKeyring(KeyPath(t.TempDir())), time.Now, func(string) string { return "" })
	now := time.Unix(1_800_000_000, 0)
	si := &signIns{at: now.Add(-time.Minute)}
	Register(e.API, svc, si, func(context.Context) time.Duration { return 10 * time.Minute }, func() time.Time { return now })
	e.Start()
	e.Owner()
	code, body := e.Do(http.MethodPost, "/api/v1/stash", `{"kind":"login","name":"Shop","value":"pw-secret-value"}`)
	if code != 200 || strings.Contains(body, "pw-secret-value") {
		t.Fatalf("create %d %s", code, body)
	}
	var created StashEntry
	_ = json.Unmarshal([]byte(body), &created)
	if _, list := e.Do(http.MethodGet, "/api/v1/stash", ""); strings.Contains(list, "pw-secret-value") {
		t.Fatal("value in list")
	}
	if c, b := e.Do(http.MethodPost, "/api/v1/stash/"+created.ID+"/reveal", ""); c != 200 || !strings.Contains(b, "pw-secret-value") {
		t.Fatalf("recent reveal %d", c)
	}
	si.at = now.Add(-time.Hour)
	if c, _ := e.Do(http.MethodPost, "/api/v1/stash/"+created.ID+"/reveal", ""); c != http.StatusPreconditionRequired {
		t.Fatalf("stale session revealed: %d", c)
	}
	_, tok, _ := e.Auth.CreateAPIToken(context.Background(), "mcp", []string{"stash.*"})
	e.Token = tok
	si.at = now
	if c, _ := e.Do(http.MethodPost, "/api/v1/stash/"+created.ID+"/reveal", ""); c != 403 {
		t.Fatalf("token revealed: %d", c)
	}
	if c, _ := e.Do(http.MethodPost, "/api/v1/stash/import", `{"csv":"name,password\na,b\n"}`); c != 403 {
		t.Fatalf("token imported: %d", c)
	}
	if c, _ := e.Do(http.MethodPost, "/api/v1/stash", `{"kind":"key","name":"From agent","value":"x"}`); c != 200 {
		t.Fatalf("token create: %d", c)
	}
}

func TestSlugify(t *testing.T) {
	for in, want := range map[string]string{"Greenleaf login": "greenleaf-login", "  ": "entry", "Ünïcode!!": "n-code", strings.Repeat("a", 100): strings.Repeat("a", 56)} {
		if got := Slugify(in); got != want {
			t.Errorf("Slugify(%q)=%q", in, got)
		}
	}
}

func TestKeyringForget(t *testing.T) {
	p := filepath.Join(t.TempDir(), "stash.key")
	k := NewKeyring(p)
	a, err := k.Load()
	if err != nil {
		t.Fatal(err)
	}
	first := bytes.Clone(a)
	if err := k.Forget(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("key file kept")
	}
	b, _ := k.Load()
	if bytes.Equal(first, b) {
		t.Fatal("same key after Forget")
	}
	if err := k.Forget(); err != nil {
		t.Fatal(err)
	}
	if err := k.Forget(); err != nil {
		t.Fatal("second forget")
	}
}
