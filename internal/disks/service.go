package disks

import (
	"context"
	"log/slog"
	"time"

	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/store"
)

type Options struct {
	Store *store.Store
	// Here is what root of this machine says, Machines all of them once there are several.
	Here     func() *wire.Disks
	Machines func(ctx context.Context) ([]Machine, error)
	// TellHere and Tell give root a wish.
	TellHere func(w wire.DiskWish) error
	Tell     func(ctx context.Context, machine string, w wire.DiskWish) error
	Holders  []Holder
	Notice   func(ctx context.Context, title, body string, push bool) error
	Now      func() time.Time
	Log      *slog.Logger
}

type Service struct{ o Options }

func New(o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	return &Service{o: o}
}

func (s *Service) List(context.Context) (DiskList, error) { return DiskList{}, ErrNotBuilt }

// Orders are the last ones, the newest first; disk is empty for all.
func (s *Service) Orders(context.Context, string) ([]DiskOrder, error) { return nil, ErrNotBuilt }

func (s *Service) Look(context.Context, string) (DiskOrder, error) { return DiskOrder{}, ErrNotBuilt }

func (s *Service) Set(context.Context, string, DiskChange) error { return ErrNotBuilt }

func (s *Service) CheckDisk(context.Context, string) (DiskOrder, error) {
	return DiskOrder{}, ErrNotBuilt
}

func (s *Service) Use(context.Context, string, DiskUseInput) (DiskOrder, error) {
	return DiskOrder{}, ErrNotBuilt
}

func (s *Service) Close(context.Context, string, bool) (DiskOrder, error) {
	return DiskOrder{}, ErrNotBuilt
}

func (s *Service) Forget(context.Context, string) (DiskOrder, error) { return DiskOrder{}, ErrNotBuilt }

func (s *Service) OpenGuest(context.Context, DiskGuestInput) (DiskOrder, error) {
	return DiskOrder{}, ErrNotBuilt
}

func (s *Service) CloseGuest(context.Context, string) (DiskOrder, error) {
	return DiskOrder{}, ErrNotBuilt
}

func (s *Service) Erase(context.Context, DiskEraseInput) (DiskOrder, error) {
	return DiskOrder{}, ErrNotBuilt
}

// Ready answers the folder of a disk of this machine, or ErrNotReady. It is asked before anything is read or written there.
func (s *Service) Ready(context.Context, string) (string, error) { return "", ErrNotBuilt }

// UsedBy is what lies on a disk. ErrUnclear means that there may be more.
func (s *Service) UsedBy(context.Context, string) ([]DiskThing, error) { return nil, ErrNotBuilt }

// SharesDrive says whether two disks of a machine are lost together. The main disk is empty. With an error the answer is yes.
func (s *Service) SharesDrive(_ context.Context, _, a, b string) (bool, error) {
	if a == b {
		return true, nil
	}
	return true, ErrNotBuilt
}

// Run tells the owner what changed and orders what is due.
func (s *Service) Run(context.Context) {}
