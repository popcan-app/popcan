package app

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/upkeep"
)

const (
	relieveEvery   = time.Hour
	installsPoll   = 15 * time.Second
	imageRoom      = 20 * time.Minute
	codeOff        = "off"
	codePhoneOff   = "phone-off"
	codeNoSupport  = "unsupported"
	codeRolledBack = "rolled-back"
)

func (a *App) upkeepWindow(ctx context.Context) (upkeep.Window, *time.Location) {
	g := a.Settings.Get
	w, err := upkeep.Parse(g(ctx, "upkeep.every"), g(ctx, "upkeep.day"), g(ctx, "upkeep.start"), g(ctx, "upkeep.hours"))
	if err != nil {
		w = upkeep.Default()
	}
	return w, a.Settings.Location(ctx)
}

func (a *App) wireUpkeep() {
	a.Upkeep = upkeep.New(upkeep.Options{Window: a.upkeepWindow, File: filepath.Join(a.Config.DataDir, "upkeep.json"), Log: a.Log})
	upkeep.Register(a.API, a.Upkeep)
	a.Settings.Subscribe(func(key, _ string) {
		if strings.HasPrefix(key, "upkeep.") || key == "server.timeZone" {
			a.Upkeep.Changed()
		}
	})
}

// startUpkeep lists what service time does, in order: what keeps the phone working first, the restart last.
func (a *App) startUpkeep(ctx context.Context) {
	u := a.Upkeep
	u.Add(upkeep.Job{Name: "apps", Run: a.upkeepApps})
	u.Add(upkeep.Job{Name: "dexopt", Run: a.upkeepDexopt})
	u.Add(upkeep.Job{Name: "cleanup", Run: a.upkeepCleanup})
	u.Add(upkeep.Job{Name: "blocklists", Run: a.upkeepBlocklists})
	u.Add(upkeep.Job{Name: "phoneImage", Room: imageRoom, Run: a.upkeepPhoneImage})
	a.background(ctx, u.Run)
}

func (a *App) upkeepApps(ctx context.Context) (upkeep.Outcome, error) {
	if a.appUpdates == nil || a.PlayUpdates == nil || a.Installs == nil {
		return upkeep.Outcome{Status: upkeep.Skipped, Code: codeNoSupport}, nil
	}
	errRepos := a.appUpdates.Check(ctx)
	errPlay := a.PlayUpdates.Check(ctx, false)
	a.Installs.Wake()
	if err := a.settleInstalls(ctx); err != nil {
		return upkeep.Outcome{}, err
	}
	n := len(allUpdates{a.appUpdates, a.PlayUpdates}.Updates())
	if err := errors.Join(errRepos, errPlay); err != nil {
		return upkeep.Outcome{Count: int64(n)}, err
	}
	if n == 0 {
		return upkeep.Outcome{Status: upkeep.Nothing}, nil
	}
	return upkeep.Outcome{Count: int64(n)}, nil
}

// settleInstalls waits while an install is being done; installs that wait for an app in use stay waiting.
func (a *App) settleInstalls(ctx context.Context) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(installsPoll):
		}
		if !a.Installs.Working() {
			return nil
		}
	}
}

func (a *App) upkeepDexopt(ctx context.Context) (upkeep.Outcome, error) {
	if a.Fleet == nil || !a.Fleet.Running() {
		return upkeep.Outcome{Status: upkeep.Skipped, Code: codePhoneOff}, nil
	}
	supported := true
	err := a.Fleet.Do(ctx, func(c *deviceapi.Client) error {
		if !c.Hello().Has(deviceapi.FeatureDexopt) {
			supported = false
			return nil
		}
		return c.Dexopt(ctx)
	})
	if err != nil {
		return upkeep.Outcome{}, err
	}
	if !supported {
		return upkeep.Outcome{Status: upkeep.Skipped, Code: codeNoSupport}, nil
	}
	return upkeep.Outcome{}, nil
}

func (a *App) upkeepCleanup(ctx context.Context) (upkeep.Outcome, error) {
	freed, err := a.Housekeeping.Tick(ctx)
	if a.assets != nil {
		if _, serr := a.assets.Sweep(ctx); serr != nil {
			err = errors.Join(err, serr)
		}
	}
	if err != nil {
		return upkeep.Outcome{Count: freed}, err
	}
	if freed == 0 {
		return upkeep.Outcome{Status: upkeep.Nothing}, nil
	}
	return upkeep.Outcome{Count: freed}, nil
}

func (a *App) upkeepBlocklists(ctx context.Context) (upkeep.Outcome, error) {
	if a.refreshBlocklists == nil {
		return upkeep.Outcome{Status: upkeep.Skipped, Code: codeNoSupport}, nil
	}
	n, err := a.refreshBlocklists(ctx)
	if err != nil {
		return upkeep.Outcome{Count: int64(n)}, err
	}
	if n == 0 {
		return upkeep.Outcome{Status: upkeep.Nothing}, nil
	}
	return upkeep.Outcome{Count: int64(n)}, nil
}

// upkeepPhoneImage restarts the phone only when a newer image is there, and holds automations meanwhile.
func (a *App) upkeepPhoneImage(ctx context.Context) (upkeep.Outcome, error) {
	if !a.Settings.Bool(ctx, "upkeep.phoneImage") {
		return upkeep.Outcome{Status: upkeep.Skipped, Code: codeOff}, nil
	}
	if a.Fleet == nil {
		return upkeep.Outcome{Status: upkeep.Skipped, Code: codeNoSupport}, nil
	}
	pending, err := a.Fleet.ImagePending(ctx)
	if errors.Is(err, fleet.ErrUnsupported) {
		return upkeep.Outcome{Status: upkeep.Skipped, Code: codeNoSupport}, nil
	}
	if err != nil {
		return upkeep.Outcome{}, err
	}
	if !pending {
		return upkeep.Outcome{Status: upkeep.Nothing}, nil
	}
	if a.Installs != nil && a.Installs.Working() {
		if err := a.settleInstalls(ctx); err != nil {
			return upkeep.Outcome{}, err
		}
	}
	release := a.Upkeep.Hold()
	defer release()
	if err := a.backupBeforeUpdate(ctx, "image"); err != nil {
		return upkeep.Outcome{}, err
	}
	if _, err := a.Fleet.UpdateImage(ctx, 0); err != nil {
		if errors.Is(err, fleet.ErrUpdateFailed) {
			return upkeep.Outcome{Code: codeRolledBack}, err
		}
		return upkeep.Outcome{}, err
	}
	return upkeep.Outcome{}, nil
}
