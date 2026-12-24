// Package gateway is the one door external agents' containers have: Popcan's MCP endpoint for the
// token of a live run, and a CONNECT proxy to the public internet.
package gateway

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/popcan-app/popcan/internal/agentcli"
	"github.com/popcan-app/popcan/internal/mcp"
)

const (
	Port = 7330
	// MaxTunnels is for all CLIs together. A shell has ShellTunnels of its own: Bun opens 64 at once.
	MaxTunnels   = 64
	ShellTunnels = 80
	dialTimeout  = 15 * time.Second
	headTimeout  = 10 * time.Second
	idleTimeout  = 10 * time.Minute
	proxyUser    = "agent"
)

var errAddress = errors.New("gateway: address not allowed")

type Options struct {
	// Allow decides about every address a tunnel would connect to.
	Allow   func(netip.Addr) bool
	Log     *slog.Logger
	Version string
	// Port is for tests; -1 picks a free one.
	Port int
	dial func(ctx context.Context, address string) (net.Conn, error)
}

// door is what one password of the proxy opens.
type door struct {
	hosts agentcli.Hosts
	slots chan struct{}
	// only is the host whose name TLS has to ask for in a shell's door, where nobody vouches for the program that calls.
	only string
	shut chan struct{}
}

type run struct {
	http.Handler
	end func()
}

type Server struct {
	o     Options
	key   []byte
	slots chan struct{}

	mu    sync.Mutex
	doors map[string]*door
	runs  map[[sha256.Size]byte]run
	srv   *http.Server
	addr  netip.AddrPort
}

func New(o Options) *Server {
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.Port == 0 {
		o.Port = Port
	}
	s := &Server{o: o, key: []byte(random()), doors: map[string]*door{}, slots: make(chan struct{}, MaxTunnels), runs: map[[sha256.Size]byte]run{}}
	if s.o.dial == nil {
		d := &net.Dialer{Timeout: dialTimeout, Control: func(_, address string, _ syscall.RawConn) error {
			ap, err := netip.ParseAddrPort(address)
			if err != nil || o.Allow == nil || !o.Allow(ap.Addr().Unmap()) {
				return errAddress
			}
			return nil
		}}
		s.o.dial = func(ctx context.Context, address string) (net.Conn, error) { return d.DialContext(ctx, "tcp", address) }
	}
	return s
}

func random() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Listen serves on an address of the agents' network. Calling it again with the same address does nothing.
func (s *Server) Listen(ctx context.Context, a netip.Addr) error {
	a = a.Unmap()
	if !a.IsValid() || a.IsUnspecified() {
		return errAddress
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.srv != nil && s.addr.Addr() == a {
		return nil
	}
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", net.JoinHostPort(a.String(), strconv.Itoa(max(s.o.Port, 0))))
	if err != nil {
		return err
	}
	if s.srv != nil {
		_ = s.srv.Close()
	}
	s.addr, _ = netip.ParseAddrPort(ln.Addr().String())
	s.srv = &http.Server{Handler: s, ReadHeaderTimeout: headTimeout, IdleTimeout: idleTimeout, MaxHeaderBytes: 16 << 10}
	srv := s.srv
	go func() { _ = srv.Serve(ln) }()
	return nil
}

func (s *Server) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.runs {
		r.end()
	}
	clear(s.runs)
	if s.srv == nil {
		return nil
	}
	err := s.srv.Close()
	s.srv = nil
	return err
}

func (s *Server) host() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.addr.String()
}

func (s *Server) MCPURL() string { return "http://" + s.host() + mcp.Path }

// ProxyURL is the way out to these hosts and no others. The same hosts always give the same password.
func (s *Server) ProxyURL(hosts agentcli.Hosts) string {
	m := hmac.New(sha256.New, s.key)
	for _, h := range slices.Sorted(slices.Values(hosts)) {
		_, _ = io.WriteString(m, h+"\n")
	}
	password := hex.EncodeToString(m.Sum(nil))
	s.mu.Lock()
	if s.doors[password] == nil {
		s.doors[password] = &door{hosts: slices.Clone(hosts), slots: s.slots}
	}
	s.mu.Unlock()
	return s.proxyURL(password)
}

func (s *Server) proxyURL(password string) string {
	return (&url.URL{Scheme: "http", User: url.UserPassword(proxyUser, password), Host: s.host()}).String()
}

// ShellURL is the way out of one shell to one host, given as Hosts take it. A tunnel must open with a TLS handshake that
// asks for that host by name, since other sites answer at the same addresses. end closes the door and its tunnels.
func (s *Server) ShellURL(host string) (proxy string, end func()) {
	name := host
	if h, _, err := net.SplitHostPort(host); err == nil {
		name = h
	}
	password := random()
	d := &door{hosts: agentcli.Hosts{host}, slots: make(chan struct{}, ShellTunnels), only: strings.ToLower(name), shut: make(chan struct{})}
	s.mu.Lock()
	s.doors[password] = d
	s.mu.Unlock()
	return s.proxyURL(password), sync.OnceFunc(func() {
		s.mu.Lock()
		delete(s.doors, password)
		s.mu.Unlock()
		close(d.shut)
	})
}

// Open mints the token of one run. Only its hash is kept, and end makes it worthless and closes the run's MCP sessions.
func (s *Server) Open(rt mcp.RunTools, meta map[string]any) (token string, end func()) {
	token = random()
	k := sha256.Sum256([]byte(token))
	h, closeRun := mcp.RunHandler(rt, meta, s.o.Version)
	s.mu.Lock()
	s.runs[k] = run{h, closeRun}
	s.mu.Unlock()
	return token, func() {
		s.mu.Lock()
		delete(s.runs, k)
		s.mu.Unlock()
		closeRun()
	}
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodConnect:
		s.connect(w, r)
	case r.URL.Path == mcp.Path:
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		s.mu.Lock()
		h, live := s.runs[sha256.Sum256([]byte(strings.TrimSpace(token)))]
		s.mu.Unlock()
		if !ok || !live {
			http.Error(w, "the run's token is not valid", http.StatusUnauthorized)
			return
		}
		h.ServeHTTP(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) door(r *http.Request) (*door, bool) {
	enc, ok := strings.CutPrefix(r.Header.Get("Proxy-Authorization"), "Basic ")
	if !ok {
		return nil, false
	}
	got, err := base64.StdEncoding.DecodeString(enc)
	user, password, _ := strings.Cut(string(got), ":")
	if err != nil || user != proxyUser {
		return nil, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.doors[password]
	return d, ok
}

func (s *Server) connect(w http.ResponseWriter, r *http.Request) {
	d, ok := s.door(r)
	if !ok {
		w.Header().Set("Proxy-Authenticate", `Basic realm="popcan"`)
		http.Error(w, "the proxy needs its password", http.StatusProxyAuthRequired)
		return
	}
	host, port, err := net.SplitHostPort(r.Host)
	named := err == nil && slices.Contains(d.hosts, net.JoinHostPort(strings.ToLower(strings.TrimSuffix(host, ".")), port))
	if err != nil || host == "" || port != "443" && !named {
		http.Error(w, "only HTTPS is allowed", http.StatusForbidden)
		return
	}
	if !named && !d.hosts.Allow(host) {
		http.Error(w, "this agent has no need for that host", http.StatusForbidden)
		return
	}
	select {
	case d.slots <- struct{}{}:
		defer func() { <-d.slots }()
	default:
		http.Error(w, "too many connections", http.StatusServiceUnavailable)
		return
	}
	address := net.JoinHostPort(host, port)
	if d.only != "" {
		s.checked(w, r, d, address)
		return
	}
	up, err := s.dial(r.Context(), address)
	if err != nil {
		code := http.StatusBadGateway
		if errors.Is(err, errAddress) {
			code = http.StatusForbidden
		}
		http.Error(w, "the address cannot be reached", code)
		return
	}
	defer up.Close()
	c, in, err := accept(w)
	if err != nil {
		return
	}
	defer c.Close()
	join(c, up, in, d.shut)
}

func (s *Server) dial(ctx context.Context, address string) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	return s.o.dial(ctx, address)
}

// checked opens a tunnel only after its first bytes asked for the door's host.
func (s *Server) checked(w http.ResponseWriter, r *http.Request, d *door, address string) {
	c, in, err := accept(w)
	if err != nil {
		return
	}
	defer c.Close()
	ctx := context.WithoutCancel(r.Context())
	hello, err := readHello(ctx, c, in, d.only)
	if err != nil {
		s.o.Log.Debug("external agent: a shell's tunnel was refused", "err", err)
		return
	}
	up, err := s.dial(ctx, address)
	if err != nil {
		return
	}
	defer up.Close()
	join(c, up, io.MultiReader(bytes.NewReader(hello), in), d.shut)
}

func accept(w http.ResponseWriter) (net.Conn, io.Reader, error) {
	hj, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "no tunnel", http.StatusInternalServerError)
		return nil, nil, http.ErrNotSupported
	}
	c, buf, err := hj.Hijack()
	if err != nil {
		return nil, nil, err
	}
	_ = c.SetDeadline(time.Time{})
	if _, err := io.WriteString(c, "HTTP/1.1 200 Connection established\r\n\r\n"); err != nil {
		_ = c.Close()
		return nil, nil, err
	}
	return c, buf.Reader, nil
}

func join(c, up net.Conn, in io.Reader, shut <-chan struct{}) {
	done := make(chan struct{}, 2)
	go func() { pipe(up, c, in); done <- struct{}{} }()
	go func() { pipe(c, up, up); done <- struct{}{} }()
	select {
	case <-done:
	case <-shut:
	}
}

func pipe(dst, src net.Conn, r io.Reader) {
	buf := make([]byte, 32<<10)
	for {
		_ = src.SetReadDeadline(time.Now().Add(idleTimeout))
		n, err := r.Read(buf)
		if n > 0 {
			_ = dst.SetWriteDeadline(time.Now().Add(idleTimeout))
			if _, werr := dst.Write(buf[:n]); werr != nil {
				return
			}
		}
		if err != nil {
			return
		}
	}
}
