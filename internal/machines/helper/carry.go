package helper

import (
	"context"
	"errors"

	"github.com/popcan-app/popcan/internal/machines/wire"
)

// carryPhone and carryApp bring one side of a copy up and lend its socket to the main machine, or end that. They are not
// built yet.
func (h *Helper) carryPhone(context.Context, *entry, wire.Phone) error { return errors.ErrUnsupported }

func (h *Helper) carryApp(context.Context, *entry, wire.App) error { return errors.ErrUnsupported }
