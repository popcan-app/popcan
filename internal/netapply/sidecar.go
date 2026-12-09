package netapply

import (
	"context"
	"io"

	"github.com/popcan-app/popcan/internal/netplan"
)

type boundedClient struct{ netplan.Client }

func (c boundedClient) PutNet(ctx context.Context, s netplan.Sidecar) (netplan.Applied, error) {
	ctx, cancel := context.WithTimeout(ctx, SidecarWait)
	defer cancel()
	return c.Client.PutNet(ctx, s)
}

func (c boundedClient) PutBlocklist(ctx context.Context, ref netplan.BlocklistRef, body io.Reader) error {
	ctx, cancel := context.WithTimeout(ctx, BlocklistWait)
	defer cancel()
	return c.Client.PutBlocklist(ctx, ref, body)
}

func (c boundedClient) NetState(ctx context.Context) (netplan.State, error) {
	ctx, cancel := context.WithTimeout(ctx, SidecarWait)
	defer cancel()
	return c.Client.NetState(ctx)
}

func (a *Applier) sidecar(ctx context.Context, id string) (netplan.Client, error) {
	if a.o.Sidecar == nil {
		return nil, ErrNoSidecar
	}
	ctx, cancel := context.WithTimeout(ctx, SidecarWait)
	defer cancel()
	c, err := a.o.Sidecar(ctx, id)
	if err != nil {
		return nil, err
	}
	return boundedClient{c}, nil
}
