package app

import (
	"context"
	"errors"
	"time"

	"github.com/popcan-app/popcan/internal/devicekeys"
	"github.com/popcan-app/popcan/internal/people"
	"github.com/popcan-app/popcan/internal/serverapps"
)

func (a *App) newDeviceKeys() *devicekeys.Keys {
	return devicekeys.New(devicekeys.Deps{
		Store: a.Store, Apps: appsForKeys{a}, Now: time.Now,
		Ended: func(context.Context) {
			if d := a.theDoor(); d != nil {
				d.Recheck()
			}
		},
	})
}

func (a *App) recentForKeys() devicekeys.Recent {
	return devicekeys.Recent{
		Owner: a.recentOwner,
		Member: func(ctx context.Context, person, token string) error {
			err := a.serverSide.people.Recent(ctx, person, token)
			if errors.Is(err, people.ErrOld) {
				return devicekeys.ErrOld
			}
			return err
		},
	}
}

type appsForKeys struct{ a *App }

func (k appsForKeys) ForKeys(ctx context.Context, app string) (devicekeys.AppFacts, error) {
	m := k.a.serverSide.manager
	if m == nil {
		return devicekeys.AppFacts{}, devicekeys.ErrNotFound
	}
	p, err := m.Page(ctx, app)
	if errors.Is(err, serverapps.ErrNotFound) || err == nil && p.Web == nil {
		return devicekeys.AppFacts{}, devicekeys.ErrNotFound
	}
	if err != nil {
		return devicekeys.AppFacts{}, err
	}
	return devicekeys.AppFacts{Address: p.App.Address, Phones: m.PhonesOf(ctx, app)}, nil
}
