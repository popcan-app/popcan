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
			next := r.next(records, there)
			for name, x := range records {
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
		return cmp.Or(records[a].Since.Compare(records[b].Since), strings.Compare(a, b))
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
		return cmp.Or(records[a].Since.Compare(records[b].Since), strings.Compare(a, b))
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
		return cmp.Or(records[a].Since.Compare(records[b].Since), strings.Compare(a, b))
	})
	for _, name := range waits {
		takes := r.takes(name, records[name])
		if sum+takes > most {
			continue
		}
		if err := r.put(name, func(x *record) { x.Wanted, x.GaveUp, x.Done = true, "", "" }); err != nil {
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
		if err != nil {
			if x.Wanted && !r.expired(x) {
				return
			}
			p, err = r.planOf(ctx, name, x.Runs, x.RunsMark)
		}
		switch {
		case err != nil:
		case !x.Wanted:
			err = r.down(ctx, a, p, x.RunsMark, nil)
		case r.expired(x):
			err = r.off(ctx, a, name, p, x.RunsMark, "")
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
		if s.again.IsZero() {
			if gave, err := r.ended(ctx, a, p, mark, v, s, now); err != nil || gave {
				return err
			}
		}
		if !s.again.IsZero() && !now.Before(s.again) {
			r.set(s, func(s *service) { s.again = time.Time{} })
			if err := r.startOne(ctx, a, p, mark, v); err != nil {
				return err
			}
		}
	}
	if p.Web != nil && !there[named(p.App, mark, "-pipe")].runs() {
		resume = true
	}
	if resume && !now.Before(a.later) {
		err := r.up(ctx, a, p, mark, true)
		if errors.Is(err, run.ErrNeeds) {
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

func (r *Runtime) sees(s *service, c found) {
	r.set(s, func(s *service) {
		started := time.Unix(c.StartedAt, 0)
		if !s.seen || !s.started.Equal(started) {
			s.events, s.killed = "", 0
			if !s.seen {
				s.killed = -1
			}
			s.seen, s.started, s.again, s.checked, s.fails = true, started, time.Time{}, time.Time{}, 0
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

// ended decides what follows when a service ended by itself. gave says that the whole app was stopped.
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
			s.state, s.again = run.Failing, now.Add(time.Duration(len(s.ends)-1)*5*time.Second)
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
		return true, r.off(ctx, a, p.App, p, mark, Crashed)
	}
	return false, nil
}

// up starts the pipe and the services in their order. resume leaves what ran to its end as it is.
func (r *Runtime) up(ctx context.Context, a *app, p spec.Plan, mark string, resume bool) error {
	there, err := r.list(ctx)
	if err != nil {
		return err
	}
	if pipe := named(p.App, mark, "-pipe"); p.Web != nil && !there[pipe].runs() {
		if err := r.folderOfDoor(ctx, p.App); err != nil {
			return err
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
		if resume && r.record(p.App).done(name) {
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
	_, err := r.folders(ctx, folders.Job{Door: app}, nil, 0)
	return folderErr(err)
}

func (r *Runtime) await(ctx context.Context, a *app, p spec.Plan, mark string, n spec.Need) error {
	v, ok := p.Service(n.Service)
	if !ok || n.Until == spec.Started {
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
	name := named(p.App, mark, v.Name)
	if err := r.join(ctx, p, v.Name, name); err != nil {
		return err
	}
	if err := r.act(ctx, name, "init", nil); err != nil {
		return err
	}
	var want []folders.Mounted
	for _, m := range v.Mounts {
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
			return run.ErrUnavailable
		}
		if _, err := r.folders(ctx, folders.Job{Mounted: want}, nil, c.State.Pid); err != nil {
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
	if p.Web != nil {
		if err := r.act(ctx, named(p.App, mark, "-pipe"), "stop", nil); err != nil && !errors.Is(err, run.ErrNotFound) {
			errs = append(errs, err)
		}
	}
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
	was, checked, started, fails := s.state, s.checked, s.started, s.fails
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
	if c.Labels[labelCheck] != "" {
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
			next = run.Failing
		}
	} else {
		if now.Sub(started) < settle {
			return
		}
		if p.Web == nil || p.Web.Service != v.Name || r.answers(ctx, p) {
			next = run.Healthy
		}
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

// answers says whether the page of the app answers anything that is HTTP.
func (r *Runtime) answers(ctx context.Context, p spec.Plan) bool {
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	c, err := r.Dial(ctx, p.App, p.Web.Service, p.Web.Port)
	if err != nil {
		return false
	}
	defer c.Close()
	defer context.AfterFunc(ctx, func() { _ = c.Close() })()
	if p.Web.TLS {
		c = tls.Client(c, &tls.Config{InsecureSkipVerify: true}) //nolint:gosec // a certificate of the app itself, over a socket
	}
	return speaksHTTP(ctx, c, or(p.Web.Host, "localhost"), or(p.Web.Path, "/"))
}

func speaksHTTP(ctx context.Context, c net.Conn, host, path string) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+host+path, nil)
	if err != nil {
		return false
	}
	req.Close = true
	if req.Write(c) != nil {
		return false
	}
	res, err := http.ReadResponse(bufio.NewReader(io.LimitReader(c, 1<<20)), req)
	if err != nil {
		return false
	}
	return res.Body.Close() == nil
}

// watchDisks has a loop of its own: an app with very many files makes a measurement take minutes.
func (r *Runtime) watchDisks(ctx context.Context) {
	t := time.NewTicker(diskEvery)
	defer t.Stop()
	var size time.Time
	for {
		if r.ready() == nil {
			if now := time.Now(); now.Sub(size) >= sizeEvery || now.Sub(size) >= sizeSoon && r.unmeasured() {
				size = now
				r.measure(ctx)
			}
			r.watchDisk(ctx)
			if there, err := r.list(ctx); err == nil {
				r.forgotten(ctx, there)
			}
		}
		if r.full() {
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

func (r *Runtime) watchDisk(ctx context.Context) {
	free, all, ok := r.disk(ctx)
	if !ok {
		return
	}
	low := free < min(all/10, diskFloor)
	r.mu.Lock()
	was, before := r.low, r.free
	r.low, r.empty, r.free = low, free < diskEmpty, free
	r.mu.Unlock()
	if low && !was {
		r.c.Said(Event{Code: DiskLow, Bytes: free})
	}
	if free < diskEmpty && !r.endTakes(ctx) && (free < before || !was) {
		r.stopLargest(ctx, free)
	}
}

// endTakes ends the copies to this machine, which go before any app that runs here.
func (r *Runtime) endTakes(ctx context.Context) (some bool) {
	there, err := r.list(ctx)
	if err != nil {
		return false
	}
	err = r.dropCarries(ctx, there, func(_, side string) bool {
		some = some || side == string(run.Take)
		return side == string(run.Take)
	})
	return some && err == nil
}

// besideSize is what a move of an app takes beside its own folders.
type besideSize struct{ shared, images int64 }

func (r *Runtime) measured(ctx context.Context) (map[string]int64, map[string]besideSize, error) {
	got, err := r.folders(ctx, folders.Job{Measure: true}, nil, 0)
	if err != nil {
		return nil, nil, err
	}
	out := got.Apps
	if out == nil {
		out = map[string]int64{}
	}
	var all []struct {
		Labels  map[string]string
		ImageID string
		Size    *struct {
			RwSize int64 `json:"rwSize"`
		}
	}
	q := url.Values{"all": {"true"}, "size": {"true"}}
	if err := r.e.Do(ctx, http.MethodGet, "/libpod/containers/json", q, nil, &all); err != nil {
		return nil, nil, r.mapErr("measured", err)
	}
	var images []struct {
		ID   string `json:"Id"`
		Size int64
	}
	if err := r.e.Do(ctx, http.MethodGet, "/libpod/images/json", nil, nil, &images); err != nil {
		return nil, nil, r.mapErr("measured", err)
	}
	sizes, uses := map[string]int64{}, map[string]map[string]bool{}
	for _, i := range images {
		sizes[plainID(i.ID)] = i.Size
	}
	for _, c := range all {
		n := c.Labels[labelApp]
		if n == "" {
			continue
		}
		if c.Size != nil {
			out[n] += c.Size.RwSize
		}
		if uses[n] == nil {
			uses[n] = map[string]bool{}
		}
		uses[n][plainID(c.ImageID)] = true
	}
	others := map[string]besideSize{}
	for n, x := range r.records() {
		o := besideSize{}
		if p, err := r.f.plan(n, or(x.Runs, x.Next)); err == nil {
			o.shared = sharedSize(p, got.Shared)
		}
		for id := range uses[n] {
			o.images += sizes[id]
		}
		others[n] = o
	}
	return out, others, nil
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
	got, others, err := r.measured(ctx)
	if err != nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for n := range r.kept.Apps {
		got[n] += 0
	}
	r.sizes, r.beside = got, others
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

// stopLargest stops the running app that grew most since the last look. The disk is the phone's and the database's too.
func (r *Runtime) stopLargest(ctx context.Context, free int64) {
	got, _, err := r.measured(ctx)
	r.mu.Lock()
	before := r.sizes
	r.mu.Unlock()
	if err != nil {
		got = nil
	}
	wanted := []string{}
	for n, x := range r.records() {
		if x.Wanted {
			wanted = append(wanted, n)
		}
	}
	name := ""
	if before != nil {
		name = largest(wanted, before, got)
	}
	if got != nil && (before == nil || name != "") {
		r.mu.Lock()
		r.sizes = got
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
	r.c.Said(Event{Code: DiskFull, App: name, Bytes: free})
}
