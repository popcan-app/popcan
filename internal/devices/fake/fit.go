package fake

import (
	"context"
	"slices"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/phonefit"
)

var _ devices.DataFitter = (*Provider)(nil)

// OnFit answers for the data of the devices, and without it every app runs.
func (p *Provider) OnFit(f func(j phonefit.Job) (phonefit.Report, error)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.fit = f
}

// Fits are the jobs so far.
func (p *Provider) Fits() []phonefit.Job {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.fits)
}

func (p *Provider) FitData(_ context.Context, id string, j phonefit.Job) (phonefit.Report, error) {
	if err := j.Check(); err != nil {
		return phonefit.Report{}, err
	}
	p.mu.Lock()
	d, err := p.get(id)
	if err == nil && !j.Look && d.d.State == devices.Running {
		err = devices.ErrState
	}
	if err != nil {
		p.mu.Unlock()
		return phonefit.Report{}, err
	}
	p.fits = append(p.fits, j)
	f := p.fit
	p.mu.Unlock()
	if f == nil {
		return phonefit.Report{Changed: !j.Look, Apps: []phonefit.App{}}, nil
	}
	return f(j)
}
