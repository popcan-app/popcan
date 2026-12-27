package backup

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/backup/places"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/store/db"
)

// First is what the first backup waits for.
type First string

const (
	FirstNow   First = "now"
	FirstPhone First = "phone"
	FirstKey   First = "key"

	restBegin = "first backup"
	// settleWait is how long the first backup waits for a phone that does not come up.
	settleWait = 30 * time.Minute
	// appSettles leaves a new app alone while its owner signs in for the first time.
	appSettles = 10 * time.Minute
	// noneAfter is how long a thing may be without a backup before the doctor speaks.
	noneAfter = 24 * time.Hour
)

// opens says that a backup is of use when this server is lost: the owner has the key, or gave it another place.
func (p *Popcan) opens(plan BackupPlan) bool {
	k, err := p.keys.read()
	return err == nil && (k.Saved || slices.ContainsFunc(plan.Places, func(id string) bool { return id != places.Here }))
}

// bare says that there is no backup of a thing, and that this is known: what lies on this server was read.
func (p *Popcan) bare(ctx context.Context, thing string) (none, known bool) {
	n, err := p.q.BackupItemsCount(ctx, thing)
	if err != nil {
		return false, false
	}
	all, err := p.areas(ctx)
	known = err == nil && p.known() && !slices.ContainsFunc(all, func(a db.BackupArea) bool {
		return a.Thing == thing && a.Place == places.Here && !p.marked(p.looked, a.ID)
	})
	return n.N == 0, known
}

func (p *Popcan) settled(ctx context.Context) bool {
	return p.o.Settled == nil || p.o.Settled(ctx) || p.s.now().Sub(p.began) >= settleWait
}

// first answers nothing when there is a backup of Popcan or none is planned.
func (p *Popcan) first(ctx context.Context) First {
	plan, err := p.Plan(ctx)
	if err != nil {
		return ""
	}
	return p.firstOf(ctx, ThingPopcan, plan)
}

func (p *Popcan) firstOf(ctx context.Context, thing string, plan BackupPlan) First {
	if none, _ := p.bare(ctx, thing); !none || plan.Preset == presetOff {
		return ""
	}
	switch {
	case !p.opens(plan):
		return FirstKey
	case !p.settled(ctx):
		return FirstPhone
	}
	return FirstNow
}

// begin makes the first backup of Popcan. It answers false when it is not the time for it.
func (p *Popcan) begin(ctx context.Context) (bool, error) {
	if p.first(ctx) != FirstNow || p.resting(restBegin) {
		return false, nil
	}
	if _, known := p.bare(ctx, ThingPopcan); !known {
		return false, nil
	}
	it, err := p.createNow(ctx, triggerSchedule)
	if err == nil && it.Status != itemDone {
		err = ErrNotDone
	}
	if errors.Is(err, ErrBusy) {
		return false, nil
	}
	p.rested(restBegin, err)
	return true, err
}

// PhoneFirst says that the first backup of the phone should be made as soon as the phone can be stopped.
func (p *Popcan) PhoneFirst(ctx context.Context) bool {
	if p.resting(restAnew) || p.half() || p.arriving() != "" {
		return false
	}
	plan, err := p.PhonePlan(ctx)
	if err != nil || plan.Preset == presetOff || !p.opens(plan) {
		return false
	}
	none, known := p.bare(ctx, ThingPhone)
	return none && known
}

// Missing are the things without any backup although they are here and planned for a day: popcan, phone and the apps with
// the time they came.
func (p *Popcan) Missing(ctx context.Context, apps map[string]time.Time) []string {
	return p.missing(ctx, apps, p.phone() != nil, func(thing string) bool {
		none, known := p.bare(ctx, thing)
		return none && known
	})
}

// MissingAt is Missing beside the server that works, by its database and its key.
func MissingAt(ctx context.Context, q *db.Queries, dataDir string, now func() time.Time, apps map[string]time.Time, wish func(context.Context, string) AppWish) []string {
	p := &Popcan{s: &Service{now: now}, q: q, book: &places.Book{}, keys: &keyring{dir: KeysDir(dataDir)}, wish: wish}
	return p.missing(ctx, apps, true, func(thing string) bool {
		n, err := q.BackupItemsCount(ctx, thing)
		return err == nil && n.N == 0
	})
}

// SharedAt is Shared beside the server that works.
func SharedAt(ctx context.Context, q *db.Queries) ([]string, error) {
	return (&Popcan{q: q}).Shared(ctx)
}

func (p *Popcan) missing(ctx context.Context, apps map[string]time.Time, phone bool, bare func(thing string) bool) []string {
	k, err := p.keys.read()
	if err != nil {
		return nil
	}
	since := map[string]time.Time{ThingPopcan: {}}
	if r, err := p.q.GetDevice(ctx, fleet.PhoneID); err == nil && r.PeerUid.Valid && phone {
		since[ThingPhone] = time.Unix(r.CreatedAt, 0)
	}
	for app, at := range apps {
		since[appThing+app] = at
	}
	out := []string{}
	for thing, at := range since {
		if key := time.Unix(k.Created, 0); at.Before(key) {
			at = key
		}
		if p.s.now().Sub(at) < noneAfter {
			continue
		}
		plan, err := p.planOf(ctx, thing)
		if err == nil && plan.Preset != presetOff && bare(thing) {
			out = append(out, thing)
		}
	}
	slices.Sort(out)
	return out
}
