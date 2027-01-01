package backup

import (
	"context"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/cron"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	// lateFile holds what the lists do not know: when this server was off, since when a plan holds, what was said.
	lateFile = "late.json"
	// lateGrace is how long a planned backup may wait for its turn and take.
	lateGrace = 6 * time.Hour
	lateAgain = 24 * time.Hour

	aliveEvery = 10 * time.Minute
	offLeast   = time.Hour
	offMost    = 60

	planWeekly = "weekly"
	weekLong   = 7 * 24 * time.Hour
)

// KeptThing is something that is here and could be backed up.
type KeptThing struct {
	Name string
}

// ThingOfApp names a server app, or the shared folders of a server, in SetKept.
func ThingOfApp(app string) string { return appThing + app }

type LateThing struct {
	Thing string `json:"thing" enum:"popcan,phone,app,shared" doc:"shared: the shared folders of a server"`
	Name  string `json:"name,omitempty" doc:"Of the app, or of the server whose folders they are; absent for the server itself"`
	Last  int64  `json:"last,omitempty" doc:"When the newest whole backup was made; absent when there is none"`
}

// BackupsCopied is how the things stand whose plan is on.
type BackupsCopied struct {
	Things int         `json:"things" doc:"How many things have a plan that is on"`
	Copied int         `json:"copied" doc:"How many of them have a whole backup"`
	Oldest int64       `json:"oldest,omitempty" doc:"When the newest backup was made of the thing that has waited longest"`
	Late   []LateThing `json:"late" doc:"Those without a new backup for longer than two of their planned times. Time the server was off does not count"`
}

type offTime struct {
	From int64 `json:"from"`
	To   int64 `json:"to"`
}

type heldPlan struct {
	Plan  string `json:"plan"`
	Since int64  `json:"since"`
}

type lateNote struct {
	Alive  int64               `json:"alive"`
	Off    []offTime           `json:"off,omitempty"`
	Plans  map[string]heldPlan `json:"plans,omitempty"`
	Told   int64               `json:"told,omitempty"`
	Named  []string            `json:"named,omitempty"`
	Shared []string            `json:"shared,omitempty"`
	// Unseen has the last backup of each disk the owner heard of.
	Unseen map[string]int64 `json:"unseen,omitempty"`
}

// SetKept says what there is besides Popcan itself: the phone while it is on, the apps, and the shared folders.
func (p *Popcan) SetKept(kept func(ctx context.Context) (map[string]KeptThing, error)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.kept = kept
}

func (p *Popcan) lateNote() lateNote {
	var n lateNote
	if !readNote(p.at(dirBackups, lateFile), &n) {
		n = lateNote{}
	}
	if n.Plans == nil {
		n.Plans = map[string]heldPlan{}
	}
	return n
}

// lived notes that the server works, and the time it did not. A clock that was set back begins anew.
func (n *lateNote) lived(now time.Time) (changed bool) {
	was := time.Unix(n.Alive, 0)
	gone := now.Sub(was)
	if n.Alive > 0 && gone >= 0 && gone < aliveEvery {
		return false
	}
	if n.Alive > 0 && gone >= offLeast {
		n.Off = append(n.Off, offTime{n.Alive, now.Unix()})
		n.Off = n.Off[max(len(n.Off)-offMost, 0):]
	}
	n.Alive = now.Unix()
	return true
}

// planWord tells one rhythm of backups from another, empty for none.
func (p *Popcan) planWord(ctx context.Context, thing string) (string, error) {
	plan, err := p.planOf(ctx, thing)
	if err != nil || plan.Preset == presetOff {
		return "", err
	}
	app, isApp := strings.CutPrefix(thing, appThing)
	if thing == ThingPhone || isApp && p.wished(ctx, app).When == planWeekly {
		return planWeekly, nil
	}
	return plan.Schedule, nil
}

func twoTimes(plan string, from time.Time) (first, second time.Time) {
	if plan == planWeekly {
		return from.Add(weekLong), from.Add(2 * weekLong)
	}
	when, err := cron.Parse(plan)
	if err != nil {
		return time.Time{}, time.Time{}
	}
	if first = when.Next(from); first.IsZero() {
		return first, first
	}
	return first, when.Next(first)
}

// lateAt is when a thing is late that was last backed up, or planned, at from. A server that was off for as long as one
// interval begins it anew, a shorter time off is added.
func lateAt(plan string, from time.Time, off []offTime) time.Time {
	added := time.Duration(0)
	for _, x := range off {
		begins, ends := time.Unix(x.From, 0).In(from.Location()), time.Unix(x.To, 0).In(from.Location())
		if !ends.After(from) {
			continue
		}
		if begins.Before(from) {
			begins = from
		}
		first, second := twoTimes(plan, from)
		if gone := ends.Sub(begins); gone >= second.Sub(first) {
			from, added = ends, 0
		} else {
			added += gone
		}
	}
	_, second := twoTimes(plan, from)
	if second.IsZero() {
		return second
	}
	return second.Add(added + lateGrace)
}

func (p *Popcan) lastWhole(ctx context.Context, thing string) (time.Time, error) {
	rows, err := p.q.BackupItemsDone(ctx, db.BackupItemsDoneParams{Thing: thing, Limit: 100})
	if err != nil {
		return time.Time{}, err
	}
	whole, _, err := p.lies(ctx, rows)
	if err != nil {
		return time.Time{}, err
	}
	for _, r := range rows {
		if whole[r.ID] {
			return time.UnixMilli(r.CreatedAt).In(p.s.now().Location()), nil
		}
	}
	return time.Time{}, nil
}

func (p *Popcan) thingsPlanned(ctx context.Context) (map[string]KeptThing, map[string]string, error) {
	p.mu.Lock()
	kept := p.kept
	p.mu.Unlock()
	all := map[string]KeptThing{}
	if kept != nil {
		var err error
		if all, err = kept(ctx); err != nil {
			return nil, nil, err
		}
	}
	all[ThingPopcan] = KeptThing{}
	plans := map[string]string{}
	for thing := range all {
		word, err := p.planWord(ctx, thing)
		if err != nil {
			return nil, nil, err
		}
		if word != "" {
			plans[thing] = word
		}
	}
	return all, plans, nil
}

func lateThing(thing, name string, last time.Time) LateThing {
	out := LateThing{Thing: thing, Name: name}
	if app, ok := strings.CutPrefix(thing, appThing); ok {
		out.Thing = "app"
		if _, shared := spec.SharedIn(app); shared {
			out.Thing = "shared"
		}
	}
	if !last.IsZero() {
		out.Last = last.Unix()
	}
	return out
}

// Copied answers from the lists and the note alone, so it says nothing is late before the first look.
func (p *Popcan) Copied(ctx context.Context) (BackupsCopied, error) {
	all, plans, err := p.thingsPlanned(ctx)
	if err != nil {
		return BackupsCopied{Late: []LateThing{}}, err
	}
	out, _, err := p.copied(ctx, p.lateNote(), all, plans)
	return out, err
}

func (p *Popcan) copied(ctx context.Context, n lateNote, all map[string]KeptThing, plans map[string]string) (BackupsCopied, []string, error) {
	out, named := BackupsCopied{Things: len(plans), Late: []LateThing{}}, []string{}
	things := make([]string, 0, len(plans))
	for thing := range plans {
		things = append(things, thing)
	}
	slices.SortFunc(things, func(a, b string) int {
		if isApp(a) != isApp(b) {
			if isApp(a) {
				return 1
			}
			return -1
		}
		return strings.Compare(b, a)
	})
	now := p.s.now()
	for _, thing := range things {
		last, err := p.lastWhole(ctx, thing)
		if err != nil {
			return out, nil, err
		}
		if !last.IsZero() {
			out.Copied++
			if at := last.Unix(); out.Oldest == 0 || at < out.Oldest {
				out.Oldest = at
			}
		}
		held, ok := n.Plans[thing]
		if !ok || held.Plan != plans[thing] {
			continue
		}
		if plan, err := p.planOf(ctx, thing); err == nil && p.visiting(ctx, plan) {
			continue
		}
		from := time.Unix(held.Since, 0).In(now.Location())
		if last.After(from) {
			from = last
		}
		if at := lateAt(plans[thing], from, n.Off); !at.IsZero() && now.After(at) {
			out.Late, named = append(out.Late, lateThing(thing, all[thing].Name, last)), append(named, thing)
		}
	}
	return out, named, nil
}

// watchLate tells the owner of everything that is late in one message, at most once a day, and takes it back when
// nothing is late any more.
func (p *Popcan) watchLate(ctx context.Context) error {
	p.lateMu.Lock()
	defer p.lateMu.Unlock()
	n, now := p.lateNote(), p.s.now()
	changed := n.lived(now)
	all, plans, err := p.thingsPlanned(ctx)
	if err != nil {
		return err
	}
	for thing := range n.Plans {
		if _, on := plans[thing]; !on {
			delete(n.Plans, thing)
			changed = true
		}
	}
	for thing, word := range plans {
		if n.Plans[thing].Plan != word {
			n.Plans[thing] = heldPlan{Plan: word, Since: now.Unix()}
			changed = true
		}
	}
	c, named, err := p.copied(ctx, n, all, plans)
	if err != nil {
		return err
	}
	again := now.Sub(time.Unix(n.Told, 0)) >= lateAgain
	if (len(named) > 0 && again || !slices.Equal(named, n.Named)) && p.o.Late != nil {
		if err := p.o.Late(context.WithoutCancel(ctx), c.Late, again); err != nil {
			return err
		}
		if len(named) > 0 && again {
			n.Told = now.Unix()
		}
		n.Named, changed = named, true
	}
	unseen, err := p.unseen(ctx, &n)
	if err != nil {
		return err
	}
	if !changed && !unseen {
		return nil
	}
	return p.saveLate(n)
}

// watch goes on beside the work, which may take longer than the server would have to be off to count as that.
func (p *Popcan) watch(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		if err := p.watchLate(ctx); err != nil && ctx.Err() == nil {
			p.o.Log.WarnContext(ctx, "it is not known whether backups are late", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (p *Popcan) saveLate(n lateNote) error {
	if err := os.MkdirAll(p.at(dirBackups), 0o700); err != nil {
		return err
	}
	return writeNote(p.at(dirBackups, lateFile), n, p.s.sync, p.s.rename)
}

// Unkept are those of the shared folders nobody decided about and the owner was not told of. folders has the names for
// each name of spec.SharedOf. tell is asked once with all of them.
func (p *Popcan) Unkept(ctx context.Context, folders map[string][]string, tell func(names []string) error) error {
	p.lateMu.Lock()
	defer p.lateMu.Unlock()
	n := p.lateNote()
	var names, keys []string
	for thing, all := range folders {
		plan, err := p.planOf(ctx, appThing+thing)
		if err != nil {
			return err
		}
		if plan.Preset != presetOff || p.chose(ctx, appThing+thing) {
			continue
		}
		for _, name := range all {
			key := thing + "/" + name
			if slices.Contains(n.Shared, key) || slices.Contains(keys, key) {
				continue
			}
			keys = append(keys, key)
			if !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}
	if len(keys) == 0 {
		return nil
	}
	slices.Sort(names)
	if err := tell(names); err != nil {
		return err
	}
	n.Shared = append(n.Shared, keys...)
	return p.saveLate(n)
}

func (p *Popcan) chose(ctx context.Context, thing string) bool {
	_, err := p.q.BackupPlanGet(ctx, thing)
	return err == nil
}
