package app

import (
	"context"
	"path/filepath"
	"time"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/assets"
)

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
	if data := a.Agents.Data; data != nil {
		svc.Used(func(ctx context.Context) ([]string, error) { return dataRefs(ctx, data) })
	}
	a.assets = svc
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

// dataRefs are the pictures the databases of skills and agents name, such as the ones a capture gave a skill.
func dataRefs(ctx context.Context, data *agentdata.Store) ([]string, error) {
	owners, err := data.Owners()
	if err != nil {
		return nil, err
	}
	var out []string
	for _, o := range owners {
		if err := data.Find(ctx, o.Owner, assets.Prefix, func(v string) { out = append(out, assets.Refs(v)...) }); err != nil {
			return nil, err
		}
	}
	return out, nil
}
