package remote

import (
	"context"
	"errors"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/phonefit"
)

var (
	_ devices.DataFitter = (*Placed)(nil)
	_ devices.DataFitter = (*Provider)(nil)
)

// FitData can be repeated: a second run finds what the first one did.
func (p *Provider) FitData(ctx context.Context, id string, j phonefit.Job) (phonefit.Report, error) {
	r, err := again(ctx, p, wire.PhoneFit, wire.Phone{ID: id, Fit: &j}, nil, func(r phonefit.Report) bool { return !errors.Is(r.Check(), phonefit.ErrFormat) || r.Error != "" })
	if err != nil {
		return phonefit.Report{}, err
	}
	return r, r.Check()
}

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
