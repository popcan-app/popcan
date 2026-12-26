package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/remote"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/serverapps/carry"
	"github.com/popcan-app/popcan/internal/store/db"
)

var _ machines.PhoneGround = (*Service)(nil)

func (s *Service) KeyOf(ctx context.Context, id string) (string, error) {
	row, err := s.one(ctx, id)
	return s.keyOf(row.ID), err
}

// keyOf is how the rows of the phone, of apps and of ways back name a machine.
func (s *Service) keyOf(id string) string {
	if id == s.me().id {
		return ""
	}
	return id
}

func (s *Service) IDOf(_ context.Context, key string) (string, error) {
	if key == "" {
		return s.me().id, nil
	}
	return key, nil
}

func (s *Service) PhoneAt(ctx context.Context, key string, placement int64) (devices.Provider, func() error, error) {
	if key == "" {
		return s.here.Under(), func() error { return nil }, nil
	}
	row, err := s.one(ctx, key)
	if err != nil {
		return nil, nil, err
	}
	f, err := s.farOf(row)
	if err != nil {
		return nil, nil, err
	}
	p := remote.New(remote.Options{
		Net: s, Address: f.address, Term: func() wire.Term { return s.termFor(key) }, Placement: func() int64 { return placement }, Settings: s.o.Settings, Log: s.o.Log,
	})
	return p, p.Close, nil
}

// Under leaves out the check of Create: a move makes the phone where it is not placed yet.
func (m *maker) Under() devices.Provider { return m.Full }

func (s *Service) Targets(ctx context.Context) ([]machines.PhoneTarget, error) {
	rows, err := s.rows(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]machines.PhoneTarget, 0, len(rows))
	for _, r := range rows {
		if s.undecided(r.ID) {
			continue
		}
		d, err := s.detail(ctx, r)
		if err != nil {
			return nil, err
		}
		out = append(out, machines.PhoneTarget{Machine: d.ID, Name: d.Name, Main: d.Main, Here: s.hasPhone(r.ID), Arch: d.Arch, Problems: d.Problems, Moves: s.canMove(r)})
	}
	return out, nil
}

func (s *Service) canMove(row db.Machine) bool {
	if row.ID == s.me().id {
		return s.moves
	}
	f, err := s.farOf(row)
	if err != nil {
		return false
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.said.CheckedAt == 0 || f.said.Facts.Moves
}

func (s *Service) PhoneMoved(ctx context.Context) error { return s.readPlace(ctx) }

// phoneThing is how the jobs and the ways back of a move name the phone.
const phoneThing = "phone"

// moving is ErrMoving while the phone moves, and ErrMainMoves while Popcan does. id asks for a move of the phone from or
// to that machine alone, and only until the phone is at the other side: the move cannot be stopped from then on, and would
// wait for good for a machine that died.
func (s *Service) moving(ctx context.Context, id string) error {
	jobs, err := s.o.Store.Q.ServerJobsRunning(ctx)
	if err != nil {
		return err
	}
	for _, j := range jobs {
		if j.Thing == machines.MainJobs {
			return machines.ErrMainMoves
		}
		var d struct {
			From, To carry.Slot
			Switched bool
		}
		if j.Thing == phoneThing && (id == "" || json.Unmarshal([]byte(j.Data), &d) != nil || !d.Switched && (d.From.Machine == id || d.To.Machine == id)) {
			return machines.ErrMoving
		}
	}
	return nil
}

// inTheWay is an older phone that a move left, while the phone it belongs to is deleted or its machine was removed.
func (s *Service) inTheWay(ctx context.Context, to string) error {
	ways, err := s.o.Store.Q.WaysBackOf(ctx, phoneThing)
	if err != nil {
		return err
	}
	at := s.where().Machine
	if slices.ContainsFunc(ways, func(w db.WaysBack) bool { return w.Machine == at || w.Machine == to }) {
		return machines.ErrKept
	}
	if at != "" {
		if _, err := s.o.Store.Q.MachineGet(ctx, at); errors.Is(err, sql.ErrNoRows) {
			return machines.ErrKept
		} else if err != nil {
			return err
		}
	}
	return nil
}

// dropOldPhone deletes what a move of the phone left on a machine that is to be removed. The owner saw it among the uses.
// While a move runs the machine stays.
func (s *Service) dropOldPhone(ctx context.Context, id string) error {
	if err := s.moving(ctx, ""); err != nil {
		return err
	}
	ways, err := s.o.Store.Q.WaysBackAt(ctx, id)
	if err != nil {
		return err
	}
	for _, w := range ways {
		if w.Thing != phoneThing {
			continue
		}
		p, free, err := s.PhoneAt(ctx, id, w.Placement)
		if err != nil {
			return err
		}
		if err = p.Delete(ctx, s.o.Phone); errors.Is(err, devices.ErrNotFound) {
			err = nil
		}
		if err = errors.Join(err, free()); err != nil {
			return err
		}
		if _, err := s.o.Store.Q.WayBackDelete(ctx, w.Job); err != nil {
			return err
		}
	}
	return nil
}
