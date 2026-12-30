package move

import (
	"context"
	"io"
	"log/slog"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/store"
)

type Options struct {
	Store    *store.Store
	Gate     objects.Gate
	Clients  objects.Clients
	Storages objects.Storages
	Desk     objects.Desk
	// Switched hears of a bucket that is on its new side, so that a backup of Popcan is made.
	Switched func(ctx context.Context, bucket string)
	Now      func() time.Time
	Log      *slog.Logger
}

// Mover moves buckets while their apps go on.
type Mover struct{}

var _ objects.MoveService = (*Mover)(nil)

func New(Options) *Mover { return &Mover{} }

// Run takes up what a stop of Popcan cut and works until ctx ends.
func (*Mover) Run(context.Context) {}

func (*Mover) Look(context.Context, string, string) (objects.BucketMove, error) {
	return objects.BucketMove{}, objects.ErrNotBuilt
}

func (*Mover) Start(context.Context, string, string) (objects.BucketMove, error) {
	return objects.BucketMove{}, objects.ErrNotBuilt
}

func (*Mover) Get(context.Context, string) (objects.BucketMove, error) {
	return objects.BucketMove{}, objects.ErrNotBuilt
}

func (*Mover) Pause(context.Context, string, bool) (objects.BucketMove, error) {
	return objects.BucketMove{}, objects.ErrNotBuilt
}

func (*Mover) Now(context.Context, string) (objects.BucketMove, error) {
	return objects.BucketMove{}, objects.ErrNotBuilt
}

func (*Mover) Stop(context.Context, string) (objects.BucketMove, error) {
	return objects.BucketMove{}, objects.ErrNotBuilt
}

func (*Mover) LookBack(context.Context, string) (objects.BucketMoveBack, error) {
	return objects.BucketMoveBack{}, objects.ErrNotBuilt
}
func (*Mover) Lost(context.Context, string, io.Writer) error { return objects.ErrNotBuilt }
func (*Mover) Back(context.Context, string, bool) (objects.BucketMove, error) {
	return objects.BucketMove{}, objects.ErrNotBuilt
}

func (*Mover) Clean(context.Context, string, string, bool) (objects.BucketMove, error) {
	return objects.BucketMove{}, objects.ErrNotBuilt
}
