package helper

import (
	"context"

	"github.com/popcan-app/popcan/internal/machines/wire"
)

// held is what lies here for the main machine, nil while that is not known.
func (h *Helper) held(context.Context) *wire.Held { return nil }
