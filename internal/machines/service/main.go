package service

import (
	"context"
	"net"

	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/handover"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

var _ handover.Ground = (*Service)(nil)

func (s *Service) MainSelf() (string, wire.Term) {
	me := s.me()
	return me.id, me.term
}

func (s *Service) MainTargets(context.Context) ([]machines.MainTarget, error) {
	return []machines.MainTarget{}, nil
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
