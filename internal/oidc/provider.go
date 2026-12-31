package oidc

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/store/db"
)

type Options struct {
	Q      *db.Queries
	People People
	Apps   Apps
	Now    func() time.Time
	Log    *slog.Logger
}

// Provider is the Service. Codes and tokens are in memory only, so a restart costs one more click.
type Provider struct {
	o      Options
	grants grants
	server *http.Server
	conns  chan net.Conn
	closed chan struct{}
	once   sync.Once

	keyMu sync.Mutex
	kept  *keys
	row   db.OidcKey

	connMu sync.Mutex
	open   map[string]int
}

var _ Service = (*Provider)(nil)

func New(o Options) *Provider {
	p := &Provider{o: o, conns: make(chan net.Conn), closed: make(chan struct{}), open: map[string]int{}}
	p.server = &http.Server{
		Handler: p.routes(),
		ConnContext: func(ctx context.Context, c net.Conn) context.Context {
			if x, ok := c.(*fromApp); ok {
				return context.WithValue(ctx, appKey{}, x.app)
			}
			return ctx
		},
		ReadTimeout:    30 * time.Second,
		WriteTimeout:   30 * time.Second,
		IdleTimeout:    2 * time.Minute,
		MaxHeaderBytes: 32 << 10,
		ErrorLog:       slog.NewLogLogger(o.Log.Handler(), slog.LevelDebug),
	}
	go func() { _ = p.server.Serve(listener{p}) }()
	return p
}

// Close ends every connection of an app.
func (p *Provider) Close() error { return p.server.Close() }

func (p *Provider) End(app string) { p.grants.end(app) }
