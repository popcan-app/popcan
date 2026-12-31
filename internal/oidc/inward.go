package oidc

import (
	"context"
	"net"
	"sync"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// maxConns is how many connections one app has at a time.
const maxConns = 64

type appKey struct{}

type fromApp struct {
	net.Conn
	app  string
	once sync.Once
	gone func()
}

func (c *fromApp) Close() error {
	c.once.Do(c.gone)
	return c.Conn.Close()
}

// Take hands a connection over and does not wait for its end.
func (p *Provider) Take(ctx context.Context, app, service string, c net.Conn) {
	if app == "" || service != spec.WaySignIn || !p.enter(app) {
		_ = c.Close()
		return
	}
	in := &fromApp{Conn: c, app: app, gone: func() { p.leave(app) }}
	select {
	case p.conns <- in:
	case <-p.closed:
		_ = in.Close()
	case <-ctx.Done():
		_ = in.Close()
	}
}

func (p *Provider) enter(app string) bool {
	p.connMu.Lock()
	defer p.connMu.Unlock()
	if p.open[app] >= maxConns {
		return false
	}
	p.open[app]++
	return true
}

func (p *Provider) leave(app string) {
	p.connMu.Lock()
	defer p.connMu.Unlock()
	if p.open[app]--; p.open[app] <= 0 {
		delete(p.open, app)
	}
}

type listener struct{ p *Provider }

func (l listener) Accept() (net.Conn, error) {
	select {
	case c := <-l.p.conns:
		return c, nil
	case <-l.p.closed:
		return nil, net.ErrClosed
	}
}

func (l listener) Close() error {
	l.p.once.Do(func() { close(l.p.closed) })
	return nil
}

func (listener) Addr() net.Addr { return &net.UnixAddr{Name: "apps", Net: "unix"} }
