package service

import (
	"context"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/remote"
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
		return s.o.Here.Phone, func() error { return nil }, nil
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

func (s *Service) PhoneMoved(ctx context.Context) error { return s.readPlace(ctx) }
