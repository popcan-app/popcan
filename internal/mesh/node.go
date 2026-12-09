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
	ID      string
	Key     relay.EndpointID
	Name    string
	Main    bool
	Address string
}

type Roster func(ctx context.Context) ([]Peer, error)

type Stream interface {
	net.Conn
	RemoteID() relay.EndpointID
}

type NodeOptions struct {
	Roster    Roster
	Listen    func(mains []relay.EndpointID) (net.Listener, error)
	DialMain  func(ctx context.Context, main Peer) (net.Conn, error)
	Rotations Rotations
	Log       *slog.Logger
}

type Node struct {
	API *api.Server

	opt    NodeOptions
	token  string
	allow  *http.ServeMux
	srv    *http.Server
	conns  conns
	back   *chanListener
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu     sync.Mutex
	ln     net.Listener
	mains  []relay.EndpointID
	revs   map[string]context.CancelFunc
	closed bool
}

type callerKey struct{}

func NewNode(opt NodeOptions) *Node {
	if opt.Log == nil {
		opt.Log = slog.New(slog.DiscardHandler)
	}
	ctx, cancel := context.WithCancel(context.Background())
	n := &Node{opt: opt, token: rand.Text(), allow: http.NewServeMux(), conns: conns{max: maxNodeConns}, back: newChanListener(), ctx: ctx, cancel: cancel, revs: map[string]context.CancelFunc{}}
	n.API = api.New(n)
	n.allow.Handle("GET "+devicesPath, n.handle(false))
	n.allow.Handle("POST "+devicesPath, n.handle(false))
	n.allow.Handle("GET "+appsDataPath, n.handle(false))
	for _, r := range routes {
		n.allow.Handle(r.method+" "+r.base+"/{id}"+r.path, n.handle(r.upgrade))
	}
	n.rotationRoutes()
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
	n.wg.Go(func() { _ = n.srv.Serve(n.back) })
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
	return auth.Principal{Kind: "server", TokenID: server, Scopes: []string{scopeRead, scopeWrite, scopeFilesRead, scopeFilesWrite, scopeTrafficRead, scopeTrafficWrite}}, nil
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
	n.markRotation(w)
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
	n.syncBack(list)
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

func (n *Node) syncBack(list []Peer) {
	want := map[string]Peer{}
	if n.opt.DialMain != nil {
		for _, p := range list {
			if p.Main && p.Address != "" {
				want[p.Key.String()+"|"+p.Address] = p
			}
		}
	}
	for k, stop := range n.revs {
		if _, ok := want[k]; !ok {
			stop()
			delete(n.revs, k)
		}
	}
	for k, p := range want {
		if _, ok := n.revs[k]; ok {
			continue
		}
		ctx, stop := context.WithCancel(n.ctx)
		n.revs[k] = stop
		for range spareConns {
			n.wg.Go(func() { n.dialBack(ctx, p) })
		}
	}
}

func (n *Node) dialBack(ctx context.Context, p Peer) {
	fails := 0
	for ctx.Err() == nil {
		if fails > 0 && !pause(ctx, retryDelay(fails)) {
			return
		}
		c, err := n.opt.DialMain(ctx, p)
		if err != nil {
			fails++
			continue
		}
		stop := context.AfterFunc(ctx, func() { _ = c.Close() })
		var b [1]byte
		_, err = io.ReadFull(c, b[:])
		stop()
		if err != nil || b[0] != takeMarker || ctx.Err() != nil || !n.approved(ctx, p.Key) {
			_ = c.Close()
			fails++
			continue
		}
		fails = 0
		out, ok := n.conns.add(c, p.Key)
		if !ok {
			_ = c.Close()
			fails++
			continue
		}
		if !n.back.offer(ctx, out) {
			_ = out.Close()
		}
	}
}

func retryDelay(fails int) time.Duration {
	d := firstRetry
	for range min(fails-1, 10) {
		if d *= 2; d >= lastRetry {
			return lastRetry
		}
	}
	return d
}

func pause(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}

func (n *Node) Close() error {
	n.cancel()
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

type chanListener struct {
	ch   chan net.Conn
	done chan struct{}
	once sync.Once
}

func newChanListener() *chanListener {
	return &chanListener{ch: make(chan net.Conn), done: make(chan struct{})}
}

func (l *chanListener) offer(ctx context.Context, c net.Conn) bool {
	select {
	case l.ch <- c:
		return true
	case <-l.done:
	case <-ctx.Done():
	}
	return false
}

func (l *chanListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.ch:
		return c, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}

func (l *chanListener) Close() error   { l.once.Do(func() { close(l.done) }); return nil }
func (l *chanListener) Addr() net.Addr { return backAddr{} }

type backAddr struct{}

func (backAddr) Network() string { return "mesh" }
func (backAddr) String() string  { return "main-server" }
