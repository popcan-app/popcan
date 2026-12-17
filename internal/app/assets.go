package app

import (
	"context"
	"path/filepath"
	"time"

	"github.com/popcan-app/popcan/internal/assets"
)

const assetSweepEvery = 6 * time.Hour

func (a *App) wireAssets(ctx context.Context) error {
	svc, err := assets.New(filepath.Join(a.Config.DataDir, "assets"), a.Store.Q, time.Now)
	if err != nil {
		return err
	}
	a.Agents.Assets = svc
	assets.Register(a.API, svc)
	q := a.Store.Q
	svc.Used(func(ctx context.Context) ([]string, error) { return refsIn(q.WidgetAssetBlocks(ctx)) })
	svc.Used(func(ctx context.Context) ([]string, error) { return refsIn(q.RenderedAssetRefs(ctx)) })
	svc.Used(func(ctx context.Context) ([]string, error) { return refsIn(q.WalletAssetData(ctx)) })
	a.background(ctx, func(ctx context.Context) {
		t := time.NewTicker(assetSweepEvery)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if _, err := svc.Sweep(ctx); err != nil {
					a.Log.Warn("asset sweep failed")
				}
			}
		}
	})
	return nil
}

func refsIn(texts []string, err error) ([]string, error) {
	if err != nil {
		return nil, err
	}
	var out []string
	for _, t := range texts {
		out = append(out, assets.Refs(t)...)
	}
	return out, nil
}
