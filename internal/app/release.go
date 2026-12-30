package app

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/docker"
	"github.com/popcan-app/popcan/internal/release/signed"
	releasewatch "github.com/popcan-app/popcan/internal/release/watch"
	"github.com/popcan-app/popcan/internal/serverapps"
)

func (a *App) wireRelease(ctx context.Context) {
	k := signed.New(serverapps.NewRegistry(), Version)
	a.find = finder(k, a.Log)
	o := releasewatch.Options{Finder: k, Version: Version, Now: time.Now, Log: a.Log}
	real := a.Settings.Get(ctx, "devices.provider") != "fake"
	if real {
		o.Own = docker.New(a.engineConfig(), time.Now).OwnDigest
	}
	w := releasewatch.New(o)
	releasewatch.Register(a.API, w)
	if real {
		a.background(ctx, w.Run)
	}
}

// finder says in the log why an image is not fetched. What reaches the owner is a code.
func finder(k *signed.Checker, log *slog.Logger) func(context.Context, string) (string, error) {
	return func(ctx context.Context, ref string) (string, error) {
		found, err := k.Find(ctx, ref)
		if errors.Is(err, signed.ErrRefused) {
			log.Warn("an image is not fetched", "image", ref, "why", err)
			return "", devices.ErrUnsigned
		}
		return found, err
	}
}
