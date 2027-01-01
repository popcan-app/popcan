package backup

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/places"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	// diskSpare stays free on a further disk, whose apps need room to work.
	diskSpare = 10 << 30
	// hereSpare stays free on the main disk when a copy comes to it from another disk.
	hereSpare = 5 << 30
)

func (p *Popcan) onDisk(id string) bool {
	pl, err := p.book.Get(id)
	return err == nil && pl.Kind == places.KindDisk
}

// gone says that a place is a disk that is not connected.
func (p *Popcan) gone(ctx context.Context, id string) bool {
	pl, err := p.book.Get(id)
	return err == nil && p.book.Gone(ctx, pl)
}

// roomIn refuses a backup that would begin in a place on this server with little room.
func (p *Popcan) roomIn(ctx context.Context, pl places.Place) error {
	free, least := p.s.freeBytes(), int64(spare)
	switch pl.Kind {
	case places.KindHere:
	case places.KindDisk:
		free, least = p.book.Free(ctx, pl), diskSpare
	default:
		return nil
	}
	if free > 0 && free < least {
		return errNoRoom
	}
	return nil
}

func (p *Popcan) roomAt(ctx context.Context, place string) error {
	pl, err := p.book.Get(place)
	if err != nil {
		return err
	}
	return p.roomIn(ctx, pl)
}

// liesOn is the disk of this server an app or a bucket lies on, empty for the main one and for whatever is not here.
func (p *Popcan) liesOn(ctx context.Context, thing string) (string, error) {
	app, ok := strings.CutPrefix(thing, appThing)
	if !ok {
		return "", nil
	}
	if spec.IsBucket(app) {
		return p.bucketOn(ctx, app)
	}
	row, err := p.q.ServerAppGet(ctx, app)
	if errors.Is(err, sql.ErrNoRows) || err == nil && row.Machine != "" {
		return "", nil
	}
	return row.Seat, err
}

func (p *Popcan) bucketOn(ctx context.Context, name string) (string, error) {
	all, err := p.q.StorageBuckets(ctx)
	if err != nil {
		return "", err
	}
	for _, b := range all {
		if spec.BucketOf(b.Name) != name {
			continue
		}
		s, err := p.q.StoragePlaceGet(ctx, b.Storage)
		if err != nil || s.Machine != "" {
			return "", err
		}
		return s.Disk, nil
	}
	return "", nil
}

// firstPlace is where a copy of an app or a bucket is made: on another disk than its own if it can, so that the files are not written to
// their own disk first and do not fill it. All other places get it from there.
func (p *Popcan) firstPlace(ctx context.Context, thing string, plan BackupPlan) (places.Place, error) {
	own, err := p.liesOn(ctx, thing)
	if err != nil {
		return places.Place{}, err
	}
	var same *places.Place
	var full error
	disks := 0
	for _, id := range plan.Places {
		pl, err := p.book.Get(id)
		if err != nil || pl.Kind != places.KindDisk {
			continue
		}
		disks++
		if p.book.Gone(ctx, pl) {
			continue
		}
		if err := p.roomIn(ctx, pl); err != nil {
			full = err
			continue
		}
		if !p.book.OnDisk(ctx, pl, own) {
			return pl, nil
		}
		if same == nil {
			same = &pl
		}
	}
	switch {
	case disks == 0 || slices.Contains(plan.Places, places.Here):
		here, err := p.book.Get(places.Here)
		if err != nil {
			return here, err
		}
		return here, p.roomIn(ctx, here)
	case same != nil:
		return *same, nil
	case full != nil:
		return places.Place{}, full
	}
	return places.Place{}, engine.ErrPlaceGone
}

// firstArea is the area a copy of an app is made in, with the turn of its place.
func (p *Popcan) firstArea(ctx context.Context, thing string, plan BackupPlan) (context.Context, db.BackupArea, func(), error) {
	pl, err := p.firstPlace(ctx, thing, plan)
	if err != nil {
		return ctx, db.BackupArea{}, nil, err
	}
	in, leave, err := p.claim(ctx, pl.ID)
	if err != nil {
		return ctx, db.BackupArea{}, nil, err
	}
	row, err := p.areaIn(in, thing, pl.ID)
	if err != nil {
		leave()
		return ctx, db.BackupArea{}, nil, err
	}
	return in, row, leave, nil
}

// fitsHere says that the main disk has room for a copy that was made on another one.
func (p *Popcan) fitsHere(ctx context.Context, thing string, x engine.Snapshot) bool {
	free, need := p.s.freeBytes(), x.Size
	if row, ok, err := p.areaOf(ctx, thing, places.Here); err == nil && ok && row.Bytes > 0 {
		need = x.Added
	}
	return free <= 0 || need+need/10+hereSpare <= free
}
