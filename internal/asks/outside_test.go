package asks

import (
	"errors"
	"fmt"
	"testing"
)

func TestRequestsFromOutsideAreCountedApart(t *testing.T) {
	t.Parallel()
	e := setup(t)
	n := 0
	ask := func(list string) error {
		n++
		c := runOf(fmt.Sprintf("run_%d", n), "")
		c.List = list
		_, err := e.Request(t.Context(), c, Request{Kind: KindConfirm, Action: "x", Title: "Send it"})
		return err
	}
	for i := range maxPendingOutside {
		if err := ask(fmt.Sprintf("svc_%d", i/maxPendingOfList)); err != nil {
			t.Fatal(i, err)
		}
		if i == maxPendingOfList-1 {
			if err := ask("svc_0"); !errors.Is(err, ErrFull) {
				t.Fatal(err)
			}
		}
	}
	if err := ask("svc_new"); !errors.Is(err, ErrFull) {
		t.Fatal(err)
	}
	for i := range maxPendingOf {
		if err := ask(""); err != nil {
			t.Fatal("the owner's own runs of the skill:", i, err)
		}
	}
	if err := ask(""); !errors.Is(err, ErrFull) {
		t.Fatal(err)
	}
}
