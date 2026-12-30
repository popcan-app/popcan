package vault

import (
	"bytes"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/store/db"
)

func overwrite(t *testing.T, s *Service, id, value string, by StashActor) {
	t.Helper()
	e, err := s.Get(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update(t.Context(), id, StashInput{Name: e.Name, Username: e.Username, Sites: e.Sites, Apps: e.Apps, Value: &value}, by); err != nil {
		t.Fatal(err)
	}
}

func earlierValues(t *testing.T, s *Service, id string) []string {
	t.Helper()
	list, err := s.Earlier(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, x := range list {
		v, err := s.RevealEarlier(t.Context(), id, x.ID, you)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, v.Value)
	}
	return out
}

func TestNobodyPushesOutAPasswordOfTheOwner(t *testing.T) {
	t.Parallel()
	s, _, _ := newSvc(t)
	e, err := s.Create(t.Context(), StashInput{Kind: KindLogin, Name: "Shop", Value: new("mine"), Access: AccessAll}, you)
	if err != nil {
		t.Fatal(err)
	}
	for i := range keepEarlier + 3 {
		overwrite(t, s, e.ID, "junk-"+strconv.Itoa(i), client)
	}
	for range keepHistory + 1 {
		if _, err := s.Resolve(t.Context(), e.Slug, StashActor{Kind: "agent", Name: "Scout"}); err != nil {
			t.Fatal(err)
		}
	}
	got := earlierValues(t, s, e.ID)
	if len(got) != keepEarlier+1 || got[len(got)-1] != "mine" || got[0] != "junk-"+strconv.Itoa(keepEarlier+1) {
		t.Fatalf("%d kept, the last %q", len(got), got[len(got)-1])
	}
}

func TestNewFieldsPushOutNothingOfTheOwner(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, _, _ := newSvc(t)
	e, err := s.Create(ctx, StashInput{Kind: KindLogin, Name: "Shop", Value: new("mine"), Access: AccessAll}, you)
	if err != nil {
		t.Fatal(err)
	}
	overwrite(t, s, e.ID, "", client)
	overwrite(t, s, e.ID, "mine again", you)
	overwrite(t, s, e.ID, "junk", client)
	for i := range keepEarlier + 3 {
		in := StashInput{Name: "Shop", Fields: []StashField{{Label: "F" + strconv.Itoa(i), Value: "junk"}}}
		if _, err := s.Update(ctx, e.ID, in, client); err != nil {
			t.Fatal(err)
		}
	}
	for i := range keepEarlier + 3 {
		overwrite(t, s, e.ID, "junk-"+strconv.Itoa(i), client)
	}
	got := earlierValues(t, s, e.ID)
	if !slices.Contains(got, "mine") || !slices.Contains(got, "mine again") || len(got) != keepEarlier+2 {
		t.Fatalf("%d kept: %q", len(got), got)
	}
}

func TestAnEarlierValueIsSealedInItsPlace(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, st, _ := newSvc(t)
	e, err := s.Create(ctx, StashInput{Kind: KindLogin, Name: "Shop", Value: new("first-password")}, you)
	if err != nil {
		t.Fatal(err)
	}
	overwrite(t, s, e.ID, "second-password", client)
	overwrite(t, s, e.ID, "third-password", client)
	rows, err := st.Q.StashEarlierOf(ctx, e.ID)
	if err != nil || len(rows) != 2 {
		t.Fatal(len(rows), err)
	}
	for _, r := range rows {
		if bytes.Contains(r.Sealed, []byte("password")) {
			t.Fatal("a value stored in plain form")
		}
	}
	if _, err := st.DB.ExecContext(ctx, "UPDATE stash_earlier SET sealed = ? WHERE id = ?", rows[0].Sealed, rows[1].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RevealEarlier(ctx, e.ID, rows[1].ID, you); !errors.Is(err, ErrKey) {
		t.Fatalf("a value moved to another change opened: %v", err)
	}
	other, err := s.Create(ctx, StashInput{Kind: KindLogin, Name: "Other", Value: new("x")}, you)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.BringBack(ctx, other.ID, rows[0].ID, you); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a value came to another entry: %v", err)
	}
	file, err := s.Export(ctx, you)
	if err != nil || strings.Contains(file.CSV, "second-password") {
		t.Fatal("an earlier value is in the export", err)
	}
	dup, err := s.Duplicate(ctx, e.ID, you)
	if err != nil || len(earlierValues(t, s, dup.ID)) != 0 {
		t.Fatal("a copy has the earlier values", err)
	}
}

func TestBringBackChangesOnlyWhatWasReplaced(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, _, _ := newSvc(t)
	const seed = "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"
	e, err := s.Create(ctx, StashInput{Kind: KindLogin, Name: "Shop", Value: new("first"), Fields: []StashField{{Label: "PIN", Value: "1234", Secret: true}, {Label: "Branch", Value: "North"}}}, you)
	if err != nil {
		t.Fatal(err)
	}
	overwrite(t, s, e.ID, "second", client)
	in := StashInput{Name: "Shop", Username: "alex", Seed: new(seed), Fields: []StashField{{Label: "PIN", Value: "9999", Secret: true}, {Label: "Branch", Value: "North"}}}
	if _, err := s.Update(ctx, e.ID, in, you); err != nil {
		t.Fatal(err)
	}
	list, err := s.Earlier(ctx, e.ID)
	if err != nil || len(list) != 2 || !slices.Equal(list[0].Parts, []string{usedField}) || !slices.Equal(list[0].Fields, []string{"PIN"}) || list[1].By != client {
		t.Fatalf("%+v %v", list, err)
	}
	for _, x := range list {
		if _, err := s.BringBack(ctx, e.ID, x.ID, you); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.Reveal(ctx, e.ID, you)
	if err != nil || got.Value != "first" || got.Seed != seed || got.Fields[0].Value != "1234" || len(got.Fields) != 2 {
		t.Fatalf("brought back: %d fields, %v", len(got.Fields), err)
	}
	if now, err := s.Get(ctx, e.ID); err != nil || now.Username != "alex" || !now.Password || !now.Code || now.Version != 5 {
		t.Fatalf("%+v %v", now.StashSummary, err)
	}
	if v := earlierValues(t, s, e.ID); !slices.Contains(v, "second") || slices.Contains(v, "first") {
		t.Fatal("what was replaced now is not kept, or what is back is kept twice")
	}
	for _, x := range must(s.Earlier(ctx, e.ID)) {
		if err := s.ForgetEarlier(ctx, e.ID, x.ID, you); err != nil {
			t.Fatal(err)
		}
	}
	if len(earlierValues(t, s, e.ID)) != 0 {
		t.Fatal("a deleted value is still there")
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func TestACardAndAKeyComeBackAsTheyWere(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, _, _ := newSvc(t)
	for kind, v := range map[Kind][2]string{KindCard: {"4242424242424242", "5555555555554444"}, KindKey: {"env:POPCAN_TEST_TOKEN", "plain"}} {
		e, err := s.Create(ctx, StashInput{Kind: kind, Name: "One", Value: &v[0]}, you)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Update(ctx, e.ID, StashInput{Name: "One", Value: &v[1], Meta: &e.Meta}, you); err != nil {
			t.Fatal(err)
		}
		back, err := s.BringBack(ctx, e.ID, must(s.Earlier(ctx, e.ID))[0].ID, you)
		if err != nil || back.Password || back.Ref != e.Ref || jsonOf(back.Meta) != jsonOf(e.Meta) {
			t.Fatalf("%s: %+v %v", kind, back, err)
		}
	}
}

func TestEveryWayToReplaceAPasswordKeepsIt(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, st, _ := newSvc(t)
	e, err := s.Create(ctx, StashInput{Kind: KindLogin, Name: "Shop", Username: "alex", Value: new("first"), Sites: []string{"shop.example"}}, you)
	if err != nil {
		t.Fatal(err)
	}
	in := SignIn{Name: "Shop", Username: "alex", Password: "typed", Site: "shop.example"}
	nothing := func(*db.Queries) error { return nil }
	broken := errors.New("broken")
	agent := StashActor{Kind: "agent", Name: "Scout"}
	if err := s.SaveSignIn(ctx, in, agent, nothing, func(*db.Queries, string, string) error { return broken }); !errors.Is(err, broken) {
		t.Fatal(err)
	}
	if got := earlierValues(t, s, e.ID); len(got) != 0 {
		t.Fatal("a change that did not happen left a value")
	}
	if err := s.SaveSignIn(ctx, in, agent, nothing, func(*db.Queries, string, string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if got := earlierValues(t, s, e.ID); !slices.Equal(got, []string{"first"}) {
		t.Fatalf("%d kept", len(got))
	}
	if err := s.Delete(ctx, e.ID, you); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Earlier(ctx, e.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if err := s.Purge(ctx, e.ID); err != nil {
		t.Fatal(err)
	}
	if rows := must(st.Q.StashEarlierOf(ctx, e.ID)); len(rows) != 0 {
		t.Fatal("an entry deleted for good left its earlier values")
	}

	own, err := s.Create(ctx, StashInput{Kind: KindKey, Name: "Mailbox", Value: new("a"), Own: true}, you)
	if err != nil {
		t.Fatal(err)
	}
	overwrite(t, s, own.ID, "b", you)
	if rows := must(st.Q.StashEarlierOf(ctx, own.ID)); len(rows) != 0 {
		t.Fatal("a value of Popcan itself was kept")
	}
}
