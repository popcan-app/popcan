package backup

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

// After makes a backup of Popcan unless one was begun later than at. It is ErrBusy while other work goes on, and does
// nothing while the owner has these backups off.
func (p *Popcan) After(ctx context.Context, at time.Time) error {
	plan, err := p.Plan(ctx)
	if err != nil || plan.Preset == presetOff {
		return err
	}
	rows, err := p.q.BackupItemsDone(ctx, db.BackupItemsDoneParams{Thing: ThingPopcan, Limit: 1})
	if err != nil || len(rows) > 0 && time.UnixMilli(rows[0].CreatedAt).After(at) {
		return err
	}
	it, err := p.createNow(ctx, triggerSchedule)
	if err == nil && it.Status != itemDone {
		err = ErrNotDone
	}
	return err
}

// OnThisDisk says that a copy lies nowhere but on the disk of this server.
func (p *Popcan) OnThisDisk(placeIDs []string) bool { return p.OnDisk(placeIDs, "") }

// OnDisk says that a copy lies nowhere but where this disk of the server lies, empty for the one it starts from.
func (p *Popcan) OnDisk(placeIDs []string, disk string) bool {
	return !slices.ContainsFunc(placeIDs, func(id string) bool {
		pl, err := p.book.Get(id)
		return err == nil && !p.book.OnDisk(p.s.life, pl, disk)
	})
}

func isBucket(thing string) bool { return spec.IsBucket(strings.TrimPrefix(thing, appThing)) }
