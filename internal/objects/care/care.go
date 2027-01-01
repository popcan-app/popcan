// Package care keeps the files of buckets with the backups, brings them back with their app, and looks after what nobody
// else does: uploads that were never finished and what the owner has to hear about.
package care

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/desk"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
)

const (
	every = time.Minute
	// copyAgain is the rest after a copy that was not made.
	copyAgain = 6 * time.Hour
	holdWait  = time.Minute
	// cutWait is how long a copy that was ended may take to stop.
	cutWait = time.Minute
	// goneFor is how long no copy begins of a bucket that is being deleted.
	goneFor  = time.Hour
	readWait = 10 * time.Minute
	readLook = 2 * time.Second

	sweepFirst = time.Hour
	sweepEvery = 24 * time.Hour
	// uploadsStay is how long an upload that nobody finished keeps its parts.
	uploadsStay = 7 * 24 * time.Hour
	// clocksApart is how far a storage and this server may differ before nothing is deleted by its age.
	clocksApart = time.Hour
	clockJump   = 24 * time.Hour

	awayFor  = 10 * time.Minute
	oldFiles = 30 * 24 * time.Hour
)

// Desk is what care needs of the storages.
type Desk interface {
	Kept(ctx context.Context) ([]desk.Kept, error)
	// Up starts the storage and looks at its buckets.
	Up(ctx context.Context, storage string) error
	Reopen(ctx context.Context, bucket string) error
	CloseGone(ctx context.Context, bucket string) error
	Page(ctx context.Context) (objects.StoragesPage, error)
	// Told are the notices that hold, also those from before a restart.
	Told(ctx context.Context) ([]string, error)
	SetTold(ctx context.Context, notice string, holds bool) error
}

type Options struct {
	Gate     objects.Gate
	Desk     Desk
	Clients  objects.Clients
	Runtimes serverapps.Runtimes
	// Copier is asked for when it is needed, since the backups may be wired later.
	Copier func() serverapps.Copier
	// Read says that all copies of a name are known by now. Without it they always are.
	Read func(ctx context.Context, name string) (bool, error)
	// Moved is when a move last changed where files lie, zero when none did. Popcan makes a backup of the server unless
	// there is one from after that.
	Moved  func(ctx context.Context) (time.Time, error)
	Popcan func(ctx context.Context, after time.Time) error
	// OnDisk says that these places are lost together with a disk of the server, empty for the one it starts from.
	OnDisk func(places []string, disk string) bool
	Tell   func(ctx context.Context, n Notice)
	Now    func() time.Time
	Log    *slog.Logger
}

// Care makes backups of buckets and looks after them.
type Care struct {
	o Options

	// one has the place of the only copy of a bucket that runs.
	one     chan struct{}
	copying copying

	began  time.Time
	seen   time.Time
	jumped time.Time
	swept  time.Time
	tried  map[string]try
	told   map[string]bool
	knows  bool
}

// try is the last copy that failed, and for which copy of the app it was.
type try struct {
	at  time.Time
	app string
}

func New(o Options) *Care {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	return &Care{o: o, one: make(chan struct{}, 1), tried: map[string]try{}, told: map[string]bool{}, copying: copying{gone: map[string]time.Time{}}}
}

// Run works until ctx ends. It is called again when server apps are turned on again.
func (c *Care) Run(ctx context.Context) {
	c.began, c.seen, c.jumped, c.swept = c.o.Now(), c.o.Now(), time.Time{}, time.Time{}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			c.round(ctx)
		}
	}
}

func (c *Care) round(ctx context.Context) {
	for _, x := range []struct {
		what string
		do   func(context.Context) error
	}{
		{"backing up Popcan after a move", c.afterMoves}, {"backing up buckets", c.copies}, {"sweeping unfinished uploads", c.sweep}, {"looking for what the owner has to hear", c.look},
	} {
		if err := x.do(ctx); err != nil && ctx.Err() == nil {
			c.o.Log.Warn("care of the storages did not work", "at", x.what, "err", err)
		}
	}
}

// afterMoves keeps the backup of Popcan from pointing at a side that was left.
func (c *Care) afterMoves(ctx context.Context) error {
	if c.o.Moved == nil || c.o.Popcan == nil {
		return nil
	}
	at, err := c.o.Moved(ctx)
	if err != nil || at.IsZero() || c.rests("", at.String()) {
		return err
	}
	// The time is one of whole seconds.
	err = c.o.Popcan(ctx, at.Add(time.Second))
	if errors.Is(err, serverapps.ErrBusy) {
		return nil
	}
	c.noted("", at.String(), err)
	return err
}

func (c *Care) rests(name, app string) bool {
	x, ok := c.tried[name]
	return ok && x.app == app && c.o.Now().Sub(x.at).Abs() < copyAgain
}

func (c *Care) noted(name, app string, err error) {
	if err == nil {
		delete(c.tried, name)
		return
	}
	c.tried[name] = try{c.o.Now(), app}
}

// alone waits until no copy of a bucket runs or waits for its turn.
func (c *Care) alone(ctx context.Context) (done func(), err error) {
	select {
	case c.one <- struct{}{}:
		return func() { <-c.one }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (c *Care) copier() (serverapps.Copier, error) {
	if c.o.Copier != nil {
		if x := c.o.Copier(); x != nil {
			return x, nil
		}
	}
	return nil, objects.ErrNotBuilt
}

func (c *Care) runtime(ctx context.Context, k desk.Kept) (run.Runtime, error) {
	if !k.Own {
		return nil, objects.ErrUnsupported
	}
	rt, err := c.o.Runtimes.Apps(ctx, k.Machine)
	if err != nil {
		return nil, err
	}
	return run.OneBucket(rt, k.At)
}

func (c *Care) kept(ctx context.Context, bucket string) (desk.Kept, error) {
	all, err := c.o.Desk.Kept(ctx)
	if err != nil {
		return desk.Kept{}, err
	}
	for _, k := range all {
		if k.Name == bucket {
			return k, nil
		}
	}
	return desk.Kept{}, objects.ErrNotFound
}

// ofApp are the buckets of an app on servers of the owner.
func (c *Care) ofApp(ctx context.Context, app string) ([]desk.Kept, error) {
	all, err := c.o.Desk.Kept(ctx)
	out := []desk.Kept{}
	for _, k := range all {
		if k.App == app && k.Own {
			out = append(out, k)
		}
	}
	return out, err
}
