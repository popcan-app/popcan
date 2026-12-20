package runner

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/scripthost"
)

const (
	DefaultIdle = 2 * time.Minute
	DefaultWait = 10 * time.Second

	maxDial     = 30 * time.Minute
	maxGreeting = 30 * time.Second
	maxClose    = 10 * time.Second
)

var (
	errStarting = fmt.Errorf("%w: they are still starting (the first start downloads their image); try again in a minute", scripthost.ErrUnavailable)
	errVersion  = fmt.Errorf("%w: the scripts image was made for another version of Popcan (this one speaks protocol %d, which every script needs); pull the image named in the setting agents.image again, or set it back to the default", scripthost.ErrUnavailable, Version)
	errGreeting = fmt.Errorf("%w: the scripts image did not answer as expected; check the setting agents.image", scripthost.ErrUnavailable)
	errStopped  = fmt.Errorf("%w: the script runtime stopped; try again", scripthost.ErrUnavailable)
	errCut      = fmt.Errorf("%w: the script runtime stopped while the script ran; what the script did before that stays done", scripthost.ErrUnavailable)
	errClosed   = fmt.Errorf("%w: Popcan is shutting down", scripthost.ErrUnavailable)
)

// Link reaches a supervisor. Closing the connection ends it and every script under it.
type Link interface {
	Dial(ctx context.Context) (io.ReadWriteCloser, error)
}

type Options struct {
	Zone string
	// Idle is how long a supervisor without sessions is kept.
	Idle time.Duration
	// Wait is how long a session waits for a supervisor that is starting. The start goes on without it.
	Wait time.Duration
}

type Pool struct {
	link Link
	o    Options
	life context.Context //nolint:containedctx // a start outlives the session that asked for it and ends with the pool
	stop context.CancelFunc

	mu      sync.Mutex
	cur     *mux
	dialing *dial
}

type dial struct {
	done chan struct{}
	m    *mux
	err  error
}

func NewPool(l Link, o Options) *Pool {
	if o.Idle <= 0 {
		o.Idle = DefaultIdle
	}
	if o.Wait <= 0 {
		o.Wait = DefaultWait
	}
	life, stop := context.WithCancel(context.Background())
	return &Pool{link: l, o: o, life: life, stop: stop}
}

func (p *Pool) Start(ctx context.Context) (Conn, error) {
	return p.start(ctx, func(m *mux) (Conn, error) { return m.open(p.o.Zone) })
}

// StartBundle opens a session of the supervisor's bundler (Bundle).
func (p *Pool) StartBundle(ctx context.Context) (Conn, error) {
	return p.start(ctx, func(m *mux) (Conn, error) { return m.openAs(typeBundle, nil) })
}

func (p *Pool) start(ctx context.Context, open func(*mux) (Conn, error)) (Conn, error) {
	late := time.NewTimer(p.o.Wait)
	defer late.Stop()
	for {
		m, d := p.current()
		if m == nil {
			select {
			case <-d.done:
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-late.C:
				return nil, errStarting
			}
			if d.err != nil {
				return nil, d.err
			}
			m = d.m
		}
		c, err := open(m)
		if err == nil {
			return c, nil
		}
		p.forget(m)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-late.C:
			return nil, errStopped
		default:
		}
	}
}

func (p *Pool) current() (*mux, *dial) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cur != nil {
		return p.cur, nil
	}
	if p.dialing == nil {
		d := &dial{done: make(chan struct{})}
		p.dialing = d
		go p.dial(d)
	}
	return nil, p.dialing
}

func (p *Pool) forget(m *mux) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cur == m {
		p.cur = nil
	}
}

func (p *Pool) dial(d *dial) {
	d.m, d.err = p.connect()
	p.mu.Lock()
	p.dialing = nil
	if d.err == nil && p.life.Err() != nil {
		d.m.fail(errClosed)
		d.err = errClosed
	}
	if d.err == nil {
		p.cur = d.m
	}
	p.mu.Unlock()
	close(d.done)
}

func (p *Pool) connect() (*mux, error) {
	if p.life.Err() != nil {
		return nil, errClosed
	}
	ctx, cancel := context.WithTimeout(p.life, maxDial)
	defer cancel()
	rw, err := p.link.Dial(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", scripthost.ErrUnavailable, clip(err.Error(), maxLabel))
	}
	m := newMux(rw, p.o.Idle)
	if err := p.greet(ctx, m); err != nil {
		m.fail(errLink)
		<-m.gone
		return nil, err
	}
	return m, nil
}

// greet runs an empty session, so an image that cannot run or speaks another protocol is known before a script is blamed for it.
func (p *Pool) greet(ctx context.Context, m *mux) error {
	ctx, cancel := context.WithTimeout(ctx, maxGreeting)
	defer cancel()
	c, err := m.open(p.o.Zone)
	if err != nil {
		return errGreeting
	}
	defer func() { _ = c.Close() }()
	defer context.AfterFunc(ctx, func() { _ = c.Close() })()
	var out message
	if writeFrame(c, request{Version: Version, Op: opLint, Files: map[string]string{}}) != nil || readFrame(bufio.NewReader(c), &out, MaxFrame) != nil || out.Kind != kindDone {
		return errGreeting
	}
	if out.Err != nil {
		if slices.Contains(out.Err.Kinds, "panic") && strings.HasSuffix(out.Err.Text, "protocol version") {
			return errVersion
		}
		return errGreeting
	}
	return nil
}

// Close ends every session and waits a short time for the supervisor to go.
func (p *Pool) Close() error {
	p.stop()
	p.mu.Lock()
	m, d := p.cur, p.dialing
	p.cur = nil
	p.mu.Unlock()
	late := time.After(maxClose)
	if d != nil {
		select {
		case <-d.done:
			if d.m != nil {
				m = d.m
			}
		case <-late:
			return errors.New("runner: the supervisor did not stop in time")
		}
	}
	if m == nil {
		return nil
	}
	m.fail(errLink)
	select {
	case <-m.gone:
		return nil
	case <-late:
		return errors.New("runner: the supervisor did not stop in time")
	}
}
