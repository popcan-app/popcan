package service

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/popcan-app/popcan/internal/machines/wire"
)

const (
	noteEvery = time.Minute
	// noteAsk is how long a place may take to answer, noteAgain how soon it is asked again before this server begins.
	noteAsk   = 10 * time.Second
	noteAgain = 5 * time.Second
	phoneFile = "phone.json"
)

// NotePlace is a backup place that another server of this Popcan may read too. Read answers nil without a note.
type NotePlace struct {
	// Apart says that it does not lie in this machine, so that a server that took over reaches it.
	Apart bool
	Read  func(ctx context.Context, name string) ([]byte, error)
	Write func(ctx context.Context, name string, raw []byte) error
}

func (s *Service) notePlaces() []NotePlace {
	if s.o.Notes == nil {
		return nil
	}
	return s.o.Notes()
}

// readNotes looks into every place at once, stands aside for a later main server and keeps what else the notes know. With
// leave it puts the note of this server where there is an older one or none.
func (s *Service) readNotes(ctx context.Context, leave bool) error {
	list := s.notePlaces()
	if len(list) == 0 {
		return nil
	}
	me, err := s.loaded(ctx)
	if err != nil || me.term == (wire.Term{}) {
		return err
	}
	if leave {
		if err := s.keepPhone(ctx); err != nil {
			s.o.Log.Warn("the number of the phone is kept later", "error", err)
		}
	}
	ctx, stop := context.WithTimeout(ctx, noteAsk)
	defer stop()
	var all sync.WaitGroup
	errs := make([]error, len(list))
	for i, p := range list {
		all.Go(func() { errs[i] = s.readNote(ctx, me, p, leave) })
	}
	all.Wait()
	return errors.Join(errs...)
}

func (s *Service) readNote(ctx context.Context, me self, p NotePlace, leave bool) error {
	raw, err := p.Read(ctx, me.key.NoteName())
	if err != nil {
		return err
	}
	if p.Apart {
		s.spoke.Store(true)
	}
	n, err := me.key.OpenNote(raw)
	if err == nil {
		if n.Term.Number > me.term.Number {
			panel := ""
			if len(n.Panels) > 0 {
				panel = n.Panels[0]
			}
			return s.giveUp(n.Term, panel)
		}
		if err := s.raisePhone(n.Phone); err != nil {
			return err
		}
		if n.Term.Number < me.term.Number {
			if err := s.nameLost(ctx, n.Panels); err != nil {
				return err
			}
		}
	}
	if !leave || s.newer.Load() || s.asking() || s.me().term != me.term {
		return nil
	}
	own := wire.MainNote{Term: me.term, Panels: s.foundAt(ctx), Phone: s.phoneKept()}
	if err == nil && n.Term == own.Term && n.Phone == own.Phone && slices.Equal(n.Panels, own.Panels) {
		return nil
	}
	if raw, err = me.key.SealNote(own); err != nil {
		return err
	}
	return p.Write(ctx, me.key.NoteName(), raw)
}

// nameLost keeps where the server before this one said it is, to tell it there that it is not the main one any more.
func (s *Service) nameLost(ctx context.Context, panels []string) error {
	t, asks := s.took()
	more := slices.DeleteFunc(s.notHere(ctx, origins(panels...)), func(a string) bool {
		return t == nil || slices.Contains(t.Named, a) || slices.Contains(t.Lost, a)
	})
	if t == nil || asks || len(more) == 0 {
		return nil
	}
	return s.change(func(t *taking) {
		t.Named = origins(append(more, t.Named...)...)
		t.Named = t.Named[:min(len(t.Named), wire.MaxAddresses)]
	})
}

// lookAtNotes holds nothing up: a place that is away is asked again in the next minute.
func (s *Service) lookAtNotes(ctx context.Context) {
	now := s.o.Now()
	if s.o.Notes == nil || now.Sub(s.notesRead) < noteEvery || s.asking() || s.newer.Load() || !s.noting.CompareAndSwap(false, true) {
		return
	}
	s.notesRead = now
	s.works.Go(func() {
		defer s.noting.Store(false)
		if err := s.readNotes(ctx, true); err != nil && ctx.Err() == nil {
			s.o.Log.Debug("a backup place says nothing of other main servers", "error", err)
		}
	})
}

func (s *Service) phoneFile() string { return filepath.Join(s.o.Dir, phoneFile) }

// phoneKept is the highest number of the phone outside the database, which can be put back to an older state.
func (s *Service) phoneKept() wire.PhoneNumber {
	var n wire.PhoneNumber
	if b, err := os.ReadFile(s.phoneFile()); err != nil || json.Unmarshal(b, &n) != nil {
		return wire.PhoneNumber{}
	}
	return n
}

// keepPhone writes down the number the database has, unless a higher one of the same phone is known.
func (s *Service) keepPhone(ctx context.Context) error {
	d, err := s.o.Store.Q.GetDevice(ctx, s.o.Phone)
	if err != nil {
		return ignoreNone(err)
	}
	if d.DataID == "" {
		return nil
	}
	s.phones.Lock()
	defer s.phones.Unlock()
	if was := s.phoneKept(); was.Data == d.DataID && was.Number >= d.Placement {
		return nil
	}
	return s.putPhone(wire.PhoneNumber{Data: d.DataID, Number: d.Placement})
}

// raisePhone takes a number from a note only for the phone that is known here.
func (s *Service) raisePhone(n wire.PhoneNumber) error {
	s.phones.Lock()
	defer s.phones.Unlock()
	if was := s.phoneKept(); n.Data == "" || n.Number > mostPlacement || was.Data == n.Data && was.Number >= n.Number || was.Data != "" && was.Data != n.Data {
		return nil
	}
	return s.putPhone(n)
}

func (s *Service) putPhone(n wire.PhoneNumber) error {
	b, err := json.Marshal(n)
	if err != nil {
		return err
	}
	return put(s.phoneFile(), b)
}

// PhoneHighest is the highest number that phone was ever given, as far as anything outside the database knows.
func (s *Service) PhoneHighest(data string) int64 {
	s.phones.Lock()
	defer s.phones.Unlock()
	if n := s.phoneKept(); n.Data == data {
		return n.Number
	}
	return 0
}

// notes is what a main server knows of the others before it begins.
type notes struct {
	// spoke says that a place outside this machine answered, met that a helper still obeys this server.
	spoke, met atomic.Bool
	noting     atomic.Bool
	notesRead  time.Time
	phones     sync.Mutex
}

// Doubts says that another server may have taken over and that nobody could tell: this server has other ones, none of them
// answered, no shared backup place did, and its address at home is not the one it had. At its old address the new server
// would have told it, and a helper that is only off changes no address.
func (s *Service) Doubts(ctx context.Context) (bool, error) {
	if others, err := s.fromBackup(ctx); err != nil || !others || s.asking() || s.newer.Load() || s.met.Load() || s.spoke.Load() || s.o.Home == nil {
		return false, err
	}
	text, err := s.o.Store.Q.MachineSelfAddresses(ctx)
	if err != nil {
		return false, err
	}
	var kept []string
	if err := json.Unmarshal([]byte(text), &kept); err != nil {
		return false, err
	}
	home := originOf(s.o.Home(ctx))
	return home != "" && len(kept) > 0 && !slices.Contains(origins(kept...), home), nil
}
