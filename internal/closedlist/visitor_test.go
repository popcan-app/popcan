package closedlist

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/skills"
)

func TestOneVisitorDoesNotUseUpThePage(t *testing.T) {
	t.Parallel()
	s, w, c := open(t)
	c.Kind, c.List, c.Limits = skills.CallerVisitor, "page:poll", Limits{PerCaller: 2, PerMinute: 3, PerDay: 100}
	c.Tools = []Tool{{Name: "vote", Function: "public/poll#vote", Input: json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`)}}
	call := func(id string) error {
		c.ID = id
		_, err := s.Call(t.Context(), c, "vote", nil)
		return err
	}
	for i, want := range []error{nil, nil, ErrTooFast, ErrTooFast, ErrTooFast} {
		if err := call("v_a"); !errors.Is(err, want) {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	if err := call("v_b"); err != nil {
		t.Fatalf("what one visitor is refused counts for the others: %v", err)
	}
	if err := call("v_c"); !errors.Is(err, ErrTooFast) {
		t.Fatalf("the page has no limit of its own: %v", err)
	}
	w.now = w.now.Add(time.Minute)
	if err := call("v_a"); err != nil {
		t.Fatal(err)
	}
	if r := w.submitted[0]; r.Ref != "public/poll#vote" || r.ForTask != "page:poll" || r.Caller.Kind != skills.CallerVisitor {
		t.Fatalf("%+v", r)
	}
}
