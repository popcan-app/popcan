package backup

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/places"
	"github.com/popcan-app/popcan/internal/store/db"
)

// rekey brings an area to the present key and takes every other one from it. It can be cut anywhere: what the area
// opens with is looked up again.
func (p *Popcan) rekey(ctx context.Context, row *db.BackupArea) error {
	p.doing(ctx, BackupWork{Kind: "key", Place: row.Place})
	keys, err := p.keys.read()
	if err != nil {
		return err
	}
	if opensWith(row) != keys.id() {
		if err := p.with(ctx, row, true, func(a engine.Area) error {
			if row.Hint == "" || opensWith(row) == keys.id() {
				return nil
			}
			b := a
			b.Key, b.Hint = keys.secret(), ""
			all, err := p.eng.Keys(ctx, b)
			id := current(all)
			if errors.Is(err, engine.ErrKey) {
				id, err = p.eng.AddKey(ctx, a, keys.secret(), keyName)
			}
			if err != nil {
				return err
			}
			p.step("key added")
			row.OpensWith, row.Hint = keys.id()+"+"+opensWith(row), id
			return p.put(ctx, row)
		}); err != nil {
			return err
		}
	}
	p.step("key noted")
	ctx, free, err := p.sole(ctx, row.ID, true)
	if err != nil {
		return err
	}
	defer free()
	if err := p.with(ctx, row, true, func(a engine.Area) error {
		all, err := p.eng.Keys(ctx, a)
		if err != nil {
			return err
		}
		for _, k := range all {
			if k.Current || strings.HasPrefix(k.Name, writerKeys) {
				continue
			}
			if err := p.eng.RemoveKey(ctx, a, k.ID); err != nil {
				return err
			}
			p.step("key removed")
		}
		return nil
	}); err != nil {
		return err
	}
	if err := p.guard(ctx, row); err != nil {
		return err
	}
	p.step("key guarded")
	row.OpensWith = keys.id()
	if err := p.put(ctx, row); err != nil {
		return err
	}
	return p.settle(ctx)
}

// settle forgets the earlier keys no area opens with.
func (p *Popcan) settle(ctx context.Context) error {
	if !p.known() {
		return nil
	}
	all, err := p.areas(ctx)
	if err != nil {
		return err
	}
	need := map[string]bool{}
	for _, a := range all {
		for id := range strings.SplitSeq(a.OpensWith, "+") {
			need[id] = true
		}
	}
	return p.keys.update(func(k *keyState) {
		k.Old = slices.DeleteFunc(k.Old, func(t string) bool { return !need[keyID(t)] })
	})
}

// startOver goes on with new areas under a new key until a backup lies in them; only then are the earlier ones given up.
func (p *Popcan) startOver(ctx context.Context) error {
	if !p.known() {
		if err := p.find(ctx); err != nil {
			return err
		}
	}
	keys, err := p.keys.read()
	if err != nil {
		return err
	}
	all, err := p.areas(ctx)
	if err != nil {
		return err
	}
	good := false
	for _, a := range all {
		if a.Old == areaOld || a.Old == 0 && opensWith(&a) != keys.id() {
			a.Old = areaParted
			if err := p.put(ctx, &a); err != nil {
				return err
			}
		}
	}
	p.step("set aside")
	counts, err := p.q.BackupAreas(ctx, ThingPopcan)
	if err != nil {
		return err
	}
	for _, a := range counts {
		good = good || a.Old == 0 && a.Good > 0
	}
	if !good {
		id, err := p.record(ctx, ThingPopcan, triggerManual, "")
		if err != nil {
			return err
		}
		if err := p.make(ctx, id, triggerManual, false); err != nil {
			return err
		}
	}
	p.step("begun anew")
	if err := p.part(ctx); err != nil {
		return err
	}
	if err := p.keys.update(func(k *keyState) { k.Over = false }); err != nil {
		return err
	}
	return p.settle(ctx)
}

// renewed says that nothing in its place needs an area any more that starting over set aside.
func (p *Popcan) renewed(all []db.BackupAreasRow, old db.BackupAreasRow, stolen bool) bool {
	here := func(a db.BackupAreasRow) bool { return a.Thing == old.Thing && a.Place == old.Place && a.Old == 0 }
	if i := slices.IndexFunc(all, here); i >= 0 && all[i].Good > 0 {
		return true
	}
	good := func(thing string) bool {
		return slices.ContainsFunc(all, func(a db.BackupAreasRow) bool { return a.Thing == thing && a.Old == 0 && a.Good > 0 })
	}
	if stolen {
		return good(ThingPopcan)
	}
	if !good(old.Thing) {
		return false
	}
	plan, err := p.planOf(context.Background(), old.Thing)
	return err == nil && !slices.Contains(plan.Places, old.Place)
}

// counted are the areas of every thing with how many backups lie in them.
func (p *Popcan) counted(ctx context.Context) ([]db.BackupAreasRow, error) {
	var out []db.BackupAreasRow
	things, err := p.things(ctx)
	if err != nil {
		return nil, err
	}
	for _, thing := range things {
		rows, err := p.q.BackupAreas(ctx, thing)
		if err != nil {
			return nil, err
		}
		out = append(out, rows...)
	}
	return out, nil
}

// part gives up each area set aside whose place has a new backup.
func (p *Popcan) part(ctx context.Context) error {
	keys, err := p.keys.read()
	if err != nil {
		return err
	}
	all, err := p.counted(ctx)
	if err != nil {
		return err
	}
	if err := p.tx(ctx, func(q *db.Queries) error {
		for _, a := range all {
			if a.Old != areaParted || !p.renewed(all, a, keys.Stolen) {
				continue
			}
			row, err := q.BackupAreaGet(ctx, a.ID)
			if err != nil {
				return err
			}
			row.Old = areaLeft
			if err := q.BackupAreaPut(ctx, db.BackupAreaPutParams(row)); err != nil {
				return err
			}
		}
		things, err := thingsOf(ctx, q)
		if err != nil {
			return err
		}
		for _, thing := range things {
			if _, err := q.BackupItemsLeft(ctx, thing); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return err
	}
	p.step("given up")
	return nil
}

func (p *Popcan) Key(ctx context.Context) (BackupKeyFacts, error) {
	k, err := p.keys.read()
	if err != nil {
		return BackupKeyFacts{Broken: true}, nil //nolint:nilerr // a broken key is an answer
	}
	out := BackupKeyFacts{ID: k.id(), Created: k.Created, Saved: k.Saved}
	if len(k.Old) == 0 && !k.Over {
		return out, nil
	}
	all, err := p.areas(ctx)
	if err != nil {
		return BackupKeyFacts{}, err
	}
	if !k.Over && !slices.ContainsFunc(all, func(a db.BackupArea) bool { return a.Old != areaLeft && a.OpensWith != k.id() }) && len(all) > 0 {
		return out, nil
	}
	out.Change = &BackupKeyChange{Started: k.Started, Places: []BackupKeyPlace{}}
	for _, a := range all {
		if a.Old == 0 || a.Old == areaParted {
			at := BackupKeyPlace{Place: a.Place, Done: a.OpensWith == k.id(), Error: BackupTrouble(a.Error)}
			i := slices.IndexFunc(out.Change.Places, func(o BackupKeyPlace) bool { return o.Place == a.Place })
			if i < 0 {
				out.Change.Places = append(out.Change.Places, at)
				continue
			}
			was := &out.Change.Places[i]
			was.Done, was.Error = was.Done && at.Done, cmp.Or(was.Error, at.Error)
		}
	}
	return out, nil
}

// ShowKey answers the key and every earlier one that still opens backups somebody may need.
func (p *Popcan) ShowKey(ctx context.Context) (BackupKeyText, error) {
	k, err := p.keys.read()
	if err != nil {
		return BackupKeyText{}, err
	}
	out := BackupKeyText{ID: k.id(), Key: k.Key, Old: []string{}}
	all, err := p.areas(ctx)
	if err != nil {
		return BackupKeyText{}, err
	}
	known := p.known()
	for _, old := range k.Old {
		if !known || slices.ContainsFunc(all, func(a db.BackupArea) bool {
			return a.Old != areaLeft && slices.Contains(strings.Split(a.OpensWith, "+"), keyID(old))
		}) {
			out.Old = append(out.Old, old)
		}
	}
	return out, nil
}

func (p *Popcan) CheckKey(_ context.Context, typed string) (BackupKeyAnswer, error) {
	text, err := parseKey(typed)
	if err != nil {
		return BackupKeyAnswer{Result: "incomplete"}, nil //nolint:nilerr // a key that is not whole is an answer
	}
	k, err := p.keys.read()
	switch {
	case err == nil && text == k.Key:
		return BackupKeyAnswer{Result: "current"}, p.keys.update(func(k *keyState) { k.Saved = k.Saved || k.Key == text })
	case err == nil && slices.Contains(k.Old, text):
		return BackupKeyAnswer{Result: "old"}, nil
	}
	return BackupKeyAnswer{Result: "none"}, nil
}

func (p *Popcan) KeySaved(_ context.Context, id string) error {
	known := false
	if err := p.keys.update(func(k *keyState) {
		if known = k.id() == id; known {
			k.Saved = true
		}
	}); err != nil {
		return err
	}
	if !known {
		return ErrNotFound
	}
	return nil
}

func (p *Popcan) PutKey(ctx context.Context, typed string) (BackupKeyFacts, error) {
	text, err := parseKey(typed)
	if err != nil {
		return BackupKeyFacts{}, err
	}
	if err := p.alone(ctx); err != nil {
		return BackupKeyFacts{}, err
	}
	defer p.kick()
	defer p.end()
	if k, err := p.keys.read(); err == nil {
		if k.Key != text {
			return BackupKeyFacts{}, ErrKey
		}
		p.keyBack(ctx)
		return p.Key(ctx)
	}
	if err := p.opensAny(ctx, text); err != nil {
		return BackupKeyFacts{}, err
	}
	now := p.s.now().Unix()
	if err := p.keys.write(keyState{Key: text, Created: now, Saved: true}); err != nil {
		return BackupKeyFacts{}, err
	}
	p.setFound(false)
	p.keyBack(ctx)
	return p.Key(ctx)
}

// opensAny says whether a key opens a backup of this server, in any place that answers.
func (p *Popcan) opensAny(ctx context.Context, text string) error {
	all, err := p.areas(ctx)
	if err != nil {
		return err
	}
	if len(all) == 0 {
		for _, pl := range p.book.List() {
			for _, thing := range []string{ThingPopcan, ThingPhone} {
				all = append(all, db.BackupArea{Thing: thing, Place: pl.ID, Name: thing})
			}
		}
	}
	var away error
	tried := false
	for _, row := range all {
		a, err := p.door(ctx, &row, text, "")
		if err == nil {
			_, err = p.eng.Keys(ctx, a)
		}
		switch {
		case err == nil:
			return nil
		case errors.Is(err, engine.ErrKey):
			tried = true
		case !errors.Is(err, engine.ErrNoArea) && !errors.Is(err, places.ErrNotFound):
			away = err
		}
	}
	if away == nil || tried {
		return ErrKey
	}
	return away
}

func (p *Popcan) ChangeKey(ctx context.Context) (BackupKeyFacts, error) {
	if err := p.alone(ctx); err != nil {
		return BackupKeyFacts{}, err
	}
	defer p.again()
	defer p.end()
	k, err := p.keys.read()
	if err == nil {
		err = p.prepare(ctx)
	}
	if err == nil && !p.known() {
		err = p.find(ctx)
	}
	if err != nil {
		return BackupKeyFacts{}, err
	}
	all, err := p.areas(ctx)
	if err != nil {
		return BackupKeyFacts{}, err
	}
	if k.Over || slices.ContainsFunc(all, func(a db.BackupArea) bool { return a.Old != areaLeft && opensWith(&a) != k.id() }) {
		return BackupKeyFacts{}, ErrBusy
	}
	if _, err := p.keys.change(false, false); err != nil {
		return BackupKeyFacts{}, err
	}
	p.step("key made")
	p.forgetMove()
	if err := p.settle(ctx); err != nil {
		return BackupKeyFacts{}, err
	}
	return p.Key(ctx)
}

func (p *Popcan) StartOver(ctx context.Context, stolen bool) (BackupKeyFacts, error) {
	if err := p.alone(ctx); err != nil {
		return BackupKeyFacts{}, err
	}
	defer p.again()
	defer p.end()
	if k, err := p.keys.read(); err == nil && k.Over {
		return BackupKeyFacts{}, ErrBusy
	}
	if _, err := p.keys.change(true, stolen); err != nil {
		return BackupKeyFacts{}, err
	}
	p.keyBack(ctx)
	p.step("key made")
	p.forgetMove()
	return p.Key(ctx)
}
