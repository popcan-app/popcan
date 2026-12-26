package egress

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	"github.com/popcan-app/popcan/internal/exits"
	"github.com/popcan-app/popcan/internal/netplan"
)

type AddrSource interface {
	EgressAddr(ctx context.Context) (netip.Addr, error)
}

const (
	MaxConns     = 1024
	MaxPerDevice = 256
	MaxPending   = 128
	HeadTimeout  = 10 * time.Second
	IdleTimeout  = 5 * time.Minute
	DialTimeout  = 10 * time.Second
	meterFlush   = 1 << 20
	writeTimeout = 5 * time.Second
)

type Options struct {
	Pool         exits.Pool
	Tokens       exits.Tokens
	Meter        exits.Meter
	Log          *slog.Logger
	Port         int
	MaxConns     int
	MaxPerDevice int
	MaxPending   int
	HeadTimeout  time.Duration
	IdleTimeout  time.Duration
	DialTimeout  time.Duration
}

type Server struct {
	o Options

	mu        sync.Mutex
	total     int
	pending   int
	perDevice map[string]int
	conns     map[net.Conn]struct{}
	routes    map[net.Conn]route
	listeners map[net.Listener]struct{}
	addr      net.Addr
	closed    bool
	wg        sync.WaitGroup
}

func New(o Options) *Server {
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.Port == 0 {
		o.Port = netplan.PortEgress
	}
	if o.Port < 0 {
		o.Port = 0
	}
	o.MaxConns = positive(o.MaxConns, MaxConns)
	o.MaxPerDevice = positive(o.MaxPerDevice, MaxPerDevice)
	o.MaxPending = positive(o.MaxPending, MaxPending)
	o.HeadTimeout = positive(o.HeadTimeout, HeadTimeout)
	o.IdleTimeout = positive(o.IdleTimeout, IdleTimeout)
	o.DialTimeout = positive(o.DialTimeout, DialTimeout)
	return &Server{o: o, perDevice: map[string]int{}, conns: map[net.Conn]struct{}{}, routes: map[net.Conn]route{}, listeners: map[net.Listener]struct{}{}}
}

func positive[T int | time.Duration](v, def T) T {
	if v <= 0 {
		return def
	}
	return v
}

var ErrClosed = errors.New("egress: server closed")

type route struct {
	device, exit string
	up           net.Conn
}

const (
	acceptBackoffMin = 5 * time.Millisecond
	acceptBackoffMax = time.Second
)

func (s *Server) Serve(ln net.Listener) error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		_ = ln.Close()
		return ErrClosed
	}
	s.listeners[ln] = struct{}{}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.listeners, ln)
		s.mu.Unlock()
	}()
	var backoff time.Duration
	for {
		c, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) || s.isClosed() {
				return err
			}
			backoff = min(max(2*backoff, acceptBackoffMin), acceptBackoffMax)
			s.o.Log.Debug("egress accept failed", "backoff", backoff)
			time.Sleep(backoff)
			continue
		}
		backoff = 0
		if !s.track(c) {
			_ = c.Close()
			return ErrClosed
		}
		s.wg.Go(func() { s.handle(c) })
	}
}

func (s *Server) isClosed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

func (s *Server) Recheck() int {
	s.mu.Lock()
	open := make(map[net.Conn]route, len(s.routes))
	maps.Copy(open, s.routes)
	s.mu.Unlock()
	cut := 0
	for c, r := range open {
		if !s.o.Tokens.Allowed(r.device, r.exit) {
			_ = c.Close()
			_ = r.up.Close()
			cut++
		}
	}
	return cut
}

func (s *Server) Addr() net.Addr {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.addr
}

func (s *Server) setAddr(a net.Addr) {
	s.mu.Lock()
	s.addr = a
	s.mu.Unlock()
}

func (s *Server) Close() error {
	s.mu.Lock()
	s.closed = true
	for ln := range s.listeners {
		_ = ln.Close()
	}
	for c := range s.conns {
		_ = c.Close()
	}
	s.mu.Unlock()
	s.wg.Wait()
	return nil
}

const UnboundRetry = 2 * time.Second

func (s *Server) Run(ctx context.Context, src AddrSource, every time.Duration) {
	var (
		cur netip.Addr
		ln  net.Listener
	)
	stop := func() {
		if ln != nil {
			s.setAddr(nil)
			_ = ln.Close()
			ln = nil
		}
	}
	defer stop()
	check := func() {
		a, err := src.EgressAddr(ctx)
		if err != nil || !a.IsValid() || a.Unmap().IsUnspecified() {
			if ln == nil {
				s.o.Log.Debug("egress address unavailable")
			}
			return
		}
		a = a.Unmap()
		if ln != nil && a == cur {
			return
		}
		stop()
		l, err := (&net.ListenConfig{}).Listen(ctx, "tcp", netip.AddrPortFrom(a, uint16(s.o.Port)).String()) //nolint:gosec // the port is 0 to 65535 from New
		if err != nil {
			s.o.Log.Warn("egress listen failed", "err", err)
			return
		}
		ln, cur = l, a
		s.setAddr(l.Addr())
		s.wg.Go(func() { _ = s.Serve(l) })
	}
	for {
		check()
		wait := every
		if ln == nil {
			wait = min(every, UnboundRetry)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

func (s *Server) track(c net.Conn) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false
	}
	s.conns[c] = struct{}{}
	return true
}

func (s *Server) untrack(c net.Conn) {
	s.mu.Lock()
	delete(s.conns, c)
	delete(s.routes, c)
	s.mu.Unlock()
	_ = c.Close()
}

func (s *Server) bind(c, up net.Conn, device, exit string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false
	}
	s.conns[up] = struct{}{}
	s.routes[c] = route{device: device, exit: exit, up: up}
	return true
}

func (s *Server) admit() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.total >= s.o.MaxConns || s.pending >= s.o.MaxPending {
		return false
	}
	s.total++
	s.pending++
	return true
}

func (s *Server) headDone() {
	s.mu.Lock()
	s.pending--
	s.mu.Unlock()
}

func (s *Server) release() {
	s.mu.Lock()
	s.total--
	s.mu.Unlock()
}

func (s *Server) takeDevice(device string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.perDevice[device] >= s.o.MaxPerDevice {
		return false
	}
	s.perDevice[device]++
	return true
}

func (s *Server) releaseDevice(device string) {
	s.mu.Lock()
	if s.perDevice[device]--; s.perDevice[device] <= 0 {
		delete(s.perDevice, device)
	}
	s.mu.Unlock()
}

var statusText = map[int]string{400: "Bad Request", 403: "Forbidden", 502: "Bad Gateway", 503: "Service Unavailable"}

func refuse(c net.Conn, code int, reason string) {
	_ = c.SetWriteDeadline(time.Now().Add(writeTimeout))
	_, _ = fmt.Fprintf(c, "HTTP/1.1 %d %s\r\n%s: %s\r\nContent-Length: 0\r\nConnection: close\r\n\r\n", code, statusText[code], netplan.HeaderReason, reason)
}

func (s *Server) handle(c net.Conn) {
	defer s.untrack(c)
	defer func() {
		if r := recover(); r != nil {
			s.o.Log.Error("egress connection panicked")
		}
	}()
	if !s.admit() {
		refuse(c, 503, netplan.ReasonBusy)
		return
	}
	defer s.release()
	_ = c.SetReadDeadline(time.Now().Add(s.o.HeadTimeout))
	br := bufio.NewReaderSize(c, MaxHead)
	head, err := readHead(br)
	s.headDone()
	if err != nil {
		refuse(c, 400, netplan.ReasonBadRequest)
		return
	}
	req, err := ParseConnect(head)
	if errors.Is(err, ErrNoToken) {
		refuse(c, 403, netplan.ReasonToken)
		return
	}
	if err != nil {
		refuse(c, 400, netplan.ReasonBadRequest)
		return
	}
	device, ok := s.o.Tokens.Device(req.Token)
	if !ok {
		s.o.Log.Debug("egress refused", "reason", netplan.ReasonToken)
		refuse(c, 403, netplan.ReasonToken)
		return
	}
	if !s.o.Tokens.Allowed(device, req.Exit) {
		s.o.Log.Debug("egress refused", "device", device, "exit", req.Exit, "reason", exits.ReasonDenied)
		refuse(c, 403, exits.ReasonDenied)
		return
	}
	if !s.takeDevice(device) {
		refuse(c, 503, netplan.ReasonBusy)
		return
	}
	defer s.releaseDevice(device)
	ctx, cancel := context.WithTimeout(context.Background(), s.o.DialTimeout)
	up, err := s.o.Pool.Dial(ctx, req.Exit, "tcp", req.Target.String())
	cancel()
	if err != nil {
		code, reason := 502, netplan.ReasonDial
		switch {
		case errors.Is(err, exits.ErrUnknown):
			code, reason = 403, netplan.ReasonExit
		case errors.Is(err, exits.ErrDown), errors.Is(err, exits.ErrClosed):
			code, reason = 503, netplan.ReasonDown
		}
		s.o.Log.Debug("egress refused", "device", device, "exit", req.Exit, "reason", reason)
		refuse(c, code, reason)
		return
	}
	if !s.bind(c, up, device, req.Exit) {
		_ = up.Close()
		return
	}
	defer s.untrack(up)
	if !s.o.Tokens.Allowed(device, req.Exit) {
		refuse(c, 403, exits.ReasonDenied)
		return
	}
	_ = c.SetReadDeadline(time.Time{})
	_ = c.SetWriteDeadline(time.Now().Add(writeTimeout))
	if _, err := io.WriteString(c, "HTTP/1.1 200 Connection established\r\n\r\n"); err != nil {
		return
	}
	if n := br.Buffered(); n > 0 {
		early, _ := br.Peek(n)
		_ = up.SetWriteDeadline(time.Now().Add(writeTimeout))
		if _, err := up.Write(early); err != nil {
			return
		}
		s.meter(device, req.Exit, uint64(n)) //nolint:gosec // n is a buffered byte count
	}
	s.splice(c, up, device, req.Exit)
}

func readHead(br *bufio.Reader) ([]byte, error) {
	var head []byte
	for {
		line, err := br.ReadSlice('\n')
		if len(head)+len(line) > MaxHead {
			return nil, ErrBadRequest
		}
		head = append(head, line...)
		if err != nil {
			return nil, ErrBadRequest
		}
		if len(line) == 2 && line[0] == '\r' {
			return head, nil
		}
	}
}

func (s *Server) meter(device, exit string, n uint64) {
	if s.o.Meter != nil && n > 0 {
		s.o.Meter.Add(device, exit, n)
	}
}

func (s *Server) splice(client, up net.Conn, device, exit string) {
	var last atomic.Int64
	last.Store(time.Now().UnixNano())
	idle := s.o.IdleTimeout
	pipe := func(dst, src net.Conn) bool {
		buf := make([]byte, 32<<10)
		var pending uint64
		defer func() { s.meter(device, exit, pending) }()
		for {
			_ = src.SetReadDeadline(time.Now().Add(idle))
			n, err := src.Read(buf)
			if n > 0 {
				last.Store(time.Now().UnixNano())
				_ = dst.SetWriteDeadline(time.Now().Add(idle))
				if _, werr := dst.Write(buf[:n]); werr != nil {
					return false
				}
				if pending += uint64(n); pending >= meterFlush { //nolint:gosec // n is a read count
					s.meter(device, exit, pending)
					pending = 0
				}
			}
			if err != nil {
				var ne net.Error
				if errors.As(err, &ne) && ne.Timeout() && time.Since(time.Unix(0, last.Load())) < idle {
					continue
				}
				return errors.Is(err, io.EOF)
			}
		}
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer func() {
			if r := recover(); r != nil {
				s.o.Log.Error("egress splice panicked")
				_ = client.Close()
				_ = up.Close()
			}
		}()
		if pipe(client, up) {
			closeWrite(client)
		} else {
			_ = client.Close()
			_ = up.Close()
		}
	}()
	if pipe(up, client) {
		closeWrite(up)
	} else {
		_ = client.Close()
		_ = up.Close()
	}
	<-done
}

func closeWrite(c net.Conn) {
	if cw, ok := c.(interface{ CloseWrite() error }); ok {
		_ = cw.CloseWrite()
		return
	}
	_ = c.Close()
}
