package fake

import (
	"context"
	"errors"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
)

var (
	_ devices.Trier       = (*Provider)(nil)
	_ devices.DataCarrier = (*Provider)(nil)
)

// StartCarry has no container to copy with. Moves in tests copy through carrytest.
func (*Provider) StartCarry(context.Context, string, devices.Carry) (devices.Dial, error) {
	return nil, errors.ErrUnsupported
}

func (*Provider) EndCarry(context.Context, string, string) error { return errors.ErrUnsupported }

// StartOnTrial starts a device that EndTrial stops, as its deadline would.
func (p *Provider) StartOnTrial(ctx context.Context, id string, trial time.Duration) error {
	if trial <= 0 {
		return devices.ErrInvalid
	}
	if err := p.Start(ctx, id); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.trials == nil {
		p.trials = map[string]bool{}
	}
	p.trials[id] = true
	return nil
}

func (p *Provider) ConfirmTrial(_ context.Context, id string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	d, err := p.get(id)
	if err != nil {
		return err
	}
	if d.d.State != devices.Running {
		return devices.ErrState
	}
	delete(p.trials, id)
	return nil
}

func (p *Provider) OnTrial(id string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.trials[id]
}

// EndTrial is the moment of the deadline: a device nobody confirmed stops.
func (p *Provider) EndTrial(ctx context.Context, id string) error {
	if !p.OnTrial(id) {
		return nil
	}
	p.mu.Lock()
	delete(p.trials, id)
	p.mu.Unlock()
	return p.Stop(ctx, id)
}
