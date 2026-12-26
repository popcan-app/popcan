package remote

import (
	"context"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

func (p *Provider) MainGround(ctx context.Context, a wire.MainGrounds) error {
	return p.tell(ctx, wire.MainGround, a)
}

func (p *Provider) MainFetch(ctx context.Context, a wire.MainFetches, said func(devices.Fetched)) (wire.MainCopied, error) {
	if said == nil {
		said = func(devices.Fetched) {}
	}
	return give(ctx, p, wire.MainFetch, 0, a, said, func(c wire.MainCopied) bool { return c.Check() == nil && (c.Sum != "") == a.Last })
}

func (p *Provider) MainDrop(ctx context.Context, job string) error {
	return p.tell(ctx, wire.MainDrop, wire.MainDrops{Job: job})
}

func (p *Provider) MainBegin(ctx context.Context, a wire.MainBegins) error {
	return p.tell(ctx, wire.MainBegin, a)
}

func (p *Provider) MainClear(ctx context.Context) error {
	return p.tell(ctx, wire.MainClear, wire.MainClears{})
}

// MainSide is nil on a machine that has nothing to do with it.
func (p *Provider) MainSide(ctx context.Context) (*wire.MainSide, error) {
	f, err := p.Facts(ctx)
	return f.Main, err
}
