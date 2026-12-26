package vault

import (
	"errors"
	"slices"
	"testing"
	"time"
)

func TestAutofillKeepsToTheReaders(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, _, _ := newSvc(t)
	pw := "s3cret-value"
	e, err := s.Create(ctx, StashInput{Kind: KindLogin, Name: "Example", Value: &pw, Apps: []string{"com.example"}, Access: AccessAsk}, you)
	if err != nil {
		t.Fatal(err)
	}
	agent := StashActor{Kind: "agent", Name: "Helper"}
	for _, by := range [][]StashActor{nil, {{Kind: "mcp"}}, {{Kind: "skill"}}, {{Kind: "task"}}, {agent}, {you, agent}} {
		if got, err := s.AutofillReveal(ctx, e.ID, AutofillWant{Login: true, Password: true}, Place{}, by); !errors.Is(err, ErrClosed) || got.Password != "" {
			t.Fatalf("%+v: err=%v", by, err)
		}
	}
	if _, err := s.Update(ctx, e.ID, StashInput{Name: "Example", Apps: e.Apps, Access: AccessAll}, you); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AutofillReveal(ctx, e.ID, AutofillWant{Login: true, Password: true}, Place{}, []StashActor{agent, {Kind: "stranger"}}); !errors.Is(err, ErrClosed) {
		t.Fatalf("a stranger: %v", err)
	}
	filled := func() (n int) {
		if err := s.AutofillFilled(ctx, s.now().Add(-time.Hour), func(v string, _ time.Time) {
			if v != pw {
				t.Error("another value came back")
			}
			n++
		}); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if filled() != 0 {
		t.Fatal("a refused fill counts as one")
	}
	if got, err := s.AutofillReveal(ctx, e.ID, AutofillWant{Login: true, Password: true}, Place{}, []StashActor{agent}); err != nil || got.Password != pw {
		t.Fatalf("an open entry was refused: %v", err)
	}
	got, err := s.Get(ctx, e.ID)
	if err != nil || got.History[0].StashActor != agent || got.History[0].Change != "give" || got.LastUse != nil {
		t.Fatalf("history %+v err=%v", got.History, err)
	}
	if filled() != 1 {
		t.Fatal("what went to the phone is not hidden again")
	}
}

func TestOnlyAPasswordThatWentOutIsHiddenAgain(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, _, _ := newSvc(t)
	e, err := s.Create(ctx, StashInput{Kind: KindLogin, Name: "Example", Username: "ada", Value: new("s3cret-value")}, you)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AutofillReveal(ctx, e.ID, AutofillWant{Login: true}, Place{}, []StashActor{you}); err != nil {
		t.Fatal(err)
	}
	if err := s.AutofillFilled(ctx, s.now().Add(-time.Hour), func(string, time.Time) { t.Error("a password that never went out") }); err != nil {
		t.Fatal(err)
	}
}

func TestOnlyAFilledLoginIsUsed(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, _, _ := newSvc(t)
	pw := "s3cret-value"
	e, err := s.Create(ctx, StashInput{Kind: KindLogin, Name: "Example", Value: &pw}, you)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		filled          bool
		change, summary string
	}{{false, "give", unfilledSummary}, {true, "read", filledSummary}} {
		sec, err := s.AutofillReveal(ctx, e.ID, AutofillWant{Login: true, Password: true}, Place{App: "com.example"}, []StashActor{you})
		if err != nil || len(sec.Notes) != 1 {
			t.Fatalf("%d notes, %v", len(sec.Notes), err)
		}
		if err := s.AutofillDone(ctx, sec.Notes, c.filled); err != nil {
			t.Fatal(err)
		}
		got, err := s.Get(ctx, e.ID)
		if err != nil {
			t.Fatal(err)
		}
		if h := got.History[0]; h.Change != c.change || h.Summary != c.summary || (got.LastUse != nil) != c.filled || h.App != "com.example" || !slices.Equal(h.Used, []string{PartPassword}) {
			t.Errorf("%+v, last use %+v", h, got.LastUse)
		}
	}
}
