package gitssh

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/popcan-app/popcan/internal/gitssh/gitpack"
)

// User is the only name a client signs in with.
const User = "git"

// Limits bound what clients can take from the server. Zero fields get the defaults.
type Limits struct {
	Conns int
	// PerMinute and Failed count the connections and the refused ones of one address in a minute.
	PerMinute int
	Failed    int
	Handshake time.Duration
	// Idle ends a connection that moves no data, Total any connection.
	Idle  time.Duration
	Total time.Duration
	Pack  gitpack.Limits
}

func (l Limits) filled() Limits {
	num := func(v *int, d int) {
		if *v <= 0 {
			*v = d
		}
	}
	span := func(v *time.Duration, d time.Duration) {
		if *v <= 0 {
			*v = d
		}
	}
	num(&l.Conns, 8)
	num(&l.PerMinute, 60)
	num(&l.Failed, 20)
	span(&l.Handshake, 10*time.Second)
	span(&l.Idle, time.Minute)
	span(&l.Total, 20*time.Minute)
	return l
}

type Options struct {
	Repo   Repository
	Limits Limits
	// HostKey answers the key the server proves itself with; it is asked when the server starts to listen.
	HostKey func(ctx context.Context) (ssh.Signer, error)
	// Allowed finds the key of the owner a client has, nothing when there is none.
	Allowed func(ctx context.Context, k ssh.PublicKey) (id, name string, ok bool)
	Used    func(ctx context.Context, id string)
	Now     func() time.Time
	Log     *slog.Logger
}

type Server struct {
	o Options

	mu    sync.Mutex
	addr  string
	ln    net.Listener
	stop  context.CancelFunc
	conns map[*conn]bool
	done  sync.WaitGroup

	rateMu sync.Mutex
	window int64
	counts map[netip.Prefix]*tally
}

type tally struct{ conns, failed int }

const (
	maxPeers = 4096
	goodbye  = 3 * time.Second
)

func NewServer(o Options) *Server {
	o.Limits = o.Limits.filled()
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	return &Server{o: o, conns: map[*conn]bool{}, counts: map[netip.Prefix]*tally{}}
}

// Listen serves at addr and nowhere else; an empty addr closes the port and every connection.
func (s *Server) Listen(ctx context.Context, addr string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if addr == s.addr {
		return nil
	}
	s.close()
	if addr == "" {
		return nil
	}
	key, err := s.o.HostKey(ctx)
	if err != nil {
		return err
	}
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	s.addr, s.ln, s.stop = addr, ln, cancel
	s.done.Go(func() { s.accept(ctx, ln, key) })
	s.o.Log.Info("git over ssh: listening")
	return nil
}

func (s *Server) close() {
	if s.ln == nil {
		return
	}
	s.stop()
	_ = s.ln.Close()
	for c := range s.conns {
		_ = c.Close()
	}
	s.ln, s.addr, s.stop = nil, "", nil
}

// Close closes the port and waits until the last connection is gone.
func (s *Server) Close() {
	s.mu.Lock()
	s.close()
	s.mu.Unlock()
	s.done.Wait()
}

func (s *Server) Addr() net.Addr {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ln == nil {
		return nil
	}
	return s.ln.Addr()
}

// Drop ends the connections of a key that was taken away.
func (s *Server) Drop(keyID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for c := range s.conns {
		if c.key == keyID {
			_ = c.Close()
		}
	}
}

func peerOf(a net.Addr) netip.Prefix {
	ap, err := netip.ParseAddrPort(a.String())
	if err != nil {
		return netip.Prefix{}
	}
	ip, bits := ap.Addr().Unmap(), 32
	if ip.Is6() {
		bits = 64
	}
	p, _ := ip.WithZone("").Prefix(bits)
	return p
}

func (s *Server) tally(peer netip.Prefix, f func(t *tally) bool) bool {
	s.rateMu.Lock()
	defer s.rateMu.Unlock()
	if w := s.o.Now().Unix() / 60; w != s.window {
		clear(s.counts)
		s.window = w
	}
	t := s.counts[peer]
	if t == nil {
		if len(s.counts) >= maxPeers {
			return false
		}
		t = &tally{}
		s.counts[peer] = t
	}
	return f(t)
}

// conn ends when it moves nothing for a while or has been open too long.
type conn struct {
	net.Conn
	key  string
	end  time.Time
	once sync.Once
	free func()
	mu   sync.Mutex
	wait time.Duration
}

func (c *conn) extend() {
	c.mu.Lock()
	defer c.mu.Unlock()
	at := time.Now().Add(c.wait)
	if at.After(c.end) {
		at = c.end
	}
	_ = c.SetDeadline(at)
}

func (c *conn) patience(d time.Duration) {
	c.mu.Lock()
	c.wait = d
	c.mu.Unlock()
	c.extend()
}

func (c *conn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 {
		c.extend()
	}
	return n, err
}

func (c *conn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	if n > 0 {
		c.extend()
	}
	return n, err
}

func (c *conn) Close() error {
	c.once.Do(c.free)
	return c.Conn.Close()
}

func (s *Server) accept(ctx context.Context, ln net.Listener, key ssh.Signer) {
	for {
		nc, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(100 * time.Millisecond):
			}
			continue
		}
		peer := peerOf(nc.RemoteAddr())
		ok := s.tally(peer, func(t *tally) bool {
			t.conns++
			return t.conns <= s.o.Limits.PerMinute && t.failed < s.o.Limits.Failed
		})
		c := &conn{Conn: nc, end: time.Now().Add(s.o.Limits.Total)}
		c.free = func() {}
		s.mu.Lock()
		if !ok || ctx.Err() != nil || len(s.conns) >= s.o.Limits.Conns {
			s.mu.Unlock()
			_ = nc.Close()
			continue
		}
		s.conns[c] = true
		s.mu.Unlock()
		s.done.Go(func() {
			defer func() {
				_ = c.Close()
				s.mu.Lock()
				delete(s.conns, c)
				s.mu.Unlock()
				if v := recover(); v != nil {
					s.o.Log.Error("git over ssh: a connection failed")
				}
			}()
			s.serve(ctx, c, peer, key)
		})
	}
}

const (
	extKey  = "key"
	extName = "name"
	extRaw  = "raw"
)

var errKey = errors.New("gitssh: the key is not allowed")

func (s *Server) config(ctx context.Context, key ssh.Signer) *ssh.ServerConfig {
	cfg := &ssh.ServerConfig{
		MaxAuthTries:  6,
		ServerVersion: "SSH-2.0-Popcan",
		PublicKeyCallback: func(m ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
			if m.User() != User || usable(k) != nil {
				return nil, errKey
			}
			id, name, ok := s.o.Allowed(ctx, k)
			if !ok {
				return nil, errKey
			}
			return &ssh.Permissions{Extensions: map[string]string{extKey: id, extName: name, extRaw: string(k.Marshal())}}, nil
		},
	}
	cfg.AddHostKey(key)
	return cfg
}

func (s *Server) serve(ctx context.Context, c *conn, peer netip.Prefix, key ssh.Signer) {
	l := s.o.Limits
	c.patience(l.Handshake)
	// The deadline moves with every byte, so a slow handshake needs an end of its own.
	guard := time.AfterFunc(l.Handshake, func() { _ = c.Close() })
	sc, chans, reqs, err := ssh.NewServerConn(c, s.config(ctx, key))
	if !guard.Stop() || err != nil {
		s.tally(peer, func(t *tally) bool { t.failed++; return true })
		if sc != nil {
			_ = sc.Close()
		}
		return
	}
	defer func() { _ = sc.Close() }()
	id, name := sc.Permissions.Extensions[extKey], sc.Permissions.Extensions[extName]
	s.mu.Lock()
	c.key = id
	s.mu.Unlock()
	// The key may have gone between the sign-in and the line above.
	if k, err := ssh.ParsePublicKey([]byte(sc.Permissions.Extensions[extRaw])); err != nil {
		return
	} else if _, _, ok := s.o.Allowed(ctx, k); !ok {
		return
	}
	c.patience(l.Idle)
	if s.o.Used != nil {
		s.o.Used(ctx, id)
	}
	ctx, cancel := context.WithTimeout(ctx, l.Total)
	defer cancel()
	go func() {
		_ = sc.Wait()
		cancel()
	}()
	go ssh.DiscardRequests(reqs)
	served := false
	for nc := range chans {
		if nc.ChannelType() != "session" || served {
			_ = nc.Reject(ssh.Prohibited, "only one git command is possible here")
			continue
		}
		ch, chReqs, err := nc.Accept()
		if err != nil {
			return
		}
		served = true
		s.done.Go(func() {
			defer func() {
				if v := recover(); v != nil {
					s.o.Log.Error("git over ssh: a command failed")
				}
				// The client hangs up by itself once it has the exit status.
				time.AfterFunc(goodbye, func() { _ = sc.Close() })
			}()
			s.session(ctx, ch, chReqs, name)
		})
	}
}
