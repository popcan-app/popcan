package backup

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/places"
	"github.com/popcan-app/popcan/internal/cron"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	// appThing begins the thing of a server app in the tables. Its area is called app-<id>.
	appThing = "app:"

	tagPlan = "popcan.plan:"
	tagTree = "popcan.tree:"
	tagDays = "popcan.days:"
	tagWarm = "popcan.warm"

	turnEvery = 500 * time.Millisecond
	// behindAfter is longer than a copy to a slow place takes.
	behindAfter = 6 * time.Hour
)

func isApp(thing string) bool { return strings.HasPrefix(thing, appThing) }

// nameOf is the first name of an area. Names of apps have dashes, so what makes theirs new begins with two.
func nameOf(thing string) string { return strings.Replace(thing, ":", "-", 1) }

func ends(thing string) string {
	if isApp(thing) {
		return "--"
	}
	return "-"
}

// AppOrder is one copy of a server app.
type AppOrder struct {
	ID  string
	App string
	// Plan is the hash of what ran then, Images what that is.
	Plan   string
	Images []string
	// Tree names the files the plan was made from.
	Tree    string
	Trigger string
	// Days is how long it stays, 0 when the plan decides.
	Days int
}

type AppCopy struct {
	OwnBackup
	Plan   string
	Images []string
	Tree   string
	// Until is when it goes by itself, zero when the plan decides.
	Until time.Time
	// Waiting are the places it still has to come to.
	Waiting []string
}

// AppWish is what the file of an app says about its copies. It holds until the owner chooses a plan.
type AppWish struct {
	// When is daily, weekly, off or a cron line, empty when the file says nothing.
	When   string
	Keep   BackupKeep
	Places []string
	// With is the app a bucket belongs to: its plan holds for both.
	With string
}

type AppState struct {
	Copies  []AppCopy
	Plan    BackupPlan
	Problem string
	// First is what the first copy waits for, empty when there is one or none is planned.
	First First
}

// NewAppCopy names a copy before it is begun.
func NewAppCopy() string { return ids.New(idPrefix) }

// SetApps says what the files of the apps want.
func (p *Popcan) SetApps(wish func(ctx context.Context, app string) AppWish) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.wish = wish
}

func (p *Popcan) wished(ctx context.Context, app string) AppWish {
	p.mu.Lock()
	wish := p.wish
	p.mu.Unlock()
	if wish == nil {
		return AppWish{}
	}
	return wish(ctx, app)
}

// appPlan is the plan of an app the owner chose nothing for: the places and the hour of Popcan's own backups.
func (p *Popcan) appPlan(ctx context.Context, app string, w AppWish) (BackupPlan, error) {
	own, err := p.planOf(ctx, ThingPopcan)
	if err != nil {
		return BackupPlan{}, err
	}
	out := BackupPlan{Preset: presetLight, Schedule: own.Schedule, Places: p.grounded(own.Places), Light: RulesLight, Full: RulesFull, Rules: RulesLight}
	if _, shared := spec.SharedIn(app); shared {
		out.Preset, out.Rules = presetOff, BackupRules{}
		return out, nil
	}
	if w.With != "" && w.With != app {
		return p.planOf(ctx, appThing+w.With)
	}
	if w.Keep != (BackupKeep{}) {
		out.Preset, out.Rules.Keep = presetOwn, w.Keep
	}
	if w.When == presetOff {
		out.Preset, out.Rules = presetOff, BackupRules{}
	} else if _, err := cron.Parse(w.When); err == nil {
		out.Schedule = w.When
	}
	if len(w.Places) > 0 {
		var in []string
		for _, pl := range p.book.List() {
			if slices.ContainsFunc(w.Places, func(n string) bool { return n == pl.ID || pl.ID != places.Here && n == placeWord(pl.Name) }) {
				in = append(in, pl.ID)
			}
		}
		out.Places = p.grounded(in)
	}
	return out, nil
}

// grounded adds this server to places without another disk: a copy of an app is made in a folder and goes elsewhere from there.
func (p *Popcan) grounded(ids []string) []string {
	if !slices.Contains(ids, places.Here) && slices.ContainsFunc(ids, p.onDisk) {
		return slices.Clone(ids)
	}
	return append([]string{places.Here}, slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return id == places.Here })...)
}

// placeWord is the name of a place the way a file can write it.
func placeWord(name string) string {
	return strings.Trim(strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		return '-'
	}, strings.ToLower(name)), "-")
}

// SetAppPlan takes no places for those of Popcan itself.
func (p *Popcan) SetAppPlan(ctx context.Context, app, preset string, in []string) error {
	if !spec.ValidCopied(app) || !slices.Contains([]string{presetLight, presetFull, presetOff}, preset) {
		return ErrInvalid
	}
	own, err := p.Plan(ctx)
	if err != nil {
		return err
	}
	x := BackupPlan{Preset: preset, Schedule: own.Schedule, Places: []string{}}
	if len(in) > 0 {
		x.Places = p.grounded(in)
		for _, id := range x.Places {
			if _, err := p.book.Get(id); err != nil {
				return ErrInvalid
			}
		}
	}
	p.plans.Lock()
	defer p.plans.Unlock()
	if err := p.usePlaces(ctx, appThing+app, x); err != nil {
		return err
	}
	p.kick()
	return nil
}

// appsWithout takes a place that goes out of the plans of the apps.
func (p *Popcan) appsWithout(ctx context.Context, id string) error {
	all, err := p.things(ctx)
	for _, thing := range all {
		r, gone := p.q.BackupPlanGet(ctx, thing)
		if !isApp(thing) || gone != nil {
			continue
		}
		var in []string
		_ = json.Unmarshal([]byte(r.Places), &in)
		if !slices.Contains(in, id) {
			continue
		}
		left, _ := json.Marshal(slices.DeleteFunc(in, func(x string) bool { return x == id }))
		r.Places = string(left)
		err = errors.Join(err, p.q.BackupPlanPut(ctx, db.BackupPlanPutParams(r)))
	}
	return err
}

// turnOfApp waits for other work on the backups. The app runs on meanwhile and stops only once its copy begins.
func (p *Popcan) turnOfApp(ctx context.Context) error {
	for {
		err := p.s.turn(ctx)
		if !errors.Is(err, ErrBusy) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-p.s.life.Done():
			return engine.ErrInterrupted
		case <-time.After(turnEvery):
		}
	}
}

// KeepTurn keeps the turn for the copies made with the context it answers, so that an app stands still for no other one.
func (p *Popcan) KeepTurn(ctx context.Context) (context.Context, func()) {
	ctx, leave := p.s.keepTurn(ctx)
	return ctx, func() {
		leave()
		p.kick()
	}
}

func (p *Popcan) visits() (engine.Visits, error) {
	v, ok := p.eng.(engine.Visits)
	if !ok {
		return nil, engine.ErrCannotRun
	}
	return v, nil
}

func appTags(o AppOrder) []string {
	out := []string{tagFormat, tagWhy + o.Trigger, tagID + o.ID, tagPlan + o.Plan}
	if o.Days > 0 {
		out = append(out, tagDays+strconv.Itoa(o.Days))
	}
	if o.Tree != "" {
		out = append(out, tagTree+o.Tree)
	}
	for _, i := range o.Images {
		if i != "" && !strings.ContainsAny(i, ", \x00") {
			out = append(out, tagImage+i)
		}
	}
	return out
}

// appItem is the row of a copy of an app, from what its tags say.
func appItem(thing, id string, x engine.Snapshot) db.BackupItemPutParams {
	it := db.BackupItemPutParams{
		ID: id, Thing: thing, Trigger: triggerManual, Status: itemDone, CreatedAt: max(x.At.UnixMilli(), 0), FinishedAt: max(x.At.UnixMilli(), 0),
		Size: max(x.Size, 0), Added: max(x.Added, 0), Unread: int64(max(x.Unread, 0)), Contents: "[]", Peer: noPeer,
	}
	parts := []string{}
	for _, t := range x.Tags {
		if v, ok := strings.CutPrefix(t, tagWhy); ok && slices.Contains([]string{triggerSchedule, triggerUpdate, triggerRestore}, v) {
			it.Trigger = v
		} else if v, ok := strings.CutPrefix(t, tagPlan); ok && len(v) <= 64 {
			it.Label = v
		} else if v, ok := strings.CutPrefix(t, tagDays); ok {
			parts = append(parts, tagDays+v)
		} else if v, ok := strings.CutPrefix(t, tagTree); ok && len(v) <= 64 {
			parts = append(parts, tagTree+v)
		} else if v, ok := strings.CutPrefix(t, tagImage); ok && len(v) < 300 {
			parts = append(parts, tagImage+v)
		}
	}
	b, _ := json.Marshal(parts)
	it.Parts = string(b)
	return it
}

func toApp(x OwnBackup) AppCopy {
	out := AppCopy{OwnBackup: x, Plan: x.Label, Images: []string{}}
	days := 0
	for _, part := range x.Parts {
		if v, ok := strings.CutPrefix(part, tagImage); ok {
			out.Images = append(out.Images, v)
		} else if v, ok := strings.CutPrefix(part, tagDays); ok {
			days, _ = strconv.Atoi(v)
		} else if v, ok := strings.CutPrefix(part, tagTree); ok {
			out.Tree = v
		}
	}
	if days == 0 && (x.Trigger == triggerUpdate || x.Trigger == triggerRestore) {
		days = int(passingKeep / (24 * time.Hour))
	}
	if days > 0 && !x.Pinned {
		out.Until = time.Unix(x.Created, 0).AddDate(0, 0, days)
	}
	return out
}

func (p *Popcan) App(ctx context.Context, app, id string) (AppCopy, error) {
	if !ids.Valid(id, idPrefix) {
		return AppCopy{}, ErrNotFound
	}
	if r, err := p.q.BackupItemGet(ctx, id); err != nil || r.Thing != appThing+app {
		return AppCopy{}, ErrNotFound
	}
	x, err := p.Get(ctx, id)
	return toApp(x), err
}

// SaveApp copies an app and is over when the copy lies on a disk of this server. The same ID goes on with a copy that was cut and
// answers one that is whole.
func (p *Popcan) SaveApp(ctx context.Context, o AppOrder, by engine.Visitor, said func(engine.Progress)) (AppCopy, error) {
	if !spec.ValidCopied(o.App) || !ids.Valid(o.ID, idPrefix) || engine.CheckTags(appTags(o)) != nil {
		return AppCopy{}, ErrInvalid
	}
	thing := appThing + o.App
	if err := p.turnOfApp(ctx); err != nil {
		return AppCopy{}, err
	}
	defer p.kick()
	defer p.end()
	was, err := p.q.BackupItemGet(ctx, o.ID)
	switch {
	case err == nil && was.Thing != thing:
		return AppCopy{}, ErrNotFound
	case err == nil && was.Status == itemDone:
		return p.App(ctx, o.App, o.ID)
	case err == nil && was.Status == itemDeleting:
		return AppCopy{}, ErrNotFound
	}
	at := p.s.now()
	row := appItem(thing, o.ID, engine.Snapshot{At: at, Tags: appTags(o)})
	row.Status, row.FinishedAt = itemRunning, 0
	if err := p.q.BackupItemPut(ctx, row); err != nil {
		return AppCopy{}, err
	}
	told := p.doing(ctx, BackupWork{Kind: "backup", Thing: thing, Backup: o.ID})
	err = p.able(ctx)
	if err == nil {
		err = p.saveApp(ctx, thing, o, row, by, func(x engine.Progress) {
			told(x)
			if said != nil {
				said(x)
			}
		})
	}
	if err != nil {
		p.failed(ctx, o.ID, o.Trigger, err)
		return AppCopy{}, err
	}
	if p.o.Finished != nil {
		p.o.Finished(context.WithoutCancel(ctx), o.ID)
	}
	if err := p.keepApp(context.WithoutCancel(ctx), thing); err != nil {
		p.o.Log.WarnContext(ctx, "earlier copies of a server app stay longer than their plan says", "app", o.App, "err", err)
	}
	return p.App(context.WithoutCancel(ctx), o.App, o.ID)
}

func (p *Popcan) saveApp(ctx context.Context, thing string, o AppOrder, row db.BackupItemPutParams, by engine.Visitor, said func(engine.Progress)) error {
	v, err := p.visits()
	if err != nil {
		return err
	}
	plan, err := p.planOf(ctx, thing)
	if err != nil {
		return err
	}
	ctx, area, leave, err := p.firstArea(ctx, thing, plan)
	if err != nil {
		return err
	}
	defer leave()
	var got engine.Snapshot
	if err := p.with(ctx, &area, true, func(a engine.Area) error {
		var err error
		if got, err = v.SaveBy(ctx, a, by, appTags(o), said); err == nil || errors.Is(err, engine.ErrPartly) {
			if warm, listed := p.warm(ctx, a); listed == nil && len(warm) > 0 {
				_ = p.eng.Forget(ctx, a, warm)
			}
			fitted(&area)
			p.measure(ctx, &area, a)
		}
		return err
	}); err != nil && !errors.Is(err, engine.ErrPartly) {
		return err
	}
	p.step("app read")
	ctx = context.WithoutCancel(ctx)
	got.Tags = appTags(o)
	done := appItem(thing, o.ID, got)
	done.CreatedAt, done.FinishedAt = row.CreatedAt, p.s.now().UnixMilli()
	tooLarge := area.Place != places.Here && slices.Contains(plan.Places, places.Here) && !p.fitsHere(ctx, thing, got)
	if area.Place != places.Here && slices.Contains(plan.Places, places.Here) && !tooLarge {
		if _, err := p.areaIn(ctx, thing, places.Here); err != nil {
			p.o.Log.WarnContext(ctx, "a copy of a server app does not come to this server yet", "app", o.App, "err", err)
		}
	}
	return p.tx(ctx, func(q *db.Queries) error {
		if err := errors.Join(q.BackupItemPut(ctx, done), q.BackupSpotPut(ctx, db.BackupSpotPutParams{BackupID: o.ID, AreaID: area.ID, Snapshot: got.ID, State: spotDone, At: done.FinishedAt})); err != nil {
			return err
		}
		all, err := q.BackupAreasAll(ctx, thing)
		if err != nil {
			return err
		}
		for _, a := range all {
			if a.ID != area.ID && a.Old == 0 && slices.Contains(plan.Places, a.Place) && (a.Place != places.Here || !tooLarge) {
				if err := q.BackupSpotPut(ctx, db.BackupSpotPutParams{BackupID: o.ID, AreaID: a.ID, State: spotWaiting}); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

func (p *Popcan) warm(ctx context.Context, a engine.Area) ([]string, error) {
	all, err := p.eng.List(ctx, a)
	var out []string
	for _, s := range all {
		if slices.Contains(s.Tags, tagWarm) {
			out = append(out, s.ID)
		}
	}
	return out, err
}

// WarmApp reads an app that runs, so that the copy made while it stands still finds nearly everything there already.
func (p *Popcan) WarmApp(ctx context.Context, app string, by engine.Visitor, said func(engine.Progress)) error {
	if !spec.ValidCopied(app) {
		return ErrInvalid
	}
	if err := p.turnOfApp(ctx); err != nil {
		return err
	}
	defer p.end()
	thing := appThing + app
	told := p.doing(ctx, BackupWork{Kind: "backup", Thing: thing})
	v, err := p.visits()
	if err == nil {
		err = p.able(ctx)
	}
	if err != nil {
		return err
	}
	plan, err := p.planOf(ctx, thing)
	if err != nil {
		return err
	}
	ctx, area, leave, err := p.firstArea(ctx, thing, plan)
	if err != nil {
		return err
	}
	defer leave()
	err = p.with(ctx, &area, true, func(a engine.Area) error {
		_, err := v.SaveBy(ctx, a, by, []string{tagFormat, tagWarm}, func(x engine.Progress) {
			told(x)
			if said != nil {
				said(x)
			}
		})
		return err
	})
	if errors.Is(err, engine.ErrPartly) {
		return nil
	}
	return err
}

// BringApp lets by read a copy, from this server when it lies here.
func (p *Popcan) BringApp(ctx context.Context, app, id string, by engine.Visitor, said func(engine.Progress)) error {
	if _, err := p.App(ctx, app, id); err != nil {
		return err
	}
	if err := p.s.turn(ctx); errors.Is(err, ErrBusy) {
		// An app that stands still for its data does not wait for the copy of another one.
		if err := p.readApp(ctx, app, id, by, said); !errors.Is(err, engine.ErrInterrupted) {
			return err
		}
		if err := p.turnOfApp(ctx); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	defer p.kick()
	defer p.end()
	v, err := p.visits()
	if err == nil {
		err = p.able(ctx)
	}
	if err != nil {
		return err
	}
	it, spot, err := p.sourceOf(ctx, id, "")
	if err != nil {
		return err
	}
	told := p.doing(ctx, BackupWork{Kind: "restore", Thing: it.Thing, Backup: id, Place: spot.Place})
	ctx, leave, err := p.claim(ctx, spot.Place)
	if err != nil {
		return err
	}
	defer leave()
	p.lookFirst(ctx, spot.Place)
	row, err := p.q.BackupAreaGet(ctx, spot.AreaID)
	if err != nil {
		return err
	}
	return p.with(ctx, &row, false, func(a engine.Area) error {
		return v.BringBy(ctx, a, spot.Snapshot, by, func(x engine.Progress) {
			told(x)
			if said != nil {
				said(x)
			}
		})
	})
}

// TryApp is BringApp for a trial. It takes no turn, so other copies go on meanwhile, and whatever has to change the area
// cuts it. Cut, or not begun because the area is not free, it is engine.ErrInterrupted.
func (p *Popcan) TryApp(ctx context.Context, app, id string, by engine.Visitor) error {
	return p.readApp(ctx, app, id, by, nil)
}

func (p *Popcan) readApp(ctx context.Context, app, id string, by engine.Visitor, said func(engine.Progress)) error {
	if said == nil {
		said = func(engine.Progress) {}
	}
	if _, err := p.App(ctx, app, id); err != nil {
		return err
	}
	v, err := p.visits()
	if err != nil {
		return err
	}
	_, spot, err := p.sourceOf(ctx, id, "")
	if err != nil {
		return err
	}
	h := heldBy(ctx)
	inner, cut := context.WithCancel(ctx)
	defer cut()
	stop := context.AfterFunc(p.s.life, cut)
	defer stop()
	h.cut = cut
	inner = context.WithValue(inner, heldKey{}, h)
	done, err := p.reading(inner, spot.AreaID)
	if err != nil || !p.isReady() || !p.marked(p.unlocked, spot.AreaID) {
		if err == nil {
			done()
		}
		return engine.ErrInterrupted
	}
	defer done()
	row, err := p.q.BackupAreaGet(inner, spot.AreaID)
	if err != nil {
		return err
	}
	a, err := p.peek(inner, &row)
	if err == nil {
		err = v.BringBy(inner, a, spot.Snapshot, by, said)
	}
	if inner.Err() != nil || errors.Is(err, errLater) {
		return engine.ErrInterrupted
	}
	return err
}

// keepApp marks what no rule keeps: those before a change by their day, the rest by the plan.
func (p *Popcan) keepApp(ctx context.Context, thing string) error {
	plan, err := p.planOf(ctx, thing)
	if err != nil {
		return err
	}
	rows, err := p.q.BackupItemsDone(ctx, db.BackupItemsDoneParams{Thing: thing, Limit: maxRows})
	if err != nil {
		return err
	}
	whole, free, err := p.lies(ctx, rows)
	if err != nil {
		return err
	}
	shown, err := p.shown(ctx, rows...)
	if err != nil {
		return err
	}
	now, last := p.s.now(), lastGood(plan, rows, whole)
	var goes, counted []string
	var times []time.Time
	for i, r := range rows {
		at, until := time.UnixMilli(r.CreatedAt).In(now.Location()), toApp(shown[i]).Until
		switch {
		case r.Pinned != 0 || at.After(now) || !free[r.ID] || r.ID == last:
		case !until.IsZero():
			if now.After(until) {
				goes = append(goes, r.ID)
			}
		case plan.Preset == presetOff || !whole[r.ID] || r.Trigger == triggerManual && now.Before(endOfNextDay(at)):
		default:
			counted, times = append(counted, r.ID), append(times, at)
		}
	}
	for i, stays := range keepers(times, plan.Rules.Keep) {
		if !stays {
			goes = append(goes, counted[i])
		}
	}
	for _, id := range goes {
		if _, err := p.q.BackupItemGo(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

func (p *Popcan) AppCopies(ctx context.Context, app string) (AppState, error) {
	thing := appThing + app
	plan, err := p.planOf(ctx, thing)
	if err != nil {
		return AppState{}, err
	}
	out := AppState{Copies: []AppCopy{}, Plan: plan, First: p.firstOf(ctx, thing, plan)}
	l, err := p.listOf(ctx, thing, "", 100)
	if err != nil {
		return AppState{}, err
	}
	for _, x := range l.Items {
		if x.Status == itemDeleting {
			continue
		}
		c := toApp(x)
		c.Waiting = waits(x)
		out.Copies = append(out.Copies, c)
	}
	p.mu.Lock()
	cannot := p.cannot
	p.mu.Unlock()
	if _, err := p.keys.read(); err != nil || cannot {
		out.Problem = presetOff
	} else if _, err := p.firstPlace(ctx, thing, plan); errors.Is(err, errNoRoom) {
		out.Problem = "room"
	} else if errors.Is(err, engine.ErrPlaceGone) {
		out.Problem = "place"
	}
	return out, nil
}

// waits are the places a copy still has to come to.
func waits(x OwnBackup) []string {
	out := []string{}
	for _, s := range x.Places {
		if x.Status == itemDone && s.State == spotWaiting {
			out = append(out, s.Place)
		}
	}
	return out
}

// AppsBehind are the apps with a copy that was made some time ago and is not in each of its places, nor a newer one. A new
// copy does not hide that the ones before it never left.
func (p *Popcan) AppsBehind(ctx context.Context) ([]string, error) {
	things, err := p.things(ctx)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, thing := range things {
		app, ok := strings.CutPrefix(thing, appThing)
		if !ok {
			continue
		}
		st, err := p.AppCopies(ctx, app)
		if err != nil {
			return nil, err
		}
		if slices.ContainsFunc(st.Plan.Places, func(place string) bool {
			return place != places.Here && !p.idle(ctx, place) && p.behind(st.Copies, place)
		}) {
			out = append(out, app)
		}
	}
	return out, nil
}

// behind looks through the copies, the newest first, until one lies in the place.
func (p *Popcan) behind(copies []AppCopy, place string) bool {
	if _, err := p.book.Get(place); err != nil {
		return false
	}
	for _, c := range copies {
		if c.Status != itemDone {
			continue
		}
		if slices.ContainsFunc(c.Places, func(s BackupSpot) bool {
			return s.Place == place && s.State != spotWaiting && s.State != spotFailed
		}) {
			return false
		}
		if p.s.now().Sub(time.Unix(c.Finished, 0)) > behindAfter {
			return true
		}
	}
	return false
}

// LeftApp says what is known of the copies of an app another server had.
func (p *Popcan) LeftApp(ctx context.Context, app string) (LeftApp, error) {
	_, err := p.earlier(ctx, appThing+app)
	if err == nil {
		return LeftHas, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return "", err
	}
	read, err := p.AppRead(ctx, app)
	switch {
	case err != nil:
		return "", err
	case !read:
		return LeftLooks, nil
	case len(p.book.Suggested()) > 0:
		return LeftWaits, nil
	}
	return LeftNone, nil
}

// AppRead says that the copies of an app are known in every place in use, and that no place of the other server is being read.
func (p *Popcan) AppRead(ctx context.Context, app string) (bool, error) {
	unused := p.book.Suggested()
	p.mu.Lock()
	looks := slices.ContainsFunc(unused, func(x places.Place) bool { return p.accepting[x.ID].looks })
	p.mu.Unlock()
	rows, err := p.q.BackupAreasAll(ctx, appThing+app)
	return err == nil && !looks && p.known() && !slices.ContainsFunc(rows, func(a db.BackupArea) bool { return !p.marked(p.looked, a.ID) }), err
}

type LeftApp string

const (
	LeftHas LeftApp = "has"
	// LeftLooks is while the backups are read, LeftWaits while one of their places is not in use.
	LeftLooks LeftApp = "looks"
	LeftWaits LeftApp = "waits"
	LeftNone  LeftApp = "none"
)

// AppDue says that the plan wants a copy of the app now. began is when the app came here.
func (p *Popcan) AppDue(ctx context.Context, app string, began time.Time) (bool, error) {
	thing := appThing + app
	plan, err := p.planOf(ctx, thing)
	if err != nil || plan.Preset == presetOff || p.nowhere(ctx, thing, plan) {
		return false, err
	}
	when, err := cron.Parse(plan.Schedule)
	if err != nil {
		return false, err
	}
	last, err := p.q.BackupItemLastPlanned(ctx, thing)
	if err != nil {
		return false, err
	}
	now := p.s.now()
	if none, known := p.bare(ctx, thing); last == 0 && none && known && p.opens(plan) && now.Sub(began) >= appSettles && p.settled(ctx) {
		return true, nil
	}
	if last > 0 {
		began = time.UnixMilli(last)
		if p.wants(ctx, plan, began) {
			return true, nil
		}
		if p.wished(ctx, app).When == "weekly" && now.Sub(began) < 6*24*time.Hour+12*time.Hour {
			return false, nil
		}
	}
	next := when.Next(began.In(now.Location()))
	return !next.IsZero() && !now.Before(next), nil
}

// appHere is the area on this server, or on another disk of it, that stands for the copies of an app.
func (p *Popcan) appHere(ctx context.Context, app string) (db.BackupArea, error) {
	all, err := p.q.BackupAreasAll(ctx, appThing+app)
	if err != nil {
		return db.BackupArea{}, err
	}
	for _, here := range []bool{true, false} {
		if i := slices.IndexFunc(all, func(a db.BackupArea) bool {
			return a.Old == 0 && (a.Place == places.Here) == here && (here || p.onDisk(a.Place))
		}); i >= 0 {
			return all[i], nil
		}
	}
	return db.BackupArea{}, ErrNotFound
}

// AppTrial is the copy a trial should put back now, or nothing.
func (p *Popcan) AppTrial(ctx context.Context, app string) string {
	thing := appThing + app
	row, err := p.appHere(ctx, app)
	if err != nil || !due(everyMonth, row.TriedAt, p.s.now()) || p.gone(ctx, row.Place) {
		return ""
	}
	rows, err := p.q.BackupItemsDone(ctx, db.BackupItemsDoneParams{Thing: thing, Limit: 1})
	if err != nil || len(rows) == 0 {
		return ""
	}
	if whole, _, err := p.lies(ctx, rows); err != nil || !whole[rows[0].ID] {
		return ""
	}
	return rows[0].ID
}

// AppLastTrial says whether a copy of the app was ever put back in a trial, and whether the last one came back whole.
func (p *Popcan) AppLastTrial(ctx context.Context, app string) (done, works bool) {
	row, err := p.appHere(ctx, app)
	return err == nil && row.TriedAt > 0, err == nil && row.TriedError == ""
}

func (p *Popcan) AppTried(ctx context.Context, app, id string, why error) error {
	row, err := p.appHere(ctx, app)
	if err != nil {
		return err
	}
	row.TriedAt, row.TriedID, row.TriedError = p.s.now().UnixMilli(), id, ""
	if why != nil {
		row.TriedError = string(TroubleOf(why))
	}
	return p.put(ctx, &row)
}

func (p *Popcan) DeleteApp(ctx context.Context, app, id string) error {
	if _, err := p.App(ctx, app, id); err != nil {
		return err
	}
	_, err := p.Delete(ctx, id)
	return err
}

// ForgetApp gives up every area of an app. Each goes as soon as its place answers.
func (p *Popcan) ForgetApp(ctx context.Context, app string) error {
	thing := appThing + app
	err := p.tx(ctx, func(q *db.Queries) error {
		all, err := q.BackupAreasAll(ctx, thing)
		if err != nil {
			return err
		}
		for _, a := range all {
			a.Old = areaLeft
			if err := q.BackupAreaPut(ctx, db.BackupAreaPutParams(a)); err != nil {
				return err
			}
		}
		if _, err := q.BackupItemsLeft(ctx, thing); err != nil {
			return err
		}
		if _, err := q.BackupItemsFailedDelete(ctx, thing); err != nil {
			return err
		}
		return q.BackupPlanDelete(ctx, thing)
	})
	p.kick()
	return err
}

// Shared are the shared folders with copies or a plan, by the names of spec.SharedOf.
func (p *Popcan) Shared(ctx context.Context) ([]string, error) {
	all, err := p.things(ctx)
	out := []string{}
	for _, thing := range all {
		name, ok := strings.CutPrefix(thing, appThing)
		if _, shared := spec.SharedIn(name); ok && shared {
			out = append(out, name)
		}
	}
	return out, err
}

// RoomFor is what is free where the next copy of an app is made, 0 when that is not known.
func (p *Popcan) RoomFor(ctx context.Context, app string) int64 {
	plan, err := p.planOf(ctx, appThing+app)
	if err != nil {
		return p.s.freeBytes()
	}
	pl, err := p.firstPlace(ctx, appThing+app, plan)
	if err != nil || pl.Kind != places.KindDisk {
		return p.s.freeBytes()
	}
	return p.book.Free(ctx, pl)
}
