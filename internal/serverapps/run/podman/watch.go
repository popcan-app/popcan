package podman

import (
	"bufio"
	"cmp"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/popcan-app/popcan/internal/engine"
	"github.com/popcan-app/popcan/internal/serverapps/folders"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

const (
	look      = 2 * time.Second
	settle    = 10 * time.Second
	patience  = 5 * time.Minute
	manyEnds  = 3
	endsIn    = 10 * time.Minute
	diskEvery = 30 * time.Second
	lowEvery  = 5 * time.Second
	sizeEvery = time.Hour
	sizeSoon  = 2 * time.Minute
	pause     = 30 * time.Second
	// sweepEvery is how often empty volumes are looked for while the locks are short.
	sweepEvery = time.Hour
	knockTime  = 10 * time.Second
	// turnTime is how long the next app waits for one that was started, turnMost how long for one that does not start.
	turnTime = 20 * time.Second
	turnMost = 2 * time.Minute
	// atOnce is how many apps come up side by side.
	atOnce = 3
	// roomAfter is how long the room of an app that was stopped is kept for it: a restart or a change wants it back.
	roomAfter = time.Minute
	// starvedFor is how long an end is blamed on a process that was ended for want of memory before it.
	starvedFor = time.Minute

	diskFloor = 5 << 30
	diskEmpty = 2 << 30
	grew      = 64 << 20
)

// Run keeps the apps as they should be until ctx ends: it starts them after a restart of the machine, asks for their
// health, starts again what ended, ends trials and watches the disk. The engine does none of it here. A container it
// started again by itself would also mount its folders without anybody looking for links.
func (r *Runtime) Run(ctx context.Context) {
	t := time.NewTicker(look)
	defer t.Stop()
	r.setAway(true)
	var work sync.WaitGroup
	defer work.Wait()
	defer r.closeAllWays()
	work.Go(func() { r.watchDisks(ctx) })
	for {
		if there, err := r.list(ctx); err != nil {
			r.setAway(true)
		} else {
			if r.setAway(false) {
				r.tidy(ctx, there)
				if err := r.fit(there); err != nil {
					r.log.Warn("the server apps that do not fit any more could not be left off", "err", err)
				}
			}
			if err := r.back(); err != nil {
				r.log.Warn("the server apps that fit again were not started", "err", err)
			}
			records := r.records()
			gone := r.gone(records)
			next := r.next(without(records, gone), there)
			for name, x := range records {
				if gone[name] {
					// Another look decides when the disk is back.
					r.missed(r.live(name), nil)
				}
				if gone[name] && x.Wanted {
					if r.stirred(name) || !x.Until.IsZero() || r.running(there, name, x.RunsMark) {
						r.attend(ctx, &work, name)
					}
					continue
				}
				if x.Wanted && (len(next) == 0 || slices.Contains(next, name) || r.known(name) || r.running(there, name, x.RunsMark)) || leftover(there, name, x) {
					r.attend(ctx, &work, name)
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// known says whether anything of an app was seen to run since the engine is here.
func (r *Runtime) known(name string) bool {
	a := r.live(name)
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, s := range a.services {
		if s.seen {
			return true
		}
	}
	return false
}

// next are the apps whose turn it is to come up, none when none is waiting. After a restart of the machine a few come at a
// time, those that were wanted first at the front: together none would get enough of the processor. Each has the time until
// it is healthy, or a little after it was started.
func (r *Runtime) next(records map[string]record, there map[string]found) (turns []string) {
	names := slices.DeleteFunc(slices.Collect(maps.Keys(records)), func(n string) bool { return !records[n].Wanted })
	slices.SortFunc(names, func(a, b string) int {
		return cmp.Or(before(a, b), records[a].Since.Compare(records[b].Since), strings.Compare(a, b))
	})
	now, waits := r.c.Now(), []string{}
	for _, n := range names {
		a := r.live(n)
		up := r.known(n) || r.running(there, n, records[n].RunsMark)
		r.mu.Lock()
		turned, later := a.turned, a.later
		r.mu.Unlock()
		switch {
		case !turned.IsZero() && now.Sub(turned) >= turnMost, !later.IsZero() && now.Before(later):
			continue
		case !turned.IsZero() && (!up || now.Sub(turned) < turnTime && r.state(n, records[n], there).State == run.Starting):
			turns = append(turns, n)
		case !up:
			waits = append(waits, n)
		}
	}
	for _, n := range waits {
		if len(turns) >= atOnce {
			break
		}
		if p, err := r.f.plan(n, records[n].Runs); err != nil || records[n].idle(p) {
			continue
		}
		a := r.live(n)
		r.mu.Lock()
		a.turned = now
		r.mu.Unlock()
		turns = append(turns, n)
	}
	return turns
}

// leftover says that something of an app runs that should not: its stop was cut off or failed.
func leftover(there map[string]found, app string, x record) bool {
	for _, c := range there {
		if !x.Wanted && x.RunsMark != "" && c.Labels[labelApp] == app && c.Labels[labelMark] == x.RunsMark && c.runs() {
			return true
		}
	}
	return false
}

func (r *Runtime) records() map[string]record {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.kept.Apps
}

// setAway forgets what was seen when the engine went: after it nothing that stands still ended by itself.
func (r *Runtime) setAway(away bool) (changed bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	changed = r.away != away
	r.away = away
	if away {
		for _, a := range r.apps {
			a.turned, a.fault = time.Time{}, nil
			for _, s := range a.services {
				s.seen = false
			}
		}
	}
	return changed
}

// fit leaves off what would not have room beside the others when the machine comes back with less memory. What runs
// already goes on.
func (r *Runtime) fit(there map[string]found) error {
	r.admit.Lock()
	defer r.admit.Unlock()
	most, ok := r.memory()
	if !ok {
		return nil
	}
	records := r.records()
	wanted := []string{}
	for name, x := range records {
		if x.Wanted {
			wanted = append(wanted, name)
		}
	}
	slices.SortFunc(wanted, func(a, b string) int {
		x, y := r.running(there, a, records[a].RunsMark), r.running(there, b, records[b].RunsMark)
		if x != y {
			return map[bool]int{true: -1, false: 1}[x]
		}
		return cmp.Or(before(a, b), records[a].Since.Compare(records[b].Since), strings.Compare(a, b))
	})
	var sum int64
	for _, name := range wanted {
		x := records[name]
		takes := r.takes(name, x)
		if sum+takes <= most || r.running(there, name, x.RunsMark) {
			sum += takes
			continue
		}
		if err := r.put(name, func(x *record) {
			// A trial nobody confirmed does not come back by itself: the app may run on its other machine by then.
			if x.Wanted, x.GaveUp = false, NoRoom; !x.Until.IsZero() {
				x.Until, x.GaveUp = time.Time{}, ""
			}
		}); err != nil {
			return err
		}
	}
	return nil
}

// back wants the apps again that were left off for want of memory, as soon as they fit beside the others.
func (r *Runtime) back() error {
	r.admit.Lock()
	defer r.admit.Unlock()
	most, ok := r.memory()
	records, waits := r.records(), []string{}
	for name, x := range records {
		if x.GaveUp == NoRoom && !x.Before && x.Runs != "" && x.RunsMark == x.NextMark {
			waits = append(waits, name)
		}
	}
	if !ok || len(waits) == 0 {
		return nil
	}
	var sum int64
	for name, x := range records {
		stopped := x.GaveUp == "" && x.Runs != "" && (r.c.Now().Sub(x.Since) < roomAfter || len(r.live(name).turn) > 0)
		if x.Wanted || stopped {
			sum += r.takes(name, x)
		}
	}
	slices.SortFunc(waits, func(a, b string) int {
		return cmp.Or(before(a, b), records[a].Since.Compare(records[b].Since), strings.Compare(a, b))
	})
	for _, name := range waits {
		takes := r.takes(name, records[name])
		if sum+takes > most {
			continue
		}
		if err := r.put(name, func(x *record) { x.Wanted, x.GaveUp, x.Done, x.Lost = true, "", "", "" }); err != nil {
			return err
		}
		sum += takes
		a := r.live(name)
		r.mu.Lock()
		clear(a.services)
		a.turned, a.later, a.fault = time.Time{}, time.Time{}, nil
		r.mu.Unlock()
	}
	return nil
}

func (r *Runtime) tidy(ctx context.Context, there map[string]found) {
	r.strays(ctx, there)
	for name, c := range there {
		if c.Labels[labelRole] == roleHelper && time.Since(c.Created) > helperTime {
			_ = r.drop(ctx, name)
		}
	}
	r.forgotten(ctx, there)
}

// forgotten removes the containers of copies nobody ended.
func (r *Runtime) forgotten(ctx context.Context, there map[string]found) {
	for name, c := range there {
		if c.Labels[labelRole] == roleCarry && time.Since(c.Created) > carryMost {
			_ = r.drop(ctx, name)
		}
	}
}

// attend looks after one app unless something else works on it.
func (r *Runtime) attend(ctx context.Context, work *sync.WaitGroup, name string) {
	a := r.live(name)
	select {
	case a.turn <- struct{}{}:
	default:
		return
	}
	ctx, done := r.begin(ctx, a)
	work.Go(func() {
		defer done()
		x := r.record(name)
		p, err := r.f.plan(name, x.Runs)
		_, disk := r.ground(x.Seat)
		if err != nil {
			if x.Wanted && !r.expired(x) && disk == nil {
				return
			}
			p, err = r.planOf(ctx, name, x.Runs, x.RunsMark)
		}
		switch {
		case err != nil:
		case !x.Wanted:
			err = r.down(ctx, a, p, x.RunsMark, nil)
		case r.expired(x), disk != nil && !x.Until.IsZero():
			err = r.off(ctx, a, name, p, x.RunsMark, "")
		case disk != nil:
			// It stays wanted. Without its disk an app has nothing to put away, so it is not given long.
			if err = r.down(ctx, a, p, x.RunsMark, url.Values{"timeout": {"10"}}); err == nil {
				r.rest(a)
			}
		default:
			within, stop := r.within(ctx, x)
			err = r.tend(within, a, p, x.RunsMark)
			stop()
		}
		if err != nil && ctx.Err() == nil {
			r.log.Warn("a server app could not be looked after", "app", name, "err", err)
		}
	})
}

func (r *Runtime) tend(ctx context.Context, a *app, p spec.Plan, mark string) error {
	there, err := r.list(ctx)
	if err != nil {
		return err
	}
	now, x := r.c.Now(), r.record(p.App)
	resume := false
	for _, v := range p.Services {
		s, c := r.one(a, v.Name), there[named(p.App, mark, v.Name)]
		if c.runs() {
			r.sees(s, c)
			r.starved(ctx, p, v, s, named(p.App, mark, v.Name))
			continue
		}
		if x.lost(v.Name) {
			continue
		}
		if !s.seen {
			resume = resume || !x.done(v.Name)
			continue
		}
		if s.state == run.Stopped {
			if s.finished() && !x.done(v.Name) {
				if err := r.put(p.App, func(x *record) { x.setDone(v.Name, true) }); err != nil {
					return err
				}
			}
			continue
		}
		if gave, err := r.revive(ctx, a, p, mark, v, s, now); err != nil || gave {
			return err
		}
	}
	if piped(p) && !there[named(p.App, mark, "-pipe")].runs() {
		resume = true
	}
	if err := r.openWays(p); err != nil {
		return err
	}
	if resume && !now.Before(a.later) {
		g, err := r.ground(x.Seat)
		if err == nil && g.seat != "" {
			err = r.still(ctx, g, p, x.Placement)
			r.missed(a, err)
		}
		if err == nil {
			err = r.blame(ctx, r.up(ctx, a, p, mark, true))
		}
		if errors.Is(err, run.ErrNeeds) {
			if !r.record(p.App).Wanted {
				return nil
			}
			r.c.Said(Event{Code: Unready, App: p.App})
			return r.off(ctx, a, p.App, p, mark, Unready)
		}
		if ctx.Err() != nil {
			return err
		}
		r.mu.Lock()
		if a.fault = err; err != nil {
			a.later = now.Add(pause)
		}
		r.mu.Unlock()
		return err
	}
	for _, v := range p.Services {
		r.check(ctx, a, p, mark, v, there[named(p.App, mark, v.Name)])
	}
	return nil
}

// revive follows the end of a service: it is started again when its time has come, or left off.
func (r *Runtime) revive(ctx context.Context, a *app, p spec.Plan, mark string, v spec.Service, s *service, now time.Time) (gave bool, err error) {
	if s.again.IsZero() {
		if gave, err := r.ended(ctx, a, p, mark, v, s, now); err != nil || gave || s.again.IsZero() {
			return gave, err
		}
	}
	if now.Before(s.again) {
		return false, nil
	}
	if err = r.blame(ctx, r.startOne(ctx, a, p, mark, v)); err != nil && ctx.Err() == nil {
		// Nothing ran, so nothing ended: this is no end to count.
		r.set(s, func(s *service) { s.again, s.fault = now.Add(pause), err })
	}
	return false, err
}

func (r *Runtime) sees(s *service, c found) {
	r.set(s, func(s *service) {
		started := time.Unix(c.StartedAt, 0)
		if !s.seen || !s.started.Equal(started) {
			s.events, s.killed = "", 0
			if !s.seen {
				s.killed = -1
			}
			s.seen, s.started, s.again, s.checked, s.fails = true, started, time.Time{}, time.Time{}, 0
			s.fault, s.blind, s.asked = nil, false, ""
			if s.state != run.Healthy {
				s.state = run.Starting
			}
		}
	})
}

// starved looks for a process the kernel ended for want of memory while its service goes on, which the engine does not say.
func (r *Runtime) starved(ctx context.Context, p spec.Plan, v spec.Service, s *service, container string) {
	r.mu.Lock()
	events, before := s.events, s.killed
	r.mu.Unlock()
	if events == "" {
		var c struct{ State struct{ CgroupPath string } }
		if r.e.Do(ctx, http.MethodGet, at(container, "json"), nil, nil, &c) != nil {
			return
		}
		events = strings.Trim(c.State.CgroupPath, "/") + "/memory.events"
		r.set(s, func(s *service) { s.events = events })
	}
	n, ok := r.killed(events)
	if !ok || n == before {
		return
	}
	more, now := before >= 0 && n > before, r.c.Now()
	say := false
	r.set(s, func(s *service) {
		if s.killed = n; more {
			say = now.Sub(s.said) >= starvedFor
			s.memory, s.starved = true, now
		}
		if say {
			s.said = now
		}
	})
	if say {
		r.c.Said(Event{Code: Memory, App: p.App, Service: v.Name, Bytes: v.Limits.Memory})
	}
}

// killed reads a counter below the folder of the cgroups alone: the engine that names the place may be taken over.
func (r *Runtime) killed(events string) (int64, bool) {
	f, err := os.OpenInRoot(r.c.Cgroups, events)
	if err != nil {
		return 0, false
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 4<<10))
	if err != nil {
		return 0, false
	}
	for line := range strings.Lines(string(b)) {
		if v, ok := strings.CutPrefix(line, "oom_kill "); ok {
			n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
			return n, err == nil
		}
	}
	return 0, false
}

// ended decides what follows when a service ended by itself. gave says that the whole app was stopped, which only the
// service of its page can cause where there is one. An app with several goes on with the others.
func (r *Runtime) ended(ctx context.Context, a *app, p spec.Plan, mark string, v spec.Service, s *service, now time.Time) (gave bool, err error) {
	var c engine.ContainerInfo
	if err := r.e.Do(ctx, http.MethodGet, at(named(p.App, mark, v.Name), "json"), nil, nil, &c); err != nil {
		return false, r.mapErr("ended", err)
	}
	if err := r.ready(); err != nil {
		return false, err
	}
	code, memory := c.State.ExitCode, c.State.OOMKilled
	again := v.Restart.When == spec.RestartUnasked || v.Restart.When == spec.RestartFailed && code != 0
	r.set(s, func(s *service) {
		s.ends = append(slices.DeleteFunc(s.ends, func(t time.Time) bool { return now.Sub(t) > endsIn }), now)
		memory = memory || code != 0 && !s.starved.IsZero() && now.Sub(s.starved) < starvedFor
		s.exit, s.memory = code, memory
		if again && v.Restart.When == spec.RestartFailed && v.Restart.Most > 0 && len(s.ends) > v.Restart.Most {
			again = false
		}
		if again {
			s.state, s.again = run.Starting, now.Add(time.Duration(len(s.ends)-1)*5*time.Second)
		} else {
			s.state = run.Stopped
		}
	})
	if memory {
		r.c.Said(Event{Code: Memory, App: p.App, Service: v.Name, Bytes: v.Limits.Memory})
	}
	if !again && code == 0 {
		return false, r.put(p.App, func(x *record) { x.setDone(v.Name, true) })
	}
	if again && len(s.ends) >= manyEnds {
		r.c.Said(Event{Code: Crashed, App: p.App, Service: v.Name})
		if len(p.Pages) == 0 && (p.Web == nil || p.Web.Service == v.Name) {
			return true, r.off(ctx, a, p.App, p, mark, Crashed)
		}
		if err := r.put(p.App, func(x *record) { x.setLost(v.Name) }); err != nil {
			return false, err
		}
		r.set(s, func(s *service) { s.state, s.again = run.Failing, time.Time{} })
	}
	return false, nil
}

// up starts the pipe and the services in their order. resume leaves what ran to its end as it is.
func (r *Runtime) up(ctx context.Context, a *app, p spec.Plan, mark string, resume bool) error {
	there, err := r.list(ctx)
	if err != nil {
		return err
	}
	if err := r.openWays(p); err != nil {
		return err
	}
	if pipe := named(p.App, mark, "-pipe"); piped(p) && !there[pipe].runs() {
		if p.Web != nil {
			if err := r.folderOfDoor(ctx, p.App); err != nil {
				return err
			}
		}
		if err := r.act(ctx, pipe, "start", nil); err != nil {
			return err
		}
	}
	if err := r.reach(ctx, p, there); err != nil {
		return err
	}
	for _, name := range p.Order {
		v, _ := p.Service(name)
		c := there[named(p.App, mark, name)]
		if c.runs() {
			r.sees(r.one(a, name), c)
			continue
		}
		if x := r.record(p.App); resume && (x.done(name) || x.lost(name)) {
			continue
		}
		for _, n := range v.Needs {
			if err := r.await(ctx, a, p, mark, n); err != nil {
				return err
			}
		}
		if err := r.startOne(ctx, a, p, mark, v); err != nil {
			return err
		}
	}
	return nil
}

// folderOfDoor makes the folder of the pipe's socket again: it lies in memory and is gone after a restart.
func (r *Runtime) folderOfDoor(ctx context.Context, app string) error {
	_, err := r.folders(ctx, r.main(), folders.Job{Door: app}, nil, 0)
	return folderErr(err)
}

func (r *Runtime) await(ctx context.Context, a *app, p spec.Plan, mark string, n spec.Need) error {
	v, ok := p.Service(n.Service)
	if !ok || n.Until == spec.Started || r.record(p.App).lost(n.Service) {
		return nil
	}
	end := time.Now().Add(patience)
	for {
		there, err := r.list(ctx)
		if err != nil {
			return err
		}
		c, s := there[named(p.App, mark, v.Name)], r.one(a, v.Name)
		r.check(ctx, a, p, mark, v, c)
		r.mu.Lock()
		state := s.state
		r.mu.Unlock()
		switch {
		case n.Until == spec.Healthy && state == run.Healthy, n.Until == spec.Completed && c.State == "exited" && c.ExitCode == 0:
			return nil
		case !c.runs() && s.seen && state != run.Stopped && !r.record(p.App).lost(v.Name) && time.Now().Before(end):
			if gave, err := r.revive(ctx, a, p, mark, v, s, r.c.Now()); err != nil {
				return err
			} else if gave {
				return run.ErrNeeds
			}
		case !c.runs() || time.Now().After(end):
			if n.Optional {
				return nil
			}
			return run.ErrNeeds
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

// startOne sets the container up, looks at what the kernel mounted, and only then lets it begin. A look at the folders
// before would not do: another service can put a link into one at any moment.
func (r *Runtime) startOne(ctx context.Context, a *app, p spec.Plan, mark string, v spec.Service) error {
	name, x := named(p.App, mark, v.Name), r.record(p.App)
	g, err := r.ground(x.Seat)
	if err == nil {
		err = r.lies(g, p.App, x.Placement)
	}
	if err != nil {
		return err
	}
	if err := r.join(ctx, p, v.Name, name); err != nil {
		return err
	}
	if err := r.act(ctx, name, "init", nil); err != nil {
		return r.unlessAway(g.seat, err)
	}
	var want []folders.Mounted
	var also []mount
	for _, m := range v.Mounts {
		if bound(p, m) {
			want = append(want, folders.Mounted{Files: true, Path: join(p.App+"/"+p.FilesVersion(), m.Name)})
			also = []mount{bind(r.c.Folders+"/"+ownStore, folders.Files, true)}
		}
		if m.Kind == spec.FromOwn || m.Kind == spec.FromShared {
			shared := m.Kind == spec.FromShared
			want = append(want, folders.Mounted{Shared: shared, Path: ownPath(p.App, shared, m.Name)})
		}
	}
	if len(want) > 0 {
		var c struct{ State struct{ Pid int } }
		if err := r.e.Do(ctx, http.MethodGet, at(name, "json"), nil, nil, &c); err != nil {
			return r.mapErr("startone", err)
		}
		if c.State.Pid <= 1 {
			return run.ErrRefused
		}
		if _, err := r.foldersWith(ctx, g, folders.Job{Mounted: want}, nil, c.State.Pid, helperTime, func(c *container) { c.Mounts = append(c.Mounts, also...) }); err != nil {
			_ = r.act(context.WithoutCancel(ctx), name, "stop", url.Values{"timeout": {"0"}})
			return folderErr(err)
		}
	}
	if err := r.act(ctx, name, "start", nil); err != nil {
		return err
	}
	if r.record(p.App).done(v.Name) {
		if err := r.put(p.App, func(x *record) { x.setDone(v.Name, false) }); err != nil {
			return err
		}
	}
	r.set(r.one(a, v.Name), func(s *service) {
		s.seen, s.started, s.state, s.checked, s.fails, s.again = true, time.Now().Truncate(time.Second), run.Starting, time.Time{}, 0, time.Time{}
		s.events, s.killed = "", 0
		s.fault, s.blind, s.asked = nil, false, ""
	})
	return nil
}

func (r *Runtime) down(ctx context.Context, a *app, p spec.Plan, mark string, q url.Values) error {
	var errs []error
	order := slices.Clone(p.Order)
	slices.Reverse(order)
	for _, name := range order {
		s := r.one(a, name)
		r.set(s, func(s *service) { s.seen, s.again = false, time.Time{} })
		if err := r.act(ctx, named(p.App, mark, name), "stop", q); err != nil && !errors.Is(err, run.ErrNotFound) {
			errs = append(errs, err)
			continue
		}
		r.set(s, func(s *service) { s.state = run.Stopped })
	}
	if piped(p) {
		if err := r.act(ctx, named(p.App, mark, "-pipe"), "stop", nil); err != nil && !errors.Is(err, run.ErrNotFound) {
			errs = append(errs, err)
		}
	}
	r.closeWays(p.App)
	return errors.Join(errs...)
}

// check asks for the health of a running service when it is time. A failed check never stops or restarts anything: while
// the phone or an agent is busy the apps may get next to nothing of the processor.
func (r *Runtime) check(ctx context.Context, a *app, p spec.Plan, mark string, v spec.Service, c found) {
	if !c.runs() {
		return
	}
	s := r.one(a, v.Name)
	r.sees(s, c)
	now := r.c.Now()
	r.mu.Lock()
	was, checked, started, fails, blind := s.state, s.checked, s.started, s.fails, s.blind
	r.mu.Unlock()
	every := checkEvery
	if d, err := time.ParseDuration(c.Labels[labelCheck]); err == nil && d > 0 {
		every = max(d, look)
	}
	if was != run.Healthy {
		every = min(every, 5*time.Second)
	}
	if now.Sub(checked) < every {
		return
	}
	next := run.Starting
	if c.Labels[labelCheck] != "" && !blind {
		var got struct{ Status string }
		if err := r.e.Do(ctx, http.MethodGet, at(named(p.App, mark, v.Name), "healthcheck"), nil, nil, &got); err != nil {
			if ctx.Err() != nil || errors.Is(err, engine.ErrUnavailable) {
				return
			}
			if fails == 0 {
				r.log.Warn("the check of a server app could not be asked", "app", p.App, "service", v.Name, "err", err)
			}
		}
		switch got.Status {
		case "healthy":
			next = run.Healthy
		case "unhealthy":
			if was != run.Failing && r.blind(ctx, named(p.App, mark, v.Name)) {
				r.log.Warn("the check of a server app needs a program its image does not have", "app", p.App, "service", v.Name)
				r.set(s, func(s *service) { s.blind = true })
				return
			}
			next = run.Failing
		}
	} else {
		if now.Sub(started) < settle {
			return
		}
		if w := p.WebAt(v.Name); w == nil || w.Service != v.Name || r.answers(ctx, p.App, *w) {
			next = run.Healthy
		}
	}
	if next == run.Healthy && p.Web != nil && p.Web.Service == v.Name {
		r.knock(ctx, p, s)
	}
	r.set(s, func(s *service) {
		s.checked = now
		if next == run.Healthy {
			s.fails, s.state = 0, next
			return
		}
		s.fails++
		if next == run.Failing || s.state == run.Healthy && s.fails >= 3 || s.state != run.Healthy && now.Sub(started) > patience {
			s.state = run.Failing
		}
	})
}

// notFound is what a shell says of a program it does not have.
var notFound = regexp.MustCompile(`(?m)(?:^|: )([^\s:]+): (?:command )?not found\s*$`)

// blind says that a check failed because its program is not in the image. The engine tells it for a shell alone, so any
// other command is run once more.
func (r *Runtime) blind(ctx context.Context, container string) bool {
	var c struct {
		Config struct{ Healthcheck struct{ Test []string } }
		State  struct {
			Health struct{ Log []struct{ Output string } }
		}
	}
	if r.e.Do(ctx, http.MethodGet, at(container, "json"), nil, nil, &c) != nil {
		return false
	}
	test, log := c.Config.Healthcheck.Test, c.State.Health.Log
	if len(log) > 0 && lacksProgram(test, log[len(log)-1].Output) {
		return true
	}
	if len(test) < 2 || test[0] != "CMD" {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	code, err := r.session(ctx, container, "", test[1:], io.Discard)
	return err == nil && code == 127
}

func lacksProgram(test []string, said string) bool {
	m := notFound.FindStringSubmatch(said)
	return m != nil && slices.ContainsFunc(test, func(t string) bool { return strings.Contains(t, m[1]) })
}

// visit asks for a page of the app and answers the status, 0 when nothing came that is HTTP.
func (r *Runtime) visit(ctx context.Context, app string, w spec.Web, host string, heads map[string]string) int {
	c, err := r.Dial(ctx, app, w.Service, w.Port)
	if err != nil {
		return 0
	}
	defer c.Close()
	defer context.AfterFunc(ctx, func() { _ = c.Close() })()
	if w.TLS {
		c = tls.Client(c, &tls.Config{InsecureSkipVerify: true}) //nolint:gosec // a certificate of the app itself, over a socket
	}
	return status(ctx, c, host, or(w.Path, "/"), heads)
}

// answers says whether a page of the app answers anything but that it is not ready yet.
func (r *Runtime) answers(ctx context.Context, app string, w spec.Web) bool {
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	return ready(r.visit(ctx, app, w, or(w.Host, "localhost"), nil))
}

// ready takes any other error of an app for its answer: many have nothing at the first page, or want a sign-in there.
func ready(status int) bool {
	return status > 0 && status != http.StatusBadGateway && status != http.StatusServiceUnavailable && status != http.StatusGatewayTimeout
}

// status needs the head of the answer alone: a page may be large or never end.
func status(ctx context.Context, c net.Conn, host, path string, heads map[string]string) int {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+host+path, nil)
	if err != nil {
		return 0
	}
	for name, value := range heads {
		req.Header.Set(name, value)
	}
	req.Close = true
	if req.Write(c) != nil {
		return 0
	}
	res, err := http.ReadResponse(bufio.NewReader(io.LimitReader(c, 1<<20)), req) //nolint:bodyclose // its end is that of the connection
	if err != nil {
		return 0
	}
	return res.StatusCode
}

// knock visits the page once after each start as the door does. When it refuses that and takes localhost, the door is told
// to use that.
func (r *Runtime) knock(ctx context.Context, p spec.Plan, s *service) {
	address := r.record(p.App).Address
	u, err := url.Parse(address)
	if p.Web.Host != "" || address == "" || err != nil || s.asked == address {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, knockTime)
	defer cancel()
	heads := p.Web.Forwarded(address, spec.Unknown)
	host, sure := innerHost(u.Host, p.Web.Port, p.Web.SignIn == spec.SignInApp || len(p.Web.Open) > 0, func(host string) int { return r.visit(ctx, p.App, *p.Web, host, heads) })
	if !sure {
		return
	}
	if r.record(p.App).Host != host {
		if err := r.put(p.App, func(x *record) { x.Host = host }); err != nil {
			r.log.Warn("the inner host of a server app was not kept", "app", p.App, "err", err)
			return
		}
	}
	r.set(s, func(s *service) { s.asked = address })
}

// innerHost is empty when the page takes the host its visitors use, or refuses localhost too. It is not sure when an answer
// did not come or was a fault of the app. Where strangers reach the app without the sign-in of Popcan, a page that asks who
// they are is no refusal of its host: as localhost they might get in.
func innerHost(outer string, port int, strangers bool, visit func(host string) int) (host string, sure bool) {
	refused := []int{http.StatusBadRequest, http.StatusMisdirectedRequest}
	if !strangers {
		refused = append(refused, http.StatusUnauthorized, http.StatusForbidden)
	}
	if code := visit(outer); !slices.Contains(refused, code) {
		return "", code > 0 && code < http.StatusInternalServerError
	}
	for _, host := range []string{"localhost:" + strconv.Itoa(port), "localhost"} {
		switch code := visit(host); {
		case code == 0 || code >= http.StatusInternalServerError:
			return "", false
		case code < http.StatusBadRequest:
			return host, true
		}
	}
	return "", true
}

// watchDisks has a loop of its own: an app with very many files makes a measurement take minutes.
func (r *Runtime) watchDisks(ctx context.Context) {
	t := time.NewTicker(diskEvery)
	defer t.Stop()
	var size, swept time.Time
	for {
		if r.ready() == nil {
			swept = r.watchLocks(ctx, swept)
			if now := time.Now(); now.Sub(size) >= sizeEvery || now.Sub(size) >= sizeSoon && r.unmeasured() {
				size = now
				r.measure(ctx)
			}
			grounds := r.grounds()
			r.keepLevels(grounds)
			for _, g := range grounds {
				r.watchDisk(ctx, g)
			}
			if there, err := r.list(ctx); err == nil {
				r.forgotten(ctx, there)
			}
		}
		if r.anyFull() {
			t.Reset(lowEvery)
		} else {
			t.Reset(diskEvery)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (r *Runtime) disk(ctx context.Context) (free, all int64, ok bool) {
	var info struct {
		Store struct {
			GraphRootAllocated int64 `json:"graphRootAllocated"`
			GraphRootUsed      int64 `json:"graphRootUsed"`
		} `json:"store"`
	}
	if err := r.e.Do(ctx, http.MethodGet, "/libpod/info", nil, nil, &info); err != nil || info.Store.GraphRootAllocated <= 0 {
		return 0, 0, false
	}
	free, all = info.Store.GraphRootAllocated-info.Store.GraphRootUsed, info.Store.GraphRootAllocated
	// The engine counts what is kept for root as free, which neither apps nor the server can use.
	if total, usable, ok := space(r.c.Dir); ok && total == all {
		free = min(free, usable)
	}
	return free, all, true
}

func space(dir string) (all, usable int64, ok bool) {
	var fs syscall.Statfs_t
	if syscall.Statfs(dir, &fs) != nil {
		return 0, 0, false
	}
	size := uint64(fs.Bsize)
	return int64(fs.Blocks * size), int64(fs.Bavail * size), true //nolint:gosec // no disk is that large
}

// keepLevels forgets the disks that went.
func (r *Runtime) keepLevels(grounds []ground) {
	r.mu.Lock()
	defer r.mu.Unlock()
	maps.DeleteFunc(r.levels, func(seat string, _ level) bool {
		return !slices.ContainsFunc(grounds, func(g ground) bool { return g.seat == seat })
	})
}

func (r *Runtime) anyFull() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.ContainsFunc(slices.Collect(maps.Values(r.levels)), func(l level) bool { return l.low })
}

func (r *Runtime) watchDisk(ctx context.Context, g ground) {
	free, all, ok := r.free(ctx, g)
	if !ok {
		return
	}
	now := levelOf(g.seat, free, all)
	r.mu.Lock()
	was := r.levels[g.seat]
	r.levels[g.seat] = now
	r.mu.Unlock()
	if now.low && !was.low && g.seat == "" {
		// Of the others the page of the disks tells.
		r.c.Said(Event{Code: DiskLow, Bytes: free})
	}
	if now.empty && !r.endTakes(ctx, g.seat) && (free < was.free || !was.low) {
		r.stopLargest(ctx, g.seat, free)
	}
}

// endTakes ends the copies to a disk of this machine, which go before any app that runs here.
func (r *Runtime) endTakes(ctx context.Context, seat string) (some bool) {
	there, err := r.list(ctx)
	if err != nil {
		return false
	}
	err = r.dropCarries(ctx, there, func(app, side string) bool {
		here := side == string(run.Take) && r.record(app).Seat == seat
		some = some || here
		return here
	})
	return some && err == nil
}

// besideSize is what a move of an app takes beside its own folders.
type besideSize struct{ shared, images, all int64 }

// measured answers what each app takes, how much of it its containers take, and what a move takes beside that. What lies on
// a disk that is away counts as it did last.
func (r *Runtime) measured(ctx context.Context) (out, layers map[string]int64, others map[string]besideSize, err error) {
	got, err := r.folders(ctx, r.main(), folders.Job{Measure: true}, nil, 0)
	if err != nil {
		return nil, nil, nil, err
	}
	out, layers = r.seated(ctx, got.Apps), map[string]int64{}
	var boxes []struct {
		Labels  map[string]string
		ImageID string
		Size    *struct {
			RwSize int64 `json:"rwSize"`
		}
	}
	q := url.Values{"all": {"true"}, "size": {"true"}}
	if err := r.e.Do(ctx, http.MethodGet, "/libpod/containers/json", q, nil, &boxes); err != nil {
		return nil, nil, nil, r.mapErr("measured", err)
	}
	var images []struct {
		ID   string `json:"Id"`
		Size int64
	}
	if err := r.e.Do(ctx, http.MethodGet, "/libpod/images/json", nil, nil, &images); err != nil {
		return nil, nil, nil, r.mapErr("measured", err)
	}
	sizes, uses := map[string]int64{}, map[string]map[string]bool{}
	for _, i := range images {
		sizes[plainID(i.ID)] = i.Size
	}
	for _, c := range boxes {
		n := c.Labels[labelApp]
		if n == "" {
			continue
		}
		if c.Size != nil {
			out[n] += c.Size.RwSize
			layers[n] += c.Size.RwSize
		}
		if uses[n] == nil {
			uses[n] = map[string]bool{}
		}
		uses[n][plainID(c.ImageID)] = true
	}
	all := int64(0)
	for _, n := range got.Shared {
		all += n
	}
	others = map[string]besideSize{}
	for n, x := range r.records() {
		o := besideSize{all: all}
		if p, err := r.f.plan(n, or(x.Runs, x.Next)); err == nil {
			o.shared = sharedSize(p, got.Shared)
		}
		for id := range uses[n] {
			o.images += sizes[id]
		}
		others[n] = o
	}
	return out, layers, others, nil
}

// seated puts what lies on the further disks to what was found on the main one. Of each app only the folder in use counts.
func (r *Runtime) seated(ctx context.Context, found map[string]int64) map[string]int64 {
	records, out := r.records(), map[string]int64{}
	r.mu.Lock()
	for n, x := range records {
		if x.Seat != "" {
			out[n] = r.sizes[n] - r.layers[n]
		}
	}
	r.mu.Unlock()
	for _, g := range r.grounds() {
		if g.seat != "" {
			got, err := r.folders(ctx, g, folders.Job{Measure: true}, nil, 0)
			if err != nil {
				r.log.Warn("a disk with server apps could not be measured", "err", err)
				continue
			}
			found = got.Apps
		}
		for n, size := range found {
			if records[n].Seat == g.seat {
				out[n] = size
			}
		}
	}
	return out
}

// sharedSize counts the shared folders of a plan by the first part of their names, as they are measured.
func sharedSize(p spec.Plan, sizes map[string]int64) (sum int64) {
	seen := map[string]bool{}
	for _, f := range p.Folders {
		top, _, _ := strings.Cut(f.Name, "/")
		if f.Kind != spec.Shared || seen[top] {
			continue
		}
		if top == "." {
			sum = 0
			for _, n := range sizes {
				sum += n
			}
			return sum
		}
		seen[top] = true
		sum += sizes[top]
	}
	return sum
}

// unmeasured says whether an app came since the last measurement.
func (r *Runtime) unmeasured() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for n, x := range r.kept.Apps {
		if _, ok := r.sizes[n]; !ok && x.Runs != "" && !x.Removed {
			return true
		}
	}
	return false
}

func (r *Runtime) measure(ctx context.Context) {
	got, layers, others, err := r.measured(ctx)
	if err != nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for n := range r.kept.Apps {
		got[n] += 0
	}
	r.sizes, r.layers, r.beside = got, layers, others
}

// largest is the wanted app that grew most, "" when none grew by much. Without a measurement of now it is the largest.
func largest(wanted []string, before, now map[string]int64) string {
	name, most := "", int64(grew)
	for _, n := range slices.Sorted(slices.Values(wanted)) {
		size := now[n] - before[n]
		if now == nil {
			size = before[n]
		}
		if size >= most {
			name, most = n, size
		}
	}
	return name
}

// stopLargest stops the running app that grew most on a disk since the last look. The main one is the phone's and the
// database's too.
func (r *Runtime) stopLargest(ctx context.Context, seat string, free int64) {
	got, layers, _, err := r.measured(ctx)
	r.mu.Lock()
	before, had := r.sizes, r.layers
	r.mu.Unlock()
	if err != nil {
		got = nil
	}
	wanted := []string{}
	for n, x := range r.records() {
		if x.Wanted && (seat == "" || x.Seat == seat) {
			wanted = append(wanted, n)
		}
	}
	name := ""
	if before != nil {
		name = largest(owners(wanted), r.on(seat, before, had), r.on(seat, got, layers))
	}
	if got != nil && (before == nil || name != "") {
		r.mu.Lock()
		r.sizes, r.layers = got, layers
		r.mu.Unlock()
	}
	if name == "" {
		return
	}
	ctx, a, done, err := r.take(ctx, name, true)
	if err != nil {
		return
	}
	defer done()
	x := r.record(name)
	p, err := r.planOf(ctx, name, x.Runs, x.RunsMark)
	if err != nil || !x.Wanted {
		return
	}
	if err := r.off(ctx, a, name, p, x.RunsMark, DiskFull); err != nil {
		r.log.Warn("the disk is nearly full and a server app could not be stopped", "app", name, "err", err)
	}
	r.c.Said(Event{Code: DiskFull, App: name, Seat: seat, Bytes: free})
}
