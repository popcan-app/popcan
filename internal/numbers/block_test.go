package numbers

import (
	"errors"
	"testing"
)

func TestShortExtensionsCanBeBlocked(t *testing.T) {
	t.Parallel()
	e := setup(t)
	ctx := t.Context()
	for _, n := range []string{"7", "42", "1002"} {
		if err := e.svc.Block(ctx, n, true); err != nil {
			t.Fatalf("%s: %v", n, err)
		}
		if got, err := e.svc.st.Q.TelIsBlocked(ctx, n); err != nil || got != 1 {
			t.Fatalf("%s: %d %v", n, got, err)
		}
	}
	for _, n := range []string{"", "+", "\n"} {
		if err := e.svc.Block(ctx, n, true); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q: %v", n, err)
		}
	}
}
