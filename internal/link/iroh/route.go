package iroh

import (
	"context"
	"slices"
	"time"

	"github.com/popcan-app/contracts/relay"
)

const (
	findLimit = 10 * time.Second
	maxTries  = 4
	maxFound  = 64
)

func (l *Link) DialPeer(ctx context.Context, peer relay.EndpointID, alpn string) (*Conn, error) {
	last := ErrUnreachable
	for _, url := range l.tries(ctx, peer) {
		tctx, cancel := context.WithTimeout(ctx, findLimit)
		c, err := l.Dial(tctx, peer, alpn, Route{Relay: url})
		cancel()
		if err == nil {
			l.remember(peer, url)
			return c, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if tctx.Err() != nil {
			err = ErrUnreachable
		}
		last = err
	}
	l.remember(peer, "")
	return nil, last
}

func (l *Link) tries(ctx context.Context, peer relay.EndpointID) []string {
	relays := l.opt.Portal.Relays(ctx)
	l.mu.Lock()
	first := []string{l.found[peer], l.status.Relay}
	l.mu.Unlock()
	out := make([]string, 0, maxTries)
	for _, url := range append(first, relays...) {
		if len(out) < maxTries && slices.Contains(relays, url) && !slices.Contains(out, url) {
			out = append(out, url)
		}
	}
	if len(out) == 0 {
		out = append(out, "")
	}
	return out
}

func (l *Link) remember(peer relay.EndpointID, url string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if url == "" {
		delete(l.found, peer)
		return
	}
	if _, ok := l.found[peer]; !ok && len(l.found) >= maxFound {
		clear(l.found)
	}
	l.found[peer] = url
}
