package backup

import (
	"context"
	"errors"
	"path/filepath"
	"slices"

	"github.com/popcan-app/popcan/internal/fleet"
)

type RestoreRequest struct {
	PhoneOnly bool `json:"phoneOnly,omitempty" doc:"Every backup in this list is a copy of the phone alone"`
}

func (s *Service) copyIn(ctx context.Context, id string) ([]BackupDeviceSnapshot, error) {
	it, err := s.Get(ctx, id)
	switch {
	case err != nil:
		return nil, err
	case it.Status != "done":
		return nil, ErrNotDone
	case len(it.Devices) == 0:
		return nil, ErrNotFound
	}
	return slices.Clone(it.Devices), nil
}

func (s *Service) StartRestore(ctx context.Context, id string) (BackupRestoreState, error) {
	snaps, err := s.copyIn(ctx, id)
	if err != nil {
		return BackupRestoreState{}, err
	}
	devs, err := s.turn(ctx)
	if err != nil {
		return BackupRestoreState{}, err
	}
	open := lastRestore{ID: id, PhoneOnly: true, Open: true, Ref: snaps[0].Ref}
	if err := writeNote(filepath.Join(s.data, lastFile), open, s.sync, s.rename); err != nil {
		s.end()
		return BackupRestoreState{}, err
	}
	state := BackupRestoreState{ID: id, PhoneOnly: true}
	live := state
	s.mu.Lock()
	s.progress, s.order = &live, &open
	s.mu.Unlock()
	s.bg.Go(func() {
		err := ErrInvalid
		if devs != nil {
			err = devs.Restore(s.life, snaps)
		}
		res := BackupRestore{ID: id, PhoneOnly: true, Finished: s.now().Unix()}
		if err != nil {
			res.Error = restoreCode(err)
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		s.progress, s.running = nil, false
		// What the phone said already stands, also when it is slow to come back. A server that ends leaves the rest open.
		if s.order != nil && (err == nil || s.life.Err() == nil) {
			s.close(res)
		}
	})
	return state, nil
}

func restoreCode(err error) string {
	switch {
	case noRoom(err):
		return CodeNoRoom
	case errors.Is(err, fleet.ErrGivenUp):
		return codeInterrupted
	}
	return "failed"
}
