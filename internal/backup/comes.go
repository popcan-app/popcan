package backup

import (
	"context"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/backup/places"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	// unseenMost is how long a disk that comes and goes may stay away before the owner hears of it.
	unseenMost = 14 * 24 * time.Hour
	// freshFor is how old a backup may be that is not made again when such a disk is plugged in.
	freshFor    = 12 * time.Hour
	unplugAgain = 10 * time.Minute
)

// plug is a disk that is connected.
type plug struct {
	since  time.Time
	served bool
	done   bool
	rest   time.Time
}

func (p *Popcan) comes(ctx context.Context, pl places.Place) bool {
	return pl.Kind == places.KindDisk && p.o.Comes != nil && p.o.Comes(ctx, pl.Disk)
}

// idle says that a place is a disk that comes and goes and is not connected, which is nothing to tell.
func (p *Popcan) idle(ctx context.Context, id string) bool {
	pl, err := p.book.Get(id)
	return err == nil && p.comes(ctx, pl) && p.book.Gone(ctx, pl)
}

func (p *Popcan) plugged(id string) (plug, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	x := p.plugs[id]
	if x == nil {
		return plug{}, false
	}
	return *x, true
}

// seeDisks notes which disks are connected. What waits for one that came goes on at once.
func (p *Popcan) seeDisks(ctx context.Context) error {
	came := map[string]bool{}
	for _, pl := range p.book.List() {
		if pl.Kind != places.KindDisk {
			continue
		}
		gone := p.book.Gone(ctx, pl)
		p.mu.Lock()
		switch {
		case gone:
			delete(p.plugs, pl.ID)
		case p.plugs[pl.ID] == nil:
			p.plugs[pl.ID] = &plug{since: p.s.now()}
			came[pl.ID] = true
		}
		p.mu.Unlock()
	}
	if len(came) == 0 {
		return nil
	}
	all, err := p.areas(ctx)
	if err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	clear(p.rests)
	for _, a := range all {
		if came[a.Place] {
			delete(p.looked, a.ID)
			delete(p.unlocked, a.ID)
		}
	}
	return nil
}

// nowhere says that no backup of a thing can be made, because its disks are not connected.
func (p *Popcan) nowhere(ctx context.Context, thing string, plan BackupPlan) bool {
	if isApp(thing) && slices.ContainsFunc(plan.Places, p.onDisk) {
		return !slices.Contains(plan.Places, places.Here) && !slices.ContainsFunc(plan.Places, func(id string) bool { return p.onDisk(id) && !p.gone(ctx, id) })
	}
	return !slices.ContainsFunc(plan.Places, func(id string) bool { return !p.gone(ctx, id) })
}

// visiting says that a thing is backed up on disks that come and go, and on no other disk here.
func (p *Popcan) visiting(ctx context.Context, plan BackupPlan) bool {
	some := false
	for _, id := range plan.Places {
		pl, err := p.book.Get(id)
		if err != nil {
			continue
		}
		if pl.Kind == places.KindHere || pl.Kind == places.KindDisk && !p.comes(ctx, pl) {
			return false
		}
		some = some || pl.Kind == places.KindDisk
	}
	return some
}

// wants says that such a disk was plugged in after the last backup of a thing, so that one is made now.
func (p *Popcan) wants(ctx context.Context, plan BackupPlan, last time.Time) bool {
	if plan.Preset == presetOff || !p.visiting(ctx, plan) || p.s.now().Sub(last) < freshFor {
		return false
	}
	return slices.ContainsFunc(plan.Places, func(id string) bool {
		x, here := p.plugged(id)
		return here && last.Before(x.since)
	})
}

// owes says that something is still to do on a disk before it can be unplugged.
func (p *Popcan) owes(ctx context.Context, place string) (bool, error) {
	left, err := p.pieces(ctx, place)
	if err != nil || len(left) > 0 {
		return true, err
	}
	areas, err := p.areas(ctx)
	if err != nil {
		return true, err
	}
	for _, a := range areas {
		p.s.mu.Lock()
		read := len(p.s.reads[a.ID]) > 0
		p.s.mu.Unlock()
		if a.Place == place && a.Old == 0 && (a.Error != "" || read) {
			return true, nil
		}
	}
	_, planned, err := p.thingsPlanned(ctx)
	if err != nil {
		return true, err
	}
	for thing := range planned {
		plan, err := p.planOf(ctx, thing)
		if err != nil {
			return true, err
		}
		if !slices.Contains(plan.Places, place) {
			continue
		}
		last, err := p.lastWhole(ctx, thing)
		if err != nil || p.wants(ctx, plan, last) {
			return true, err
		}
	}
	return false, nil
}

// release takes a disk that comes and goes out once all is done there, and tells the owner.
func (p *Popcan) release(ctx context.Context, pl places.Place) error {
	x, here := p.plugged(pl.ID)
	if !here || x.done || p.o.Unplug == nil || p.s.now().Before(x.rest) || !p.isReady() || !p.known() || !p.comes(ctx, pl) {
		return nil
	}
	note := func(f func(*plug)) {
		p.mu.Lock()
		defer p.mu.Unlock()
		if now := p.plugs[pl.ID]; now != nil {
			f(now)
		}
	}
	if owes, err := p.owes(ctx, pl.ID); err != nil || owes {
		return err
	}
	if !x.served {
		if err := p.serveDisk(ctx, pl.ID); err != nil {
			return err
		}
		note(func(x *plug) { x.served = true })
		if owes, err := p.owes(ctx, pl.ID); err != nil || owes {
			return err
		}
	}
	mine, end, err := p.lane(ctx, pl.ID, rankPiece)
	if err != nil {
		return nil //nolint:nilerr // other work goes on there, and the next round comes by again
	}
	defer end()
	if owes, err := p.owes(mine, pl.ID); err != nil || owes {
		return err
	}
	out, err := p.o.Unplug(mine, pl.Disk)
	if err != nil {
		note(func(x *plug) { x.rest = p.s.now().Add(unplugAgain) })
		return err
	}
	note(func(x *plug) { x.done = true })
	if out {
		p.tell(ctx, Notice{Place: pl.ID, Unplug: true})
	}
	return nil
}

// serveDisk does what is due there, since such a disk is seldom connected in the time of service.
func (p *Popcan) serveDisk(ctx context.Context, place string) error {
	all, err := p.areas(ctx)
	if err != nil {
		return err
	}
	plans := map[string]BackupPlan{}
	all = slices.DeleteFunc(all, func(a db.BackupArea) bool { return a.Place != place })
	for _, a := range all {
		if plans[a.Thing], err = p.planOf(ctx, a.Thing); err != nil {
			return err
		}
	}
	_, err = p.serve(ctx, place, all, plans)
	return err
}

// unseen tells once of each disk that comes and goes and got no backup for long.
func (p *Popcan) unseen(ctx context.Context, n *lateNote) (changed bool, err error) {
	all, err := p.areas(ctx)
	if err != nil {
		return false, err
	}
	now := map[string]int64{}
	for _, pl := range p.book.List() {
		if !p.comes(ctx, pl) || !p.book.Gone(ctx, pl) {
			continue
		}
		last := int64(0)
		for _, a := range all {
			if a.Place == pl.ID && a.Old == 0 {
				last = max(last, a.LastOk)
			}
		}
		if last == 0 || p.s.now().Sub(time.UnixMilli(last)) < unseenMost {
			continue
		}
		now[pl.ID] = last
		if n.Unseen[pl.ID] != last {
			p.tell(ctx, Notice{Place: pl.ID, Unseen: true})
			changed = true
		}
	}
	changed = changed || len(now) != len(n.Unseen)
	n.Unseen = now
	return changed, nil
}

// pulled finds out whether work on a disk failed because that was unplugged: then nothing is damaged, and the program is fine.
func (p *Popcan) pulled(ctx context.Context, place string, err error) bool {
	if err == nil || ctx.Err() != nil || !p.onDisk(place) {
		return false
	}
	if p.gone(ctx, place) {
		return true
	}
	if !slices.Contains([]BackupTrouble{TroubleDamaged, TroubleGone, TroubleEngine, TroubleFailed, TroubleRefused}, TroubleOf(err)) {
		return false
	}
	// Root says a moment later that a disk is away.
	select {
	case <-ctx.Done():
		return false
	case <-time.After(p.diskWait):
	}
	return p.gone(ctx, place)
}
