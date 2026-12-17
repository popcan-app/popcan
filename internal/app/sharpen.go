package app

import (
	"context"
	"fmt"

	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/sharpen"
)

// cacheImages reaches the pictures in apps' caches for sharpen. It is the server's own
// read, outside any agent's lease: it neither shows nor changes anything on the device.
type cacheImages struct{ m *fleet.Manager }

func (c cacheImages) TopApp(ctx context.Context, display int) (string, int, error) {
	var top string
	var user int
	err := c.m.Do(ctx, func(cl *deviceapi.Client) error {
		tasks, err := cl.Tasks(ctx, &display)
		if t, ok := deviceapi.Foreground(tasks, display); ok {
			top, user = t.Package, t.User
		}
		return err
	})
	return top, user, err
}

func (c cacheImages) Images(ctx context.Context, pkg string, _ int, since int64, limit int) (sharpen.Listing, error) {
	var out sharpen.Listing
	err := c.m.Do(ctx, func(cl *deviceapi.Client) error {
		if !cl.Hello().Has(deviceapi.FeatureAppImages) {
			return sharpen.ErrUnsupported
		}
		list, err := cl.AppImages(ctx, pkg, since, limit)
		if err != nil {
			return err
		}
		out.Truncated = list.Truncated
		out.Entries = make([]sharpen.Entry, len(list.Images))
		for i, e := range list.Images {
			out.Entries[i] = sharpen.Entry(e)
		}
		return nil
	})
	return out, err
}

func (c cacheImages) Image(ctx context.Context, pkg string, _ int, path string, offset int64) ([]byte, error) {
	var out []byte
	err := c.m.Do(ctx, func(cl *deviceapi.Client) error {
		var err error
		out, err = cl.AppImage(ctx, pkg, path, offset)
		return err
	})
	if c := deviceapi.Code(err); c == "not_found" || c == "rejected" {
		return nil, fmt.Errorf("%w: %w", sharpen.ErrGone, err)
	}
	return out, err
}

func (a *App) wireSharpen(ctx context.Context) {
	if a.Fleet == nil || a.Agents.Assets == nil {
		return
	}
	svc := sharpen.New(sharpen.Options{
		Device: cacheImages{m: a.Fleet}, Assets: a.Agents.Assets, Q: a.Store.Q, Log: a.Log,
		Allowed: func(ctx context.Context, pkg string, user int) bool {
			if pkg == deviceShell || !a.Settings.Bool(ctx, "privacy.agentData") {
				return false
			}
			if a.Apps == nil {
				return true
			}
			l, err := a.Apps.Level(ctx, deviceapi.FormatAppTarget(pkg, user), asks.Open)
			return err == nil && l != asks.Never && l != asks.AskMe
		},
	})
	a.Agents.Sharpen = svc
	a.background(ctx, svc.Run)
}
