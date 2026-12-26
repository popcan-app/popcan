package backup

import (
	"context"
	"errors"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/places"
)

type leftArea struct {
	name string
	hint string
	at   int64
}

// AcceptPlace takes every area over that the present key opens. The one with the newest backup is written to from now
// on, the others are only read.
func (p *Popcan) AcceptPlace(ctx context.Context, id string) (BackupPlaceTest, error) {
	ctx, end, err := p.turnOf(ctx, id, rankFirm)
	if err != nil {
		return BackupPlaceTest{}, err
	}
	defer p.again()
	defer end()
	keys, err := p.keys.read()
	if err != nil {
		return BackupPlaceTest{}, err
	}
	var got tried
	var all, phones []leftArea
	apps := map[string][]leftArea{}
	pl, err := p.book.Accept(ctx, id, func(ctx context.Context, pl places.Place) error {
		if all, err = p.takeAll(ctx, pl, ThingPopcan, keys.secret()); err == nil {
			phones, err = p.takeAll(ctx, pl, ThingPhone, keys.secret())
		}
		if err == nil {
			apps, err = p.takeApps(ctx, pl, keys.secret())
		}
		if err != nil {
			return &places.Trouble{Step: places.StepOpen, Err: err}
		}
		if got.name = p.freeName(nil, ThingPopcan, pl.ID, len(all) == 0); len(all) > 0 {
			got.name = all[0].name
		}
		var err error
		got.Tried, err = p.book.Try(ctx, p.eng, pl, places.Trial{Thing: got.name, Key: keys.secret()})
		p.engine(err)
		return err
	})
	if err != nil {
		return answerOf(err)
	}
	for i, a := range all {
		if i == 0 {
			continue
		}
		row, err := p.enter(ctx, ThingPopcan, pl, a.name, a.hint, got.KeepsAll)
		if err != nil {
			return BackupPlaceTest{}, err
		}
		row.Old = areaOld
		if err := p.put(ctx, &row); err != nil {
			return BackupPlaceTest{}, err
		}
	}
	for i, a := range phones {
		row, err := p.enter(ctx, ThingPhone, pl, a.name, a.hint, got.KeepsAll)
		if err == nil && i > 0 {
			row.Old = areaOld
			err = p.put(ctx, &row)
		}
		if err != nil {
			return BackupPlaceTest{}, err
		}
	}
	if len(phones) > 0 {
		if err := p.usePlace(ctx, ThingPhone, pl.ID); err != nil {
			return BackupPlaceTest{}, err
		}
	}
	if err := p.enterApps(ctx, pl, apps, got.KeepsAll); err != nil {
		return BackupPlaceTest{}, err
	}
	return p.took(ctx, pl, got, true)
}

func (p *Popcan) takeAll(ctx context.Context, pl places.Place, thing string, key engine.Secret) ([]leftArea, error) {
	names, err := p.book.Things(ctx, pl)
	if err != nil {
		return nil, err
	}
	var out []leftArea
	for _, name := range names {
		if thingOf(name) != thing {
			continue
		}
		a, err := p.book.Area(ctx, pl, name, key, "")
		if err != nil {
			return nil, err
		}
		snaps, err := p.eng.List(ctx, a)
		if errors.Is(err, engine.ErrKey) || errors.Is(err, engine.ErrNoArea) || err == nil && len(snaps) == 0 {
			continue
		}
		if err != nil && (!errors.Is(err, engine.ErrDamaged) || len(snaps) == 0) {
			return nil, err
		}
		if err := p.book.Take(ctx, p.eng, a); err != nil {
			return nil, err
		}
		keys, err := p.eng.Keys(ctx, a)
		if err != nil {
			return nil, err
		}
		x := leftArea{name, current(keys), snaps[len(snaps)-1].At.Unix()}
		if len(out) > 0 && x.at > out[0].at {
			out = append([]leftArea{x}, out...)
		} else {
			out = append(out, x)
		}
	}
	return out, nil
}

func isPopcan(name string) bool { return thingOf(name) == ThingPopcan }

// DismissPlaces forgets the places of the other server with their secrets.
func (p *Popcan) DismissPlaces(context.Context) error { return p.book.Dismiss() }
