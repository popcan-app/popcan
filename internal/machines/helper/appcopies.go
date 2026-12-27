package helper

import (
	"context"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines/wire"
	apprun "github.com/popcan-app/popcan/internal/serverapps/run"
)

func (h *Helper) appCopies(ctx context.Context, e *entry, a wire.App) (any, error) {
	c, err := apprun.CopiesOf(h.o.Apps)
	if err != nil {
		return nil, err
	}
	placement, said := e.Order.Placement, func(f devices.Fetched) { h.said(e, f) }
	switch e.Order.Kind {
	case wire.AppSave:
		return c.Save(ctx, a.App, placement, apprun.Vault(*a.Backup), said)
	case wire.AppBring:
		return nil, c.Bring(ctx, a.App, placement, a.Job, apprun.Vault(*a.Backup), said)
	case wire.AppSwap:
		return nil, c.Swap(ctx, a.App, placement, a.Job, a.Back)
	case wire.AppSettle:
		s, err := apprun.SharesOf(h.o.Apps)
		if err != nil {
			return nil, err
		}
		return nil, s.Settle(ctx, a.App, a.Job, *a.Settle)
	case wire.AppDrop:
		return nil, c.DropBeside(ctx, a.App, placement, a.Job)
	}
	return nil, wire.ErrMessage
}
