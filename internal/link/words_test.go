package link

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/popcan-app/contracts/contractstest"

	"github.com/popcan-app/popcan/internal/secrets/memory"
	"github.com/popcan-app/popcan/internal/store/db"
)

func TestTheWordsOfAnotherIDAreNotKeptYet(t *testing.T) {
	r := setup(t, true)
	ctx := t.Context()
	put := func(id string) {
		t.Helper()
		if err := r.st.Q.LinkIdentityPut(ctx, db.LinkIdentityPutParams{SecretID: "s", PopID: id, CreatedAt: 1}); err != nil {
			t.Fatal(err)
		}
	}
	put("one")
	if _, err := r.st.DB.ExecContext(ctx, "UPDATE link_identity SET words_kept_at = 5"); err != nil {
		t.Fatal(err)
	}
	if !r.svc.Status(ctx).WordsKept {
		t.Fatal("the words are not kept")
	}
	put("two")
	if r.svc.Status(ctx).WordsKept {
		t.Fatal("the words of another ID count as kept")
	}
}

func TestAServerGetsItsIDOnce(t *testing.T) {
	t.Parallel()
	ctx, st := t.Context(), openStore(t)
	sw := &Switches{}
	svc := New(Options{Q: st.Q, Identity: NewKeeper(st.Q, memory.New(), nil, contractstest.Epoch), Switches: func(context.Context) Switches { return *sw }, Now: contractstest.Epoch})
	if err := svc.BeginID(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Words(ctx); !errors.Is(err, ErrNoIdentity) {
		t.Fatalf("an ID while popcan.app is off: %v", err)
	}
	if err := svc.KeepWords(ctx); !errors.Is(err, ErrNoIdentity) {
		t.Fatal(err)
	}
	sw.Enabled = true
	var first LinkCreatedID
	for i := range 2 {
		if err := svc.BeginID(ctx); err != nil {
			t.Fatal(err)
		}
		got, err := svc.Words(ctx)
		if err != nil || got.ID == "" || len(strings.Fields(got.Phrase)) != 12 {
			t.Fatal(got, err)
		}
		if i > 0 && got != first {
			t.Fatal("a second ID took the place of the first")
		}
		first = got
	}
	if svc.Status(ctx).WordsKept {
		t.Fatal("nobody has seen the words yet")
	}
	if err := svc.KeepWords(ctx); err != nil || !svc.Status(ctx).WordsKept {
		t.Fatal(err)
	}
	phrase, popID := fixturePhrase(t, 2)
	if _, err := svc.opt.Identity.(IdentityStore).Restore(ctx, phrase, true); err != nil {
		t.Fatal(err)
	}
	if err := svc.BeginID(ctx); err != nil {
		t.Fatal(err)
	}
	if got, err := svc.Words(ctx); err != nil || got.ID != popID || !svc.Status(ctx).WordsKept {
		t.Fatal(got, err)
	}
}

func TestTheOwnersNoIsInTheDatabase(t *testing.T) {
	t.Parallel()
	ctx, st := t.Context(), openStore(t)
	c := StatisticsChoice{Q: st.Q, Now: contractstest.Epoch}
	for _, off := range []bool{false, true, true, false} {
		if err := c.SetOff(ctx, off); err != nil {
			t.Fatal(err)
		}
		if got, err := c.Off(ctx); err != nil || got != off {
			t.Fatal(got, err)
		}
	}
}

func TestAnIDThatCannotSignNowKeepsWhatItOwes(t *testing.T) {
	t.Parallel()
	ctx, st, words := t.Context(), openStore(t), memory.New()
	svc := New(Options{
		Q: st.Q, Root: contractstest.Public(contractstest.RootKey()), Fetch: &fakeFetch{}, Identity: NewKeeper(st.Q, words, nil, contractstest.Epoch),
		Switches: func(context.Context) Switches { return Switches{Enabled: true} }, Now: contractstest.Epoch,
	})
	if err := svc.BeginID(ctx); err != nil {
		t.Fatal(err)
	}
	row, err := st.Q.LinkIdentityGet(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := words.Delete(ctx, row.SecretID); err != nil {
		t.Fatal(err)
	}
	svc.opt.Identity = NewKeeper(st.Q, words, nil, contractstest.Epoch)
	if _, err := svc.Statistics().EraseStatistics(ctx, row.PopID, contractstest.Epoch()); err == nil || errors.Is(err, ErrNoIdentity) {
		t.Fatalf("the ID counts as gone: %v", err)
	}
	if _, err := svc.Statistics().EraseStatistics(ctx, "pop1other", contractstest.Epoch()); !errors.Is(err, ErrNoIdentity) {
		t.Fatal(err)
	}
}
