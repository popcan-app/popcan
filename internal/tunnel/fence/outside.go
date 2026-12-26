package fence

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/dialguard"
)

const (
	apiBase  = "https://api.cftunnel.com"
	apiBytes = 64 << 10
	dialWait = 10 * time.Second
	apiWait  = 15 * time.Second
)

var edges = map[string]string{EdgeA: "region1.v2.argotunnel.com:7844", EdgeB: "region2.v2.argotunnel.com:7844"}

var ErrRefused = errors.New("fence: this address is not allowed")

// Ends is what the server gives to the helper, and nothing else.
type Ends struct {
	// Panel, Pages and Apps are the addresses of the server's own three ports.
	Panel, Pages, Apps string
	// Ready hears how many connections to Cloudflare the helper has.
	Ready func(n int)

	dial func(ctx context.Context, address string) (net.Conn, error)
	api  string
	hc   *http.Client
}

// Outside serves the other side of Inside until the link or ctx ends.
func Outside(ctx context.Context, rw io.ReadWriteCloser, e Ends) error {
	out := &net.Dialer{Timeout: dialWait, Control: dialguard.Public.Control(ErrRefused)}
	if e.dial == nil {
		e.dial = func(ctx context.Context, address string) (net.Conn, error) {
			return out.DialContext(ctx, "tcp", address)
		}
	}
	if e.api == "" {
		e.api = apiBase
	}
	if e.hc == nil {
		tr := &http.Transport{DialContext: out.DialContext, TLSHandshakeTimeout: dialWait, ForceAttemptHTTP2: true}
		defer tr.CloseIdleConnections()
		e.hc = &http.Client{Transport: tr, Timeout: apiWait, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /open/{end}", e.open)
	mux.HandleFunc("GET /api/v1/root-ca", e.ask)
	mux.HandleFunc("POST /api/v1/bootstrap", e.ask)
	mux.HandleFunc("POST /ready/{n}", func(_ http.ResponseWriter, r *http.Request) {
		if n, err := strconv.ParseUint(r.PathValue("n"), 10, 8); err == nil && e.Ready != nil {
			e.Ready(int(n))
		}
	})
	return serve(ctx, rw, mux)
}

// serve answers the inner side until the link or ctx ends.
func serve(ctx context.Context, rw io.ReadWriteCloser, mux http.Handler) error {
	l := newLink(rw, rw, rw.Close)
	srv := &http.Server{
		Handler: mux, Protocols: protocols(), ReadHeaderTimeout: dialWait,
		HTTP2: &http.HTTP2Config{
			MaxConcurrentStreams: maxStreams, MaxReceiveBufferPerStream: streamHeld, MaxReceiveBufferPerConnection: linkHeld,
			SendPingTimeout: pingEvery, PingTimeout: pingEvery,
		},
	}
	stop := context.AfterFunc(ctx, func() { _ = l.Close() })
	defer stop()
	_ = srv.Serve(&once{l: l})
	_ = srv.Close()
	_ = l.Close()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return ErrEnded
}

// once is a listener with one connection; it ends when that does.
type once struct {
	l    *link
	mu   sync.Mutex
	gave bool
}

func (o *once) Accept() (net.Conn, error) {
	o.mu.Lock()
	first := !o.gave
	o.gave = true
	o.mu.Unlock()
	if first {
		return o.l, nil
	}
	<-o.l.done
	return nil, net.ErrClosed
}

func (o *once) Close() error   { return nil }
func (o *once) Addr() net.Addr { return o.l.LocalAddr() }

func (e Ends) connect(ctx context.Context, end string) (net.Conn, error) {
	if at, ok := map[string]string{Panel: e.Panel, Pages: e.Pages, Apps: e.Apps}[end]; ok {
		if at == "" {
			return nil, ErrRefused
		}
		return (&net.Dialer{Timeout: dialWait}).DialContext(ctx, "tcp", at)
	}
	if at, ok := edges[end]; ok {
		return e.dial(ctx, at)
	}
	return nil, ErrRefused
}

func (e Ends) open(w http.ResponseWriter, r *http.Request) {
	c, err := e.connect(r.Context(), r.PathValue("end"))
	if err != nil {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	relay(w, r, c)
}

// relay carries a stream of the link to c and back until one side ends.
func relay(w http.ResponseWriter, r *http.Request, c net.Conn) {
	defer func() { _ = c.Close() }()
	stop := context.AfterFunc(r.Context(), func() { _ = c.Close() })
	defer stop()
	rc := http.NewResponseController(w)
	w.WriteHeader(http.StatusOK)
	if rc.Flush() != nil {
		return
	}
	go func() {
		_, _ = io.Copy(c, r.Body)
		if h, ok := c.(interface{ CloseWrite() error }); ok {
			_ = h.CloseWrite()
		}
	}()
	b := make([]byte, 32<<10)
	for {
		n, err := c.Read(b)
		if n > 0 {
			if _, werr := w.Write(b[:n]); werr != nil || rc.Flush() != nil {
				return
			}
		}
		if err != nil {
			return
		}
	}
}

// ask passes on the two questions the helper has for Cloudflare before it connects.
func (e Ends) ask(w http.ResponseWriter, r *http.Request) {
	req, err := http.NewRequestWithContext(r.Context(), r.Method, e.api+r.URL.Path[len("/api"):], http.MaxBytesReader(w, r.Body, apiBytes))
	if err != nil {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	for _, h := range []string{"Authorization", "Content-Type", "User-Agent"} {
		if v := r.Header.Get(h); v != "" {
			req.Header.Set(h, v)
		}
	}
	res, err := e.hc.Do(req)
	if err != nil {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(res.Body, apiBytes+1))
	if err != nil || len(body) > apiBytes {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", res.Header.Get("Content-Type"))
	w.WriteHeader(res.StatusCode)
	_, _ = w.Write(body)
}
