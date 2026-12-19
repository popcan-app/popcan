package app

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/api/devicesapi"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/settings"
)

const a11ySyncEvery = 30 * time.Second

func (a *App) a11yOptions(o *devicesapi.Options) {
	o.Holder = func(display int) (string, bool) {
		if a.Slots == nil {
			return "", false
		}
		h, ok := a.Slots.Snapshot().Driver(display)
		return h.Name, ok
	}
	o.Present = func(display int) {
		if a.Slots != nil && display == 0 {
			a.Slots.OwnerActivity()
		}
	}
	o.A11yOn = func(ctx context.Context) bool { return a.Settings.Get(ctx, "a11y.mode") == "on" }
	o.Excluded = func(ctx context.Context) []string { return packageList(a.Settings.Get(ctx, "a11y.excludePackages")) }
}

func packageList(v string) []string {
	var out []string
	for p := range strings.SplitSeq(v, ",") {
		if p = strings.TrimSpace(p); p != "" && deviceapi.ValidPackage(p) && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

// a11yConfig is what the phone is told of Accessibility mode: the service on for the whole device or off, and the
// apps the bridge stays off for. Nothing is hidden from an app; it sees accessibility as it is.
func a11yConfig(ctx context.Context, s *settings.Store) deviceapi.A11yConfig {
	mode := "off"
	if s.Get(ctx, "a11y.mode") == "on" {
		mode = "device"
	}
	ex := packageList(s.Get(ctx, "a11y.excludePackages"))
	if ex == nil {
		ex = []string{}
	}
	return deviceapi.A11yConfig{Mode: mode, ExcludePackages: &ex}
}

type a11ySync struct {
	m    *fleet.Manager
	s    *settings.Store
	kick chan struct{}
	mu   sync.Mutex
	last string
}

func (a *App) wireA11ySync(ctx context.Context, m *fleet.Manager) {
	y := &a11ySync{m: m, s: a.Settings, kick: make(chan struct{}, 1)}
	a.Settings.Subscribe(func(key, _ string) {
		if key == "a11y.mode" || key == "a11y.excludePackages" {
			select {
			case y.kick <- struct{}{}:
			default:
			}
		}
	})
	a.background(ctx, y.run)
}

func (y *a11ySync) run(ctx context.Context) {
	t := time.NewTicker(a11ySyncEvery)
	defer t.Stop()
	for {
		y.push(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-y.kick:
		}
	}
}

func (y *a11ySync) push(ctx context.Context) {
	if !y.m.Running() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cfg := a11yConfig(ctx, y.s)
	_ = y.m.Do(ctx, func(c *deviceapi.Client) error {
		if !c.Hello().Has(deviceapi.FeatureA11yMode) {
			return nil
		}
		key := fmt.Sprintf("%p %s %v", c, cfg.Mode, *cfg.ExcludePackages)
		y.mu.Lock()
		same := key == y.last
		y.mu.Unlock()
		if same {
			return nil
		}
		if _, err := c.A11ySet(ctx, cfg); err != nil {
			return err
		}
		y.mu.Lock()
		y.last = key
		y.mu.Unlock()
		return nil
	})
}
