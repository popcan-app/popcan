package remote

import (
	"context"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/phonefit"
)

var _ devices.DataFitter = (*Placed)(nil)

func (p *Placed) FitData(ctx context.Context, id string, j phonefit.Job) (phonefit.Report, error) {
	at, err := p.where(ctx)
	if err != nil {
		return phonefit.Report{}, err
	}
	f, ok := devices.As[devices.DataFitter](at.Phone)
	if !ok {
		return phonefit.Report{}, devices.ErrUnavailable
	}
	return f.FitData(ctx, id, j)
}
