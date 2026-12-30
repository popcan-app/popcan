package app

import (
	"context"
	"time"

	"github.com/popcan-app/popcan/internal/settings"
	"github.com/popcan-app/popcan/internal/tunnel"
)

type imageKeeper interface {
	KeepImages(ctx context.Context, refs []string) error
}

// pinnedImages lists the images this server runs. Those of external agents count while one is connected.
func (a *App) pinnedImages(ctx context.Context) []string {
	refs := []string{a.Settings.Get(ctx, "devices.image"), a.Settings.Get(ctx, "devices.sidecarImage"), a.Settings.Get(ctx, "agents.image")}
	if a.tunnel != nil && a.tunnel.On(ctx) {
		refs = append(refs, tunnel.Image)
	}
	if a.localSpeech != nil {
		refs = append(refs, a.localSpeech.Images()...)
	}
	if a.Agents.Agent == nil || a.Agents.External == nil {
		return refs
	}
	for _, id := range a.Agents.Agent.ExternalEnabled(ctx) {
		if ag, ok := a.Agents.External.Registry().Find(id); ok {
			refs = append(refs, ag.Recipe().Image, settings.ShellImage)
		}
	}
	return refs
}

func (a *App) keepImages(ctx context.Context) error {
	if a.images == nil {
		return nil
	}
	return a.images.KeepImages(ctx, a.pinnedImages(ctx))
}

func (a *App) keepImagesOnceUp(ctx context.Context) {
	for wait := prepareFirst; a.keepImages(ctx) != nil; wait = min(2*wait, prepareMax) {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}
