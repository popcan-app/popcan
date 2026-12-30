package docker

import (
	"context"
	"net/http"
	"net/url"
	"time"

	"github.com/popcan-app/popcan/internal/coldmem"
)

const swapLook = time.Minute

// withSwap is a limit of memory as engines take it, memory and swap together.
func withSwap(c Config, limit int64) int64 { return limit + coldmem.Host{Proc: c.Proc}.Share(limit) }

// shareSwap gives a phone with a limit of memory the share of zram this machine has for it now.
func (p *Provider) shareSwap(ctx context.Context, c Config, e *engine, a containerInfo) error {
	limit := a.HostConfig.Memory
	if limit <= 0 || a.HostConfig.MemorySwap == withSwap(c, limit) {
		return nil
	}
	body := map[string]int64{"Memory": limit, "MemorySwap": withSwap(c, limit)}
	return mapErr(e.do(ctx, http.MethodPost, "/containers/"+url.PathEscape(androidName(metaFrom(a).ID))+"/update", nil, body, nil))
}

// WatchSwap follows zram that comes or goes, and a swap on a disk that joins it, while phones run. It asks the engine
// only when the machine's answer is another one.
func (p *Provider) WatchSwap(ctx context.Context) {
	t := time.NewTicker(swapLook)
	defer t.Stop()
	was := int64(-1)
	for {
		was = p.lookAtSwap(ctx, was)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (p *Provider) lookAtSwap(ctx context.Context, was int64) int64 {
	c, e := p.config(ctx)
	now := coldmem.Host{Proc: c.Proc}.Share(1 << 60)
	if now == was {
		return was
	}
	phones, err := p.List(ctx)
	if err != nil {
		return -1
	}
	for _, d := range phones {
		if err := p.shareSwapOf(ctx, c, e, d.ID); err != nil {
			c.Log.Warn("the phone's share of zram not updated", "device", d.ID, "err", err)
			now = -1
		}
	}
	return now
}

func (p *Provider) shareSwapOf(ctx context.Context, c Config, e *engine, id string) error {
	defer p.lock(id)()
	a, err := p.inspect(ctx, e, androidName(id))
	if err != nil {
		return err
	}
	return p.shareSwap(ctx, c, e, a)
}
