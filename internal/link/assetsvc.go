package link

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/popcan-app/contracts/bundle"

	"github.com/popcan-app/popcan/internal/link/assets"
)

const (
	assetRoute      = "/api/v1/link/assets/"
	failureCooldown = 5 * time.Minute
	maxFailures     = 256
)

var imageTypes = map[string]bool{"image/png": true, "image/jpeg": true, "image/webp": true, "image/gif": true}

func AssetPath(sha string) string {
	if !assets.ValidHash(sha) {
		return ""
	}
	return assetRoute + sha
}

type fetches struct {
	mu       sync.Mutex
	inflight map[string]chan struct{}
	failed   map[string]time.Time
}

func referenced(b *bundle.Bundle) map[string]bundle.Asset {
	out := map[string]bundle.Asset{}
	add := func(a *bundle.Asset) {
		if a != nil && assets.ValidHash(a.SHA256) {
			out[a.SHA256] = *a
		}
	}
	for _, n := range b.News {
		add(n.Image)
	}
	for _, a := range b.Catalog {
		add(a.Preview)
		for _, v := range a.Variants {
			add(v.Preview)
		}
	}
	for _, p := range b.Providers {
		add(p.Logo)
	}
	return out
}

func (s *Service) servable(ctx context.Context, sha string) (bundle.Asset, bool) {
	sw := s.opt.Switches(ctx)
	b, _ := s.current(ctx)
	if b == nil {
		return bundle.Asset{}, false
	}
	if sw.news() {
		for _, n := range b.News {
			if n.Image != nil && n.Image.SHA256 == sha {
				return *n.Image, true
			}
		}
	}
	if sw.achievements() {
		for _, a := range b.Catalog {
			if a.Preview != nil && a.Preview.SHA256 == sha {
				return *a.Preview, true
			}
			for _, v := range a.Variants {
				if v.Preview != nil && v.Preview.SHA256 == sha {
					return *v.Preview, true
				}
			}
		}
	}
	if sw.hosting() {
		for _, p := range b.Providers {
			if p.Logo != nil && p.Logo.SHA256 == sha {
				return *p.Logo, true
			}
		}
	}
	return bundle.Asset{}, false
}

func (s *Service) Asset(ctx context.Context, sha string) ([]byte, string, error) {
	if !s.opt.Switches(ctx).Enabled {
		return nil, "", ErrOff
	}
	if s.opt.Assets == nil || !assets.ValidHash(sha) {
		return nil, "", ErrNotFound
	}
	ref, ok := s.servable(ctx, sha)
	if !ok {
		return nil, "", ErrNotFound
	}
	for range 2 {
		if raw, err := s.opt.Assets.Get(sha); err == nil {
			return typed(raw)
		}
		wait, leader, err := s.claim(sha)
		if err != nil {
			return nil, "", err
		}
		if !leader {
			select {
			case <-wait:
				continue
			case <-ctx.Done():
				return nil, "", ErrFetch
			}
		}
		raw, err := s.download(ctx, ref)
		s.release(sha, err)
		if err != nil {
			return nil, "", err
		}
		return typed(raw)
	}
	return nil, "", ErrFetch
}

func typed(raw []byte) ([]byte, string, error) {
	ct := http.DetectContentType(raw)
	if !imageTypes[ct] {
		return nil, "", ErrDocument
	}
	return raw, ct, nil
}

func (s *Service) download(ctx context.Context, ref bundle.Asset) ([]byte, error) {
	if s.opt.Fetch == nil {
		return nil, ErrFetch
	}
	if ref.Size > s.opt.Assets.MaxItem() {
		return nil, ErrNotFound
	}
	raw, err := s.opt.Fetch.Asset(ctx, ref, s.opt.Assets.MaxItem())
	if err != nil {
		if errors.Is(err, ErrDocument) {
			return nil, ErrDocument
		}
		return nil, ErrFetch
	}
	if _, _, err := typed(raw); err != nil {
		return nil, err
	}
	if err := s.opt.Assets.Put(ref.SHA256, raw); err != nil {
		return nil, ErrDocument
	}
	return raw, nil
}

func (s *Service) claim(sha string) (chan struct{}, bool, error) {
	f := &s.fetches
	f.mu.Lock()
	defer f.mu.Unlock()
	if at, ok := f.failed[sha]; ok && s.opt.Now().Sub(at) < failureCooldown {
		return nil, false, ErrFetch
	}
	if ch, ok := f.inflight[sha]; ok {
		return ch, false, nil
	}
	if f.inflight == nil {
		f.inflight = map[string]chan struct{}{}
	}
	ch := make(chan struct{})
	f.inflight[sha] = ch
	return ch, true, nil
}

func (s *Service) release(sha string, err error) {
	f := &s.fetches
	f.mu.Lock()
	defer f.mu.Unlock()
	close(f.inflight[sha])
	delete(f.inflight, sha)
	if err == nil {
		delete(f.failed, sha)
		return
	}
	if f.failed == nil {
		f.failed = map[string]time.Time{}
	}
	now := s.opt.Now()
	for k, at := range f.failed {
		if now.Sub(at) >= failureCooldown {
			delete(f.failed, k)
		}
	}
	if len(f.failed) < maxFailures {
		f.failed[sha] = now
	}
}
