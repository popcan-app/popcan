package fence

import (
	"bufio"
	"context"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/dialguard"
)

const (
	proxyAt = "127.0.0.1:3128"
	// ProxyURL is where a program behind Proxy finds it.
	ProxyURL = "http://" + proxyAt

	proxySlots = 64
	awayFor    = time.Minute
)

// ErrAway is a place none of whose addresses answered for a while, though the program asked for one.
var ErrAway = errors.New("fence: the addresses do not answer")

// Proxy runs in the container a program shares its network with. It is an HTTP proxy for that program: CONNECT and plain
// requests go to the server over in and out, which decides about every address.
func Proxy(ctx context.Context, in io.ReadCloser, out io.WriteCloser) error {
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", proxyAt)
	if err != nil {
		return err
	}
	return proxy(ctx, in, out, ln)
}

func proxy(ctx context.Context, in io.ReadCloser, out io.WriteCloser, ln net.Listener) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	f, l := join(in, out)
	defer f.leave(l)
	p := &forward{f: f, ctx: ctx, free: make(chan struct{}, proxySlots)}
	plain := &http.Transport{DisableCompression: true, DialContext: p.dial, IdleConnTimeout: pingEvery}
	defer plain.CloseIdleConnections()
	silent := log.New(io.Discard, "", 0)
	p.plain = &httputil.ReverseProxy{Transport: plain, ErrorLog: silent, Rewrite: func(*httputil.ProxyRequest) {}}
	srv := &http.Server{Handler: p, ReadHeaderTimeout: dialWait, ErrorLog: silent, BaseContext: func(net.Listener) context.Context { return ctx }}
	defer func() { _, _ = srv.Close(), ln.Close() }()
	if err := f.say(ctx, 0); err != nil {
		return ErrEnded
	}
	go func() { _ = srv.Serve(ln) }()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-l.done:
		return ErrEnded
	}
}

type forward struct {
	f     *inner
	ctx   context.Context //nolint:containedctx // it ends connections that outlive their request
	free  chan struct{}
	plain http.Handler
}

func (p *forward) take() bool {
	select {
	case p.free <- struct{}{}:
		return true
	default:
		return false
	}
}

func (p *forward) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodConnect:
		p.connect(w, r)
	case r.URL.Scheme == "http" && r.URL.Host != "":
		p.plain.ServeHTTP(w, r)
	default:
		w.WriteHeader(http.StatusBadRequest)
	}
}

// rest reads a taken over connection, what is already read of it first.
type rest struct {
	*bufio.Reader
	half
}

func (r rest) Read(b []byte) (int, error) { return r.Reader.Read(b) }

func (p *forward) connect(w http.ResponseWriter, r *http.Request) {
	if !p.take() {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	defer func() { <-p.free }()
	c, rw, err := http.NewResponseController(w).Hijack()
	if err != nil {
		return
	}
	defer func() { _ = c.Close() }()
	res, err := p.f.open(p.ctx, rest{rw.Reader, half{c}}, r.Host)
	if err != nil {
		_, _ = io.WriteString(c, "HTTP/1.1 502 Bad Gateway\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
		return
	}
	defer func() { _ = res.Close() }()
	if _, err := io.WriteString(c, "HTTP/1.1 200 OK\r\n\r\n"); err == nil {
		_, _ = io.Copy(c, res)
	}
}

// piped is a pipe whose reading side ends only with all of it.
type piped struct{ net.Conn }

func (piped) CloseRead() error { return nil }

func (p *forward) dial(_ context.Context, _, address string) (net.Conn, error) {
	if !p.take() {
		return nil, ErrRefused
	}
	here, there := net.Pipe()
	go func() {
		defer func() { <-p.free }()
		p.f.carry(p.ctx, piped{there}, address)
	}()
	return here, nil
}

// Addresses is what the server gives to a program behind Proxy, and nothing else.
type Addresses struct {
	// Allowed are hosts with their ports, as the program asks for them.
	Allowed []string
	// Ready hears that the proxy listens.
	Ready func()
	// Away is how long nothing may answer before ErrAway, a minute when zero.
	Away time.Duration

	// Dial opens an allowed address. Without it that is a connection of this machine to a public or home address.
	Dial func(ctx context.Context, address string) (net.Conn, error)
}

// Serve is the other side of Proxy until the link or ctx ends, or ErrAway.
func (a Addresses) Serve(ctx context.Context, rw io.ReadWriteCloser) error {
	if a.Dial == nil {
		out := &net.Dialer{Timeout: dialWait, Control: dialguard.Network.Control(ErrRefused)}
		a.Dial = func(ctx context.Context, address string) (net.Conn, error) {
			return out.DialContext(ctx, "tcp", address)
		}
	}
	if a.Away == 0 {
		a.Away = awayFor
	}
	ctx, end := context.WithCancelCause(ctx)
	defer end(nil)
	s := &silence{limit: a.Away, end: func() { end(ErrAway) }}
	defer s.broken()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /ready/{n}", func(http.ResponseWriter, *http.Request) {
		if a.Ready != nil {
			a.Ready()
		}
	})
	mux.HandleFunc("POST /open/{end}", func(w http.ResponseWriter, r *http.Request) {
		c, err := a.connect(r.Context(), r.PathValue("end"), s)
		if err != nil {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		relay(w, r, c)
	})
	err := serve(ctx, rw, mux)
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	return err
}

func (a Addresses) connect(ctx context.Context, end string, s *silence) (net.Conn, error) {
	host, port, err := net.SplitHostPort(end)
	if err != nil || !slices.ContainsFunc(a.Allowed, func(at string) bool { return strings.EqualFold(at, end) }) {
		return nil, ErrRefused
	}
	if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 || host == "" {
		return nil, ErrRefused
	}
	c, err := a.Dial(ctx, end)
	if err != nil {
		if ctx.Err() == nil {
			s.begin()
		}
		return nil, err
	}
	s.broken()
	return heard{c, s}, nil
}

// silence ends the work when connections fail and nothing moves on the others until the limit.
type silence struct {
	limit time.Duration
	end   func()

	mu    sync.Mutex
	timer *time.Timer
}

func (s *silence) begin() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.timer == nil {
		s.timer = time.AfterFunc(s.limit, s.end)
	}
}

func (s *silence) broken() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
}

type heard struct {
	net.Conn
	s *silence
}

func (h heard) Read(b []byte) (int, error) {
	n, err := h.Conn.Read(b)
	if n > 0 {
		h.s.broken()
	}
	return n, err
}

func (h heard) Write(b []byte) (int, error) {
	n, err := h.Conn.Write(b)
	if n > 0 {
		h.s.broken()
	}
	return n, err
}

func (h heard) CloseWrite() error {
	if c, ok := h.Conn.(interface{ CloseWrite() error }); ok {
		return c.CloseWrite()
	}
	return nil
}
