package vault

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
)

var (
	client  = StashActor{Kind: byClient, Name: "tok_a"}
	another = StashActor{Kind: byClient, Name: "tok_b"}
)

func TestAClientChangesOnlyTheRulesOfItsOwnEntries(t *testing.T) {
	ctx := t.Context()
	s, _, _ := newSvc(t)
	entry := func(by StashActor) StashEntry {
		in := StashInput{Kind: KindLogin, Name: "Shop", Username: "me", Value: new("one"), Sites: []string{"shop.example"}, Apps: []string{"com.example.shop"}}
		e, err := s.Create(ctx, in, by)
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	same := func(e StashEntry) StashInput {
		m := e.Meta
		return StashInput{Kind: e.Kind, Name: e.Name, Slug: e.Slug, Username: e.Username, Access: e.Access, Meta: &m, Sites: e.Sites, Apps: e.Apps}
	}
	changes := map[string]func(*StashInput){
		"another site": func(in *StashInput) { in.Sites = []string{"evil.example"} },
		"no site":      func(in *StashInput) { in.Sites = nil },
		"another app":  func(in *StashInput) { in.Apps = append(in.Apps, "com.example.evil") },
		"access":       func(in *StashInput) { in.Access = AccessAll },
		"slug":         func(in *StashInput) { in.Slug = "elsewhere" },
	}
	for _, made := range []StashActor{you, another} {
		e := entry(made)
		for name, change := range changes {
			in := same(e)
			change(&in)
			if _, err := s.Update(ctx, e.ID, in, client); !errors.Is(err, ErrOwner) {
				t.Errorf("%s of an entry by %s: %v", name, made.Kind, err)
			}
		}
		in := same(e)
		in.Value, in.Note = new("two"), "changed after a rotation"
		got, err := s.Update(ctx, e.ID, in, client)
		if err != nil || got.Note != in.Note || got.By != made || got.Access != AccessAsk {
			t.Fatalf("a new value: %+v %v", got, err)
		}
		in.Sites = []string{"evil.example"}
		if _, err := s.Update(ctx, e.ID, in, client); !errors.Is(err, ErrOwner) {
			t.Fatalf("an edit made the entry the client's own: %v", err)
		}
	}
	mine := entry(client)
	for name, change := range changes {
		in := same(mine)
		change(&in)
		if name == "slug" {
			in.Slug = "mine"
		}
		if _, err := s.Update(ctx, mine.ID, in, client); err != nil {
			t.Errorf("%s of its own entry: %v", name, err)
		}
	}
	if e, err := s.Update(ctx, mine.ID, same(mine), you); err != nil || e.By != you {
		t.Fatalf("%+v %v", e.By, err)
	}
	in := same(mine)
	in.Sites = []string{"evil.example"}
	if _, err := s.Update(ctx, mine.ID, in, client); !errors.Is(err, ErrOwner) {
		t.Fatalf("an entry the owner took over: %v", err)
	}
}

func TestAClientDoesNotChangeTheFaceOfACard(t *testing.T) {
	ctx := t.Context()
	s, _, _ := newSvc(t)
	e, err := s.Create(ctx, StashInput{Kind: KindCard, Name: "Card", Value: new("4242424242424242")}, you)
	if err != nil {
		t.Fatal(err)
	}
	m := e.Meta
	if _, err := s.Update(ctx, e.ID, StashInput{Name: "Card", Meta: &m}, client); err != nil {
		t.Fatal(err)
	}
	loose := *m.Card
	loose.Holder = "SOMEBODY ELSE"
	m.Card = &loose
	if _, err := s.Update(ctx, e.ID, StashInput{Name: "Card", Meta: &m}, client); !errors.Is(err, ErrOwner) {
		t.Fatal(err)
	}
}

func TestAClientDeletesOnlyWhatItMade(t *testing.T) {
	ctx := t.Context()
	s, _, _ := newSvc(t)
	for name, c := range map[string]struct {
		kind Kind
		made StashActor
		by   StashActor
		want error
	}{
		"the owner's":        {KindKey, you, client, ErrOwner},
		"another client's":   {KindKey, another, client, ErrOwner},
		"its own":            {KindKey, client, client, nil},
		"its own passkey":    {KindLogin, client, client, ErrOwner},
		"the owner's by you": {KindLogin, you, you, nil},
		"a client's by you":  {KindKey, client, you, nil},
	} {
		e, err := s.Create(ctx, StashInput{Kind: c.kind, Name: name, Value: new("v")}, c.made)
		if err != nil {
			t.Fatal(name, err)
		}
		if c.kind == KindLogin {
			if _, err := s.CreatePasskey(ctx, createReq("example.com", algES256), e.ID, c.made); err != nil {
				t.Fatal(name, err)
			}
		}
		if err := s.DeleteBy(ctx, e.ID, c.by); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := s.Get(ctx, e.ID); (err == nil) != (c.want != nil) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := s.DeleteBy(ctx, "stash_missing", client); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestOnlyTheOwnerSetsReferences(t *testing.T) {
	ctx := t.Context()
	s, _, _ := newSvc(t)
	for _, by := range []StashActor{client, {Kind: "agent", Name: "a"}, {Kind: "task", Name: "t"}, {Kind: "skill", Name: "s"}, {}} {
		for _, ref := range []string{"env:HOME", "file:/etc/hostname"} {
			if _, err := s.Create(ctx, StashInput{Kind: KindKey, Name: "x", Value: &ref}, by); !errors.Is(err, ErrOwner) {
				t.Errorf("%s created %s: %v", by.Kind, ref, err)
			}
			e, err := s.Create(ctx, StashInput{Kind: KindKey, Name: "x", Value: new("v")}, by)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.Update(ctx, e.ID, StashInput{Name: "x", Value: &ref}, by); !errors.Is(err, ErrOwner) {
				t.Errorf("%s changed to %s: %v", by.Kind, ref, err)
			}
		}
	}
	e, err := s.Create(ctx, StashInput{Kind: KindKey, Name: "ref", Value: new("env:POPCAN_TEST_TOKEN")}, you)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update(ctx, e.ID, StashInput{Name: "ref", Value: new("mine")}, client); !errors.Is(err, ErrOwner) {
		t.Fatalf("a client replaced a reference: %v", err)
	}
}

func TestALiteralValueIsNoReference(t *testing.T) {
	ctx := t.Context()
	s, _, _ := newSvc(t)
	e, err := s.Create(ctx, StashInput{Kind: KindKey, Name: "x", Value: new("file:/etc/hostname"), Literal: true}, you)
	if err != nil || e.IsRef {
		t.Fatal(e.IsRef, err)
	}
	if v, err := s.Resolve(ctx, e.Slug, you); err != nil || v != "file:/etc/hostname" {
		t.Fatal(v, err)
	}
	if _, err := s.Import(ctx, []byte("name,url,username,password\nShop,https://shop.example,me,env:POPCAN_TEST_TOKEN\n"), you); err != nil {
		t.Fatal(err)
	}
	if v, err := s.Resolve(ctx, "shop", you); err != nil || v != "env:POPCAN_TEST_TOKEN" {
		t.Fatal(v, err)
	}
}

func TestReferencesNeverReachTheDataFolder(t *testing.T) {
	ctx := t.Context()
	s, _, data := newSvc(t)
	if _, err := s.keys.Load(); err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	write := func(path, text string) string {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	link := func(to, name string) string {
		t.Helper()
		p := filepath.Join(out, name)
		if err := os.Symlink(to, p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	seed := "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"
	secretFile := write(filepath.Join(data, "backups", "backup.key"), seed)
	fine := write(filepath.Join(out, "token"), "fine")
	folder := link(data, "folder")
	for _, p := range []string{
		KeyPath(data), secretFile, out + "/../" + filepath.Base(out) + "/folder/stash.key",
		link(secretFile, "file"), filepath.Join(folder, "backups", "backup.key"), link(filepath.Join(out, "file"), "twice"),
		filepath.Join(out, "missing"),
	} {
		e, err := s.Create(ctx, StashInput{Kind: KindLogin, Name: "x", Seed: new("file:" + p)}, you)
		if err != nil {
			t.Fatal(err)
		}
		if v, err := s.Reveal(ctx, e.ID, you); err != nil || v.Resolved || v.Seed != "" {
			t.Errorf("revealed %s: %v", p, err)
		}
		if _, err := s.OTP(ctx, e.ID); !errors.Is(err, ErrUnresolved) {
			t.Errorf("code of %s: %v", p, err)
		}
		if _, err := s.OTPBySlug(ctx, e.Slug, 0, you); !errors.Is(err, ErrUnresolved) {
			t.Errorf("resolved %s: %v", p, err)
		}
		if _, err := s.AutofillReveal(ctx, e.ID, AutofillWant{Code: true}, Place{}, []StashActor{you}); err == nil {
			t.Errorf("filled %s", p)
		}
		if _, err := s.Part(ctx, e.ID, PartCode); err == nil {
			t.Errorf("typed %s", p)
		}
	}
	moving := link(fine, "moving")
	e, err := s.Create(ctx, StashInput{Kind: KindKey, Name: "moving", Value: new("file:" + moving)}, you)
	if err != nil {
		t.Fatal(err)
	}
	if v, err := s.Resolve(ctx, e.Slug, you); err != nil || v != "fine" {
		t.Fatal(v, err)
	}
	if err := os.Remove(moving); err != nil {
		t.Fatal(err)
	}
	link(secretFile, "moving")
	if _, err := s.Resolve(ctx, e.Slug, you); !errors.Is(err, ErrUnresolved) {
		t.Fatalf("a link that moved: %v", err)
	}
}

func TestTheAPIAsksWhoMadeAnEntry(t *testing.T) {
	e := apitest.New(t)
	svc := New(e.Store, NewKeyring(KeyPath(t.TempDir())), time.Now, func(string) string { return "from-env" })
	Register(e.API, svc, signIns{time.Now()}, nil, time.Now)
	e.Start()
	owner := e.Owner()
	make := func(body string) StashEntry {
		t.Helper()
		code, b := e.Do(http.MethodPost, "/api/v1/stash", body)
		var out StashEntry
		if err := json.Unmarshal([]byte(b), &out); code != http.StatusOK || err != nil {
			t.Fatal(code, b, err)
		}
		return out
	}
	theirs := make(`{"kind":"login","name":"Bank","value":"v","sites":["bank.example"]}`)
	_, tok, err := e.Auth.CreateAPIToken(t.Context(), "bot", []string{"*"})
	if err != nil {
		t.Fatal(err)
	}
	e.Token = tok
	mine := make(`{"kind":"login","name":"Shop","value":"v","sites":["shop.example"]}`)
	for _, c := range []struct {
		method, path, body string
		want               int
	}{
		{http.MethodPost, "", `{"kind":"key","name":"x","value":"env:HOME"}`, 403},
		{http.MethodPost, "", `{"kind":"key","name":"x","value":"file:/etc/passwd"}`, 403},
		{http.MethodPut, "/" + theirs.ID, `{"kind":"login","version":1,"name":"Bank","sites":["evil.example"]}`, 403},
		{http.MethodPut, "/" + theirs.ID, `{"kind":"login","version":1,"name":"Bank","sites":["bank.example"],"value":"w"}`, 200},
		{http.MethodPut, "/" + theirs.ID, `{"kind":"login","version":1,"name":"Bank","sites":["bank.example"],"note":"late"}`, 412},
		{http.MethodPut, "/" + theirs.ID, `{"kind":"login","name":"Bank","sites":["bank.example"]}`, 422},
		{http.MethodDelete, "/" + theirs.ID, "", 403},
		{http.MethodPut, "/" + mine.ID, `{"kind":"login","version":1,"name":"Shop","sites":["store.example"]}`, 200},
		{http.MethodDelete, "/" + mine.ID, "", 204},
	} {
		if code, b := e.Do(c.method, "/api/v1/stash"+c.path, c.body); code != c.want || strings.Contains(b, "from-env") {
			t.Errorf("%s %s %s: %d %s", c.method, c.path, c.body, code, b)
		}
	}
	e.Token = owner
	if code, b := e.Do(http.MethodDelete, "/api/v1/stash/"+theirs.ID, ""); code != http.StatusNoContent {
		t.Fatal(code, b)
	}
}

func TestWhatTheOwnerTypesStaysOutOfAClientsEntry(t *testing.T) {
	ctx := t.Context()
	s, _, _ := newSvc(t)
	in := StashInput{Kind: KindLogin, Name: "Shop", Username: "kim", Value: new("old"), Sites: []string{"shop.example", "elsewhere.example"}, Access: AccessAll}
	theirs, err := s.Create(ctx, in, client)
	if err != nil {
		t.Fatal(err)
	}
	typed := SignIn{Name: "Shop", Username: "kim", Password: "typed", Site: "shop.example"}
	_, id, err := s.signInForTest(ctx, typed)
	if err != nil || id == theirs.ID {
		t.Fatalf("%s: %v", id, err)
	}
	if v, err := s.Part(ctx, theirs.ID, PartPassword); err != nil || v != "old" {
		t.Fatalf("the client's entry holds %q: %v", v, err)
	}
	typed.Password = "typed again"
	if _, again, err := s.signInForTest(ctx, typed); err != nil || again != id {
		t.Fatalf("the owner's own entry was not renewed: %v", err)
	}
}
