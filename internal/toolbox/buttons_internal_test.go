package toolbox

import (
	"errors"
	"testing"
)

func TestButtonsOfAClientFailClosed(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	client := Caller{Kind: "agent", ID: "tok_x", Client: "tok_x", Can: func(string) bool { return true }}
	for _, ref := range []string{"a#b", "nonsense", "A#B", "a#meta"} {
		if err := (Deps{}).buttons(ctx, client, []string{"", "answer", ref}); !errors.Is(err, ErrArgs) {
			t.Errorf("%q passed: %v", ref, err)
		}
		if err := (Deps{}).buttons(ctx, Caller{Kind: "agent", ID: "agent"}, []string{ref}); err != nil {
			t.Errorf("the owner's agent is checked like a client: %v", err)
		}
	}
	if err := (Deps{}).buttons(ctx, client, []string{"", "answer", "open:/wallet"}); err != nil {
		t.Error(err)
	}
}
