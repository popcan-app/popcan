package changes_test

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/changes"
	"github.com/popcan-app/popcan/internal/store"
)

func open(t *testing.T) *store.Store {
	st, err := store.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func note(t *testing.T, st *store.Store, collection, object string, gone int) {
	t.Helper()
	if _, err := st.DB.ExecContext(t.Context(), "INSERT INTO collection_notes (collection, object, gone) VALUES (?, ?, ?)", collection, object, gone); err != nil {
		t.Fatal(err)
	}
}

func TestPages(t *testing.T) {
	t.Parallel()
	st := open(t)
	for i := range 5 {
		note(t, st, "a", strconv.Itoa(i), 0)
	}
	note(t, st, "a", "1", 1)
	note(t, st, "a", "0", 0)
	note(t, st, "b", "x", 0)
	var got []string
	state := int64(0)
	for {
		p, err := changes.Since(t.Context(), st.Q, "a", state, 2)
		if err != nil {
			t.Fatal(err)
		}
		for _, o := range p.Objects {
			got = append(got, o.ID)
		}
		if state = p.State; !p.More {
			break
		}
	}
	if strings.Join(got, "") != "2340" {
		t.Errorf("%v", got)
	}
	if n, _ := changes.State(t.Context(), st.Q, "a"); n != state {
		t.Errorf("state %d, last page %d", n, state)
	}
}

func TestWhatWasForgottenIsNotHidden(t *testing.T) {
	t.Parallel()
	st := open(t)
	ctx := t.Context()
	note(t, st, "a", "1", 0)
	before, _ := changes.State(ctx, st.Q, "a")
	note(t, st, "a", "1", 1)
	after, _ := changes.State(ctx, st.Q, "a")
	note(t, st, "a", "2", 0)
	note(t, st, "b", "x", 0)
	other, _ := changes.State(ctx, st.Q, "b")
	if err := changes.Prune(ctx, st.Q, time.Now()); err != nil {
		t.Fatal(err)
	}
	if p, err := changes.Since(ctx, st.Q, "a", before, 10); err != nil || len(p.Objects) != 2 {
		t.Fatalf("%+v %v", p, err)
	}
	if err := changes.Prune(ctx, st.Q, time.Now().Add(changes.Keep+time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := changes.Since(ctx, st.Q, "a", before, 10); !errors.Is(err, changes.ErrStale) {
		t.Errorf("a deletion was forgotten in silence: %v", err)
	}
	if p, err := changes.Since(ctx, st.Q, "a", after, 10); err != nil || len(p.Objects) != 1 {
		t.Errorf("%+v %v", p, err)
	}
	if p, err := changes.Since(ctx, st.Q, "b", other, 10); err != nil || len(p.Objects) != 0 {
		t.Errorf("a calendar without deletions starts again: %+v %v", p, err)
	}
	for _, state := range []int64{-1, 1 << 40} {
		if _, err := changes.Since(ctx, st.Q, "a", state, 10); !errors.Is(err, changes.ErrStale) {
			t.Errorf("%d: %v", state, err)
		}
	}
}

func TestACollectionThatComesBackHasNoOldNumbers(t *testing.T) {
	t.Parallel()
	st := open(t)
	ctx := t.Context()
	note(t, st, "a", "1", 0)
	note(t, st, "a", "1", 1)
	old, _ := changes.State(ctx, st.Q, "a")
	if err := changes.Prune(ctx, st.Q, time.Now().Add(changes.Keep+time.Hour)); err != nil {
		t.Fatal(err)
	}
	if n, _ := changes.State(ctx, st.Q, "a"); n != 0 {
		t.Fatal("an empty collection stays for ever")
	}
	note(t, st, "b", "x", 0)
	note(t, st, "a", "2", 0)
	if _, err := changes.Since(ctx, st.Q, "a", old, 10); !errors.Is(err, changes.ErrStale) {
		t.Error(err)
	}
}

func TestALongCollectionCanBeReadAfterOldDeletionsAreForgotten(t *testing.T) {
	t.Parallel()
	st := open(t)
	for i := range 5 {
		note(t, st, "a", strconv.Itoa(i), 0)
	}
	note(t, st, "a", "9", 0)
	note(t, st, "a", "9", 1)
	if err := changes.Prune(t.Context(), st.Q, time.Now().Add(changes.Keep+time.Hour)); err != nil {
		t.Fatal(err)
	}
	p, err := changes.Since(t.Context(), st.Q, "a", 0, 2)
	if err != nil || len(p.Objects) != 5 || p.More {
		t.Fatalf("%+v %v", p, err)
	}
	for i := range 5 {
		note(t, st, "a", strconv.Itoa(i), 0)
	}
	var got []string
	for more := true; more; more = p.More {
		if p, err = changes.Since(t.Context(), st.Q, "a", p.State, 2); err != nil {
			t.Fatal(err)
		}
		for _, o := range p.Objects {
			got = append(got, o.ID)
		}
	}
	if strings.Join(got, "") != "01234" {
		t.Errorf("%v", got)
	}
}
