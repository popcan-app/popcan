package disks

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/store"
)

const (
	lookEvery  = 5 * time.Second
	checkEvery = 30 * 24 * time.Hour
	checkAgain = 3 * 24 * time.Hour
)

type Options struct {
	Store *store.Store
	// Here is what root of this machine says, Machines all of them once there are several.
	Here     func() *wire.Disks
	Machines func(ctx context.Context) ([]Machine, error)
	// Room is the main disk of this machine.
	Room func() (free, size int64)
	// Left is what the file system of a further disk of this machine has free now, below 0 when that is not known.
	Left func(folder string) int64
	// TellHere and Tell give root a wish.
	TellHere func(w wire.DiskWish) error
	Tell     func(ctx context.Context, machine string, w wire.DiskWish) error
	Holders  []Holder
	Notice   func(ctx context.Context, title, body string, push bool) error
	// Quiet says that the owner lets heavy work begin now.
	Quiet func(ctx context.Context) bool
	// Audit writes an order into the log of everything.
	Audit func(ctx context.Context, actor, action, target string)
	// Dir and ReadFile are Dir and os.ReadFile, unless a test has its own.
	Dir      string
	ReadFile func(path string) ([]byte, error)
	Now      func() time.Time
	Log      *slog.Logger
}

type Service struct {
	o Options
	// mu is held while the rows follow root's words, and while an order is written down.
	mu   sync.Mutex
	lies lies
}

func New(o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.Here == nil {
		o.Here = func() *wire.Disks { return nil }
	}
	if o.Dir == "" {
		o.Dir = Dir
	}
	if o.ReadFile == nil {
		o.ReadFile = os.ReadFile
	}
	return &Service{o: o, lies: lies{by: map[string]lie{}}}
}

func (s *Service) state(ctx context.Context) (*state, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sync(ctx)
}

// ask asks every holder anew. With an error there may be more than it answers.
func (s *Service) ask(ctx context.Context, machine string) ([]Lying, error) {
	out, errs := []Lying{}, []error{}
	for _, h := range s.o.Holders {
		all, err := h.Lying(ctx, machine)
		out = append(out, all...)
		if err != nil {
			errs = append(errs, err)
		}
	}
	return out, errors.Join(errs...)
}

// UsedBy is what lies on a disk. ErrUnclear means that there may be more.
func (s *Service) UsedBy(ctx context.Context, id string) ([]DiskThing, error) {
	st, err := s.state(ctx)
	if err != nil {
		return nil, errors.Join(ErrUnclear, err)
	}
	d := st.disk(id)
	if d == nil {
		return nil, ErrNotFound
	}
	return s.usedBy(ctx, d)
}

func (s *Service) usedBy(ctx context.Context, d *disk) ([]DiskThing, error) {
	all, err := s.ask(ctx, d.Machine)
	if err != nil {
		err = errors.Join(ErrUnclear, err)
	}
	return on(all, d.ID), err
}

// Run tells the owner what changed and orders what is due.
func (s *Service) Run(ctx context.Context) {
	t := time.NewTicker(lookEvery)
	defer t.Stop()
	said := ""
	for {
		text := ""
		if err := s.round(ctx); err != nil && ctx.Err() == nil {
			if text = err.Error(); text != said {
				s.o.Log.Warn("the disks were not looked after", "err", err)
			}
		}
		said = text
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Service) round(ctx context.Context) error {
	s.mu.Lock()
	st, err := s.sync(ctx)
	if err == nil {
		err = s.tell(ctx, st)
	}
	s.mu.Unlock()
	if err != nil {
		return err
	}
	return s.due(ctx, st)
}

// due orders that a disk is read through once a month, one on each machine at a time.
func (s *Service) due(ctx context.Context, st *state) error {
	if s.o.Quiet == nil || !s.o.Quiet(ctx) {
		return nil
	}
	now, busy := s.o.Now(), map[string]bool{}
	var errs []error
	for i := range st.disks {
		d := &st.disks[i]
		m, there := st.machine(d.Machine)
		if !there || m.Away || m.Disks == nil || d.State != string(wire.DiskHere) || len(m.Disks.Works) > 0 || busy[d.Machine] {
			continue
		}
		e := entryOf(m.Disks, d.ID)
		if e == nil || now.Sub(time.Unix(max(e.Checked, d.AddedAt), 0)) < checkEvery {
			continue
		}
		last, err := s.o.Store.Q.DiskOrdersOf(ctx, dbOrdersOf(d.ID))
		if err != nil {
			return err
		}
		if checkedLately(last, now) {
			continue
		}
		busy[d.Machine] = true
		if _, err := s.check(ctx, d.ID, actorPopcan); err != nil && !errors.Is(err, ErrDoing) && !errors.Is(err, ErrWorking) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
