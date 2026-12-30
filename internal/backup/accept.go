package backup

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/places"
)

// takesAtOnce is how many areas of a place are read side by side. An SSH server refuses the eleventh connection that signs in.
const takesAtOnce = 4

type leftArea struct {
	name  string
	hint  string
	area  engine.Area
	snaps []engine.Snapshot
}

func (x leftArea) at() time.Time { return x.snaps[len(x.snaps)-1].At }

// AcceptPlace takes every area over that the present key opens. The one with the newest backup is written to from now
// on, the others are only read.
func (p *Popcan) AcceptPlace(ctx context.Context, id string, off places.Off) (BackupPlaceTest, error) {
	ctx, end, err := p.turnOf(ctx, id, rankFirm)
	if err != nil {
		return BackupPlaceTest{}, err
	}
	defer p.again()
	defer end()
	p.accepts(id, BackupPlaceTest{}, true)
	got, err := p.acceptPlace(ctx, id, off)
	if err != nil {
		got.Error = TroubleOf(err)
	}
	p.accepts(id, got, false)
	return got, err
}

// accepts notes how a suggested place stands, for whoever looks at it later.
func (p *Popcan) accepts(id string, got BackupPlaceTest, looks bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.accepting == nil {
		p.accepting = map[string]accepting{}
	}
	p.accepting[id] = accepting{looks, got.Error}
}

type accepting struct {
	looks bool
	why   BackupTrouble
}

func (p *Popcan) acceptPlace(ctx context.Context, id string, off places.Off) (BackupPlaceTest, error) {
	keys, err := p.keys.read()
	if err != nil {
		return BackupPlaceTest{}, err
	}
	var got tried
	var left map[string][]leftArea
	pl, err := p.book.Accept(ctx, id, func(ctx context.Context, pl places.Place) error {
		var err error
		if left, err = p.takeAll(ctx, pl, keys.secret(), off); err != nil {
			return &places.Trouble{Step: places.StepOpen, Err: err}
		}
		if all := left[ThingPopcan]; len(all) > 0 {
			got.name = all[0].name
		} else {
			got.name = p.freeName(nil, ThingPopcan, pl.ID, true)
		}
		got.Tried, err = p.book.Try(ctx, p.eng, pl, places.Trial{Thing: got.name, Key: keys.secret()})
		p.engine(err)
		return err
	})
	if err != nil {
		return answerOf(err)
	}
	if err := p.enterAll(ctx, pl, left, got.KeepsAll); err != nil {
		return BackupPlaceTest{}, err
	}
	return p.took(ctx, pl, got, true)
}

// takeAll takes the areas of a place, some at once, and answers those of each thing with the newest backup first.
func (p *Popcan) takeAll(ctx context.Context, pl places.Place, key engine.Secret, off places.Off) (map[string][]leftArea, error) {
	names, err := p.book.Things(ctx, pl)
	if err != nil {
		return nil, err
	}
	names = slices.DeleteFunc(names, func(n string) bool { return thingOf(n) == "" })
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	took := make([]*leftArea, len(names))
	turn := make(chan struct{}, takesAtOnce)
	var all sync.WaitGroup
	for i, name := range names {
		turn <- struct{}{}
		all.Go(func() {
			defer func() { <-turn }()
			x, err := p.takeOne(ctx, pl, name, key, off)
			if err != nil {
				stop(err)
			}
			took[i] = x
		})
	}
	all.Wait()
	if err := context.Cause(ctx); err != nil {
		return nil, err
	}
	out := map[string][]leftArea{}
	for _, x := range took {
		if x != nil {
			thing, err := putAwayIn(ctx, p.q, thingOf(x.name), x.snaps)
			if err != nil {
				return nil, err
			}
			out[thing] = append(out[thing], *x)
		}
	}
	for _, l := range out {
		slices.SortStableFunc(l, func(a, b leftArea) int { return b.at().Compare(a.at()) })
	}
	return out, nil
}

// takeOne is nil for an area with nothing in it that the key opens.
func (p *Popcan) takeOne(ctx context.Context, pl places.Place, name string, key engine.Secret, off places.Off) (*leftArea, error) {
	a, err := p.book.Area(ctx, pl, name, key, "")
	if err != nil {
		return nil, err
	}
	snaps, err := p.eng.List(ctx, a)
	if errors.Is(err, engine.ErrKey) || errors.Is(err, engine.ErrNoArea) || err == nil && len(snaps) == 0 {
		return nil, nil //nolint:nilnil // see above
	}
	if err != nil && (!errors.Is(err, engine.ErrDamaged) || len(snaps) == 0) {
		return nil, err
	}
	hint, err := p.book.Take(ctx, p.eng, pl, a, off)
	if err != nil {
		return nil, err
	}
	return &leftArea{name, hint, a, snaps}, nil
}

// enterAll knows the areas of a place that was accepted, and at once what lies in those of the phone and of the apps. An
// app without a copy here is brought back from there.
func (p *Popcan) enterAll(ctx context.Context, pl places.Place, left map[string][]leftArea, keepsAll bool) error {
	var missing []string
	for thing, areas := range left {
		if isApp(thing) {
			if _, err := p.earlier(ctx, thing); errors.Is(err, ErrNotFound) {
				missing = append(missing, thing)
			} else if err != nil {
				return err
			}
		}
		for i, a := range areas {
			// The test of the place enters this one.
			if thing == ThingPopcan && i == 0 {
				continue
			}
			row, err := p.enter(ctx, thing, pl, a.name, a.hint, keepsAll)
			if err == nil && i > 0 {
				row.Old = areaOld
				err = p.put(ctx, &row)
			}
			if err == nil && thing != ThingPopcan {
				err = p.know(ctx, &row, a.area, a.snaps)
			}
			if err != nil {
				return err
			}
		}
		if thing == ThingPhone {
			if err := p.usePlace(ctx, ThingPhone, pl.ID); err != nil {
				return err
			}
		}
	}
	if err := p.awaitApps(missing...); err != nil {
		return err
	}
	p.tellComing(ctx)
	return nil
}

func (p *Popcan) tellComing(ctx context.Context) {
	if p.o.Coming != nil {
		p.o.Coming(ctx)
	}
}

func isPopcan(name string) bool { return thingOf(name) == ThingPopcan }

// DismissPlaces forgets the places of the other server with their secrets.
func (p *Popcan) DismissPlaces(context.Context) error { return p.book.Dismiss() }
