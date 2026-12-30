package service

import (
	"context"

	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

// SystemAt is what a machine said last of its Alpine. System is nil while it said nothing.
type SystemAt struct {
	ID, Name string
	Main     bool
	State    machines.State
	Phone    bool
	System   *wire.System
}

// Systems are all machines, this one first, or none while the switch is off.
func (s *Service) Systems(ctx context.Context) ([]SystemAt, error) {
	if !s.o.On(ctx) {
		return nil, nil
	}
	list, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]SystemAt, 0, len(list))
	for _, v := range list {
		x := SystemAt{ID: v.ID, Name: v.Name, Main: v.Main, State: v.State, Phone: v.Phone}
		if !v.Main {
			s.mu.Lock()
			f := s.far[v.ID]
			s.mu.Unlock()
			if f != nil {
				f.mu.Lock()
				x.System = f.said.Facts.System
				f.mu.Unlock()
			}
		}
		out = append(out, x)
	}
	return out, nil
}

// TellSystem gives root of another machine a wish about its Alpine. Its answer is asked for soon.
func (s *Service) TellSystem(ctx context.Context, id string, w wire.SystemWish) error {
	_, f, err := s.other(ctx, id)
	if err != nil {
		return err
	}
	if _, away := s.heard(id); away {
		return wire.ErrAway
	}
	if err := f.phone.System(ctx, w); err != nil {
		return err
	}
	f.mu.Lock()
	if v := f.said.Facts.System; v != nil {
		next := *v
		next.Did, next.Number, next.Doing, next.Ended, next.EndedAt = w.Do, w.Number, string(w.Do), "", 0
		f.said.Facts.System = &next
	}
	f.said.CheckedAt = 0
	f.mu.Unlock()
	return nil
}
