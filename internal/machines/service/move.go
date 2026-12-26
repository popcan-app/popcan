package service

import (
	"context"
	"errors"
	"slices"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/remote"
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
		Net: s, Address: f.address, Term: s.currentTerm, Placement: func() int64 { return placement }, Settings: s.o.Settings, Log: s.o.Log,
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
		d, err := s.detail(ctx, r)
		if err != nil {
			return nil, err
		}
		out = append(out, machines.PhoneTarget{Machine: d.ID, Name: d.Name, Main: d.Main, Here: s.hasPhone(r.ID), Arch: d.Arch, Problems: d.Problems})
	}
	return out, nil
}

func (s *Service) PhoneMoved(ctx context.Context) error { return s.readPlace(ctx) }

// phoneThing is how the jobs and the ways back of a move name the phone.
const phoneThing = "phone"

// dropOldPhone deletes what a move of the phone left on a machine that is to be removed. The owner saw it among the uses.
// While a move runs the machine stays.
func (s *Service) dropOldPhone(ctx context.Context, id string) error {
	jobs, err := s.o.Store.Q.ServerJobsRunning(ctx)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(jobs, func(j db.ServerJob) bool { return j.Thing == phoneThing }) {
		return machines.ErrState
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
