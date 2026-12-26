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
