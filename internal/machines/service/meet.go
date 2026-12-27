package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/machines/wire"
)

const (
	meetLook = 200 * time.Millisecond
	meetAsk  = 5 * time.Second
	// meetAlone is how long a server waits whose shared backup place names no later one while nobody else answers.
	meetAlone = tellLostEvery + meetAsk
)

// Ordered says that this machine gave orders before, by its folder alone. One that never did has nobody to ask.
func Ordered(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, "term.json"))
	return !errors.Is(err, os.ErrNotExist)
}

// Meet asks the other machines whom they obey, and the shared backup places whether a later main server left a note there,
// before this server does anything else, and gives no order. It ends once one of the machines knows of no later one and the
// places answered or had a moment for it, meetAlone after the start when only a place outside this server knows of none, once a
// later one proved itself, or after most. It is true for a later one: this server is replaced then, and that is on the disk.
func (s *Service) Meet(ctx context.Context, most time.Duration) (replaced bool, err error) {
	others, err := s.fromBackup(ctx)
	if err != nil || s.asking() || !others && len(s.notePlaces()) == 0 {
		return false, err
	}
	ctx, stop := context.WithTimeout(ctx, most)
	defer stop()
	begun, read := time.Now(), make(chan struct{})
	go func() {
		defer close(read)
		for s.readNotes(ctx, false) != nil && !s.newer.Load() {
			select {
			case <-ctx.Done():
				return
			case <-time.After(noteAgain):
			}
		}
	}()
	defer func() {
		stop()
		<-read
		replaced = s.newer.Load()
	}()
	t := time.NewTicker(meetLook)
	defer t.Stop()
	said := false
	for {
		if others && !s.met.Load() {
			met, err := s.meet(ctx)
			if err != nil && !said && ctx.Err() == nil {
				said = true
				s.o.Log.Warn("the other servers cannot be asked whom they obey", "error", err)
			}
			if met {
				s.met.Store(true)
			}
		}
		if s.newer.Load() {
			return true, nil
		}
		// A new server that does not use that place yet still has the time to say that it took over.
		if s.spoke.Load() && time.Since(begun) >= s.alone {
			return false, nil
		}
		if s.met.Load() || !others {
			select {
			case <-read:
				return false, nil
			default:
				if time.Since(begun) >= noteAgain {
					return false, nil
				}
			}
		}
		select {
		case <-ctx.Done():
			return false, nil
		case <-t.C:
		}
	}
}

// meet asks everybody who is there, since one of them may know more than another.
func (s *Service) meet(ctx context.Context) (bool, error) {
	if _, err := s.up(ctx); err != nil {
		return false, err
	}
	rows, err := s.o.Store.Q.MachineList(ctx)
	if err != nil {
		return false, err
	}
	me, met := s.me(), false
	var errs []error
	for _, row := range rows {
		if _, away := s.heard(row.ID); row.ID == me.id || away {
			continue
		}
		f, err := s.farOf(row)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		theirs, err := s.obeys(ctx, f)
		switch {
		case err != nil || !me.key.Proves(theirs):
		case theirs.Number > me.term.Number:
			return false, s.giveUp(theirs, "")
		default:
			met = true
		}
	}
	return met, errors.Join(errs...)
}

func (s *Service) obeys(ctx context.Context, f *far) (wire.Term, error) {
	ctx, stop := context.WithTimeout(ctx, meetAsk)
	defer stop()
	facts, err := f.phone.Facts(ctx)
	return facts.Term, err
}

// refuses are the machines that obey a main server which came after the backup, by a proof.
func (s *Service) refuses(t *taking) []string {
	me, out := s.me(), []string{}
	s.mu.Lock()
	all := make([]*far, 0, len(s.far))
	for _, f := range s.far {
		all = append(all, f)
	}
	s.mu.Unlock()
	for _, f := range all {
		f.mu.Lock()
		theirs := f.said.Facts.Term
		f.mu.Unlock()
		if slices.Contains(t.Machines, f.id) && t.later(me, theirs) {
			out = append(out, f.id)
		}
	}
	return out
}

func (t *taking) later(me self, theirs wire.Term) bool {
	return me.key.Proves(theirs) && (theirs.Machine() != me.id || t.BackupAt != 0 && theirs.Number > t.BackupAt)
}
