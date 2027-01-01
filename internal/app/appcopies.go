package app

import (
	"context"
	"database/sql"
	"errors"
	"net/netip"
	"time"

	"github.com/popcan-app/popcan/internal/backup"
	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/engine/restic"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/machines/copies"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	copiesEvery = time.Minute
	// copyAgain is the rest after a planned copy that was not made.
	copyAgain = 6 * time.Hour
)

func resticBy(r engine.Runner) engine.Engine { return restic.New(r) }

// appCopier keeps the copies of server apps with the other backups. Without one there are none.
func (a *App) appCopier() serverapps.Copier {
	if a.Surfaces.Own == nil {
		return nil
	}
	a.Surfaces.Own.SetApps(a.appWish)
	return appCopies{a.Surfaces.Own, a.tellAppTrial}
}

// appWish is what the plan that holds for an app says about its copies.
func (a *App) appWish(ctx context.Context, app string) backup.AppWish {
	if spec.IsBucket(app) {
		b, ok := a.bucketKept(ctx, app)
		if !ok {
			return backup.AppWish{}
		}
		w := a.appWish(ctx, b.App)
		w.With = b.App
		return w
	}
	row, err := a.Store.Q.ServerAppGet(ctx, app)
	if err != nil {
		return backup.AppWish{}
	}
	r, err := a.Store.Q.ServerAppPlanGet(ctx, db.ServerAppPlanGetParams{App: app, Hash: row.Plan})
	if err != nil {
		return backup.AppWish{}
	}
	p, err := spec.Decode([]byte(r.Plan))
	if err != nil {
		return backup.AppWish{}
	}
	return wishOf(p.Copies)
}

func wishOf(c spec.Copies) backup.AppWish {
	return backup.AppWish{When: c.When, Keep: backup.BackupKeep{Daily: c.Daily, Weekly: c.Weekly, Monthly: c.Monthly}, Places: c.Places}
}

type appCopies struct {
	own *backup.Popcan
	// tell is about a copy that did not come back in a trial.
	tell func(ctx context.Context, app string)
}

func (a *App) tellAppTrial(ctx context.Context, app string) {
	title := app
	if row, err := a.Store.Q.ServerAppGet(ctx, app); err == nil {
		title = row.Title
	}
	_, err := a.Surfaces.Inbox.Post(ctx, inbox.Message{
		Kind: inbox.KindInfo, Source: "system", Sender: "Server apps", SenderKey: "server-apps:" + app, Title: "A copy of " + textcap.Quote(title, 80) + " did not come back in a trial",
		Body: "Popcan puts the newest copy of each app back once a month to see whether it would work, beside the app and without a network. This time it did not. The app itself is as it was. Make a new copy and look at it.", Push: inbox.PushFailure,
	})
	if err != nil {
		a.Log.Warn("the owner was not told about a trial", "app", app, "err", err)
	}
}

func (c appCopies) Trial(ctx context.Context, app string) string { return c.own.AppTrial(ctx, app) }

func (c appCopies) Try(ctx context.Context, rt run.Runtime, app string, placement int64, job, id string) error {
	by, err := c.bringer(ctx, rt, app, placement, job, id)
	if err != nil {
		return err
	}
	return copyFault(ctx, c.own.TryApp(ctx, app, id, by))
}

func (c appCopies) Tried(ctx context.Context, app, id string, err error) error {
	if err != nil && backup.TroubleOf(err) == backup.TroubleInterrupted {
		return nil
	}
	if err != nil && !errors.Is(err, run.ErrDisk) {
		c.tell(ctx, app)
	}
	return c.own.AppTried(ctx, app, id, err)
}

func (c appCopies) LastTrial(ctx context.Context, app string) serverapps.CopyTrial {
	done, works := c.own.AppLastTrial(ctx, app)
	switch {
	case !done:
		return serverapps.TrialNone
	case works:
		return serverapps.TrialWorks
	}
	return serverapps.TrialFails
}

func visitor(rt run.Runtime, app string, placement int64, job string, dumped bool, size int64) (engine.Visitor, error) {
	c, err := run.CopiesOf(rt)
	if err != nil {
		return engine.Visitor{}, err
	}
	at, far := copies.Here, false
	if x, ok := rt.(interface{ Address() netip.Addr }); ok {
		at, far = x.Address(), true
	}
	open := func(v engine.Visit) run.Vault {
		return run.Vault{Run: v.Run, Password: v.Password.Open(), Hint: v.Hint, Tags: v.Tags, At: v.At, Snapshot: v.Snapshot, Dumped: dumped, Size: max(size, 0)}
	}
	heard := func(said func(engine.Progress)) func(devices.Fetched) {
		return func(f devices.Fetched) {
			if said != nil {
				said(engine.Progress{Bytes: f.Bytes, TotalBytes: f.Total, Files: -1})
			}
		}
	}
	return engine.Visitor{
		Address: at,
		Save: func(ctx context.Context, v engine.Visit, said func(engine.Progress)) (engine.Snapshot, error) {
			s, err := c.Save(ctx, app, placement, open(v), heard(said))
			if err == nil && s.Unread > 0 {
				err = engine.ErrPartly
			}
			return engine.Snapshot{ID: s.Snapshot, At: v.At, Files: s.Files, Size: s.Size, Unread: s.Unread, Tags: v.Tags}, faultOf(err, far)
		},
		Bring: func(ctx context.Context, v engine.Visit, said func(engine.Progress)) error {
			return faultOf(c.Bring(ctx, app, placement, job, open(v), heard(said)), far)
		},
	}, nil
}

// faultOf is an error of the machine of the app for the backups. What another machine says about the area is only its word.
func faultOf(err error, far bool) error {
	switch {
	case err == nil, errors.Is(err, engine.ErrPartly):
		return err
	case errors.Is(err, run.ErrDisk):
		return errors.Join(engine.ErrElsewhere, engine.ErrNoSpace, err)
	case errors.Is(err, run.ErrUnavailable):
		return errors.Join(engine.ErrElsewhere, engine.ErrInterrupted, err)
	case far, errors.Is(err, run.ErrPlacement), errors.Is(err, run.ErrDatabase), errors.Is(err, run.ErrState), errors.Is(err, run.ErrNotFound):
		return errors.Join(engine.ErrElsewhere, err)
	}
	return err
}

// copyFault is an error of the backups for the jobs of the apps.
func copyFault(ctx context.Context, err error) error {
	switch {
	case err == nil:
		return nil
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, run.ErrDisk), errors.Is(err, run.ErrUnavailable), errors.Is(err, run.ErrPlacement), errors.Is(err, run.ErrAway):
		return err
	case errors.Is(err, run.ErrGone):
		return errors.Join(serverapps.ErrNoData, err)
	case errors.Is(err, engine.ErrPlaceGone):
		return errors.Join(serverapps.ErrPlaceAway, err)
	case errors.Is(err, backup.ErrNotFound):
		return errors.Join(serverapps.ErrNotFound, err)
	case errors.Is(err, backup.ErrInvalid):
		return errors.Join(serverapps.ErrInvalid, err)
	case backup.TroubleOf(err) == backup.TroubleNoSpace:
		return errors.Join(run.ErrDisk, err)
	}
	return errors.Join(serverapps.ErrCopy, err)
}

func (c appCopies) Save(ctx context.Context, rt run.Runtime, o serverapps.CopyOrder, said func(devices.Fetched)) (serverapps.ServerAppCopy, error) {
	by, err := visitor(rt, o.App, o.Placement, "", o.Mode == serverapps.CopyLive, 0)
	if err != nil {
		return serverapps.ServerAppCopy{}, err
	}
	if o.Mode == serverapps.CopyWarm {
		return serverapps.ServerAppCopy{}, copyFault(ctx, c.own.WarmApp(ctx, o.App, by, fetched(said)))
	}
	by = begun(by, o.Begins)
	x, err := c.own.SaveApp(ctx, backup.AppOrder{ID: o.ID, App: o.App, Plan: o.Plan, Images: o.Images, Tree: o.Tree, Trigger: string(o.Trigger), Days: o.Days}, by, fetched(said))
	if err != nil {
		return serverapps.ServerAppCopy{}, copyFault(ctx, err)
	}
	return whole(o, x)
}

// begun calls begins before by reads the app. The backups ask by only once it is their turn.
func begun(by engine.Visitor, begins func(ctx context.Context) error) engine.Visitor {
	if begins == nil {
		return by
	}
	save := by.Save
	by.Save = func(ctx context.Context, v engine.Visit, said func(engine.Progress)) (engine.Snapshot, error) {
		if err := begins(ctx); err != nil {
			return engine.Snapshot{}, errors.Join(engine.ErrElsewhere, err)
		}
		return save(ctx, v, said)
	}
	return by
}

// whole refuses the copy of an update or of an app that is put away that has not all of the data: going back would delete the rest.
func whole(o serverapps.CopyOrder, x backup.AppCopy) (serverapps.ServerAppCopy, error) {
	if (o.Whole || o.Trigger == serverapps.CopyBeforeUpdate) && x.Unread > 0 {
		return serverapps.ServerAppCopy{}, serverapps.ErrCopy
	}
	return copyOf(x), nil
}

func fetched(said func(devices.Fetched)) func(engine.Progress) {
	return func(p engine.Progress) { said(devices.Fetched{Bytes: max(p.Bytes, 0), Total: max(p.TotalBytes, 0)}) }
}

func (c appCopies) Bring(ctx context.Context, rt run.Runtime, app string, placement int64, job, id string, said func(devices.Fetched)) error {
	by, err := c.bringer(ctx, rt, app, placement, job, id)
	if err != nil {
		return err
	}
	return copyFault(ctx, c.own.BringApp(ctx, app, id, by, fetched(said)))
}

func (c appCopies) bringer(ctx context.Context, rt run.Runtime, app string, placement int64, job, id string) (engine.Visitor, error) {
	x, err := c.own.App(ctx, app, id)
	if err != nil {
		return engine.Visitor{}, copyFault(ctx, err)
	}
	return visitor(rt, app, placement, job, false, x.Size)
}

func copyOf(x backup.AppCopy) serverapps.ServerAppCopy {
	out := serverapps.ServerAppCopy{
		ID: x.ID, Created: x.Created, Trigger: serverapps.CopyTrigger(x.Trigger), Status: x.Status, Error: string(x.Error), Size: x.Size, Unread: x.Unread, Plan: x.Plan,
		Images: x.Images, Tree: x.Tree, Places: []string{}, Waiting: append([]string{}, x.Waiting...),
	}
	for _, s := range x.Places {
		if s.State == "done" || s.State == "kept" {
			out.Places = append(out.Places, s.Place)
		}
	}
	if !x.Until.IsZero() {
		out.Until = x.Until.Unix()
	}
	return out
}

func (c appCopies) List(ctx context.Context, app string) (serverapps.ServerAppCopies, error) {
	st, err := c.own.AppCopies(ctx, app)
	if err != nil {
		return serverapps.ServerAppCopies{}, err
	}
	out := serverapps.ServerAppCopies{Copies: offered(st.Copies), Plan: serverapps.ServerAppCopyPlan{Preset: st.Plan.Preset, Places: st.Plan.Places}, Problem: st.Problem}
	if _, shared := spec.SharedIn(app); !shared && !spec.IsBucket(app) {
		out.First = string(st.First)
	}
	if out.Plan.Preset == "own" {
		out.Plan.Preset = "light"
		if k := st.Plan.Rules.Keep; k.Daily > st.Plan.Light.Keep.Daily || k.Weekly > st.Plan.Light.Keep.Weekly || k.Monthly > st.Plan.Light.Keep.Monthly {
			out.Plan.Preset = "full"
		}
	}
	return out, nil
}

func offered(all []backup.AppCopy) []serverapps.ServerAppCopy {
	out := []serverapps.ServerAppCopy{}
	for _, x := range all {
		if !liesNowhere(x) {
			out = append(out, copyOf(x))
		}
	}
	return out
}

func (c appCopies) SetPlan(ctx context.Context, app string, in serverapps.ServerAppCopyPlan) error {
	return copyFault(ctx, c.own.SetAppPlan(ctx, app, in.Preset, in.Places))
}

func (c appCopies) Delete(ctx context.Context, app, id string) error {
	return copyFault(ctx, c.own.DeleteApp(ctx, app, id))
}

func (c appCopies) Shared(ctx context.Context) ([]string, error) { return c.own.Shared(ctx) }

func (c appCopies) RoomFor(ctx context.Context, app string) int64 { return c.own.RoomFor(ctx, app) }

func (c appCopies) KeepTurn(ctx context.Context) (context.Context, func()) {
	return c.own.KeepTurn(ctx)
}

func (c appCopies) Forget(ctx context.Context, app string) error { return c.own.ForgetApp(ctx, app) }

func (c appCopies) PutAway(ctx context.Context, q *db.Queries, app, name string, places []string) (string, error) {
	return c.own.PutAwayApp(ctx, q, app, name, places)
}

func (c appCopies) TakeBack(ctx context.Context, q *db.Queries, name, app, plan string) error {
	return c.own.TakeBackApp(ctx, q, name, app, plan)
}

// planCopies orders the copies the plans want, while the part is on.
func (a *App) planCopies(ctx context.Context, m *serverapps.Manager) {
	tried, came := map[string]time.Time{}, map[string]time.Time{}
	t := time.NewTicker(copiesEvery)
	defer t.Stop()
	for {
		known := false
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-a.serverSide.comes:
			known = true
		}
		if err := a.appsOnForLost(ctx, a.Surfaces.Own, a.appWord); err != nil {
			a.Log.Warn("server apps are not turned on for those of the other server yet", "err", err)
		}
		if !a.serverAppsOn(ctx) {
			continue
		}
		a.bringAppsOnce(ctx, a.Surfaces.Own, m, a.appWord, came)
		if !known {
			a.planCopiesOnce(ctx, m, tried)
			if err := a.tellUnkept(ctx); err != nil {
				a.Log.Warn("the owner was not told which shared folders are in no backup", "err", err)
			}
		}
	}
}

// appsCome wakes the clock: more is known of the apps of the other server.
func (a *App) appsCome(context.Context) {
	select {
	case a.serverSide.comes <- struct{}{}:
	default:
	}
}

// appsOnForLost turns server apps on when one of the other server is to come back here. It does that only where nobody
// ever chose: a restore on another server leaves no choice behind, and one the owner made since stays.
func (a *App) appsOnForLost(ctx context.Context, own lostStore, says func(ctx context.Context, app string) appWord) error {
	if a.serverAppsOn(ctx) {
		return nil
	}
	for app := range own.ArrivingApps(ctx) {
		row, err := a.Store.Q.ServerAppGet(ctx, app)
		if err != nil || row.Machine != "" || serverapps.State(row.State) == serverapps.Removed || says(ctx, app) != wordFree {
			continue
		}
		if _, err := a.Store.Q.GetSetting(ctx, serverapps.Setting); !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		return a.appsOn(ctx)
	}
	return nil
}

func (a *App) appsOn(ctx context.Context) error {
	if a.serverAppsOn(ctx) {
		return nil
	}
	return a.Settings.Set(ctx, serverapps.Setting, "true")
}

// bringAppsOnce puts the apps of the server this one follows back, once its machine said that they are not there. Those on
// other machines stay where they are. One that nobody decided about waits without a rest, and a removed one for its
// owner. One the owner left does not come, also when its copy was found later.
func (a *App) bringAppsOnce(ctx context.Context, own lostStore, m appBringer, says func(ctx context.Context, app string) appWord, tried map[string]time.Time) {
	left := own.ArrivingApps(ctx)
	waits := a.bringShared(ctx, own, m, left, tried)
	for app, id := range left {
		if spec.IsBucket(app) {
			// It comes with its app.
			if err := own.AppArrived(app); err != nil {
				a.Log.Warn("the files of an app are still waited for", "err", err)
			}
			continue
		}
		if _, shared := spec.SharedIn(app); shared || waits && a.usesShared(ctx, app) {
			continue
		}
		row, err := a.Store.Q.ServerAppGet(ctx, app)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			continue
		}
		state := serverapps.State(row.State)
		word := says(ctx, app)
		if err == nil && row.Machine == "" && state != serverapps.Running && word != wordLeft {
			at, rests := tried[app]
			if state == serverapps.Removed || rests && time.Since(at) < copyAgain || word == wordNone {
				continue
			}
			if _, err := m.BringBack(ctx, app, id); !errors.Is(err, serverapps.ErrThere) {
				if !passes(err) {
					tried[app] = time.Now()
				}
				if err != nil && !errors.Is(err, serverapps.ErrBusy) {
					a.Log.Warn("a server app of the other server is not brought back yet", "app", app, "err", err)
				}
				continue
			}
		}
		if err := own.AppArrived(app); err != nil {
			a.Log.Warn("a server app may be brought back twice", "app", app, "err", err)
		}
	}
}

func (a *App) planCopiesOnce(ctx context.Context, m *serverapps.Manager, tried map[string]time.Time) {
	a.planSharedOnce(ctx, m, tried)
	all, err := a.Store.Q.ServerAppList(ctx)
	if err != nil {
		return
	}
	for _, x := range all {
		if at, ok := tried[x.ID]; ok && time.Since(at) < copyAgain || x.Plan == "" {
			continue
		}
		due, err := a.Surfaces.Own.AppDue(ctx, x.ID, time.Unix(x.CreatedAt, 0))
		if err != nil || !due {
			continue
		}
		if _, err := m.CopyByPlan(ctx, x.ID); err == nil {
			tried[x.ID] = time.Now()
		}
	}
}
