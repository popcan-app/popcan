package network

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/popcan-app/popcan/internal/exits"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

// machineExit begins the id of an exit that is a machine. An id of a machine itself is no id of an exit.
const machineExit = "m-"

// ExitOfMachine is the id under which a rule names the machine.
func ExitOfMachine(machine string) string {
	return machineExit + strings.TrimPrefix(machine, wire.MachineID)
}

// SetMachines adds the other machines of the owner. It is called before anything asks for an exit.
func (s *Service) SetMachines(l machines.Lines) { s.lines = l }

// PhoneMachine is the id of the machine the phone is on, empty while Popcan has only one.
func (s *Service) PhoneMachine(ctx context.Context) (string, error) {
	if s.lines == nil {
		return "", nil
	}
	site, err := s.lines.Site(ctx)
	if err != nil && !errors.Is(err, machines.ErrNetworks) {
		return "", err
	}
	if site.Machine != "" {
		return site.Machine, nil
	}
	self, err := s.q.MachineSelf(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return self.Machine, err
}

func (s *Service) machineExits(ctx context.Context) ([]Exit, error) {
	if s.lines == nil {
		return nil, nil
	}
	list, err := s.lines.Exits(ctx)
	if err != nil {
		return nil, err
	}
	out := []Exit{}
	add := func(machine, name string, here bool) {
		out = append(out, Exit{
			ID: ExitOfMachine(machine), Name: name, Kind: exits.KindMachine, Machine: machine, Here: here,
			Addresses: []string{}, DNS: []string{}, Tags: []string{}, Enabled: true, Status: "offline",
		})
	}
	here, err := s.PhoneMachine(ctx)
	if err != nil {
		return nil, err
	}
	for _, e := range list {
		if e.Machine != here {
			add(e.Machine, e.Name, false)
		}
	}
	if here == "" {
		return out, nil
	}
	m, err := s.q.MachineGet(ctx, here)
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return nil, err
	case m.ExitOn != 0:
		add(here, m.Name, true)
	}
	return out, nil
}
