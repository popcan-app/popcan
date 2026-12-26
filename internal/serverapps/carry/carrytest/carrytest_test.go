package carrytest

import (
	"errors"
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps/carry"
)

func TestTheFakeAnswersWhatItIsTold(t *testing.T) {
	t.Parallel()
	o, ctx, j := &Opener{From: carry.Size{Now: 7}, Bytes: 5}, t.Context(), carry.Job{ID: "sjob_a", App: "notes"}
	c, err := o.Open(ctx, j)
	if err != nil || o.Jobs()["sjob_a"].App != "notes" || c.Moved() != 5 {
		t.Fatal(err, o.Jobs())
	}
	from, _, err := c.Sizes(ctx)
	if err != nil || from.Now != 7 {
		t.Fatal(from, err)
	}
	o.Fail("last", carry.ErrRoom)
	if _, err := c.Last(ctx, from.Now); !errors.Is(err, carry.ErrRoom) {
		t.Fatal(err)
	}
	if err := errors.Join(c.Warm(ctx), o.End(ctx, j)); err != nil || len(o.Jobs()) != 0 {
		t.Fatal(err)
	}
	if got := o.Calls(); !slices.Equal(got, []string{"open", "sizes", "last", "warm", "end"}) || !slices.Equal(o.Since(), []int64{7}) {
		t.Fatal(got, o.Since())
	}
}
