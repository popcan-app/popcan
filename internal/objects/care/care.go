package care

import (
	"context"
	"log/slog"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
)

type Options struct {
	Gate    objects.Gate
	Desk    objects.Desk
	Clients objects.Clients
	Now     func() time.Time
	Log     *slog.Logger
}

// Care makes backups of buckets and keeps their limits.
type Care struct{}

func New(Options) *Care { return &Care{} }

func (*Care) Run(context.Context) {}

// Save writes the files of a bucket below dir as they were at one moment, Return brings them back.
func (*Care) Save(context.Context, string, string) error   { return objects.ErrNotBuilt }
func (*Care) Return(context.Context, string, string) error { return objects.ErrNotBuilt }
