package mesh

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"io"
	"log"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/popcan-app/contracts/id"
	"github.com/popcan-app/contracts/relay"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/auth"
)

const maxNodeConns = 24

type Peer struct {
	ID   string
	Key  relay.EndpointID
	Name string
	Main bool
}

type Roster func(ctx context.Context) ([]Peer, error)

type Stream interface {
	net.Conn
	RemoteID() relay.EndpointID
}

type NodeOptions struct {
	Roster Roster
	Listen func(mains []relay.EndpointID) (net.Listener, error)
	Log    *slog.Logger
}

type Node struct {
	API *api.Server

	opt   NodeOptions
	token string
	allow *http.ServeMux
	srv   *http.Server
	conns conns
	wg    sync.WaitGroup

	mu     sync.Mutex
	ln     net.Listener
	mains  []relay.EndpointID
	closed bool
}

type callerKey struct{}

func NewNode(opt NodeOptions) *Node {
	if opt.Log == nil {
		opt.Log = slog.New(slog.DiscardHandler)
	}
	n := &Node{opt: opt, token: rand.Text(), allow: http.NewServeMux(), conns: conns{max: maxNodeConns}}
	n.API = api.New(n)
	n.allow.Handle("GET "+devicesPath, n.handle(false))
	for _, r := range routes {
		n.allow.Handle(r.method+" "+devicesPath+"/{id}"+r.path, n.handle(r.upgrade))
	}
	n.srv = &http.Server{
		Handler:           http.HandlerFunc(n.serve),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    maxHeader,
		ErrorLog:          log.New(io.Discard, "", 0),
		ConnContext: func(ctx context.Context, c net.Conn) context.Context {
			return context.WithValue(ctx, callerKey{}, c.(*conn).key)
		},
	}
	return n
}

func (n *Node) Authenticate(ctx context.Context, token string) (auth.Principal, error) {
	key, ok := ctx.Value(callerKey{}).(relay.EndpointID)
	if !ok || subtle.ConstantTimeCompare([]byte(token), []byte(n.token)) != 1 {
		return auth.Principal{}, auth.ErrUnauthorized
	}
	server, err := id.EncodeID(key[:])
	if err != nil {
		return auth.Principal{}, auth.ErrUnauthorized
	}
	return auth.Principal{Kind: "server", TokenID: server, Scopes: []string{scopeRead, scopeWrite}}, nil
}

func (n *Node) approved(ctx context.Context, key relay.EndpointID) bool {
	list, err := n.opt.Roster(ctx)
	if err != nil {
		return false
	}
	for _, p := range list {
		if p.Main && p.Key == key {
			return true
		}
	}
	return false
}

func (n *Node) serve(w http.ResponseWriter, r *http.Request) {
	key, ok := r.Context().Value(callerKey{}).(relay.EndpointID)
	if !ok || !n.approved(r.Context(), key) {
		w.Header().Set("Connection", "close")
		http.Error(w, "not this server's main server", http.StatusForbidden)
		return
	}
	n.allow.ServeHTTP(w, r)
}

func (n *Node) handle(upgrade bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r = r.Clone(r.Context())
		r.Header = inbound(r.Header, upgrade && wantsUpgrade(r.Header))
		r.Header.Set("Authorization", "Bearer "+n.token)
		r.Host = "mesh"
		n.API.Mux.ServeHTTP(w, r)
	}
}

func (n *Node) Sync(ctx context.Context) {
	list, err := n.opt.Roster(ctx)
	if err != nil {
		return
	}
	var mains []relay.EndpointID
	for _, p := range list {
		if p.Main && !slices.Contains(mains, p.Key) {
			mains = append(mains, p.Key)
		}
	}
	slices.SortFunc(mains, func(a, b relay.EndpointID) int { return bytes.Compare(a[:], b[:]) })
	n.conns.drop(func(k relay.EndpointID) bool { return slices.Contains(mains, k) })
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.closed {
		return
	}
	if n.ln != nil && !slices.Equal(n.mains, mains) {
		_ = n.ln.Close()
		n.ln, n.mains = nil, nil
	}
	if len(mains) == 0 || n.ln != nil {
		return
	}
	ln, err := n.opt.Listen(mains)
	if err != nil {
		n.opt.Log.Warn("the main server cannot reach this server's devices")
		return
	}
	n.ln, n.mains = ln, mains
	n.wg.Go(func() { _ = n.srv.Serve(&door{Listener: ln, n: n}) })
}

func (n *Node) Listening() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.ln != nil
}

func (n *Node) Close() error {
	n.mu.Lock()
	n.closed = true
	if n.ln != nil {
		_ = n.ln.Close()
		n.ln = nil
	}
	n.mu.Unlock()
	n.conns.close()
	_ = n.srv.Close()
	n.wg.Wait()
	return nil
}

type door struct {
	net.Listener
	n *Node
}

func (d *door) Accept() (net.Conn, error) {
	for {
		c, err := d.Listener.Accept()
		if err != nil {
			return nil, err
		}
		s, ok := c.(Stream)
		if !ok || !d.n.approved(context.Background(), s.RemoteID()) {
			_ = c.Close()
			continue
		}
		if out, ok := d.n.conns.add(c, s.RemoteID()); ok {
			return out, nil
		}
		_ = c.Close()
	}
}
