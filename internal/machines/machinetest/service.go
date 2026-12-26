package machinetest

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

// Service is a machines.Service that remembers nothing after the test. It begins with the main machine, on which the
// phone is. Machines come with Joins, everything else is changed with Set.
type Service struct {
	mu      sync.Mutex
	n       int
	servers []machines.ServerDetail
	uses    map[string][]machines.Use
	codes   map[string]machines.Code
	made    bool
	logins  machines.PhoneLogins
}

var _ machines.Service = (*Service)(nil)

const (
	MainID = "m_main"
	at     = 1_700_000_000
)

func NewService() *Service {
	s := &Service{uses: map[string][]machines.Use{}, codes: map[string]machines.Code{}, made: true}
	home := server(MainID, "Living room")
	home.Main, home.Way, home.Phone = true, machines.WayHere, true
	s.servers = append(s.servers, home)
	return s
}

func server(id, name string) machines.ServerDetail {
	return machines.ServerDetail{
		ID: id, Name: name, State: machines.Works, SeenAt: at, JoinedAt: at, Way: machines.WayDirect, Version: "1.0.0", Arch: "amd64", CPUs: 4,
		Room: machines.Room{Memory: 16 << 30, MemoryFree: 11 << 30, Disk: 2000 << 30, DiskFree: 1000 << 30}, Tight: []string{}, Apps: []machines.App{},
		CheckedAt: at, Checks: []machines.Check{{ID: "line", Status: "ok"}, {ID: "binder", Status: "ok", Detail: "binder is there"}}, Speed: 940_000_000, Problems: []machines.Problem{},
	}
}

// Set changes a machine as the test likes.
func (s *Service) Set(id string, f func(*machines.ServerDetail)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if d := s.find(id); d != nil {
		f(d)
	}
}

func (s *Service) SetUses(id string, uses ...machines.Use) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.uses[id] = uses
}

func (s *Service) SetMade(made bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.made = made
}

func (s *Service) SetLogins(l machines.PhoneLogins) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.logins = l
}

// Joins lets a machine join with an open code and answers its id.
func (s *Service) Joins(code, name string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.codes[code]
	if !ok || c.State != machines.CodeOpen {
		return ""
	}
	d := server(s.next("m_"), name)
	d.From = "203.0.113.40"
	s.servers = append(s.servers, d)
	c.State, c.UsedAt, c.Machine = machines.CodeUsed, at, &d.Server
	s.codes[code] = c
	return d.ID
}

func (s *Service) next(prefix string) string {
	s.n++
	return prefix + strconv.Itoa(s.n)
}

func (s *Service) find(id string) *machines.ServerDetail {
	i := slices.IndexFunc(s.servers, func(d machines.ServerDetail) bool { return d.ID == id })
	if i < 0 {
		return nil
	}
	return &s.servers[i]
}

func (s *Service) one(id string, f func(*machines.ServerDetail) error) (machines.ServerDetail, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.find(id)
	if d == nil {
		return machines.ServerDetail{}, machines.ErrNotFound
	}
	err := f(d)
	return *d, err
}

func (s *Service) List(context.Context) ([]machines.Server, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []machines.Server{}
	for _, d := range s.servers {
		out = append(out, d.Server)
	}
	return out, nil
}

func (s *Service) Get(_ context.Context, id string) (machines.ServerDetail, error) {
	return s.one(id, func(*machines.ServerDetail) error { return nil })
}

func (s *Service) Uses(_ context.Context, id string) ([]machines.Use, error) {
	out := []machines.Use{}
	_, err := s.one(id, func(*machines.ServerDetail) error {
		out = append(out, s.uses[id]...)
		return nil
	})
	return out, err
}

func (s *Service) Rename(_ context.Context, id, name string) (machines.Server, error) {
	d, err := s.one(id, func(d *machines.ServerDetail) error {
		if strings.TrimSpace(name) == "" || len(name) > machines.MaxName {
			return machines.ErrName
		}
		d.Name = name
		return nil
	})
	return d.Server, err
}

func (s *Service) SetExit(_ context.Context, id string, on bool) (machines.Server, error) {
	d, err := s.one(id, func(d *machines.ServerDetail) error {
		d.Exit = on
		return nil
	})
	return d.Server, err
}

func (s *Service) Check(_ context.Context, id string) (machines.ServerDetail, error) {
	return s.one(id, func(d *machines.ServerDetail) error {
		if d.State == machines.Away {
			return wire.ErrAway
		}
		return nil
	})
}

func (s *Service) Update(_ context.Context, id string) (machines.Server, error) {
	d, err := s.one(id, func(d *machines.ServerDetail) error {
		switch {
		case d.Main:
			return machines.ErrMain
		case d.State == machines.Away:
			return wire.ErrAway
		case d.State != machines.Outdated:
			return machines.ErrState
		}
		d.State = machines.Updating
		return nil
	})
	return d.Server, err
}

func (s *Service) Remove(_ context.Context, id string, lost bool) (machines.Server, error) {
	d, err := s.one(id, func(d *machines.ServerDetail) error {
		used := slices.ContainsFunc(s.uses[id], func(u machines.Use) bool { return u.Kind == machines.UsePhone || u.Kind == machines.UseApp })
		switch {
		case d.Main:
			return machines.ErrMain
		case used && !lost:
			return machines.ErrUsed
		case d.State == machines.Away && !lost:
			return wire.ErrAway
		}
		d.State = machines.Leaving
		return nil
	})
	if err == nil && lost {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.servers = slices.DeleteFunc(s.servers, func(x machines.ServerDetail) bool { return x.ID == id })
	}
	return d.Server, err
}

func (s *Service) NewCode(context.Context) (machines.NewCode, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.servers) >= wire.MaxMachines {
		return machines.NewCode{}, machines.ErrFull
	}
	id, ends := s.next("mc_"), time.Unix(at, 0).Add(wire.CodeLives).Unix()
	s.codes[id] = machines.Code{ID: id, State: machines.CodeOpen, ExpiresAt: ends}
	return machines.NewCode{ID: id, Command: "popcan-join https://panel.example.com PCJ1-" + strings.Repeat("0000-", 7) + "0000", ExpiresAt: ends}, nil
}

func (s *Service) Code(_ context.Context, id string) (machines.Code, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.codes[id]
	if !ok {
		return machines.Code{}, machines.ErrNotFound
	}
	return c, nil
}

func (s *Service) DropCode(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.codes[id].State != machines.CodeOpen {
		return machines.ErrNotFound
	}
	delete(s.codes, id)
	return nil
}

func (s *Service) Hello(context.Context) (wire.Hello, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.codes {
		if c.State == machines.CodeOpen {
			return wire.Hello{Protocol: wire.Protocol, Main: wire.Key{1}, UDP: []string{"panel.example.com:20001"}}, nil
		}
	}
	return wire.Hello{}, wire.ErrClosed
}

func (s *Service) place() machines.PhonePlace {
	p := machines.PhonePlace{Made: s.made, Places: []machines.Place{}}
	for _, d := range s.servers {
		if d.Phone {
			p.Machine = d.ID
		}
		p.Places = append(p.Places, machines.Place{Machine: d.ID, Name: d.Name, Main: d.Main, Problems: slices.Clone(d.Problems)})
	}
	return p
}

func (s *Service) Phone(context.Context) (machines.PhonePlace, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.place(), nil
}

func (s *Service) PlacePhone(_ context.Context, id string) (machines.PhonePlace, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.find(id)
	switch {
	case d == nil:
		return machines.PhonePlace{}, machines.ErrNotFound
	case s.made:
		return machines.PhonePlace{}, machines.ErrPhone
	case slices.ContainsFunc(d.Problems, func(p machines.Problem) bool { return p.Hard }):
		return machines.PhonePlace{}, machines.ErrFit
	}
	for i := range s.servers {
		s.servers[i].Phone = s.servers[i].ID == id
	}
	return s.place(), nil
}

func (s *Service) DeletePhone(context.Context) (machines.PhonePlace, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if d := s.find(s.place().Machine); d != nil && d.State == machines.Away {
		return machines.PhonePlace{}, wire.ErrAway
	}
	s.made = false
	return s.place(), nil
}

func (s *Service) Logins(context.Context) (machines.PhoneLogins, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.logins
	l.Asked = append([]machines.PhoneLogin{}, l.Asked...)
	return l, nil
}

func (s *Service) AllowLogins(ctx context.Context, on bool) (machines.PhoneLogins, error) {
	s.mu.Lock()
	s.logins.StoppedAt = at
	if on {
		s.logins.StoppedAt = 0
	}
	s.mu.Unlock()
	return s.Logins(ctx)
}

func (s *Service) ServeLink(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNotFound)
}

func (s *Service) ServeRemoved(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNotFound)
}

// Lines is a machines.Lines whose machines are what the test says. Public takes the place of the internet.
type Lines struct {
	Public func(ctx context.Context, machine string, to netip.AddrPort) (net.Conn, error)

	mu      sync.Mutex
	site    machines.Site
	unknown bool
	exits   []machines.Exit
	changed chan struct{}
	egress  chan net.Conn
}

var _ machines.Lines = (*Lines)(nil)

func NewLines() *Lines { return &Lines{changed: make(chan struct{}), egress: make(chan net.Conn)} }

// SetSite places the phone. known says whether its machine told its networks.
func (l *Lines) SetSite(s machines.Site, known bool) {
	l.change(func() { l.site, l.unknown = s, !known })
}

func (l *Lines) SetExits(exits ...machines.Exit) { l.change(func() { l.exits = exits }) }

func (l *Lines) change(f func()) {
	l.mu.Lock()
	defer l.mu.Unlock()
	f()
	close(l.changed)
	l.changed = make(chan struct{})
}

func (l *Lines) Site(context.Context) (machines.Site, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.unknown {
		return machines.Site{Machine: l.site.Machine, Away: l.site.Away}, machines.ErrNetworks
	}
	return l.site, nil
}

func (l *Lines) Exits(context.Context) ([]machines.Exit, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.exits), nil
}

func (l *Lines) DialExit(ctx context.Context, machine string, to netip.AddrPort) (net.Conn, error) {
	l.mu.Lock()
	i := slices.IndexFunc(l.exits, func(e machines.Exit) bool { return e.Machine == machine })
	away := i >= 0 && l.exits[i].Away
	l.mu.Unlock()
	switch {
	case i < 0:
		return nil, machines.ErrNotFound
	case away || l.Public == nil:
		return nil, wire.ErrAway
	}
	return l.Public(ctx, machine, to)
}

// Sidecar connects to the egress as the phone's sidecar on the other machine does.
func (l *Lines) Sidecar(ctx context.Context) (net.Conn, error) {
	here, there := net.Pipe()
	select {
	case l.egress <- there:
		return here, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (l *Lines) Egress(context.Context) (net.Listener, error) {
	return &egress{in: l.egress, done: make(chan struct{})}, nil
}

func (l *Lines) Changed() <-chan struct{} {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.changed
}

type egress struct {
	in   chan net.Conn
	once sync.Once
	done chan struct{}
}

func (e *egress) Accept() (net.Conn, error) {
	select {
	case c := <-e.in:
		return c, nil
	case <-e.done:
		return nil, net.ErrClosed
	}
}

func (e *egress) Close() error {
	e.once.Do(func() { close(e.done) })
	return nil
}

func (e *egress) Addr() net.Addr {
	return net.TCPAddrFromAddrPort(netip.AddrPortFrom(wire.Main, wire.PortEgress))
}
