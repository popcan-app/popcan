package fleet

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/sidecar"
)

const (
	backoffMin = 500 * time.Millisecond
	backoffMax = 30 * time.Second
	dialWait   = 20 * time.Second
	maxSubs    = 32
)

type conn struct {
	id       string
	endpoint string
	client   *sidecar.Client
	lim      PoolLimits
	log      *slog.Logger
	sem      chan struct{}

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu        sync.Mutex
	idle      []*deviceapi.Client
	features  []string
	connected bool
	subs      map[int]chan deviceapi.Event
	nextSub   int
}

func newConn(id, endpoint string, cl *sidecar.Client, lim PoolLimits, log *slog.Logger) *conn {
	ctx, cancel := context.WithCancel(context.Background())
	return &conn{id: id, endpoint: endpoint, client: cl, lim: lim, log: log, sem: make(chan struct{}, lim.Open), ctx: ctx, cancel: cancel, subs: map[int]chan deviceapi.Event{}}
}

func (c *conn) start() {
	c.wg.Go(c.events)
}

func (c *conn) close() {
	c.cancel()
	c.wg.Wait()
	c.mu.Lock()
	idle := c.idle
	c.idle = nil
	for k, ch := range c.subs {
		close(ch)
		delete(c.subs, k)
	}
	c.mu.Unlock()
	for _, cl := range idle {
		_ = cl.Close()
	}
}

func (c *conn) status() (bool, []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.connected, slices.Clone(c.features)
}

func (c *conn) acquire(ctx context.Context) (*deviceapi.Client, func(), error) {
	select {
	case c.sem <- struct{}{}:
	case <-ctx.Done():
		return nil, nil, ErrBusy
	case <-c.ctx.Done():
		return nil, nil, ErrNotRunning
	}
	cl, err := c.take(ctx)
	if err != nil {
		<-c.sem
		return nil, nil, err
	}
	var once sync.Once
	release := func() {
		once.Do(func() {
			c.put(cl)
			<-c.sem
		})
	}
	return cl, release, nil
}

func (c *conn) take(ctx context.Context) (*deviceapi.Client, error) {
	c.mu.Lock()
	for len(c.idle) > 0 {
		cl := c.idle[len(c.idle)-1]
		c.idle = c.idle[:len(c.idle)-1]
		if cl.Err() == nil {
			c.mu.Unlock()
			return cl, nil
		}
	}
	c.mu.Unlock()
	dctx, cancel := context.WithTimeout(ctx, dialWait)
	defer cancel()
	stop := context.AfterFunc(c.ctx, cancel)
	defer stop()
	return c.client.Dial(dctx)
}

func (c *conn) put(cl *deviceapi.Client) {
	c.mu.Lock()
	if cl.Err() == nil && c.ctx.Err() == nil && len(c.idle) < c.lim.Idle {
		c.idle = append(c.idle, cl)
		c.mu.Unlock()
		return
	}
	c.mu.Unlock()
	_ = cl.Close()
}

func (c *conn) subscribe() (<-chan deviceapi.Event, func()) {
	ch := make(chan deviceapi.Event, c.lim.EventsBuf)
	c.mu.Lock()
	if c.ctx.Err() != nil || len(c.subs) >= maxSubs {
		c.mu.Unlock()
		close(ch)
		return ch, func() {}
	}
	k := c.nextSub
	c.nextSub++
	c.subs[k] = ch
	c.mu.Unlock()
	var once sync.Once
	return ch, func() {
		once.Do(func() {
			c.mu.Lock()
			if s, ok := c.subs[k]; ok {
				delete(c.subs, k)
				close(s)
			}
			c.mu.Unlock()
		})
	}
}

func (c *conn) waitConnected(ctx context.Context) error {
	t := time.NewTicker(20 * time.Millisecond)
	defer t.Stop()
	limit := time.NewTimer(dialWait)
	defer limit.Stop()
	for {
		if ok, _ := c.status(); ok {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-c.ctx.Done():
			return ErrNotRunning
		case <-limit.C:
			return sidecar.ErrUnavailable
		case <-t.C:
		}
	}
}

func (c *conn) publish(ev deviceapi.Event) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, ch := range c.subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

func (c *conn) setConnected(ok bool, features []string) {
	c.mu.Lock()
	c.connected = ok
	if ok {
		c.features = slices.Sorted(slices.Values(features))
	}
	c.mu.Unlock()
}

func (c *conn) events() {
	wait := backoffMin
	for c.ctx.Err() == nil {
		dctx, cancel := context.WithTimeout(c.ctx, dialWait)
		cl, err := c.client.Dial(dctx)
		cancel()
		if err != nil {
			c.setConnected(false, nil)
			select {
			case <-c.ctx.Done():
				return
			case <-time.After(wait):
			}
			wait = min(wait*2, backoffMax)
			continue
		}
		wait = backoffMin
		c.setConnected(true, cl.Hello().Features)
		c.pump(cl)
		_ = cl.Close()
		c.setConnected(false, nil)
	}
}

func (c *conn) pump(cl *deviceapi.Client) {
	for {
		select {
		case <-c.ctx.Done():
			return
		case ev, ok := <-cl.Events():
			if !ok {
				return
			}
			c.publish(ev)
		}
	}
}
