package app

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/api/devicesapi"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/settings"
)

const (
	a11ySyncEvery  = 30 * time.Second
	readingSettles = 3 * time.Second
	readingRests   = 30 * time.Second
)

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
	o.ReadingOff = func(ctx context.Context) bool { return a.Settings.Get(ctx, "a11y.reading") == "off" }
	o.Excluded = a.keptApps
	o.Notice = a.agentsNotice
	o.As = a.phoneAs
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

// a11yConfig is what the phone is told of reading its screen: who does it and which apps nobody reads. An app is
// never told anything else than what is so.
func a11yConfig(ctx context.Context, s *settings.Store, modes bool) deviceapi.A11yConfig {
	mode := s.Get(ctx, "a11y.reading")
	if !modes {
		mode = map[string]string{"visible": "device"}[mode]
		mode = cmp.Or(mode, "off")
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
	on   *deviceapi.Client
	last string
	// mute is the phone that did not answer in time; calls of the owner do not wait for it again for readingRests.
	mute atomic.Pointer[mutePhone]
	wait time.Duration
}

type mutePhone struct {
	c     *deviceapi.Client
	until time.Time
}

// phoneAs marks the calls of anyone but the owner's own session as an agent's: a token is one, whichever door it uses.
func (a *App) phoneAs(ctx context.Context, c *deviceapi.Client) (*deviceapi.Client, error) {
	p, _ := api.PrincipalFrom(ctx)
	if p.Kind == "owner" {
		if a.a11y != nil {
			a.a11y.settle(ctx, c)
		}
		return c, nil
	}
	if p.Kind != "token" || p.Can("devices.write") {
		a.drives.noteToken(ctx, anyDisplay)
	}
	if a.a11y != nil {
		if err := a.a11y.kept(ctx, c); err != nil {
			return nil, err
		}
	}
	return c.ForAgent(), nil
}

func (a *App) keptApps(ctx context.Context) []string {
	return packageList(a.Settings.Get(ctx, "a11y.excludePackages"))
}

func (a *App) wireA11ySync(ctx context.Context, m *fleet.Manager) {
	y := &a11ySync{m: m, s: a.Settings, kick: make(chan struct{}, 1)}
	a.a11y = y
	a.Settings.Subscribe(func(key, _ string) {
		if key == "a11y.reading" || key == "a11y.excludePackages" {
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
	_ = y.m.Do(ctx, func(c *deviceapi.Client) error { return y.set(ctx, c) })
}

// kept is asked before every call of an agent, so that a change of the list, a new phone or a restart leaves no gap.
func (y *a11ySync) kept(ctx context.Context, c *deviceapi.Client) error {
	if err := y.set(ctx, c); err != nil {
		return err
	}
	if !c.Hello().Has(deviceapi.FeatureAgentCalls) && len(packageList(y.s.Get(ctx, "a11y.excludePackages"))) > 0 {
		return fmt.Errorf("%w: this phone cannot keep the owner's apps from agents until it is updated", agenttools.ErrDenied)
	}
	if !c.Hello().Has(deviceapi.FeatureReadingModes) && y.s.Get(ctx, "a11y.reading") == "off" {
		return fmt.Errorf("%w: reading the screen is off, and this phone cannot keep to that until it is updated", agenttools.ErrDenied)
	}
	return nil
}

func (y *a11ySync) set(ctx context.Context, c *deviceapi.Client) error {
	if !c.Hello().Has(deviceapi.FeatureA11yMode) {
		return nil
	}
	y.mu.Lock()
	defer y.mu.Unlock()
	return y.tell(ctx, c)
}

// settle lets a call of the owner wait shortly for the phone to have the latest choice, and never fails it.
func (y *a11ySync) settle(ctx context.Context, c *deviceapi.Client) {
	if !c.Hello().Has(deviceapi.FeatureA11yMode) {
		return
	}
	if m := y.mute.Load(); m != nil && m.c == c && time.Now().Before(m.until) {
		return
	}
	call := ctx
	ctx, cancel := context.WithTimeout(ctx, cmp.Or(y.wait, readingSettles))
	defer func() {
		if ctx.Err() == context.DeadlineExceeded && call.Err() == nil {
			y.mute.Store(&mutePhone{c: c, until: time.Now().Add(readingRests)})
		}
	}()
	if y.mu.TryLock() {
		defer cancel()
		defer y.mu.Unlock()
		_ = y.tell(ctx, c)
		return
	}
	done := make(chan struct{})
	go func() {
		defer cancel()
		defer close(done)
		_ = y.set(ctx, c)
	}()
	select {
	case <-done:
	case <-ctx.Done():
	}
}

func (y *a11ySync) tell(ctx context.Context, c *deviceapi.Client) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	cfg := a11yConfig(ctx, y.s, c.Hello().Has(deviceapi.FeatureReadingModes))
	key := fmt.Sprintf("%s %v", cfg.Mode, *cfg.ExcludePackages)
	if c == y.on && key == y.last {
		return nil
	}
	if _, err := c.A11ySet(ctx, cfg); err != nil {
		return err
	}
	y.on, y.last = c, key
	y.mute.Store(nil)
	return nil
}
