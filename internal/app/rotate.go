package app

import (
	"context"
	"crypto/ed25519"

	"github.com/popcan-app/contracts/id"

	"github.com/popcan-app/popcan/internal/api/peersapi"
	"github.com/popcan-app/popcan/internal/mesh"
	"github.com/popcan-app/popcan/internal/peers"
)

type rotator struct{ a *App }

func (r rotator) RotateKey(ctx context.Context, force bool) (peersapi.Rotated, error) {
	a := r.a
	list, err := a.Peers.Servers(ctx)
	if err != nil {
		return peersapi.Rotated{}, err
	}
	main, members := false, 0
	for _, s := range list {
		if s.Role == peers.RoleMain {
			main = true
		} else {
			members++
		}
	}
	if main {
		if _, err := a.Peers.Rotate(ctx); err != nil {
			return peersapi.Rotated{}, err
		}
		return peersapi.Rotated{State: "waiting", ID: a.Peers.ID(), Unreached: []string{}}, nil
	}
	if members > 0 && !force {
		down, err := a.unreachable(ctx)
		if err != nil {
			return peersapi.Rotated{}, err
		}
		if len(down) > 0 {
			return peersapi.Rotated{}, &peersapi.Unreachable{Servers: down}
		}
	}
	stmt, err := a.Peers.Rotate(ctx)
	if err != nil {
		return peersapi.Rotated{}, err
	}
	missed := []string{}
	if members > 0 {
		missed = append(missed, a.Hub.PushRotation(ctx, stmt)...)
	}
	if err := a.Peers.CommitRotation(context.WithoutCancel(ctx), stmt); err != nil {
		return peersapi.Rotated{}, err
	}
	return peersapi.Rotated{State: "done", ID: a.Peers.ID(), Unreached: missed}, nil
}

func (a *App) unreachable(ctx context.Context) ([]string, error) {
	list, err := a.Hub.Devices(ctx)
	if err != nil {
		return nil, err
	}
	var down []string
	for _, s := range list {
		if s.State != mesh.StateOnline {
			down = append(down, s.ID)
		}
	}
	return down, nil
}

func (a *App) rekeyed(key ed25519.PrivateKey) {
	if a.Iroh != nil {
		_ = a.Iroh.SetKey(key)
	}
	if v, err := id.EncodeID(key.Public().(ed25519.PublicKey)); err == nil {
		a.Log.Info("server key in use", "server", id.Short(v))
	}
}
