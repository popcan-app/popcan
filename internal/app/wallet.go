package app

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/popcan-app/popcan/internal/deviceapi"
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
