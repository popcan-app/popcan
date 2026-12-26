package service

import (
	"context"
	"maps"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strconv"

	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/handover"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	mainSpare = 1 << 30
	// mainPause is how long two restarts take, and sumRate how many bytes a second are read and summed while Popcan stands still.
	mainPause = 30
	sumRate   = 200 << 20
)

var _ handover.Ground = (*Service)(nil)

func (s *Service) MainSelf() (string, wire.Term) {
	me := s.me()
	return me.id, me.term
}

// MainTargets needs room for the data twice: what comes lies beside what is there until it takes its place.
func (s *Service) MainTargets(ctx context.Context, bytes int64, tunnel bool) ([]machines.MainTarget, error) {
	rows, err := s.rows(ctx)
	if err != nil {
		return nil, err
	}
	out := []machines.MainTarget{}
	for _, r := range rows {
		if r.ID == s.me().id {
			continue
		}
		d, err := s.detail(ctx, r)
		if err != nil {
			return nil, err
		}
		t := machines.MainTarget{Machine: d.ID, Name: d.Name, Problems: []machines.Problem{}, Bytes: bytes}
		no := func(p machines.Problem) {
			p.Hard = true
			t.Problems = append(t.Problems, p)
		}
		switch d.State {
		case machines.Away:
			no(machines.Problem{Code: machines.ProblemAway})
		case machines.Leaving:
			no(machines.Problem{Code: machines.ProblemLeaving})
		case machines.Outdated, machines.Updating:
			no(machines.Problem{Code: machines.ProblemOutdated})
		default:
			if d.Version != s.o.Version {
				no(machines.Problem{Code: machines.ProblemOutdated})
			}
		}
		if s.o.Digest == nil {
			no(machines.Problem{Code: machines.ProblemMove})
		}
		if need := 2*bytes + mainSpare; d.Room.Disk > 0 && d.Room.DiskFree < need {
			no(machines.Problem{Code: machines.ProblemDisk, Need: need, Have: d.Room.DiskFree})
		}
		if tunnel && d.Way == machines.WayPanel {
			// The tunnel ends before the last part goes over.
			no(machines.Problem{Code: machines.ProblemLine})
		}
		if d.Way == machines.WayDirect {
			t.Panel = s.panelOn(ctx, r)
		}
		if t.Pause = mainPause + 2*bytes/sumRate; d.Speed > 0 {
			t.Seconds = bytes*8/d.Speed + 1
		}
		out = append(out, t)
	}
	return out, nil
}

// panelOn is where the panel will be on another machine, as far as this one sees it: a panel that is known by its numbers gets
// those of that machine. It is empty for a name, which stays.
func (s *Service) panelOn(ctx context.Context, row db.Machine) string {
	at, err := url.Parse(s.addresses(ctx).Panel)
	if err != nil {
		return ""
	}
	if _, err := netip.ParseAddr(at.Hostname()); err != nil {
		return ""
	}
	key, err := wire.ParseKey(row.PublicKey)
	l := s.line.Load()
	if err != nil || l == nil {
		return ""
	}
	to := l.From(key)
	if !to.IsValid() {
		return ""
	}
	_, port, _ := net.SplitHostPort(config.DefaultListen)
	if f, err := s.farOf(row); err == nil {
		f.mu.Lock()
		if n := f.said.Facts.Port; n != 0 {
			port = strconv.Itoa(n)
		}
		f.mu.Unlock()
	}
	return "http://" + net.JoinHostPort(to.Unmap().String(), port)
}

// MainNews tells every machine that answers now. One that is away hears it when it comes back.
func (s *Service) MainNews(ctx context.Context, next *wire.Addresses) {
	s.next.Store(next)
	s.mu.Lock()
	all := slices.Collect(maps.Values(s.far))
	s.mu.Unlock()
	for _, f := range all {
		f.mu.Lock()
		reached := !f.away && !f.outdated
		f.mu.Unlock()
		if !reached || s.newer.Load() {
			continue
		}
		ctx, stop := context.WithTimeout(ctx, orderLasts)
		s.tellAddresses(ctx, f)
		stop()
	}
}

// withNext adds where the next main machine will be, for all but that one.
func (s *Service) withNext(machine string, a wire.Addresses) wire.Addresses {
	next := s.next.Load()
	if next == nil || s.isHeir(machine) {
		return a
	}
	if next.Panel != "" {
		a.Panel = next.Panel
	}
	a.UDP = slices.Clone(a.UDP)
	for _, u := range next.UDP {
		if len(a.UDP) < wire.MaxAddresses && !slices.Contains(a.UDP, u) {
			a.UDP = append(a.UDP, u)
		}
	}
	return a
}

func (s *Service) MainAt(ctx context.Context, machine string) (handover.Orders, error) {
	row, err := s.one(ctx, machine)
	if err != nil {
		return nil, err
	}
	if row.ID == s.me().id {
		return nil, machines.ErrMain
	}
	f, err := s.farOf(row)
	if err != nil {
		return nil, err
	}
	return f.phone, nil
}

// MainTerm changes nothing here: who gives the role away writes that down by itself.
func (s *Service) MainTerm(machine string) (wire.Term, error) {
	me := s.me()
	if me.key.IsZero() || !wire.ValidMachine(machine) || machine == me.id {
		return wire.Term{}, machines.ErrState
	}
	return me.key.Prove(wire.NextTerm(me.term.Number, s.o.Now()), machine), nil
}

func (s *Service) MainDoor(machine string) net.Listener {
	s.heir.Store(&machine)
	return heirDoor{s.follows(wire.PortMain), s}
}

type heirDoor struct {
	net.Listener
	s *Service
}

func (d heirDoor) Close() error {
	d.s.heir.Store(nil)
	return d.Listener.Close()
}

func (s *Service) isHeir(machine string) bool {
	h := s.heir.Load()
	return h != nil && *h == machine
}
