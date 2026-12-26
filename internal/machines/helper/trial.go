package helper

import (
	"context"
	"errors"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

func (h *Helper) phoneTrial(ctx context.Context, a wire.Phone) error {
	t, ok := devices.As[devices.Trier](h.o.Phone)
	if !ok {
		return errors.ErrUnsupported
	}
	return t.StartOnTrial(ctx, a.ID, a.Trial)
}

func (h *Helper) phoneConfirm(ctx context.Context, a wire.Phone) error {
	t, ok := devices.As[devices.Trier](h.o.Phone)
	if !ok {
		return errors.ErrUnsupported
	}
	return t.ConfirmTrial(ctx, a.ID)
}

// moves says that a phone can come here from another machine and go to one.
func moves(p devices.Provider) bool {
	_, carries := devices.As[devices.DataCarrier](p)
	_, tries := devices.As[devices.Trier](p)
	_, marks := devices.As[devices.CopyMarker](p)
	return carries && tries && marks
}
