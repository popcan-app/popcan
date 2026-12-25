package vault

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
)

func persona() *StashPersona {
	return &StashPersona{
		Name:      "A Tester",
		Emails:    []StashPersonaItem{{ID: "e1", Value: "tester@example.com"}},
		Phones:    []StashPersonaItem{{ID: "p1", Value: "+1 555 0100", Sensitive: true}},
		Addresses: []StashPersonaAddress{{ID: "a1", Label: "Home", Street: "1 Example Way", City: "Testville", Sensitive: true}},
		Birthday:  "1990-04-01", BirthdaySensitive: true,
		Pickups:   []StashPersonaItem{{ID: "k1", Label: "Parcel service", Value: "Locker 12, Example Square"}, {ID: "k2", Value: "Locker 7"}},
		Preferred: "k2",
	}
}

func TestPersonaSealedAndBlanked(t *testing.T) {
	ctx := context.Background()
	s, st, _ := newSvc(t)
	e, err := s.Create(ctx, StashInput{Kind: KindPersona, Name: "Home", Persona: persona()}, you)
	if err != nil {
		t.Fatal(err)
	}
	var sealed []byte
	_ = st.DB.QueryRowContext(ctx, "SELECT sealed FROM stash_entries WHERE id = ?", e.ID).Scan(&sealed)
	if bytes.Contains(sealed, []byte("Example Way")) || bytes.Contains(sealed, []byte("tester@")) {
		t.Fatal("persona stored in plain form")
	}
	p := e.Persona
	if p == nil || p.Name != "A Tester" || p.Emails[0].Value != "tester@example.com" {
		t.Fatalf("persona %+v", p)
	}
	if p.Phones[0].Value != "" || p.Addresses[0].Street != "" || p.Addresses[0].Label != "Home" || p.Birthday != "" || p.Preferred != "k2" {
		t.Fatalf("sensitive values leaked or lost: %+v", p)
	}
	raw, _ := json.Marshal(e)
	if strings.Contains(string(raw), "0100") || strings.Contains(string(raw), "1990") {
		t.Fatal("sensitive value in the entry")
	}
	edit := *p
	edit.Name = "B Tester"
	edit.Preferred = "k1"
	if _, err := s.Update(ctx, e.ID, StashInput{Name: "Home", Persona: &edit}, you); err != nil {
		t.Fatal(err)
	}
	v, _ := s.Reveal(ctx, e.ID, you)
	if v.Persona == nil || v.Persona.Name != "B Tester" || v.Persona.Phones[0].Value != "+1 555 0100" ||
		v.Persona.Addresses[0].Street != "1 Example Way" || v.Persona.Birthday != "1990-04-01" || v.Persona.Preferred != "k1" {
		t.Fatalf("an edit with blank sensitive values lost them: %+v", v.Persona)
	}
	got, err := s.Resolve(ctx, e.Slug, StashActor{Kind: "skill", Name: "shop"})
	if err != nil || !strings.Contains(got, "1 Example Way") {
		t.Fatalf("resolve %v %q", err, got)
	}
}

func TestPersonaHostileInput(t *testing.T) {
	ctx := context.Background()
	s, _, _ := newSvc(t)
	e, _ := s.Create(ctx, StashInput{Kind: KindPersona, Name: "Home", Persona: persona()}, you)
	steal := StashPersona{
		Name:   "x",
		Phones: []StashPersonaItem{{ID: "e1", Sensitive: true}},
		Emails: []StashPersonaItem{{ID: "p1", Sensitive: false}},
	}
	if _, err := s.Update(ctx, e.ID, StashInput{Name: "Home", Persona: &steal}, you); err != nil {
		t.Fatal(err)
	}
	v, _ := s.Reveal(ctx, e.ID, you)
	if v.Persona.Phones[0].Value != "" || v.Persona.Emails[0].Value != "" {
		t.Fatalf("a value moved to another item or lost its sensitive flag: %+v", v.Persona)
	}
	many := make([]StashPersonaItem, 50)
	for i := range many {
		many[i] = StashPersonaItem{ID: "dup", Value: strings.Repeat("v", 2000) + "\u202e\x00"}
	}
	hostile := StashPersona{
		Name: strings.Repeat("n", 5000), Emails: many, Birthday: "1990-13-45", Pickups: many, Preferred: "missing",
		Addresses: []StashPersonaAddress{{ID: "../../etc", Street: "\x1b[31m"}},
	}
	got, err := s.Create(ctx, StashInput{Kind: KindPersona, Name: "Hostile", Persona: &hostile}, you)
	if err != nil {
		t.Fatal(err)
	}
	p := got.Persona
	if len(p.Emails) != maxPersonaItems || len(p.Pickups) != maxPersonaItems || p.Birthday != "" || p.Preferred != "" {
		t.Fatalf("caps not applied: %d %d %q %q", len(p.Emails), len(p.Pickups), p.Birthday, p.Preferred)
	}
	ids := map[string]bool{}
	for _, it := range p.Emails {
		if ids[it.ID] || !itemIDRe.MatchString(it.ID) || len([]rune(it.Value)) > 500 || strings.ContainsAny(it.Value, "\x00\u202e") {
			t.Fatalf("item not cleaned: %q %d", it.ID, len(it.Value))
		}
		ids[it.ID] = true
	}
	if !itemIDRe.MatchString(p.Addresses[0].ID) || strings.Contains(p.Addresses[0].Street, "\x1b") {
		t.Fatalf("address not cleaned: %+v", p.Addresses[0])
	}
	other, _ := s.Create(ctx, StashInput{Kind: KindKey, Name: "Key", Value: new("k"), Persona: persona()}, you)
	if other.Persona != nil {
		t.Fatal("persona kept on a non-persona entry")
	}
}

func TestCardNumberChecked(t *testing.T) {
	ctx := context.Background()
	s, _, _ := newSvc(t)
	for _, bad := range []string{"4111 1111 1111 1112", "1234", "4111-1111-1111-111a", strings.Repeat("4", 25)} {
		if _, err := s.Create(ctx, StashInput{Kind: KindCard, Name: "Bad", Value: new(bad)}, you); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%q accepted: %v", bad, err)
		}
	}
	e, err := s.Create(ctx, StashInput{Kind: KindCard, Name: "Card", Value: new("5555 5555 5555 4444"), Meta: &StashMeta{Card: &StashCard{Last: "9999", Holder: "A TESTER"}}}, you)
	if err != nil {
		t.Fatal(err)
	}
	if e.Meta.Card.Last != "4444" || e.Meta.Card.Brand != "Mastercard" || e.Meta.Card.Holder != "A TESTER" {
		t.Fatalf("card %+v", e.Meta.Card)
	}
	v, _ := s.Reveal(ctx, e.ID, you)
	if v.Value != "5555555555554444" {
		t.Fatalf("number not stored as digits: %q", v.Value)
	}
	e, _ = s.Update(ctx, e.ID, StashInput{Name: "Card", Value: new("4111111111111111")}, you)
	if e.Meta.Card.Last != "1111" || e.Meta.Card.Holder != "A TESTER" {
		t.Fatalf("new number not reflected: %+v", e.Meta.Card)
	}
}

func TestDuplicate(t *testing.T) {
	e := apitest.New(t)
	svc := New(e.Store, NewKeyring(KeyPath(t.TempDir())), time.Now, func(string) string { return "" })
	now := time.Unix(1_800_000_000, 0)
	Register(e.API, svc, &signIns{at: now}, func(context.Context) time.Duration { return 10 * time.Minute }, func() time.Time { return now })
	e.Start()
	e.Owner()
	ctx := context.Background()
	src, _ := svc.Create(ctx, StashInput{Kind: KindLogin, Name: "Shop", Value: new("pw-secret-value"), Sites: []string{"shop.example.com"}}, you)
	code, body := e.Do(http.MethodPost, "/api/v1/stash/"+src.ID+"/duplicate", "")
	if code != 200 || strings.Contains(body, "pw-secret-value") {
		t.Fatalf("duplicate %d %s", code, body)
	}
	var cp StashEntry
	_ = json.Unmarshal([]byte(body), &cp)
	if cp.ID == src.ID || cp.Slug != "shop-2" || cp.Name != "Shop copy" || len(cp.Sites) != 1 || cp.History[0].Summary != "Duplicated" {
		t.Fatalf("copy %+v", cp)
	}
	if v, _ := svc.Reveal(ctx, cp.ID, you); v.Value != "pw-secret-value" {
		t.Fatal("sealed value not copied")
	}
	if c, _ := e.Do(http.MethodPost, "/api/v1/stash/stash_missing/duplicate", ""); c != 404 {
		t.Fatalf("missing entry: %d", c)
	}
	_, tok, _ := e.Auth.CreateAPIToken(ctx, "mcp", []string{"stash.*"})
	e.Token = tok
	if c, _ := e.Do(http.MethodPost, "/api/v1/stash/"+src.ID+"/duplicate", ""); c != 403 {
		t.Fatalf("a token copied an entry: %d", c)
	}
}

func FuzzCleanPersona(f *testing.F) {
	f.Add(`{"name":"A","emails":[{"id":"e1","value":"a@example.com","sensitive":true}],"preferred":"e1"}`)
	f.Add("{\"addresses\":[{\"id\":\"../x\",\"street\":\"\u202e\"}],\"birthday\":\"2000-02-30\"}")
	f.Fuzz(func(t *testing.T, raw string) {
		var p StashPersona
		if json.Unmarshal([]byte(raw), &p) != nil {
			return
		}
		c := cleanPersona(p)
		if len(c.Emails) > maxPersonaItems || len(c.Pickups) > maxPersonaItems || len(c.Addresses) > maxPersonaItems {
			t.Fatal("cap")
		}
		b := blankPersona(mergePersona(c, &c))
		for _, it := range b.Phones {
			if it.Sensitive && it.Value != "" {
				t.Fatal("sensitive value kept")
			}
		}
	})
}

func FuzzCardDigits(f *testing.F) {
	f.Add("4111 1111 1111 1111")
	f.Add("2200-0000-0000-0004")
	f.Fuzz(func(t *testing.T, v string) {
		d, ok := cardDigits(v)
		if ok && (len(d) < 12 || len(d) > 19 || !luhn(d) || cardBrand(d) == "\x00") {
			t.Fatal(d)
		}
	})
}

func TestAPersonaHasNoPlainFields(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, _, _ := newSvc(t)
	fields := []StashField{{Label: "Door code", Value: "4711"}}
	for name, in := range map[string]StashInput{
		"fields alone": {Kind: KindPersona, Name: "Home", Fields: fields},
		"nothing":      {Kind: KindPersona, Name: "Home"},
		"both":         {Kind: KindPersona, Name: "Home", Persona: persona(), Fields: fields},
	} {
		if e, err := s.Create(ctx, in, you); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %+v %v", name, e, err)
		}
	}
	e, err := s.Create(ctx, StashInput{Kind: KindPersona, Name: "Home", Persona: persona()}, you)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update(ctx, e.ID, StashInput{Name: "Home", Fields: fields}, you); !errors.Is(err, ErrInvalid) {
		t.Errorf("an edit: %v", err)
	}
}
