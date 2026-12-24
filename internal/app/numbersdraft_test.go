package app

import (
	"errors"
	"testing"

	"github.com/popcan-app/popcan/internal/numbers"
)

func TestNumbersDrafterWithoutAgent(t *testing.T) {
	t.Parallel()
	_, err := numbersDrafter{&App{}}.Draft(t.Context(), "system", "prompt")
	if !errors.Is(err, numbers.ErrNoAgent) {
		t.Fatalf("%v", err)
	}
}
