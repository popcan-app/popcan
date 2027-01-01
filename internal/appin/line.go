// Package appin is what the ways of an app into Popcan share: its connections, and its words made ready for a post.
package appin

import (
	"context"
	"net"
	"sync"
)

// MostConns is how many connections one app has on one line.
const MostConns = 20

// Line is the listener of one way. What is accepted from it says which app it is from.
type Line struct {
	service string
	conns   chan net.Conn
	closed  chan struct{}

	mu   sync.Mutex
	over bool
	open map[string]map[*conn]struct{}
}

type conn struct {
	net.Conn
	app  string
	line *Line
}

func NewLine(service string) *Line {
	return &Line{service: service, conns: make(chan net.Conn), closed: make(chan struct{}), open: map[string]map[*conn]struct{}{}}
}

// App is whose connection this is, or nothing for one that did not come through a line.
func App(c net.Conn) string {
	if in, ok := c.(*conn); ok {
		return in.app
	}
	return ""
}

// Take hands a connection over and does not wait for its end.
func (l *Line) Take(ctx context.Context, app, service string, c net.Conn) {
	in := &conn{Conn: c, app: app, line: l}
	if service != l.service || !l.enter(in) {
		_ = c.Close()
		return
	}
	select {
	case l.conns <- in:
	case <-l.closed:
		_ = in.Close()
	case <-ctx.Done():
		_ = in.Close()
	}
}

func (l *Line) enter(c *conn) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.over || c.app == "" || len(l.open[c.app]) >= MostConns {
		return false
	}
	if l.open[c.app] == nil {
		l.open[c.app] = map[*conn]struct{}{}
	}
	l.open[c.app][c] = struct{}{}
	return true
}

func (c *conn) Close() error {
	c.line.mu.Lock()
	defer c.line.mu.Unlock()
	return c.leave()
}

func (c *conn) leave() error {
	delete(c.line.open[c.app], c)
	if len(c.line.open[c.app]) == 0 {
		delete(c.line.open, c.app)
	}
	return c.Conn.Close()
}

func (l *Line) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

// Close ends every connection too.
func (l *Line) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.over {
		return nil
	}
	l.over = true
	close(l.closed)
	for _, of := range l.open {
		for c := range of {
			_ = c.leave()
		}
	}
	return nil
}

func (*Line) Addr() net.Addr { return &net.UnixAddr{Name: "apps", Net: "unix"} }
