package serverapps

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

func putAwayPart() part {
	truth := slices.Index(Steps[PutAway], StepSwitch)
	return part{
		heavy:   true,
		perform: func(ctx context.Context, w *work) error { return w.putAway(ctx) },
		failed:  func(w *work, _ error) (bool, *outcome) { return w.step != StepCheck, nil },
		undo: func(ctx context.Context, w *work) (*outcome, error) {
			err := w.m.at(ctx, "back", "during")
			if err == nil && slices.Contains(w.d.Beside, w.id) {
				if err := w.dropBeside(ctx); err != nil {
					w.m.warn(ctx, "what a proof brought stays beside the app", w.app, err)
				}
			}
			if err != nil || !w.d.Copy.Halted || !w.d.Wanted {
				return nil, err
			}
			err = w.start(ctx, w.d.Plan)
			return w.became(err, true), err
		},
		canStop: func(step Step) bool { return slices.Index(Steps[PutAway], step) <= truth },
		truth:   StepSwitch,
	}
}

func (w *work) putAway(ctx context.Context) error {
	switch w.step {
	case StepCheck:
		if err := w.awayCheck(ctx); err != nil {
			return err
		}
	case StepWarm:
		if err := w.awayWarm(ctx); err != nil {
			return err
		}
	case StepCopy:
		return w.lastCopy(ctx)
	case StepProve:
		return w.proveLast(ctx)
	case StepSwitch:
		return w.fold(ctx)
	case StepRemove:
		if err := w.leaveMachine(ctx); err != nil {
			return err
		}
	case StepSweep:
		return w.sweep(ctx)
	}
	return w.m.at(ctx, w.step, "during")
}

// awayCheck looks for the room of the copy, and of the proof beside the app, before anything stops.
func (w *work) awayCheck(ctx context.Context) error {
	if w.d.Away.Kept != "" {
		return w.stillGone(ctx)
	}
	st, err := w.look(ctx)
	if err != nil {
		return err
	}
	if st == nil {
		return ErrNoData
	}
	_, fits, err := w.m.awayNeeds(ctx, w.app, st.Disk)
	if err != nil {
		return err
	}
	if disk := w.m.o.Room(ctx, w.d.Machine).Disk; !w.d.Away.AsIs && disk > 0 && st.Disk > disk {
		fits = false
	}
	if !fits {
		return run.ErrDisk
	}
	return nil
}

// stillGone refuses an earlier copy as the last one when the data of the app is there again: it is newer, and would go.
func (w *work) stillGone(ctx context.Context) error {
	if gone, err := lost(ctx, w.m.o.Store.Q, w.d.Machine); err != nil || gone {
		return err
	}
	if st, err := w.look(ctx); err != nil || st != nil {
		return firstOf(err, ErrState)
	}
	return nil
}

// ranWith is the plan as the machine has it, and whether the app runs.
func (w *work) ranWith(ctx context.Context) (spec.Plan, bool, error) {
	p, err := w.plan(ctx, w.d.Plan)
	if err != nil {
		return p, false, err
	}
	st, err := w.look(ctx)
	if err != nil || st == nil {
		return p, false, err
	}
	return p.Keeping(st.Kept), slices.Contains([]run.State{run.Starting, run.Healthy, run.Failing}, st.State), nil
}

func (w *work) awayWarm(ctx context.Context) error {
	if w.d.Away.Kept != "" {
		return nil
	}
	p, runs, err := w.ranWith(ctx)
	if err != nil || !runs {
		return err
	}
	return w.copied(ctx, w.order(p, w.d.Plan, CopyByHand, CopyWarm, 0))
}

func (w *work) lastCopy(ctx context.Context) error {
	if kept := w.d.Away.Kept; kept != "" {
		w.d.Copy.Made = kept
		if err := w.save(ctx); err != nil {
			return err
		}
		return w.m.at(ctx, w.step, "during")
	}
	if err := w.name(ctx); err != nil {
		return err
	}
	p, runs, err := w.ranWith(ctx)
	if err != nil {
		return err
	}
	if err := w.m.at(ctx, w.step, "during"); err != nil {
		return err
	}
	o, stop := w.order(p, w.d.Plan, CopyByHand, CopyCold, 0), w.halted
	o.Whole = !w.d.Away.AsIs
	if !runs && !w.d.Copy.Halted {
		stop = func(context.Context) error { return nil }
	}
	done, err := w.inTurn(ctx, &o, runs && !w.d.Copy.Halted, stop)
	if err != nil {
		return err
	}
	return done(w.copied(ctx, o))
}

// proveLast puts the copy back beside the app, which still has its data. Only the owner's word lets one through that does
// not come back.
func (w *work) proveLast(ctx context.Context) error {
	if w.d.Away.Kept != "" {
		return w.m.at(ctx, w.step, "during")
	}
	if err := w.lies(ctx); err != nil {
		return err
	}
	if err := w.dropBeside(ctx); err != nil {
		return err
	}
	err := copyErr(ctx, w.call(ctx, func(rt run.Runtime) error {
		return w.m.o.Copier.Bring(ctx, rt, w.app, w.d.Placement, w.beside(), w.d.Copy.Made, w.moved)
	}))
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err := w.m.at(ctx, w.step, "during"); err != nil {
		return err
	}
	if err != nil {
		if !w.d.Away.AsIs || errors.Is(err, errOff) || errors.Is(err, errAway) || errors.Is(err, run.ErrPlacement) {
			return err
		}
		w.m.warn(ctx, "a server app is put away with a copy that did not come back whole", w.app, err)
	}
	w.d.Away.Proved = err == nil
	if err := w.dropBeside(ctx); err != nil {
		return err
	}
	return w.save(ctx)
}

// fold takes the app out of all lists in one step. From here on it is an app that was put away, and its copies are under
// a name of their own.
func (w *work) fold(ctx context.Context) error {
	if w.d.Away.Kept != "" {
		if err := w.stillGone(ctx); err != nil {
			return err
		}
	}
	c, err := w.m.copyOf(ctx, w.app, w.d.Copy.Made)
	if errors.Is(err, ErrNotFound) {
		err = ErrCopy
	}
	if err != nil {
		return err
	}
	p, err := w.plan(ctx, w.d.Plan)
	if err != nil {
		return err
	}
	a := w.d.Away
	err = w.m.o.Store.Tx(ctx, func(q *db.Queries) error {
		j, err := q.ServerJobGet(ctx, w.id)
		if err != nil {
			return err
		}
		if j.Stopping == 1 {
			return errStopped
		}
		k, err := keptOf(ctx, q, w.app, p, w.m.o.Now().Unix())
		if err != nil {
			return err
		}
		if err := endWays(ctx, q, w.app); err != nil {
			return err
		}
		if err := w.m.at(ctx, w.step, "during"); err != nil {
			return err
		}
		if k.Copies, err = w.m.o.Copier.PutAway(ctx, q, w.app, spec.AwayOf(a.ID), k.Places); err != nil {
			return err
		}
		b, err := json.Marshal(k)
		if err != nil {
			return err
		}
		proved := int64(0)
		if a.Proved {
			proved = 1
		}
		was := w.d.Was
		if was == Starting {
			was = Running
		}
		now := w.m.o.Now()
		if err := q.ServerAppAwayPut(ctx, db.ServerAppAwayPutParams{
			ID: a.ID, App: w.app, Title: k.App.Title, Machine: w.d.Machine, Plan: k.App.Plan, Was: string(was), Code: k.App.Code, Copy: c.ID, CopiedAt: c.Created, Proved: proved,
			Size: c.Size, PutAt: now.Unix(), Days: a.Days, Until: awayUntil(now, a.Days), Way: wayOut, Job: w.id, Kept: string(b),
		}); err != nil {
			return err
		}
		if err := takeRows(ctx, q, w.app, a.ID); err != nil {
			return err
		}
		_, err = q.ServerJobStep(ctx, db.ServerJobStepParams{Step: string(StepRemove), Data: w.d.encode(), ID: w.id})
		return err
	})
	if err != nil {
		return err
	}
	w.m.forgetOpenings(w.app)
	w.m.ring()
	return nil
}

// keptOf reads all rows of an app but its secrets.
func keptOf(ctx context.Context, q *db.Queries, app string, p spec.Plan, now int64) (awayKept, error) {
	k := awayKept{People: []string{}, Logins: map[string]string{}, Joined: map[string]int64{}, Places: p.Copies.Places}
	var errs [10]error
	k.App, errs[0] = found(q.ServerAppGet(ctx, app))
	var all []db.ServerAppPlan
	all, errs[1] = q.ServerAppPlansAll(ctx, app)
	for _, x := range all {
		if x.ApprovedAt > 0 {
			k.Plans = append(k.Plans, x)
		}
	}
	k.People, errs[2] = q.PersonsOfApp(ctx, app)
	k.Recipe, errs[3] = some(q.ServerAppRecipeGet(ctx, app))
	k.Setup, errs[4] = some(q.ServerAppSetupGet(ctx, app))
	if k.Setup != nil && k.Setup.EndedAt == 0 {
		k.Setup.EndedAt = now
	}
	k.Cookies, errs[5] = q.DoorCookies(ctx, app)
	k.Paths, errs[6] = q.DoorPaths(ctx, app)
	k.SignIn, errs[7] = some(q.ServerAppSignInGet(ctx, app))
	k.Settings, errs[8] = q.ServerAppSettingsOf(ctx, app)
	k.Ports, errs[9] = q.ServerAppPagePortsOf(ctx, app)
	logins, err := q.PersonLoginsOfApp(ctx, app)
	for _, l := range logins {
		k.Logins[l.Person], k.Joined[l.Person] = l.Login, l.GoodAt
	}
	return k, errors.Join(errors.Join(errs[:]...), err)
}

// endWays closes every way back of an app. What a move left on another machine is deleted soon.
func endWays(ctx context.Context, q *db.Queries, app string) error {
	ways, err := q.WaysBackOf(ctx, thingPrefix+app)
	if err != nil {
		return err
	}
	for _, r := range ways {
		if r.Kind == WayUpdate {
			if _, err := q.WayBackDelete(ctx, r.Job); err != nil {
				return err
			}
		}
	}
	_, err = q.WaysBackEnd(ctx, thingPrefix+app)
	return err
}

// takeRows moves the secrets of an app to one that was put away and deletes the app. The entries of the Stash stay as they are.
func takeRows(ctx context.Context, q *db.Queries, app, id string) error {
	mine, err := q.ServerAppSecrets(ctx, app)
	if err != nil {
		return err
	}
	for _, x := range mine {
		if err := q.ServerAppAwaySecretPut(ctx, db.ServerAppAwaySecretPutParams{Away: id, Name: x.Name, Secret: x.Secret}); err != nil {
			return err
		}
	}
	if err := handBuckets(ctx, q, app, spec.AwayOf(id)); err != nil {
		return err
	}
	logins, err := q.PersonLoginsOfApp(ctx, app)
	if err != nil {
		return err
	}
	for _, x := range logins {
		if err := q.ServerAppAwaySecretPut(ctx, db.ServerAppAwaySecretPutParams{Away: id, Person: x.Person, Secret: x.Secret}); err != nil {
			return err
		}
	}
	if _, err := q.ServerAppRecipeDelete(ctx, app); err != nil {
		return err
	}
	if _, err := q.ServerAppSetupDelete(ctx, app); err != nil {
		return err
	}
	if err := errors.Join(q.ServerAppSecretsClear(ctx, app), q.PersonLoginsClear(ctx, app)); err != nil {
		return err
	}
	_, err = q.ServerAppDelete(ctx, app)
	return err
}

// handBuckets gives the buckets of an app and its key to another name. Another app that is installed under the old one
// finds none of its files.
func handBuckets(ctx context.Context, q *db.Queries, from, to string) error {
	if _, err := q.StorageBucketsHand(ctx, db.StorageBucketsHandParams{After: to, Before: from}); err != nil {
		return err
	}
	_, err := q.StorageKeysHand(ctx, db.StorageKeysHandParams{After: to, Before: from})
	return err
}

// leaveMachine deletes the folders of the app and what lies beside its buckets, which stay. It does not give up: an app
// installed later under this name would find them and go on with them.
func (w *work) leaveMachine(ctx context.Context) error {
	for told := false; ; told = true {
		if gone, err := lost(ctx, w.m.o.Store.Q, w.d.Machine); err != nil {
			return err
		} else if gone {
			return nil
		}
		err := w.m.o.Files.Remove(ctx, w.app)
		if err == nil || errors.Is(err, ErrNotFound) {
			err = w.wipe(ctx)
		}
		if err == nil {
			err = w.m.dropAllBeside(ctx, spec.AwayOf(w.d.Away.ID))
		}
		if err == nil || ctx.Err() != nil || errors.Is(err, errOff) {
			return firstOf(ctx.Err(), err)
		}
		if !told {
			w.m.warn(ctx, "the folders of a server app that was put away are still there", w.app, err)
		}
		if err := w.m.wait(ctx, retryEvery); err != nil {
			return err
		}
	}
}

// portsAgain gives an app and its pages the ports they had, and others where somebody has them now.
func portsAgain(ctx context.Context, q *db.Queries, app string, port int64, k awayKept) error {
	taken, err := takenPorts(ctx, q)
	if err != nil {
		return err
	}
	if port > 0 && !taken[port] {
		if _, err := q.ServerAppPortSet(ctx, db.ServerAppPortSetParams{Port: port, ID: app}); err != nil {
			return err
		}
	}
	for _, x := range k.Ports {
		if !taken[x.Port] {
			if err := q.ServerAppPagePortPut(ctx, db.ServerAppPagePortPutParams{App: app, Service: x.Service, Port: x.Port}); err != nil {
				return err
			}
		}
	}
	if p := k.runs(); p != nil {
		return givePorts(ctx, q, app, p.plan)
	}
	return nil
}

// doorMost is more than the door ever learns of an app.
const doorMost = 10000

// unfold makes the rows of the app again. It is removed until its data is back.
func (m *Manager) unfold(ctx context.Context, q *db.Queries, a db.ServerAppsAway, k awayKept, machine string) error {
	if row, err := some(q.ServerAppGet(ctx, a.App)); err != nil || row != nil {
		return firstOf(err, ErrThere)
	}
	r := k.App
	r.Machine, r.Wanted, r.State, r.Code, r.Since, r.InnerHost, r.Address = machine, 0, string(Removed), "", m.o.Now().Unix(), "", ""
	port := r.Port
	r.Port = 0
	if err := q.ServerAppPutBack(ctx, db.ServerAppPutBackParams(r)); err != nil {
		return err
	}
	for _, x := range k.Plans {
		if err := q.ServerAppPlanPutBack(ctx, db.ServerAppPlanPutBackParams(x)); err != nil {
			return err
		}
	}
	if err := portsAgain(ctx, q, a.App, port, k); err != nil {
		return err
	}
	for _, person := range k.People {
		if at, err := some(q.PersonGet(ctx, person)); err != nil {
			return err
		} else if at == nil {
			continue
		}
		if err := q.PersonAppPut(ctx, db.PersonAppPutParams{Person: person, App: a.App}); err != nil {
			return err
		}
	}
	held, err := q.ServerAppAwaySecrets(ctx, a.ID)
	if err != nil {
		return err
	}
	for _, x := range held {
		if x.Person == "" {
			err = q.ServerAppSecretPut(ctx, db.ServerAppSecretPutParams{App: a.App, Name: x.Name, Secret: x.Secret})
		} else {
			err = q.PersonLoginPut(ctx, db.PersonLoginPutParams{Person: x.Person, App: a.App, Login: k.Logins[x.Person], Secret: x.Secret})
			if err == nil {
				_, err = q.PersonLoginJoined(ctx, db.PersonLoginJoinedParams{Now: k.Joined[x.Person], Person: x.Person, App: a.App, Login: k.Logins[x.Person]})
			}
		}
		if err != nil {
			return err
		}
	}
	if k.Recipe != nil {
		if err := q.ServerAppRecipePut(ctx, db.ServerAppRecipePutParams(*k.Recipe)); err != nil {
			return err
		}
	}
	if s := k.SignIn; s != nil {
		if err := q.ServerAppSignInPutBack(ctx, db.ServerAppSignInPutBackParams{
			App: a.App, State: s.State, Code: s.Code, Step: s.Step, BegunAt: s.BegunAt, OnAt: s.OnAt, Address: s.Address, Seen: s.Seen, Form: s.Form, At: s.At,
		}); err != nil {
			return err
		}
	}
	for _, s := range k.Settings {
		if err := q.ServerAppSettingPut(ctx, db.ServerAppSettingPutParams{App: a.App, Name: s.Name, State: s.State, Now: s.At}); err != nil {
			return err
		}
	}
	if k.Setup != nil {
		if err := q.ServerAppSetupPutBack(ctx, db.ServerAppSetupPutBackParams(*k.Setup)); err != nil {
			return err
		}
	}
	for _, name := range k.Cookies {
		if _, err := q.DoorCookieAdd(ctx, db.DoorCookieAddParams{App: a.App, Name: name, Most: doorMost}); err != nil {
			return err
		}
	}
	for _, x := range k.Paths {
		if _, err := q.DoorPathAdd(ctx, db.DoorPathAddParams{App: a.App, Name: x.Name, Path: x.Path, Most: doorMost}); err != nil {
			return err
		}
	}
	if err := handBuckets(ctx, q, spec.AwayOf(a.ID), a.App); err != nil {
		return err
	}
	return m.o.Copier.TakeBack(ctx, q, spec.AwayOf(a.ID), a.App, k.Copies)
}

// refold is the way back of unfold.
func (m *Manager) refold(ctx context.Context, q *db.Queries, id string) (string, error) {
	a, err := some(q.ServerAppAwayGet(ctx, id))
	if err != nil || a == nil {
		return "", err
	}
	k, err := awayRows(*a)
	if err != nil {
		return "", err
	}
	if row, err := some(q.ServerAppGet(ctx, a.App)); err != nil {
		return "", err
	} else if row != nil {
		if _, err := m.o.Copier.PutAway(ctx, q, a.App, spec.AwayOf(id), k.Places); err != nil {
			return "", err
		}
		if err := takeRows(ctx, q, a.App, id); err != nil {
			return "", err
		}
	}
	did, err := some(q.ServerJobGet(ctx, a.Job))
	if err != nil {
		return "", err
	}
	job := ""
	if did != nil {
		job = did.ID
	}
	_, err = q.ServerAppAwayWay(ctx, db.ServerAppAwayWayParams{Job: job, ID: id})
	return a.Title, err
}

// filesAgain writes the own files of the plan the app comes back with as the newest ones.
func (w *work) filesAgain(ctx context.Context) error {
	tree := w.tree(ctx, w.d.Plan)
	if tree == "" {
		return nil
	}
	f, err := w.m.o.Files.Get(ctx, w.app, tree)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if f.Own == nil {
		f.Own = map[string]OwnFile{}
	}
	_, err = w.m.o.Files.Put(ctx, w.app, f, By{Key: ownersKey, Owner: true})
	return err
}

// comesBack says that this job brings an app back that was put away.
func (w *work) comesBack() bool { return w.kind == Restore && w.d.Away != nil }

// tidyAway deletes what was put away long enough, tells the owner some days before, and settles what a job left half done
// that is not there any more, as after a restore of Popcan.
func (m *Manager) tidyAway(ctx context.Context, now time.Time) {
	if m.o.Copier == nil {
		return
	}
	rows, err := m.o.Store.Q.ServerAppsAway(ctx)
	if err != nil {
		m.warn(ctx, "the server apps that were put away were not read", "", err)
		return
	}
	for _, r := range rows {
		switch {
		case r.Way != "":
			if err := m.settleAway(ctx, r); err != nil {
				m.warn(ctx, "a server app is not put away again yet", r.App, err)
			}
		case r.Until == 0 || r.Until != awayGoes && m.held(ctx, r.App):
		case r.Until <= now.Unix() && (r.Until == awayGoes || r.ToldAt > 0 || r.Days <= int64(awaySoon/day)):
			if at, ok := m.left.tried[r.ID]; ok && now.Sub(at) < cleanEvery {
				continue
			}
			m.left.tried[r.ID] = now
			if err := m.dropAway(ctx, r.ID); err != nil && !errors.Is(err, ErrNotFound) {
				m.warn(ctx, "a server app that was put away is not deleted yet", r.App, err)
				continue
			}
			delete(m.left.tried, r.ID)
		case r.ToldAt == 0 && r.Days > int64(awaySoon/day) && time.Unix(r.Until, 0).Sub(now) <= awaySoon:
			// A server that was off for long, or whose clock jumped, still leaves the owner that time.
			until := max(r.Until, now.Add(awaySoon).Unix())
			if n, err := m.o.Store.Q.ServerAppAwayTold(ctx, db.ServerAppAwayToldParams{Now: now.Unix(), Until: until, ID: r.ID}); err != nil || n == 0 {
				continue
			}
			m.o.Tell(ctx, Notice{App: r.App, Title: r.Title, Kind: NoticeAwayEnds, Until: until})
		}
	}
}

func (m *Manager) settleAway(ctx context.Context, r db.ServerAppsAway) error {
	j, err := some(m.o.Store.Q.ServerJobGet(ctx, r.Job))
	if err != nil || j != nil && j.Status == string(JobRunning) {
		return err
	}
	if r.Way == wayBack {
		if err := m.o.Files.Remove(ctx, r.App); err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
	}
	err = m.o.Store.Tx(ctx, func(q *db.Queries) error {
		now, err := some(q.ServerAppAwayGet(ctx, r.ID))
		if err != nil || now == nil || now.Way != r.Way || now.Job != r.Job {
			return err
		}
		if r.Way == wayBack {
			_, err = m.refold(ctx, q, r.ID)
			return err
		}
		_, err = q.ServerAppAwayWay(ctx, db.ServerAppAwayWayParams{ID: r.ID})
		return err
	})
	if err == nil {
		m.ring()
	}
	return err
}

// awayAt are the apps whose folders still have to go from a machine.
func (m *Manager) awayAt(ctx context.Context, machine string) ([]db.ServerAppsAway, error) {
	rows, err := m.o.Store.Q.ServerAppsAway(ctx)
	return slices.DeleteFunc(rows, func(r db.ServerAppsAway) bool { return r.Way != wayOut || r.Machine != machine }), err
}
