package backup

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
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

func (p *Popcan) Plan(ctx context.Context) (BackupPlan, error) {
	out := BackupPlan{Preset: presetLight, Schedule: defaultCron, Places: []string{places.Here}, Rules: RulesLight, Light: RulesLight, Full: RulesFull}
	r, err := p.q.BackupPlanGet(ctx, ThingPopcan)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return BackupPlan{}, err
	}
	out.Preset, out.Schedule = r.Preset, r.Cron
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
		out.Rules = RulesFull
	case presetOff:
		out.Rules = BackupRules{}
	default:
		out.Rules = BackupRules{
			Keep:       BackupKeep{Last: int(r.KeepLast), Daily: int(r.KeepDaily), Weekly: int(r.KeepWeekly), Monthly: int(r.KeepMonthly)},
			CheckEvery: r.CheckEvery, CheckParts: int(r.CheckParts), TrialEvery: r.TrialEvery,
		}
	}
	return out, nil
}

func (p *Popcan) putPlan(ctx context.Context, x BackupPlan) error {
	ids, _ := json.Marshal(x.Places)
	r := x.Rules
	return p.q.BackupPlanPut(ctx, db.BackupPlanPutParams{
		Thing: ThingPopcan, Preset: x.Preset, Cron: x.Schedule, KeepLast: int64(r.Keep.Last), KeepDaily: int64(r.Keep.Daily), KeepWeekly: int64(r.Keep.Weekly),
		KeepMonthly: int64(r.Keep.Monthly), CheckEvery: r.CheckEvery, CheckParts: int64(r.CheckParts), TrialEvery: r.TrialEvery, Places: string(ids),
	})
}

func (p *Popcan) SetPlan(ctx context.Context, in BackupPlanChange) (BackupPlan, error) {
	if _, err := cron.Parse(in.Schedule); err != nil {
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
	p.plans.Lock()
	defer p.plans.Unlock()
	if err := p.usePlaces(ctx, x); err != nil {
		return BackupPlan{}, err
	}
	p.kick()
	return p.Plan(ctx)
}

// usePlaces stores the plan. A place that is new in it gets the newest backup, and one that left it waits for none.
func (p *Popcan) usePlaces(ctx context.Context, x BackupPlan) error {
	before, err := p.Plan(ctx)
	if err != nil {
		return err
	}
	if err := p.putPlan(ctx, x); err != nil {
		return err
	}
	areas, err := p.areas(ctx)
	if err != nil {
		return err
	}
	for _, a := range areas {
		if a.Old != 0 || slices.Contains(x.Places, a.Place) {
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
			if err := p.bringNewest(ctx, id); err != nil {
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
