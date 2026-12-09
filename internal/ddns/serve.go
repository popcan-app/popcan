package ddns

import (
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"errors"
	"log"
	"net"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/popcan-app/contracts/dns"
)

const maxConns = 512

type server struct {
	addr string
	name string
	http *http.Server
	ln   *listener
	cert atomic.Pointer[tls.Certificate]
	done chan struct{}
}

type listener struct {
	net.Listener
	mu     sync.Mutex
	conns  map[*conn]struct{}
	closed bool
}

type conn struct {
	net.Conn
	once sync.Once
	ln   *listener
}

func (c *conn) Close() error {
	c.once.Do(func() {
		c.ln.mu.Lock()
		delete(c.ln.conns, c)
		c.ln.mu.Unlock()
	})
	return c.Conn.Close()
}

func (l *listener) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		l.mu.Lock()
		if l.closed || len(l.conns) >= maxConns {
			l.mu.Unlock()
			_ = c.Close()
			continue
		}
		w := &conn{Conn: c, ln: l}
		l.conns[w] = struct{}{}
		l.mu.Unlock()
		return w, nil
	}
}

func (l *listener) drop() {
	l.mu.Lock()
	l.closed = true
	all := make([]*conn, 0, len(l.conns))
	for c := range l.conns {
		all = append(all, c)
	}
	l.mu.Unlock()
	for _, c := range all {
		_ = c.Close()
	}
}

func (s *Service) serve(ctx context.Context, cfg Config, key ed25519.PrivateKey, name string, cert *tls.Certificate) bool {
	s.mu.Lock()
	cur, handler := s.server, s.handler
	s.mu.Unlock()
	if cfg.Listen == "" {
		s.stop()
		return true
	}
	if cur != nil && cur.addr == cfg.Listen && cur.name == name {
		select {
		case <-cur.done:
		default:
			cur.cert.Store(cert)
			return true
		}
	}
	s.stop()
	ln, err := s.opt.Listen(context.WithoutCancel(ctx), "tcp", cfg.Listen)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.bindErr = err != nil
	if err != nil {
		s.opt.Log.Warn("the HTTPS listener did not open")
		return false
	}
	if handler == nil {
		handler = http.NotFoundHandler()
	}
	s.serving = serving{name: name, key: key}
	srv := &server{addr: cfg.Listen, name: name, ln: &listener{Listener: ln, conns: map[*conn]struct{}{}}, done: make(chan struct{})}
	srv.cert.Store(cert)
	srv.http = &http.Server{
		Handler:           onlyHost(name, s.Wrap(handler)),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		ErrorLog:          log.New(discard{}, "", 0),
		TLSConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
			GetCertificate: func(h *tls.ClientHelloInfo) (*tls.Certificate, error) {
				if got, err := dns.NameFromHost(h.ServerName); err != nil || got != name {
					return nil, errNoCert
				}
				return srv.cert.Load(), nil
			},
		},
	}
	go func() {
		defer close(srv.done)
		_ = srv.http.ServeTLS(srv.ln, "", "")
	}()
	s.server = srv
	return true
}

type discard struct{}

func (discard) Write(p []byte) (int, error) { return len(p), nil }

func (s *Service) stop() {
	s.mu.Lock()
	srv := s.server
	s.server = nil
	s.bindErr = false
	s.serving = serving{}
	s.mu.Unlock()
	if srv == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := srv.http.Shutdown(ctx); err != nil {
		_ = srv.http.Close()
	}
	srv.ln.drop()
	<-srv.done
}

func requestName(host string) (string, error) {
	if h, port, err := net.SplitHostPort(host); err == nil {
		if _, err := strconv.ParseUint(port, 10, 16); err != nil {
			return "", dns.ErrName
		}
		host = h
	}
	return dns.NameFromHost(host)
}

func onlyHost(name string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got, err := requestName(r.Host); err != nil || got != name {
			w.WriteHeader(http.StatusMisdirectedRequest)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Service) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != dns.PathProbe {
			next.ServeHTTP(w, r)
			return
		}
		s.probe(w, r)
	})
}

func (s *Service) probe(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	body, err := s.answer(r)
	if err != nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(body)
}

var errProbe = errors.New("ddns: probe refused")

func (s *Service) answer(r *http.Request) ([]byte, error) {
	if r.Method != http.MethodGet || !s.opt.Config(r.Context()).on() {
		return nil, errProbe
	}
	host := r.Host
	if r.TLS != nil && r.TLS.ServerName != "" {
		host = r.TLS.ServerName
	}
	name, err := requestName(host)
	if err != nil {
		return nil, errProbe
	}
	p, err := dns.ParseProbeQuery(name, r.URL.RawQuery)
	if err != nil {
		return nil, errProbe
	}
	s.mu.Lock()
	cur := s.serving
	at, declared := s.declared[p.Addr]
	s.mu.Unlock()
	if !cur.ddns || cur.name != name || !declared || s.opt.Now().Sub(at) > leaseTTL {
		return nil, errProbe
	}
	return dns.SignProbe(cur.key, p)
}
