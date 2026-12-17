package catalogue

import (
	"errors"
	"fmt"
	"testing"
)

func TestReasonsSurviveWrapping(t *testing.T) {
	for _, r := range Reasons {
		e, ok := errors.AsType[*UnavailableError](fmt.Errorf("x: %w", Unavailable(r)))
		if !ok || e.Reason != r {
			t.Fatal(r)
		}
	}
}
