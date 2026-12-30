package service

import (
	"context"
	"net"
	"net/netip"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

const listenAgain = time.Second

// allow is asked by the tunnel for every connection to this machine.
func (s *Service) allow(machine string, port uint16) bool {
	if machine == "" {
		return false
	}
	s.mu.Lock()
	f := s.far[machine]
	s.mu.Unlock()
	switch port {
	case wire.PortCopies:
		return f != nil && s.copies.Expects(f.address)
	case wire.PortMain:
		return s.isHeir(machine)
	case wire.PortEgress:
		return s.where().Machine == machine
	case wire.PortBackups:
		return s.where().Machine == machine || f != nil && s.o.Copies != nil && s.o.Copies(f.address)
	}
	return false
}

func (s *Service) Site(context.Context) (machines.Site, error) {
	at := s.where().Machine
	if at == "" {
		return machines.Site{}, nil
	}
	_, away := s.heard(at)
	out := machines.Site{Machine: at, Away: away}
	s.mu.Lock()
	f := s.far[at]
	s.mu.Unlock()
	if f == nil {
		return out, machines.ErrNetworks
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.known {
		return out, machines.ErrNetworks
	}
	out.Networks = f.networks
	return out, nil
}

// PhoneLine says whether the machine of the phone is away, and when it was heard last. The one Popcan runs on never is.
func (s *Service) PhoneLine() (time.Time, bool) {
	at := s.where().Machine
	if at == "" {
		return time.Time{}, false
	}
	st, away := s.heard(at)
	s.mu.Lock()
	f := s.far[at]
	s.mu.Unlock()
	if !st.Heard.IsZero() || f == nil {
		return st.Heard, away
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.heard, away
}

func (s *Service) Exits(ctx context.Context) ([]machines.Exit, error) {
	if !s.o.On(ctx) || s.o.Exit == nil {
		return nil, nil
	}
	rows, err := s.rows(ctx)
	if err != nil {
		return nil, err
	}
	var out []machines.Exit
	for _, r := range rows {
		if r.ExitOn == 0 || s.hasPhone(r.ID) {
			continue
		}
		away := false
		if !s.atHome(r.ID) {
			_, away = s.heard(r.ID)
		}
		out = append(out, machines.Exit{Machine: r.ID, Name: r.Name, Away: away})
	}
	return out, nil
}

func (s *Service) DialExit(ctx context.Context, machine string, to netip.AddrPort) (net.Conn, error) {
	if !s.o.On(ctx) || s.o.Exit == nil {
		return nil, machines.ErrNotFound
	}
	row, err := s.one(ctx, machine)
	if err != nil {
		return nil, err
	}
	if row.ExitOn == 0 || row.State == leaving {
		return nil, machines.ErrNotFound
	}
	if s.atHome(machine) {
		return s.o.Exit(ctx, nil, netip.Addr{}, to)
	}
	if _, away := s.heard(machine); away {
		return nil, wire.ErrAway
	}
	at, err := netip.ParseAddr(row.Address)
	if err != nil {
		return nil, err
	}
	return s.o.Exit(ctx, s, at, to)
}

// DialShelf opens the shelf of another machine, where backups of this server lie.
func (s *Service) DialShelf(ctx context.Context, machine string) (net.Conn, error) {
	if !s.o.On(ctx) || s.atHome(machine) {
		return nil, machines.ErrNotFound
	}
	row, err := s.one(ctx, machine)
	if err != nil {
		return nil, err
	}
	if row.State == leaving {
		return nil, machines.ErrNotFound
	}
	if _, away := s.heard(machine); away {
		return nil, wire.ErrAway
	}
	at, err := netip.ParseAddr(row.Address)
	if err != nil {
		return nil, err
	}
	return s.Dial(ctx, netip.AddrPortFrom(at, wire.PortShelf))
}

// Egress follows the tunnel: it goes on when the switch is turned off and on again.
func (s *Service) Egress(context.Context) (net.Listener, error) {
	return s.follows(wire.PortEgress), nil
}

// Backups is where the machine of the phone comes for its backups. It follows the tunnel as Egress does.
func (s *Service) Backups() net.Listener { return s.follows(wire.PortBackups) }

func (s *Service) follows(port uint16) net.Listener {
	e := &follower{port: port, come: make(chan net.Conn), done: make(chan struct{})}
	stop := context.AfterFunc(s.ctx, func() { _ = e.Close() })
	s.works.Go(func() {
		defer stop()
		s.takeIn(e)
	})
	return e
}

func (s *Service) takeIn(e *follower) {
	for {
		again := s.lines.wait()
		if l := s.line.Load(); l != nil {
			if in, err := l.Listen(netip.AddrPortFrom(wire.Main, e.port)); err == nil {
				e.accept(in)
			}
		}
		t := time.NewTimer(listenAgain)
		if s.line.Load() == nil {
			t.Stop()
		}
		select {
		case <-e.done:
			t.Stop()
			return
		case <-again:
		case <-t.C:
		}
		t.Stop()
	}
}

type follower struct {
	port uint16
	come chan net.Conn
	done chan struct{}
	once sync.Once
}

func (e *follower) accept(in net.Listener) {
	over := make(chan struct{})
	defer close(over)
	defer func() { _ = in.Close() }()
	go func() {
		select {
		case <-e.done:
			_ = in.Close()
		case <-over:
		}
	}()
	for {
		c, err := in.Accept()
		if err != nil {
			return
		}
		select {
		case e.come <- c:
		case <-e.done:
			_ = c.Close()
			return
		}
	}
}

func (e *follower) Accept() (net.Conn, error) {
	select {
	case c := <-e.come:
		return c, nil
	case <-e.done:
		return nil, net.ErrClosed
	}
}

func (e *follower) Close() error {
	e.once.Do(func() { close(e.done) })
	return nil
}

func (e *follower) Addr() net.Addr {
	return net.TCPAddrFromAddrPort(netip.AddrPortFrom(wire.Main, e.port))
}
