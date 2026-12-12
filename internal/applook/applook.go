package applook

import (
	"context"
	"errors"
	"math"
	"strconv"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/assets"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/wallet"
)

const (
	Owner      = "wallet:apps"
	cacheFor   = time.Hour
	maxCache   = 256
	maxDevices = 4
	minShare   = 0.05
)

var ErrNoApp = errors.New("applook: no running device has the app")

type Devices interface {
	Running(ctx context.Context) []string
	Do(ctx context.Context, id string, f func(*deviceapi.Client) error) error
}

type Saver interface {
	Save(ctx context.Context, owner string, data []byte) (assets.Asset, error)
}

type entry struct {
	look wallet.WalletLook
	at   time.Time
}

type Service struct {
	dev    Devices
	assets Saver
	now    func() time.Time

	mu    sync.Mutex
	cache map[string]entry
}

func New(dev Devices, a Saver, now func() time.Time) *Service {
	return &Service{dev: dev, assets: a, now: now, cache: map[string]entry{}}
}

func (s *Service) Look(ctx context.Context, device, pkg string) (wallet.WalletLook, error) {
	if l, ok := s.cached(pkg); ok {
		return l, nil
	}
	ids := []string{}
	if device != "" {
		ids = append(ids, device)
	}
	for _, id := range s.dev.Running(ctx) {
		if id != device && len(ids) < maxDevices {
			ids = append(ids, id)
		}
	}
	err := ErrNoApp
	for _, id := range ids {
		var l wallet.WalletLook
		if l, err = s.read(ctx, id, pkg); err == nil {
			s.keep(pkg, l)
			return l, nil
		}
		if ctx.Err() != nil {
			break
		}
	}
	return wallet.WalletLook{}, err
}

func (s *Service) read(ctx context.Context, device, pkg string) (wallet.WalletLook, error) {
	var png []byte
	var declared deviceapi.AppColors
	err := s.dev.Do(ctx, device, func(c *deviceapi.Client) error {
		var err error
		if png, err = c.AppIcon(ctx, pkg); err != nil {
			return err
		}
		if c.Hello().Has(deviceapi.FeatureAppColors) {
			declared, _ = c.AppColors(ctx, pkg)
		}
		return nil
	})
	if err != nil {
		return wallet.WalletLook{}, err
	}
	a, err := s.assets.Save(ctx, Owner, png)
	if err != nil {
		return wallet.WalletLook{}, err
	}
	swatches, _ := assets.Colors(png)
	color, from := Pick([]string{declared.Primary, declared.Accent, declared.Background}, swatches)
	return wallet.WalletLook{Icon: a.Ref, Color: color, From: from}, nil
}

func (s *Service) cached(pkg string) (wallet.WalletLook, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.cache[pkg]
	if !ok || s.now().Sub(e.at) > cacheFor {
		return wallet.WalletLook{}, false
	}
	return e.look, true
}

func (s *Service) keep(pkg string, l wallet.WalletLook) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.cache) >= maxCache {
		clear(s.cache)
	}
	s.cache[pkg] = entry{look: l, at: s.now()}
}

func Pick(declared []string, icon []assets.Swatch) (string, string) {
	for _, c := range declared {
		if usable(c) {
			return c, "theme"
		}
	}
	for _, sw := range icon {
		if sw.Share >= minShare && usable(sw.Color) {
			return sw.Color, "icon"
		}
	}
	for _, c := range declared {
		if valid(c) {
			return c, "theme"
		}
	}
	if len(icon) > 0 && valid(icon[0].Color) {
		return icon[0].Color, "icon"
	}
	return "", ""
}

func valid(c string) bool {
	if len(c) != 7 || c[0] != '#' {
		return false
	}
	_, err := strconv.ParseUint(c[1:], 16, 32)
	return err == nil
}

func usable(c string) bool {
	if !valid(c) {
		return false
	}
	v, _ := strconv.ParseUint(c[1:], 16, 32)
	r, g, b := float64(v>>16&0xff)/255, float64(v>>8&0xff)/255, float64(v&0xff)/255
	hi, lo := math.Max(r, math.Max(g, b)), math.Min(r, math.Min(g, b))
	l := (hi + lo) / 2
	if l < 0.08 || l > 0.92 || hi == lo {
		return false
	}
	return (hi-lo)/(1-math.Abs(2*l-1)) >= 0.2
}
