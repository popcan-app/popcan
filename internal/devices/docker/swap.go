package docker

import (
	"context"
	"net/http"
	"net/url"
	"time"

	"github.com/popcan-app/popcan/internal/coldmem"
)

const (
	swapLook   = time.Minute
	everything = 1 << 60
)

// withSwap is a limit of memory as engines take it, memory and swap together. When the machine has another swap than at
// the last look of WatchSwap, the next look sets every phone again: it could have changed back by then.
func (p *Provider) withSwap(c Config, limit int64) int64 {
	h := coldmem.Host{Proc: c.Proc}
	if now := h.Share(everything); now != p.zram.Load() {
		p.zram.Store(-1)
	}
	return limit + h.Share(limit)
}

// shareSwap gives a phone with a limit of memory the share of zram this machine has for it now.
func (p *Provider) shareSwap(ctx context.Context, c Config, e *engine, a containerInfo) error {
	limit := a.HostConfig.Memory
	if limit <= 0 {
		return nil
	}
	both := p.withSwap(c, limit)
	if a.HostConfig.MemorySwap == both {
		return nil
	}
	body := map[string]int64{"Memory": limit, "MemorySwap": both}
	return mapErr(e.do(ctx, http.MethodPost, "/containers/"+url.PathEscape(androidName(metaFrom(a).ID))+"/update", nil, body, nil))
}

// WatchSwap follows zram that comes or goes, and a swap on a disk that joins it, while phones run. It asks the engine
// only when the machine's answer is another one.
func (p *Provider) WatchSwap(ctx context.Context) {
	p.zram.Store(-1)
	t := time.NewTicker(swapLook)
	defer t.Stop()
	for {
		p.lookAtSwap(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (p *Provider) lookAtSwap(ctx context.Context) {
	c, e := p.config(ctx)
	now := coldmem.Host{Proc: c.Proc}.Share(everything)
	if now == p.zram.Load() {
		return
	}
	p.zram.Store(now)
	phones, err := p.List(ctx)
	if err != nil {
		p.zram.Store(-1)
		return
	}
	for _, d := range phones {
		if err := p.shareSwapOf(ctx, c, e, d.ID); err != nil {
			c.Log.Warn("the phone's share of zram not updated", "device", d.ID, "err", err)
			p.zram.Store(-1)
		}
	}
}

func (p *Provider) shareSwapOf(ctx context.Context, c Config, e *engine, id string) error {
	defer p.lock(id)()
	a, err := p.inspect(ctx, e, androidName(id))
	if err != nil {
		return err
	}
	return p.shareSwap(ctx, c, e, a)
}
