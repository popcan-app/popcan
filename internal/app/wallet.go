package app

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/popcan-app/popcan/internal/applook"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/wallet"
)

type walletSkills interface {
	Authorize(ctx context.Context, c skills.Caller, slug, name string) (skills.Grant, error)
}

type walletRuns interface {
	Submit(ctx context.Context, req runs.Request) (runs.SkillRun, error)
}

type walletRunner struct {
	sk   walletSkills
	runs walletRuns
}

func (w walletRunner) Run(ctx context.Context, req wallet.ActRequest) error {
	slug, fn, err := skills.ParseRef(req.Ref)
	if err != nil {
		return err
	}
	caller := skills.Caller{Kind: "wallet", ID: req.Item}
	if _, err := w.sk.Authorize(ctx, caller, slug, fn); err != nil {
		if errors.Is(err, skills.ErrNotApproved) {
			return wallet.ErrNotApproved
		}
		if errors.Is(err, skills.ErrAppMissing) {
			return wallet.ErrPaused
		}
		return err
	}
	params, err := json.Marshal(map[string]string{"item": req.Item, "action": req.Action})
	if err != nil {
		return err
	}
	_, err = w.runs.Submit(ctx, runs.Request{Ref: req.Ref, Params: params, Caller: caller, CallerLabel: "Wallet"})
	return err
}

type deviceDoer interface {
	Do(ctx context.Context, id string, f func(*deviceapi.Client) error) error
}

type walletLauncher struct{ m deviceDoer }

func (l walletLauncher) LaunchApp(ctx context.Context, device, pkg string) error {
	return l.m.Do(ctx, device, func(c *deviceapi.Client) error {
		_, err := c.Launch(ctx, deviceapi.LaunchRequest{Display: 0, Package: pkg})
		return err
	})
}

const (
	walletLookEvery = time.Hour
	walletLookFirst = 2 * time.Minute
	walletLookBatch = 50
)

type lookFleet struct{ m *fleet.Manager }

func (f lookFleet) Running(ctx context.Context) []string {
	list, err := f.m.List(ctx)
	if err != nil {
		return nil
	}
	var out []string
	for _, d := range list {
		if d.State == devices.Running && d.Ready {
			out = append(out, d.ID)
		}
	}
	return out
}

func (f lookFleet) Do(ctx context.Context, id string, fn func(*deviceapi.Client) error) error {
	return f.m.Do(ctx, id, fn)
}

func (a *App) wireWalletLooks(ctx context.Context, saver applook.Saver) {
	if a.Fleet == nil {
		return
	}
	w := a.Surfaces.Wallet
	w.SetLooker(applook.New(lookFleet{m: a.Fleet}, saver, time.Now))
	a.background(ctx, func(ctx context.Context) {
		t := time.NewTimer(walletLookFirst)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if _, err := w.RefreshLooks(ctx, walletLookBatch); err != nil && ctx.Err() == nil {
					a.Log.Warn("wallet app looks refresh failed")
				}
				t.Reset(walletLookEvery)
			}
		}
	})
}
