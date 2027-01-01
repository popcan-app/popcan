package desk

import (
	"context"
	"errors"
	"maps"
	"slices"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/own"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

// Kept is a bucket as its backup needs it. At is only set for one on a server of the owner.
type Kept struct {
	Name    string
	App     string
	Storage string
	Own     bool
	Backup  bool
	Moving  bool
	Closed  string
	Bytes   int64
	Machine string
	Disk    string
	At      run.BucketAt
}

// Kept are all buckets, the app of one empty once it is gone.
func (d *Desk) Kept(ctx context.Context) ([]Kept, error) {
	if err := d.owners(ctx); err != nil {
		return nil, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	out := []Kept{}
	for _, name := range slices.Sorted(maps.Keys(d.buckets)) {
		b := d.buckets[name]
		is, p := d.whole(b), d.places[b.Storage]
		k := Kept{Name: name, App: b.App, Storage: b.Storage, Backup: b.Backup == 1, Moving: b.moving, Closed: is.Closed, Bytes: b.Bytes + b.wrote}
		if b.AppGoneAt != 0 {
			k.App = ""
		}
		if p != nil && p.Kind == string(objects.Own) {
			k.Own, k.Machine, k.Disk = true, p.Machine, p.Disk
			k.At = run.BucketAt{Name: spec.BucketOf(name), App: own.App(p.ID), Placement: p.Placement, Folder: own.Folder(b.Bucket)}
		}
		out = append(out, k)
	}
	return out, nil
}

// Up starts a storage of the owner if it does not run and looks at its buckets, so that a restore has a place to go.
func (d *Desk) Up(ctx context.Context, storage string) error {
	if err := d.ready(ctx); err != nil {
		return err
	}
	if _, ok := d.Storage(storage); !ok {
		return objects.ErrNotFound
	}
	d.care(ctx, storage)
	d.mu.Lock()
	defer d.mu.Unlock()
	p := d.places[storage]
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if p == nil || !p.ready() || p.leaving || p.state != objects.Works && p.state != objects.NoWrites {
		return objects.ErrAway
	}
	return nil
}

// CloseGone closes a bucket again whose files are gone, after bringing them back was undone.
func (d *Desk) CloseGone(ctx context.Context, name string) error {
	done, err := d.turns.take(ctx, "bucket "+name)
	if err != nil {
		return err
	}
	defer done()
	b, err := d.look(name)
	if err != nil || b.Closed == objects.ClosedGone {
		return err
	}
	_, err = d.o.Store.Q.StorageBucketClosed(ctx, db.StorageBucketClosedParams{Closed: objects.ClosedGone, Name: name})
	return d.changed(ctx, name, err)
}

// Reopen opens a bucket whose files are back, and counts them.
func (d *Desk) Reopen(ctx context.Context, name string) error {
	done, err := d.turns.take(ctx, "bucket "+name)
	if err != nil {
		return err
	}
	defer done()
	b, err := d.look(name)
	if err != nil {
		return err
	}
	if err := d.flushDisk(ctx, b.At.Storage); err != nil {
		return err
	}
	if b.Closed == objects.ClosedGone || b.Closed == objects.ClosedUnseen {
		_, err := d.o.Store.Q.StorageBucketClosed(ctx, db.StorageBucketClosedParams{Closed: "", Name: name})
		if err := d.changed(ctx, name, err); err != nil {
			return err
		}
	}
	r, err := d.o.Store.Q.StorageBucketGet(ctx, name)
	if err == nil {
		err = d.count(ctx, r)
	}
	if err != nil && !errors.Is(err, context.Canceled) {
		d.o.Log.Warn("a bucket that came back was not measured", "err", err)
	}
	return nil
}

// Told are the notices about storages the owner has heard and that still hold.
func (d *Desk) Told(ctx context.Context) ([]string, error) { return d.o.Store.Q.StorageTold(ctx) }

func (d *Desk) SetTold(ctx context.Context, notice string, holds bool) error {
	if holds {
		return d.o.Store.Q.StorageTell(ctx, notice)
	}
	return d.o.Store.Q.StorageUntell(ctx, notice)
}
