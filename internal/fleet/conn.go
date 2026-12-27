package fleet

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/sidecar"
)

const (
	backoffMin = 500 * time.Millisecond
	backoffMax = 30 * time.Second
	// backoffBoot is the longest pause while the phone is starting.
	backoffBoot = 4 * time.Second
	dialWait    = 20 * time.Second
	// farWait is connectWait for a phone whose provider makes the connections, and knows how long that may take.
	farWait = 15 * time.Second
	maxSubs = 32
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
	ready     bool
	subs      map[int]chan deviceapi.Event
	nextSub   int

	side     chan struct{}
	long     chan struct{}
	pinned   func(uid uint32)
	reach    func(ctx context.Context) error
	starting func() bool
	isolated bool
	seen     bool
}

func newConn(id, endpoint string, cl *sidecar.Client, lim PoolLimits, log *slog.Logger) *conn {
	ctx, cancel := context.WithCancel(context.Background())
	return &conn{id: id, endpoint: endpoint, client: cl, lim: lim, log: log, sem: make(chan struct{}, lim.Open), side: make(chan struct{}, maxSideSockets), long: make(chan struct{}, maxApart), ctx: ctx, cancel: cancel, subs: map[int]chan deviceapi.Event{}}
}

const (
	maxSideSockets = 6
	maxApart       = 4
)

// reaching is an HTTP client whose bare connection may take wait at most. Each connection to a phone gets its own, so none
// is reused that belongs to an address from before.
func reaching(wait time.Duration, dial func(ctx context.Context, network, addr string) (net.Conn, error)) *http.Client {
	return &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			ctx, cancel := context.WithTimeout(ctx, wait)
			defer cancel()
			return dial(ctx, network, addr)
		},
		MaxIdleConns:    4,
		IdleConnTimeout: 30 * time.Second,
	}}
}

// dialer connects to the phone the way its provider does, else directly.
func dialer(p devices.Provider) *http.Client {
	if c, ok := p.(devices.Connector); ok {
		return reaching(farWait, func(ctx context.Context, _, addr string) (net.Conn, error) { return c.Connect(ctx, addr) })
	}
	return reaching(devices.ConnectWait, (&net.Dialer{}).DialContext)
}

const EventReconnected = "fleet.reconnected"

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
	return c.connected, append([]string{}, c.features...)
}

func (c *conn) isReady() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.connected && c.ready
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
	return c.sidecar().Dial(dctx)
}

func (c *conn) apart(ctx context.Context, f func(*deviceapi.Client) error) error {
	select {
	case c.long <- struct{}{}:
		defer func() { <-c.long }()
	case <-ctx.Done():
		return ErrBusy
	case <-c.ctx.Done():
		return ErrNotRunning
	}
	dctx, cancel := context.WithTimeout(ctx, dialWait)
	stop := context.AfterFunc(c.ctx, cancel)
	cl, err := c.sidecar().Dial(dctx)
	stop()
	cancel()
	if err != nil {
		return err
	}
	defer context.AfterFunc(c.ctx, func() { _ = cl.Close() })()
	defer func() { _ = cl.Close() }()
	return f(cl)
}

func (c *conn) sidecar() *sidecar.Client {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.client
}

func (c *conn) pin(ctx context.Context, cl *deviceapi.Client) bool {
	sc := c.sidecar()
	if _, ok := sc.Peer(); ok || c.pinned == nil {
		return false
	}
	want := cl.Hello().UID
	if want == nil {
		return false
	}
	hctx, cancel := context.WithTimeout(ctx, dialWait)
	h, err := sc.Health(hctx)
	cancel()
	if err != nil || h.PeerUID == nil || *h.PeerUID != *want {
		return false
	}
	c.pinned(*want)
	c.mu.Lock()
	c.client = sc.WithPeer(*want)
	c.mu.Unlock()
	return true
}

func (c *conn) isolate(ctx context.Context, cl *deviceapi.Client) {
	if c.isolated || !cl.Hello().Has("isolation") {
		return
	}
	port := endpointPort(c.endpoint)
	if port == 0 {
		return
	}
	ictx, cancel := context.WithTimeout(ctx, dialWait)
	defer cancel()
	var keep []string
	if cl.Hello().Has("isolationSubnets") {
		st, err := cl.NetIsolation(ictx)
		if err != nil {
			if ctx.Err() == nil {
				c.log.Warn("device isolation unreadable", "device", c.id, "code", deviceapi.Code(err), "error", err)
			}
			return
		}
		keep = make([]string, 0, len(st.Extra))
		for _, p := range st.Extra {
			keep = append(keep, p.String())
		}
	}
	if _, err := cl.IsolationSet(ictx, netplan.IsolationPorts(port), keep); err != nil {
		if ctx.Err() == nil {
			c.log.Warn("device isolation refused", "device", c.id, "code", deviceapi.Code(err), "error", err)
		}
		return
	}
	c.isolated = true
}

func endpointPort(endpoint string) int {
	u, err := url.Parse(endpoint)
	if err != nil {
		return 0
	}
	n, err := strconv.Atoi(u.Port())
	if err != nil || n < 1 || n > 65535 {
		return 0
	}
	return n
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

func (c *conn) setConnected(ok bool, features []string, ready bool) {
	c.mu.Lock()
	c.connected = ok
	c.ready = ok && ready
	if ok {
		c.features = slices.Sorted(slices.Values(features))
	}
	c.mu.Unlock()
}

func (c *conn) pause(wait time.Duration) time.Duration {
	if c.starting != nil && c.starting() {
		return min(wait, backoffBoot)
	}
	return min(wait, backoffMax)
}

func (c *conn) events() {
	wait := backoffMin
	for c.ctx.Err() == nil {
		dctx, cancel := context.WithTimeout(c.ctx, dialWait)
		cl, err := c.sidecar().Dial(dctx)
		cancel()
		if err != nil {
			if errors.Is(err, sidecar.ErrPeer) {
				c.log.Warn("device socket served by an unexpected process", "device", c.id)
			}
			c.setConnected(false, nil, false)
			wait = c.pause(wait)
			select {
			case <-c.ctx.Done():
				return
			case <-time.After(wait):
			}
			wait *= 2
			if c.reach != nil {
				rctx, cancel := context.WithTimeout(c.ctx, dialWait)
				_ = c.reach(rctx)
				cancel()
			}
			continue
		}
		wait = backoffMin
		if c.pin(c.ctx, cl) {
			_ = cl.Close()
			continue
		}
		c.isolate(c.ctx, cl)
		c.setConnected(true, cl.Hello().Features, cl.Hello().IsReady())
		if c.seen {
			c.publish(deviceapi.Event{Name: EventReconnected})
		}
		c.seen = true
		c.pump(cl)
		_ = cl.Close()
		c.setConnected(false, nil, false)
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
			if ev.Name == deviceapi.EventDeviceReady {
				c.mu.Lock()
				c.ready = c.connected
				c.mu.Unlock()
			}
			c.publish(ev)
		}
	}
}
