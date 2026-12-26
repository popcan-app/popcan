package serverapps

import (
	"context"
	"errors"
	"path"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	copyPrefix = "bk_"
	// restoreDays is how long the copy of what a restore replaced stays.
	restoreDays = 7
	sqlite      = "sqlite"
)

// servers are images of databases by the last part of their names. A longer name of the same program has it in it.
var servers = []struct{ part, kind string }{
	{"postgres", "postgres"}, {"postgis", "postgres"}, {"pgvector", "postgres"}, {"timescaledb", "postgres"}, {"mariadb", "mariadb"}, {"mysql", "mysql"}, {"mongo", "mongo"},
}

// aside are programs whose names have one of a database in them.
var aside = []string{"exporter", "backup", "admin", "express", "rest", "operator", "adminer", "client"}

// closed are databases whose open files only they can read, and Popcan has no dump of them.
var closed = []string{
	"arangodb", "cassandra", "clickhouse", "cockroach", "couchbase", "couchdb", "elasticsearch", "etcd", "influxdb", "meilisearch", "milvus", "neo4j", "opensearch", "percona",
	"prometheus", "qdrant", "questdb", "rabbitmq", "scylla", "surrealdb", "typesense", "victoria-metrics", "weaviate",
}

func isClosed(s spec.Service) bool {
	name := path.Base(s.Image.Source)
	return ownsData(s) && !slices.ContainsFunc(aside, func(x string) bool { return strings.Contains(name, x) }) &&
		slices.ContainsFunc(closed, func(x string) bool { return strings.Contains(name, x) })
}

func ownsData(s spec.Service) bool {
	return slices.ContainsFunc(s.Mounts, func(m spec.Mount) bool { return m.Kind == spec.FromOwn && !m.ReadOnly })
}

func serverOf(image string) string {
	name := path.Base(image)
	if slices.ContainsFunc(aside, func(s string) bool { return strings.Contains(name, s) }) {
		return ""
	}
	for _, s := range servers {
		if strings.Contains(name, s.part) {
			return s.kind
		}
	}
	return ""
}

// databases are those the file names and those Popcan knows by their image. SQLite is looked for in every other service
// with folders of its own.
func databases(p spec.Plan) (named, looked []spec.Database) {
	named = slices.Clone(p.Copies.Databases)
	for _, s := range p.Services {
		if slices.ContainsFunc(named, func(d spec.Database) bool { return d.Service == s.Name }) {
			continue
		}
		own := ownsData(s)
		if kind := serverOf(s.Image.Source); kind != "" && own {
			named = append(named, spec.Database{Service: s.Name, Kind: kind})
		} else if own {
			looked = append(looked, spec.Database{Service: s.Name, Kind: sqlite})
		}
	}
	return named, looked
}

func ownFolders(p spec.Plan) bool {
	return slices.ContainsFunc(p.Folders, func(f spec.Folder) bool { return f.Kind == spec.Own })
}

// dumps says whether all that cannot be read while it runs is written out: every database that is known, and there is
// at least one. What Popcan does not know could be anything, so an app without one stands still for its copy.
func (w *work) dumps(ctx context.Context, p spec.Plan) (bool, error) {
	if len(p.Copies.Stop) > 0 || slices.ContainsFunc(p.Services, isClosed) {
		return false, nil
	}
	if !ownFolders(p) {
		return true, nil
	}
	named, looked := databases(p)
	known := false
	for i, d := range slices.Concat(named, looked) {
		err := w.call(ctx, func(rt run.Runtime) error { return rt.Dump(ctx, w.app, w.d.Placement, d) })
		switch {
		case err == nil:
			known = true
		case ctx.Err() != nil:
			return false, ctx.Err()
		case errors.Is(err, errOff), errors.Is(err, errAway), errors.Is(err, run.ErrPlacement):
			return false, err
		case i < len(named) || !errors.Is(err, errors.ErrUnsupported):
			w.m.warn(ctx, "a database could not be written out, so the app stands still for its copy", w.app, err)
			return false, nil
		}
	}
	return known, nil
}

func (w *work) order(p spec.Plan, hash string, why CopyTrigger, mode CopyMode, days int) CopyOrder {
	o := CopyOrder{App: w.app, Machine: w.d.Machine, Placement: w.d.Placement, Plan: hash, Trigger: why, Mode: mode, Days: days, Images: []string{}}
	if mode != CopyWarm {
		o.ID = w.d.Copy.Made
	}
	for _, s := range p.Services {
		o.Images = append(o.Images, s.Image.String())
	}
	return o
}

func (w *work) moved(f devices.Fetched) {
	w.m.mu.Lock()
	w.m.fetched[w.id] = f
	w.m.mu.Unlock()
	w.m.ring()
}

func (w *work) copied(ctx context.Context, o CopyOrder) error {
	err := w.call(ctx, func(rt run.Runtime) error {
		_, err := w.m.o.Copier.Save(ctx, rt, o, w.moved)
		return err
	})
	return copyErr(ctx, err)
}

func copyErr(ctx context.Context, err error) error {
	if err == nil || ctx.Err() != nil || errors.Is(err, errOff) || errors.Is(err, errAway) || errors.Is(err, run.ErrDisk) || errors.Is(err, run.ErrPlacement) {
		return err
	}
	return errors.Join(ErrCopy, err)
}

// name gives the copy its name before it is begun, so that a job that is cut goes on with the same one.
func (w *work) name(ctx context.Context) error {
	if w.d.Copy.Made != "" {
		return nil
	}
	w.d.Copy.Made = ids.New(copyPrefix)
	return w.save(ctx)
}

func (w *work) copyNow(ctx context.Context) error {
	p, err := w.plan(ctx, w.d.Plan)
	if err != nil {
		return err
	}
	if err := w.name(ctx); err != nil {
		return err
	}
	c := w.d.Copy
	st, err := w.look(ctx)
	if err != nil {
		return err
	}
	runs := st != nil && slices.Contains([]run.State{run.Starting, run.Healthy, run.Failing}, st.State)
	if runs && !c.Halted {
		live, err := w.dumps(ctx, p)
		if err != nil {
			return err
		}
		if err := w.m.at(ctx, w.step, "during"); err != nil {
			return err
		}
		if live {
			return w.copied(ctx, w.order(p, w.d.Plan, c.Trigger, CopyLive, 0))
		}
		if err := w.copied(ctx, w.order(p, w.d.Plan, c.Trigger, CopyWarm, 0)); err != nil {
			return err
		}
		c.Halted = true
		if err := w.save(ctx); err != nil {
			return err
		}
	} else if err := w.m.at(ctx, w.step, "during"); err != nil {
		return err
	}
	if c.Halted {
		if err := w.halt(ctx); err != nil {
			return err
		}
	}
	if err := w.copied(ctx, w.order(p, w.d.Plan, c.Trigger, CopyCold, 0)); err != nil {
		return err
	}
	if !c.Halted {
		return nil
	}
	if err := w.start(ctx, w.d.Plan); err != nil {
		return err
	}
	c.Halted = false
	return w.save(ctx)
}

// tryCopy puts a copy back beside the app, its databases into a container of their own without a network, and drops it again.
func (w *work) tryCopy(ctx context.Context) error {
	t, ok := w.m.o.Copier.(Trier)
	if !ok {
		return nil
	}
	id := t.Trial(ctx, w.app)
	if id == "" {
		return nil
	}
	p, err := w.plan(ctx, w.d.Plan)
	if err != nil {
		return err
	}
	err = w.ready(ctx, p)
	if err == nil {
		err = w.call(ctx, func(rt run.Runtime) error {
			return w.m.o.Copier.Bring(ctx, rt, w.app, w.d.Placement, w.beside(), id, w.moved)
		})
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if left := w.dropBeside(ctx); left != nil {
		w.m.warn(ctx, "what a trial brought stays beside the app", w.app, left)
	}
	if errors.Is(err, errOff) || errors.Is(err, errAway) {
		return nil
	}
	return t.Tried(ctx, w.app, id, err)
}

func copyPart() part {
	return part{
		perform: func(ctx context.Context, w *work) error {
			if w.step == StepSweep {
				if w.d.Copy.Trigger == CopyPlanned {
					if err := w.tryCopy(ctx); err != nil {
						return err
					}
				}
				return w.sweep(ctx)
			}
			return w.copyNow(ctx)
		},
		failed: func(w *work, _ error) (bool, *outcome) { return w.d.Copy.Halted, nil },
		undo: func(ctx context.Context, w *work) (*outcome, error) {
			err := w.m.at(ctx, "back", "during")
			if err == nil {
				err = w.start(ctx, w.d.Plan)
			}
			return w.became(err, true), err
		},
		canStop: func(step Step) bool { return step == StepCopy },
	}
}

// became is what an app is after its job went back, or did not get that far.
func (w *work) became(err error, runs bool) *outcome {
	switch {
	case err != nil:
		return &outcome{state: Failing, code: w.codeOf(err), wanted: runs}
	case runs:
		return &outcome{state: Running, wanted: true}
	}
	return &outcome{state: Stopped}
}

// beside names what lies beside the folders of the app for this job.
func (w *work) beside() string { return w.id }

func (w *work) folders(ctx context.Context, f func(c run.Copies) error) error {
	return w.call(ctx, func(rt run.Runtime) error {
		c, err := run.CopiesOf(rt)
		if err != nil {
			return err
		}
		return f(c)
	})
}

func (w *work) restore(ctx context.Context) error {
	switch w.step {
	case StepCheck:
		return w.check(ctx)
	case StepPull:
		if err := w.pull(ctx); err != nil {
			return err
		}
		p, err := w.plan(ctx, w.d.Plan)
		if err != nil {
			return err
		}
		return w.ready(ctx, p)
	case StepBring:
		err := w.call(ctx, func(rt run.Runtime) error {
			return w.m.o.Copier.Bring(ctx, rt, w.app, w.d.Placement, w.beside(), w.d.Copy.ID, w.moved)
		})
		if err != nil {
			return copyErr(ctx, err)
		}
		w.count()
	case StepStop:
		return w.stop(ctx)
	case StepCopy:
		if !w.d.Copy.Keep {
			break
		}
		p, err := w.plan(ctx, w.d.Old)
		if err != nil {
			return err
		}
		if err := w.name(ctx); err != nil {
			return err
		}
		if err := w.copied(ctx, w.order(p, w.d.Old, CopyBeforeRestore, CopyCold, restoreDays)); err != nil {
			return err
		}
	case StepSwap:
		w.d.Copy.Swapped = true
		if err := w.save(ctx); err != nil {
			return err
		}
		if err := w.folders(ctx, func(c run.Copies) error { return c.Swap(ctx, w.app, w.d.Placement, w.beside(), false) }); err != nil {
			return err
		}
	case StepStart:
		if w.d.Wanted {
			return w.start(ctx, w.d.Plan)
		}
	case StepSwitch:
		return w.putBack(ctx)
	case StepSweep:
		if err := w.dropBeside(ctx); err != nil {
			return err
		}
		return w.sweep(ctx)
	}
	return w.m.at(ctx, w.step, "during")
}

func (w *work) dropBeside(ctx context.Context) error {
	err := w.folders(ctx, func(c run.Copies) error { return c.DropBeside(ctx, w.app, w.d.Placement, w.beside()) })
	if errors.Is(err, run.ErrNotFound) {
		return nil
	}
	return err
}

// putBack changes the truth: from here on the job only goes forward.
func (w *work) putBack(ctx context.Context) error {
	p, err := w.plan(ctx, w.d.Plan)
	if err != nil {
		return err
	}
	return w.m.o.Store.Tx(ctx, func(q *db.Queries) error {
		j, err := q.ServerJobGet(ctx, w.id)
		if err != nil {
			return err
		}
		if j.Stopping == 1 {
			return errStopped
		}
		if n, err := q.ServerAppPlanSwitch(ctx, db.ServerAppPlanSwitchParams{Plan: w.d.Plan, Title: p.Title, ID: w.app}); err != nil || n == 0 {
			return firstOf(err, ErrYes)
		}
		if _, err := q.ServerAppVersionsForget(ctx, w.app); err != nil {
			return err
		}
		if err := w.m.at(ctx, w.step, "during"); err != nil {
			return err
		}
		if w.d.Copy.Again {
			if err := dropWaysAt(ctx, q, w.app, w.d.Machine); err != nil {
				return err
			}
			if _, err := q.ServerAppMachineSet(ctx, db.ServerAppMachineSetParams{Machine: w.d.Machine, ID: w.app}); err != nil {
				return err
			}
			if _, err := q.ServerAppPlacementSet(ctx, db.ServerAppPlacementSetParams{Placement: w.d.Placement, ID: w.app}); err != nil {
				return err
			}
			if _, err := q.ServerAppWantedSet(ctx, db.ServerAppWantedSetParams{Wanted: 1, ID: w.app}); err != nil {
				return err
			}
		}
		state := Stopped
		if w.d.Wanted {
			state = Running
		}
		if _, err := q.ServerAppStateSet(ctx, db.ServerAppStateSetParams{State: string(state), Now: w.m.o.Now().Unix(), ID: w.app}); err != nil {
			return err
		}
		_, err = q.ServerJobStep(ctx, db.ServerJobStepParams{Step: string(StepSweep), Data: w.d.encode(), ID: w.id})
		return err
	})
}

func (w *work) unrestore(ctx context.Context) error {
	if slices.Index(Steps[Restore], w.step) >= slices.Index(Steps[Restore], StepStop) {
		if err := w.halt(ctx); err != nil {
			return err
		}
	}
	if err := w.m.at(ctx, "back", "during"); err != nil {
		return err
	}
	if w.d.Copy.Swapped {
		if err := w.folders(ctx, func(c run.Copies) error { return c.Swap(ctx, w.app, w.d.Placement, w.beside(), true) }); err != nil {
			return err
		}
		w.d.Copy.Swapped = false
		if err := w.save(ctx); err != nil {
			return err
		}
	}
	if err := w.dropBeside(ctx); err != nil {
		w.m.warn(ctx, "what a restore brought stays beside the app", w.app, err)
	}
	switch {
	case w.d.Copy.Fresh:
		return w.wipe(ctx)
	case w.d.Copy.Again:
		return w.drop(ctx)
	case w.d.Wanted:
		return w.start(ctx, w.d.Old)
	}
	return w.old(ctx)
}

func restorePart() part {
	return part{
		heavy:   true,
		perform: func(ctx context.Context, w *work) error { return w.restore(ctx) },
		failed:  func(w *work, _ error) (bool, *outcome) { return w.step != StepCheck, nil },
		undo: func(ctx context.Context, w *work) (*outcome, error) {
			err := w.unrestore(ctx)
			if w.d.Copy.Again {
				return nil, err
			}
			return w.became(err, w.d.Wanted), err
		},
		canStop: func(step Step) bool {
			return slices.Index(Steps[Restore], step) <= slices.Index(Steps[Restore], StepSwitch)
		},
		truth: StepSwitch,
	}
}
