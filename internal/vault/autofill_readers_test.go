package vault

import (
	"errors"
	"testing"
	"time"
)

func TestAutofillKeepsToTheReaders(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, _, _ := newSvc(t)
	pw := "s3cret-value"
	e, err := s.Create(ctx, StashInput{Kind: KindPassword, Name: "Example", Value: &pw, Apps: []string{"com.example"}, Meta: &StashMeta{Readers: StashReaders{Skills: "never", Agents: "always", MCP: "ask"}}}, you)
	if err != nil {
		t.Fatal(err)
	}
	agent := StashActor{Kind: "agent", Name: "Helper"}
	for _, by := range [][]StashActor{nil, {{Kind: "mcp"}}, {{Kind: "skill"}}, {{Kind: "task"}}, {agent, {Kind: "mcp"}}} {
		if got, err := s.AutofillReveal(ctx, e.ID, by); !errors.Is(err, ErrClosed) || got.Password != "" {
			t.Fatalf("%+v: err=%v", by, err)
		}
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
	if got, err := s.AutofillReveal(ctx, e.ID, []StashActor{agent}); err != nil || got.Password != pw {
		t.Fatalf("an open entry was refused: %v", err)
	}
	got, err := s.Get(ctx, e.ID)
	if err != nil || got.History[0].StashActor != agent || got.History[0].Change != "read" {
		t.Fatalf("history %+v err=%v", got.History, err)
	}
	if filled() != 1 {
		t.Fatal("the fill is not remembered")
	}
}
