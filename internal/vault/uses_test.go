package vault

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/declare"
	"github.com/popcan-app/popcan/internal/store/db"
)

func TestTheHistorySaysWhatWasUsedAndWhere(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, _, _ := newSvc(t)
	skill := StashActor{Kind: "skill", Name: "find-a-train"}
	e := addLogin(t, s, StashInput{Name: "RailGo", Slug: "railgo", Username: "ada", Value: new("hush"), Seed: new(testSeed), Access: AccessAll, Apps: []string{"com.example.rail"}})
	if e.LastUse != nil {
		t.Fatalf("%+v", e.LastUse)
	}
	if _, err := s.Reveal(ctx, e.ID, you); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get(ctx, e.ID); got.LastUse != nil || !slices.Equal(got.History[0].Used, []string{PartPassword}) {
		t.Fatalf("a look of the owner is a use: %+v %+v", got.LastUse, got.History[0])
	}
	rail := Place{App: "com.example.rail"}
	for _, c := range []struct {
		do   func() error
		used string
		at   Place
	}{
		{func() error { _, err := s.OTPBySlug(ctx, "railgo", 0, skill); return err }, PartCode, Place{}},
		{func() error { _, err := s.Resolve(ctx, "railgo", skill); return err }, PartPassword, Place{}},
		{func() error { s.Typed(ctx, e.ID, PartLogin, rail, skill); return nil }, PartLogin, rail},
		{func() error { s.Typed(ctx, e.ID, "card number", Place{Site: "rail.example"}, skill); return nil }, "field", Place{Site: "rail.example"}},
		{func() error {
			sec, err := s.AutofillReveal(ctx, e.ID, AutofillWant{Code: true}, rail, []StashActor{skill})
			return errors.Join(err, s.AutofillDone(ctx, sec.Notes, true))
		}, PartCode, rail},
	} {
		if err := c.do(); err != nil {
			t.Fatal(err)
		}
		got, err := s.Get(ctx, e.ID)
		if err != nil || got.LastUse == nil || !slices.Equal(got.LastUse.Used, []string{c.used}) || got.LastUse.App != c.at.App || got.LastUse.Site != c.at.Site || got.LastUse.By != skill ||
			!slices.Equal(got.History[0].Used, []string{c.used}) || got.History[0].App != c.at.App {
			t.Fatalf("want %s at %+v: %+v %v", c.used, c.at, got.LastUse, err)
		}
		if raw, _ := json.Marshal(got); strings.Contains(string(raw), "hush") {
			t.Fatal("a value in the entry")
		}
	}
}

func TestTheWholeHistoryIsThere(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, _, _ := newSvc(t)
	e := addLogin(t, s, StashInput{Name: "A", Value: new("x")})
	for range 80 {
		s.Typed(ctx, e.ID, PartPassword, Place{}, you)
	}
	if got, err := s.Get(ctx, e.ID); err != nil || len(got.History) != 81 || got.Changes != 81 {
		t.Fatalf("%d of %d %v", len(got.History), got.Changes, err)
	}
}

func TestAnImportSaysSo(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, _, _ := newSvc(t)
	if _, err := s.Import(ctx, []byte("name,url,username,password\nShop,https://shop.example,ada,pw\n"), you); err != nil {
		t.Fatal(err)
	}
	l, _ := s.List(ctx, "", "", "", "", "", 0)
	if e, err := s.Get(ctx, l.Items[0].ID); err != nil || e.History[0].Change != "import" {
		t.Fatalf("%+v %v", e.History, err)
	}
}

func TestOnlyALoginWithCodesHasALineForSkills(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, _, _ := newSvc(t)
	for want, in := range map[string]StashInput{
		`const { code } = await codes.totp("coded")`: {Kind: KindLogin, Name: "Coded", Seed: new(testSeed)},
		"": {Kind: KindNote, Name: "Door", Value: new("left")},
	} {
		if e, err := s.Create(ctx, in, you); err != nil || e.Snippet != want || e.Kind != in.Kind {
			t.Errorf("%s: %q %v", in.Name, e.Snippet, err)
		}
	}
}

func TestAnEntryNamesWhoUsesItAndItsAlias(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, st, _ := newSvc(t)
	coded := addLogin(t, s, StashInput{Name: "Rail", Slug: "rail", Username: "Rail.k4@alias.example", Seed: new(testSeed)})
	free := addLogin(t, s, StashInput{Name: "Free", Value: new("x")})
	if err := s.SyncSlots(ctx, map[string]declare.Declared{"trains": {Slots: []declare.DeclaredSlot{account("rail", "login")}}}); err != nil {
		t.Fatal(err)
	}
	if err := s.LinkSlot(ctx, "rail", 0, coded.ID); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO skill_approvals (slug, name, tree_hash, needs, approved_at) VALUES ('codes', 'f', 'h', '["stash.otp:rail"]', 1), ('others', 'f', 'h', '["stash.otp:railing"]', 1)`,
		`INSERT INTO mcp_services (id, name, title, tools, per_minute, per_day, sends_per_day, created_at, updated_at) VALUES
			('1', 'timetable', 'Timetable', '[{"name":"a","function":"trains#find"}]', 1, 1, 1, 1, 1), ('2', 'other', 'Other', '[{"name":"a","function":"others#f"}]', 1, 1, 1, 1, 1)`,
	} {
		if _, err := st.DB.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.Q.AliasSiteSet(ctx, db.AliasSiteSetParams{Site: "rail.example", Address: "rail.k4@alias.example", Service: "addy", CreatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	e, err := s.Get(ctx, coded.ID)
	if err != nil || !slices.Equal(e.Skills, []string{"codes", "trains"}) || !slices.Equal(e.Services, []StashService{{"timetable", "Timetable"}}) {
		t.Fatalf("%v %v %v", e.Skills, e.Services, err)
	}
	if e.Alias == nil || e.Alias.Service != "addy" || e.Alias.Site != "rail.example" {
		t.Fatalf("%+v", e.Alias)
	}
	if e, err := s.Get(ctx, free.ID); err != nil || len(e.Skills) != 0 || len(e.Services) != 0 || e.Alias != nil {
		t.Fatalf("%+v %v", e, err)
	}
}

func TestDuplicatesSayWhatDiffersAndWhatStopsThem(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, _, _ := newSvc(t)
	sites := func(from, n int) []string {
		out := []string{"shop.example"}
		for i := range n - 1 {
			out = append(out, fmt.Sprintf("s%d.example", from+i))
		}
		return out
	}
	a := addLogin(t, s, StashInput{Name: "A", Username: "ada", Value: new("one"), Seed: new(testSeed), Sites: sites(0, 20), Access: AccessAll})
	b := addLogin(t, s, StashInput{Name: "B", Username: "ada", Value: new("two"), Seed: new("JBSWY3DPEHPK3PXQ"), Sites: sites(100, 20)})
	s.Typed(ctx, b.ID, PartPassword, Place{App: "com.example.shop"}, you)
	l, err := s.Alike(ctx)
	if err != nil || len(l) != 1 || !slices.Equal(l[0].Differs, []string{PartPassword, PartCode}) || l[0].Cannot != "too-many-sites" {
		t.Fatalf("%+v %v", l, err)
	}
	sides := map[string]StashSide{l[0].Into.ID: l[0].Into, l[0].From.ID: l[0].From}
	if sides[a.ID].Access != AccessAll || sides[b.ID].Access != AccessAsk || sides[a.ID].LastUse != nil || sides[b.ID].LastUse == nil || len(sides[b.ID].Sites) != 20 {
		t.Fatalf("%+v", sides)
	}
	var full *JoinError
	if _, err := s.Join(ctx, a.ID, b.ID, true, "", you); !errors.As(err, &full) || full.Reason != "too-many-sites" || !errors.Is(err, ErrFull) {
		t.Fatal(err)
	}
	if _, err := s.Update(ctx, b.ID, StashInput{Name: "B", Username: "ada", Sites: sites(0, 1)}, you); err != nil {
		t.Fatal(err)
	}
	got, err := s.Join(ctx, a.ID, b.ID, true, "Shop", you)
	if err != nil || got.Name != "Shop" || len(got.Parts) != 1 || got.Parts[0].JoinedAt == 0 || !got.Parts[0].Stricter || got.Parts[0].Access != AccessAsk {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := s.TakeOut(ctx, a.ID, b.ID, you); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get(ctx, a.ID); got.Name != "A" {
		t.Fatalf("the name a join gave stayed: %q", got.Name)
	}
}

func TestDeletingEverythingNeedsTheOwnerNowAndLeavesPopcansOwn(t *testing.T) {
	a := apitest.New(t)
	s := New(a.Store, NewKeyring(KeyPath(t.TempDir())), func() time.Time { return time.Unix(1_800_000_000, 0) }, func(string) string { return "" })
	ctx := t.Context()
	now := time.Unix(1_800_000_000, 0)
	in := &signIns{at: now.Add(-time.Hour)}
	Register(a.API, s, in, func(context.Context) time.Duration { return 10 * time.Minute }, func() time.Time { return now })
	a.Start()
	a.Owner()
	addLogin(t, s, StashInput{Name: "A", Username: "ada", Value: new("one"), Sites: []string{"shop.example"}})
	base := addLogin(t, s, StashInput{Name: "B", Value: new("two")})
	part := addLogin(t, s, StashInput{Name: "C", Seed: new(testSeed)})
	bin := addLogin(t, s, StashInput{Name: "D", Value: new("three")})
	if _, err := s.Join(ctx, base.ID, part.ID, false, "", you); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, bin.ID, you); err != nil {
		t.Fatal(err)
	}
	own, err := s.Create(ctx, StashInput{Kind: KindKey, Name: "Mail", Value: new("own"), Own: true}, you)
	if err != nil {
		t.Fatal(err)
	}
	told := 0
	s.OnPasskeyChange(func() { told++ })
	if c, _ := a.Do(http.MethodDelete, "/api/v1/stash", ""); c != 428 || s.Count(ctx) != 2 {
		t.Fatalf("without a fresh sign-in: %d", c)
	}
	in.at = now
	owner := a.Token
	_, tok, _ := a.Auth.CreateAPIToken(ctx, "agent", []string{"stash.read", "stash.write"})
	a.Token = tok
	if c, _ := a.Do(http.MethodDelete, "/api/v1/stash", ""); c != 403 || s.Count(ctx) != 2 {
		t.Fatalf("a token: %d", c)
	}
	a.Token = owner
	if c, body := a.Do(http.MethodDelete, "/api/v1/stash", ""); c != 200 || !strings.Contains(body, `"deleted":4`) {
		t.Fatalf("%d %s", c, body)
	}
	left, _ := s.Deleted(ctx)
	if v, err := s.ReadFor(ctx, own.ID, "Mail"); err != nil || v != "own" || s.Count(ctx) != 0 || len(left) != 0 || told != 1 {
		t.Fatalf("%q %v, %d deleted, told %d", v, err, len(left), told)
	}
}

func TestASearchFindsTheLoginNameTheSiteAndTheApp(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, _, _ := newSvc(t)
	want := addLogin(t, s, StashInput{Name: "Trains", Username: "ada", Email: "ada@post.example", Value: new("hush"), Sites: []string{"railgo.example"}, Apps: []string{"com.example.rail"}})
	addLogin(t, s, StashInput{Name: "Other", Username: "bob", Value: new("x")})
	for q, n := range map[string]int{"TRAIN": 1, "ada": 1, "post.ex": 1, "RailGo": 1, "example.rail": 1, "hush": 0} {
		l, err := s.List(ctx, "", "", q, "", "", 0)
		if err != nil || len(l.Items) != n || n == 1 && l.Items[0].ID != want.ID {
			t.Errorf("%q: %d %v", q, len(l.Items), err)
		}
	}
}

func TestATokenIsNotToldTheOwnersServicesAndAliases(t *testing.T) {
	a := apitest.New(t)
	s := New(a.Store, NewKeyring(KeyPath(t.TempDir())), time.Now, func(string) string { return "" })
	Register(a.API, s, &signIns{}, func(context.Context) time.Duration { return time.Minute }, time.Now)
	a.Start()
	a.Owner()
	ctx := t.Context()
	e := addLogin(t, s, StashInput{Name: "Rail", Slug: "rail", Username: "rail.k4@alias.example", Seed: new(testSeed)})
	if err := a.Store.Q.AliasSiteSet(ctx, db.AliasSiteSetParams{Site: "rail.example", Address: "rail.k4@alias.example", Service: "addy", CreatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO skill_approvals (slug, name, tree_hash, needs, approved_at) VALUES ('trains', 'f', 'h', '["stash.otp:rail"]', 1)`,
		`INSERT INTO mcp_services (id, name, title, tools, per_minute, per_day, sends_per_day, created_at, updated_at) VALUES ('1', 'timetable', 'Timetable', '[{"name":"a","function":"trains#f"}]', 1, 1, 1, 1, 1)`,
	} {
		if _, err := a.Store.DB.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	get := func() StashEntry {
		t.Helper()
		var got StashEntry
		c, body := a.Do(http.MethodGet, "/api/v1/stash/"+e.ID, "")
		if err := json.Unmarshal([]byte(body), &got); c != 200 || err != nil {
			t.Fatalf("%d %s", c, body)
		}
		return got
	}
	if got := get(); len(got.Services) != 1 || got.Alias == nil {
		t.Fatalf("the owner: %+v %+v", got.Services, got.Alias)
	}
	_, a.Token, _ = a.Auth.CreateAPIToken(ctx, "agent", []string{"stash.read"})
	if got := get(); got.Services == nil || len(got.Services) != 0 || got.Alias != nil || len(got.Skills) != 1 {
		t.Fatalf("a token: %+v %+v", got.Services, got.Alias)
	}
}
