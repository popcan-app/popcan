package backup

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/backup/places"
	"github.com/popcan-app/popcan/internal/cron"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	presetLight = "light"
	presetFull  = "full"
	presetOff   = "off"
	presetOwn   = "own"

	everyWeek  = "week"
	everyMonth = "month"

	defaultCron = "0 18 * * *"
)

func (p *Popcan) Plan(ctx context.Context) (BackupPlan, error) { return p.planOf(ctx, ThingPopcan) }

// PhonePlan is the plan for the backups of the phone. It has no time of its own: they are made in service time.
func (p *Popcan) PhonePlan(ctx context.Context) (BackupPlan, error) { return p.planOf(ctx, ThingPhone) }

func (p *Popcan) planOf(ctx context.Context, thing string) (BackupPlan, error) {
	out := BackupPlan{Preset: presetLight, Schedule: defaultCron, Places: []string{places.Here}, Light: RulesLight, Full: RulesFull}
	if app, ok := strings.CutPrefix(thing, appThing); ok {
		return p.PlanFor(ctx, app, p.wished(ctx, app))
	}
	if thing == ThingPhone {
		out.Schedule, out.Light, out.Full = "", PhoneLight, PhoneFull
	}
	out.Rules = out.Light
	r, err := p.q.BackupPlanGet(ctx, thing)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return BackupPlan{}, err
	}
	return p.chosen(out, r, r.Cron), nil
}

// Off says that no backup is made by itself.
func (x BackupPlan) Off() bool { return x.Preset == presetOff }

// PlanFor is the plan an app has, or would have once its file says this about its copies.
func (p *Popcan) PlanFor(ctx context.Context, app string, w AppWish) (BackupPlan, error) {
	out, err := p.appPlan(ctx, app, w)
	if err != nil {
		return BackupPlan{}, err
	}
	r, err := p.q.BackupPlanGet(ctx, appThing+app)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	} else if err != nil {
		return BackupPlan{}, err
	}
	if r.Preset == presetLight {
		out.Rules = out.Light
	}
	// The hour stays the one of Popcan's own backups.
	out = p.chosen(out, r, out.Schedule)
	out.Places = p.grounded(out.Places)
	return out, nil
}

// chosen is what the owner set over the plan that holds by itself.
func (p *Popcan) chosen(out BackupPlan, r db.BackupPlan, schedule string) BackupPlan {
	out.Preset, out.Schedule, out.Sound = r.Preset, schedule, r.Sound != 0
	var ids []string
	_ = json.Unmarshal([]byte(r.Places), &ids)
	ids = slices.DeleteFunc(ids, func(id string) bool {
		_, err := p.book.Get(id)
		return err != nil
	})
	if len(ids) > 0 {
		out.Places = ids
	}
	switch r.Preset {
	case presetLight:
	case presetFull:
		out.Rules = out.Full
	case presetOff:
		out.Rules = BackupRules{}
	default:
		out.Rules = BackupRules{
			Keep:       BackupKeep{Last: int(r.KeepLast), Daily: int(r.KeepDaily), Weekly: int(r.KeepWeekly), Monthly: int(r.KeepMonthly)},
			CheckEvery: r.CheckEvery, CheckParts: int(r.CheckParts), TrialEvery: r.TrialEvery,
		}
	}
	return out
}

func (p *Popcan) putPlan(ctx context.Context, thing string, x BackupPlan) error {
	ids, _ := json.Marshal(x.Places)
	r := x.Rules
	var sound int64
	if x.Sound {
		sound = 1
	}
	return p.q.BackupPlanPut(ctx, db.BackupPlanPutParams{
		Thing: thing, Preset: x.Preset, Cron: x.Schedule, KeepLast: int64(r.Keep.Last), KeepDaily: int64(r.Keep.Daily), KeepWeekly: int64(r.Keep.Weekly),
		KeepMonthly: int64(r.Keep.Monthly), CheckEvery: r.CheckEvery, CheckParts: int64(r.CheckParts), TrialEvery: r.TrialEvery, Places: string(ids), Sound: sound,
	})
}

func (p *Popcan) SetPlan(ctx context.Context, in BackupPlanChange) (BackupPlan, error) {
	return p.setPlan(ctx, ThingPopcan, in)
}

func (p *Popcan) SetPhonePlan(ctx context.Context, in BackupPlanChange) (BackupPlan, error) {
	return p.setPlan(ctx, ThingPhone, in)
}

func (p *Popcan) setPlan(ctx context.Context, thing string, in BackupPlanChange) (BackupPlan, error) {
	if thing == ThingPhone {
		// The phone is off while it is backed up, so that always goes here first.
		if in.Schedule = ""; !slices.Contains(in.Places, places.Here) {
			return BackupPlan{}, ErrInvalid
		}
	} else if _, err := cron.Parse(in.Schedule); err != nil {
		return BackupPlan{}, ErrInvalid
	}
	if (in.Preset == presetOwn) != (in.Rules != nil) || len(in.Places) == 0 {
		return BackupPlan{}, ErrInvalid
	}
	x := BackupPlan{Preset: in.Preset, Schedule: in.Schedule}
	for _, pl := range p.book.List() {
		if slices.Contains(in.Places, pl.ID) {
			x.Places = append(x.Places, pl.ID)
		}
	}
	if len(x.Places) != len(in.Places) {
		return BackupPlan{}, ErrInvalid
	}
	if in.Rules != nil {
		x.Rules = *in.Rules
		if x.Rules.CheckEvery != "" && x.Rules.CheckParts < 1 {
			return BackupPlan{}, ErrInvalid
		}
	}
	if in.Sound != nil {
		if x.Sound = *in.Sound; x.Sound && thing != ThingPopcan {
			return BackupPlan{}, ErrInvalid
		}
	}
	p.plans.Lock()
	defer p.plans.Unlock()
	if in.Sound == nil {
		before, err := p.planOf(ctx, thing)
		if err != nil {
			return BackupPlan{}, err
		}
		x.Sound = before.Sound
	}
	if err := p.usePlaces(ctx, thing, x); err != nil {
		return BackupPlan{}, err
	}
	p.kick()
	return p.planOf(ctx, thing)
}

// usePlaces stores the plan. A place that is new in it gets the newest backup, and one that left it waits for none.
func (p *Popcan) usePlaces(ctx context.Context, thing string, x BackupPlan) error {
	before, err := p.planOf(ctx, thing)
	if err != nil {
		return err
	}
	if err := p.putPlan(ctx, thing, x); err != nil {
		return err
	}
	areas, err := p.areas(ctx)
	if err != nil {
		return err
	}
	for _, a := range areas {
		if a.Thing != thing || a.Old != 0 || slices.Contains(x.Places, a.Place) {
			continue
		}
		waiting, err := p.q.BackupSpotsWaiting(ctx, a.ID)
		if err != nil {
			return err
		}
		for _, id := range waiting {
			if _, err := p.q.BackupSpotDelete(ctx, db.BackupSpotDeleteParams{BackupID: id, AreaID: a.ID}); err != nil {
				return err
			}
		}
	}
	for _, id := range x.Places {
		if !slices.Contains(before.Places, id) {
			if err := p.bringNewest(ctx, thing, id); err != nil {
				return err
			}
		}
	}
	return nil
}

func due(every string, last int64, now time.Time) bool {
	switch every {
	case everyWeek:
		return now.Sub(time.UnixMilli(last)) >= 6*24*time.Hour
	case everyMonth:
		return now.Sub(time.UnixMilli(last)) >= 27*24*time.Hour
	}
	return false
}

// keepers says which backups stay: the newest ones, and the newest of each of so many days, weeks and months in which
// there is one. all has the newest first. The newest always stays.
func keepers(all []time.Time, k BackupKeep) []bool {
	keep := make([]bool, len(all))
	rule := func(n int, in func(time.Time) string) {
		last := ""
		for i, t := range all {
			if n == 0 {
				return
			}
			if at := in(t); at != last {
				keep[i], last, n = true, at, n-1
			}
		}
	}
	for i := range all {
		keep[i] = i == 0 || i < k.Last
	}
	rule(k.Daily, func(t time.Time) string { return t.Format(time.DateOnly) })
	rule(k.Weekly, func(t time.Time) string {
		y, w := t.ISOWeek()
		return strconv.Itoa(y) + "-" + strconv.Itoa(w)
	})
	rule(k.Monthly, func(t time.Time) string { return t.Format("2006-01") })
	return keep
}
