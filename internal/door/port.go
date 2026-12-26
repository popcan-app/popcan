package door

import (
	"context"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"sync"
	"time"

	"golang.org/x/net/netutil"
)

type limits struct {
	heads, idle time.Duration
	most        int
}

var usual = limits{heads: 30 * time.Second, idle: idle, most: 1024}

const maxHeads = 64 << 10

// Serve answers on ln until ctx ends, and ends open WebSockets with it. A body has no limit, a head has.
func Serve(ctx context.Context, ln net.Listener, h http.Handler) error {
	return serve(ctx, ln, h, usual)
}

// ServePort is Serve for the port of one app. There are many of them, so each takes fewer connections.
func ServePort(ctx context.Context, ln net.Listener, h http.Handler) error {
	l := usual
	l.most = 256
	return serve(ctx, ln, h, l)
}

func serve(ctx context.Context, ln net.Listener, h http.Handler, l limits) error {
	srv := &http.Server{
		Handler: h, ReadHeaderTimeout: l.heads, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: maxHeads, ErrorLog: log.New(io.Discard, "", 0),
		BaseContext: func(net.Listener) context.Context { return ctx },
	}
	stop := context.AfterFunc(ctx, func() { _ = srv.Close() })
	defer stop()
	if err := srv.Serve(slowListener{netutil.LimitListener(ln, l.most), l.idle}); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

type slowListener struct {
	net.Listener
	idle time.Duration
}

func (l slowListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return &slowConn{Conn: c, idle: l.idle}, nil
}

// slowConn ends when nothing went either way for a while. While the server sets no limit of its own for reading, such as
// the one for heads, both ways count.
type slowConn struct {
	net.Conn
	idle time.Duration

	mu   sync.Mutex
	free bool
}

func (c *slowConn) SetReadDeadline(t time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.free = t.IsZero(); c.free {
		t = time.Now().Add(c.idle)
	}
	return c.Conn.SetReadDeadline(t)
}

func (c *slowConn) SetDeadline(t time.Time) error {
	if err := c.SetReadDeadline(t); err != nil {
		return err
	}
	return c.SetWriteDeadline(t)
}

func (c *slowConn) moved() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.free {
		_ = c.Conn.SetReadDeadline(time.Now().Add(c.idle))
	}
}

func (c *slowConn) Read(b []byte) (int, error) {
	c.moved()
	return c.Conn.Read(b)
}

func (c *slowConn) Write(b []byte) (int, error) {
	c.moved()
	_ = c.SetWriteDeadline(time.Now().Add(c.idle))
	return c.Conn.Write(b)
}
