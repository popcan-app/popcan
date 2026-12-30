package gate

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
)

// Inward serves the connections apps open to Popcan's address in their network.
type Inward struct {
	conns  chan net.Conn
	closed chan struct{}
	once   sync.Once
	server *http.Server
}

type fromApp struct {
	net.Conn
	app string
}

type appKey struct{}

// NewInward serves them with g. hosts are the addresses a signature may be made for.
func NewInward(g objects.Gate, hosts func() []string, log *slog.Logger) *Inward {
	in := &Inward{conns: make(chan net.Conn), closed: make(chan struct{})}
	in.server = &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			app, _ := r.Context().Value(appKey{}).(string)
			g.Serve(objects.From{App: app, Hosts: hosts()}, w, r)
		}),
		ConnContext: func(ctx context.Context, c net.Conn) context.Context {
			if x, ok := c.(*fromApp); ok {
				return context.WithValue(ctx, appKey{}, x.app)
			}
			return ctx
		},
		ReadHeaderTimeout: 30 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    64 << 10,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelDebug),
	}
	go func() { _ = in.server.Serve(listener{in}) }()
	return in
}

// Take hands a connection over and does not wait for its end.
func (in *Inward) Take(ctx context.Context, app, _ string, c net.Conn) {
	select {
	case in.conns <- &fromApp{Conn: c, app: app}:
	case <-in.closed:
		_ = c.Close()
	case <-ctx.Done():
		_ = c.Close()
	}
}

// Close ends every connection. Writes that were sent whole end at the storage all the same.
func (in *Inward) Close() error { return in.server.Close() }

type listener struct{ in *Inward }

func (l listener) Accept() (net.Conn, error) {
	select {
	case c := <-l.in.conns:
		return c, nil
	case <-l.in.closed:
		return nil, net.ErrClosed
	}
}

func (l listener) Close() error {
	l.in.once.Do(func() { close(l.in.closed) })
	return nil
}

func (listener) Addr() net.Addr { return &net.UnixAddr{Name: "apps", Net: "unix"} }
