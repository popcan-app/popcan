package peers

import (
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"net"
	"slices"

	"github.com/popcan-app/contracts/join"
	"github.com/popcan-app/contracts/relay"
)

const (
	RelayOff      = "off"
	RelayStarting = "starting"
	RelayOn       = "on"
)

type Relay interface {
	On(ctx context.Context) bool
	Home(ctx context.Context) string
	Dial(ctx context.Context, main ed25519.PublicKey, relay string) (net.Conn, error)
	Listen() (net.Listener, error)
}

type authenticated interface{ RemoteID() relay.EndpointID }

func (s *Service) SetRelay(r Relay) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.relay = r
}

func (s *Service) OnChange(f func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.changed = append(s.changed, f)
}

func (s *Service) notify() {
	s.mu.Lock()
	fs := slices.Clone(s.changed)
	s.mu.Unlock()
	for _, f := range fs {
		f()
	}
}

func (s *Service) relayOn(ctx context.Context) Relay {
	s.mu.Lock()
	r := s.relay
	s.mu.Unlock()
	if r == nil || !r.On(ctx) {
		return nil
	}
	return r
}

func (s *Service) RelayState(ctx context.Context) string {
	r := s.relayOn(ctx)
	switch {
	case r == nil:
		return RelayOff
	case r.Home(ctx) == "":
		return RelayStarting
	}
	return RelayOn
}

func (s *Service) open(ctx context.Context) error {
	if s.ctx.Err() != nil {
		return ErrState
	}
	if r := s.relayOn(ctx); r != nil && s.relayLn == nil {
		if ln, err := r.Listen(); err == nil {
			s.relayLn = ln
			s.wg.Go(func() { s.accept(ln, s.relayed) })
		}
	}
	if s.ln != nil {
		return nil
	}
	addr := ":7443"
	if s.opt.Listen != nil {
		addr = s.opt.Listen(ctx)
	}
	raw, err := (&net.ListenConfig{}).Listen(context.WithoutCancel(ctx), "tcp", addr)
	if err != nil {
		if s.relayLn != nil {
			s.opt.Log.Warn("joins from the local network are off: the port is not free")
			return nil
		}
		return err
	}
	ln := tls.NewListener(raw, serverTLS(s.cert))
	s.ln = ln
	s.wg.Go(func() { s.accept(ln, s.direct) })
	return nil
}

func (s *Service) Addr() net.Addr {
	s.doorMu.Lock()
	defer s.doorMu.Unlock()
	if s.ln == nil {
		return nil
	}
	return s.ln.Addr()
}

func (s *Service) Sweep() {
	now := s.opt.Now()
	s.mu.Lock()
	for k, exp := range s.tokens {
		if !now.Before(exp) {
			delete(s.tokens, k)
		}
	}
	s.mu.Unlock()
	s.doorMu.Lock()
	defer s.doorMu.Unlock()
	s.closeIdle()
}

func (s *Service) closeIdle() {
	s.mu.Lock()
	busy := len(s.tokens) > 0 || len(s.pending) > 0
	s.mu.Unlock()
	if !busy || s.ctx.Err() != nil {
		s.shut()
	}
}

func (s *Service) shut() {
	for _, ln := range []net.Listener{s.ln, s.relayLn} {
		if ln != nil {
			_ = ln.Close()
		}
	}
	s.ln, s.relayLn = nil, nil
}

func (s *Service) Close() error {
	s.cancel()
	s.doorMu.Lock()
	s.shut()
	s.doorMu.Unlock()
	s.wg.Wait()
	return nil
}

func (s *Service) accept(ln net.Listener, run func(net.Conn)) {
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		select {
		case s.sessions <- struct{}{}:
		default:
			_ = c.Close()
			continue
		}
		s.wg.Go(func() {
			defer func() { <-s.sessions }()
			defer func() { _ = c.Close() }()
			_ = c.SetDeadline(s.opt.Now().Add(handshakeLimit))
			run(c)
		})
	}
}

func (s *Service) direct(raw net.Conn) {
	c := raw.(*tls.Conn)
	ctx, cancel := context.WithTimeout(s.ctx, handshakeLimit)
	err := c.HandshakeContext(ctx)
	cancel()
	if err != nil {
		return
	}
	key, err := connKey(c)
	if err != nil {
		return
	}
	s.serve(c, key, c.RemoteAddr().String())
}

func (s *Service) relayed(c net.Conn) {
	a, ok := c.(authenticated)
	if !ok {
		return
	}
	key := a.RemoteID()
	s.serve(c, key[:], "")
}

type way struct {
	address string
	relay   string
}

func (s *Service) ways(ctx context.Context, t join.Token, typed string) ([]way, error) {
	var out, hinted []way
	if typed != "" {
		if _, _, err := net.SplitHostPort(typed); err != nil {
			return nil, ErrNoRoute
		}
		out = append(out, way{address: typed})
	}
	on, wanted := s.relayOn(ctx) != nil, false
	for _, h := range t.Hints {
		switch {
		case h.Addr.IsValid():
			hinted = append(hinted, way{address: h.Addr.String()})
		case on:
			out = append(out, way{relay: h.Relay})
		default:
			wanted = true
		}
	}
	out = append(out, hinted...)
	if on {
		out = append(out, way{})
	}
	if len(out) > 0 {
		return out, nil
	}
	if wanted {
		return nil, ErrRelayOff
	}
	return nil, ErrNoRoute
}

func (s *Service) reach(ctx context.Context, t join.Token, ways []way) (net.Conn, string, error) {
	last := ErrNoRoute
	for _, w := range ways {
		if w.address == "" {
			r := s.relayOn(ctx)
			if r == nil {
				last = ErrRelayOff
				continue
			}
			if c, err := r.Dial(ctx, t.Main, w.relay); err == nil {
				return c, "", nil
			}
			last = ErrNoRoute
			continue
		}
		last = ErrNoRoute
		raw, err := s.opt.Dial(ctx, w.address)
		if err != nil {
			continue
		}
		c := tls.Client(raw, clientTLS(s.cert, t.Main))
		hctx, cancel := context.WithTimeout(ctx, handshakeLimit)
		err = c.HandshakeContext(hctx)
		cancel()
		if err != nil {
			_ = raw.Close()
			continue
		}
		return c, raw.RemoteAddr().String(), nil
	}
	return nil, "", last
}
