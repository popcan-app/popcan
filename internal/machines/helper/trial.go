package helper

import (
	"context"
	"errors"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

func (h *Helper) phoneTrial(ctx context.Context, a wire.Phone) error {
	t, ok := h.o.Phone.(devices.Trier)
	if !ok {
		return errors.ErrUnsupported
	}
	return t.StartOnTrial(ctx, a.ID, a.Trial)
}

func (h *Helper) phoneConfirm(ctx context.Context, a wire.Phone) error {
	t, ok := h.o.Phone.(devices.Trier)
	if !ok {
		return errors.ErrUnsupported
	}
	return t.ConfirmTrial(ctx, a.ID)
}

// moves says that a phone can come here from another machine and go to one.
func (h *Helper) moves() bool {
	_, carries := h.o.Phone.(devices.DataCarrier)
	_, tries := h.o.Phone.(devices.Trier)
	return carries && tries
}
