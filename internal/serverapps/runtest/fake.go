// Package runtest has the suite every run.Runtime passes, and a runtime without an engine.
package runtest

import (
	"context"
	"crypto/sha256"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// Fake runs apps in its own memory. Its clock is the caller's.
type Fake struct {
	now func() time.Time

	mu     sync.Mutex
	images map[string]bool
	last   map[string]int64
	apps   map[string]*fakeApp
	data   map[string]bool
	files  map[string]map[string][]byte
	away   bool

	own map[string]*ownData

	programs map[string]func(run.Command) (run.Result, error)
	did      map[string][]run.Command

	folders *folders

	// disks are those beside the main one, seats where the folders of each app lie.
	disks map[string]*run.Room
	seats map[string]string
}

type fakeApp struct {
	// emptied is an app whose files left its disk.
	emptied bool
	// resumes is an app that ran when its disk went.
	resumes bool
	// adds are the places its image has now, made those of the next containers, added those of the ones that run.
	adds, made, added int
	came              bool
	placement         int64
	next              spec.Plan
	runs              *spec.Plan
	// address and runsAt are those the containers of next and runs were made with, empty when they hold none.
	address, runsAt string
	state           run.State
	since           time.Time
	until           time.Time
	broken          map[string]bool
	before          bool
}

var _ run.Runtime = (*Fake)(nil)

func NewFake(now func() time.Time) *Fake {
	return &Fake{now: now, images: map[string]bool{}, last: map[string]int64{}, apps: map[string]*fakeApp{}, data: map[string]bool{}, files: map[string]map[string][]byte{}, own: map[string]*ownData{}, programs: map[string]func(run.Command) (run.Result, error){}, did: map[string][]run.Command{}, folders: newFolders(), disks: map[string]*run.Room{}, seats: map[string]string{}}
}

// Away makes every call answer ErrUnavailable. Apps go on.
func (f *Fake) Away(away bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.away = away
}

// Break makes a service fail its health check, or heals it. An app with pages is as well as the services of those.
func (f *Fake) Break(app, service string, broken bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if a := f.apps[app]; a != nil {
		a.broken[service] = broken
	}
}

// Rejoin makes everything here one from before the machine joined.
func (f *Fake) Rejoin() {
	f.mu.Lock()
	defer f.mu.Unlock()
	clear(f.last)
	for _, a := range f.apps {
		a.before, a.state, a.until = true, run.Stopped, time.Time{}
	}
}

// Adds is an image that turns out to declare one more place: the next Prepare makes other containers for the same plan.
func (f *Fake) Adds(app string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.apps[app].adds++
}

// Came says that the last Prepare of an app looked for places its image does not name.
func (f *Fake) Came(app string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.apps[app] != nil && f.apps[app].came
}

// HasData says whether folders of the app are here.
// Hide has the machine know nothing of an app until back is called, as without the disk its folders are on.
func (f *Fake) Hide(app string) (back func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	a := f.apps[app]
	delete(f.apps, app)
	return func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.apps[app] = a
	}
}

func (f *Fake) HasData(app string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.data[app]
}

func (f *Fake) enter(ctx context.Context) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f.mu.Lock()
	if f.away {
		f.mu.Unlock()
		return nil, run.ErrUnavailable
	}
	for _, a := range f.apps {
		if a.state == run.Healthy && !a.until.IsZero() && !f.now().Before(a.until) {
			a.state, a.since, a.until = run.Stopped, a.until, time.Time{}
		}
	}
	return f.mu.Unlock, nil
}

func (f *Fake) find(app string, placement int64) (*fakeApp, error) {
	if placement < f.last[app] {
		return nil, run.ErrPlacement
	}
	a := f.apps[app]
	if a == nil || a.before || a.placement != placement {
		return nil, run.ErrNotFound
	}
	return a, nil
}

func (f *Fake) Pull(ctx context.Context, images []spec.Image, said func(devices.Fetched)) error {
	leave, err := f.enter(ctx)
	if err != nil {
		return err
	}
	defer leave()
	for _, i := range images {
		if i.Digest == "" {
			return run.ErrInvalid
		}
	}
	for i, img := range images {
		f.images[img.String()] = true
		if said != nil {
			said(devices.Fetched{Bytes: int64(i + 1), Total: int64(len(images))})
		}
	}
	return nil
}

func (f *Fake) MissingFiles(ctx context.Context, app string, sums []string) ([]string, error) {
	leave, err := f.enter(ctx)
	if err != nil {
		return nil, err
	}
	defer leave()
	out := []string{}
	for _, s := range sums {
		if _, ok := f.files[app][s]; !ok {
			out = append(out, s)
		}
	}
	return out, nil
}

func (f *Fake) PutFile(ctx context.Context, app, sum string, data []byte) error {
	leave, err := f.enter(ctx)
	if err != nil {
		return err
	}
	defer leave()
	if fmt.Sprintf("%x", sha256.Sum256(data)) != sum {
		return run.ErrInvalid
	}
	if f.files[app] == nil {
		f.files[app] = map[string][]byte{}
	}
	f.files[app][sum] = data
	return nil
}

// Mounted is what the app that runs finds in one of the owner's own files, before values are filled in.
func (f *Fake) Mounted(app, name string) (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	a := f.apps[app]
	if a == nil || a.runs == nil || a.state != run.Healthy {
		return "", false
	}
	for _, x := range a.runs.Files {
		if x.Path == name {
			b, ok := f.files[app][x.Sum]
			return string(b), ok
		}
	}
	return "", false
}

func (f *Fake) Prepare(ctx context.Context, s run.Slot) error {
	if err := s.Check(); err != nil {
		return err
	}
	leave, err := f.enter(ctx)
	if err != nil {
		return err
	}
	defer leave()
	app := s.Plan.App
	if s.Placement < f.last[app] {
		return run.ErrPlacement
	}
	for _, x := range s.Plan.Services {
		if !f.images[x.Image.String()] {
			return run.ErrMissing
		}
	}
	for _, x := range s.Plan.Files {
		if _, ok := f.files[app][x.Sum]; !ok {
			return run.ErrFiles
		}
	}
	a := f.apps[app]
	if a != nil && a.before {
		return run.ErrBefore
	}
	if f.data[app] && s.Placement == f.last[app] && s.Seat != f.seats[app] {
		return run.ErrState
	}
	if a != nil && s.Seat != f.seats[app] && (a.state == run.Healthy || a.resumes) {
		return run.ErrState
	}
	if err := f.ready(s.Seat); err != nil {
		return err
	}
	if a == nil {
		a = &fakeApp{state: run.Prepared, since: f.now(), broken: map[string]bool{}}
		f.apps[app] = a
	}
	if a.emptied && a.placement == s.Placement {
		return run.ErrGone
	}
	a.emptied = false
	a.placement, a.next, a.address = s.Placement, s.Plan, ""
	if s.Plan.HoldsAddress() {
		a.address = s.Address
	}
	a.made, a.came = a.adds, s.Came
	maps.DeleteFunc(f.files[app], func(sum string, _ []byte) bool {
		has := func(p *spec.Plan) bool {
			return p != nil && slices.ContainsFunc(p.Files, func(x spec.File) bool { return x.Sum == sum })
		}
		return !has(&a.next) && !has(a.runs)
	})
	f.last[app], f.data[app], f.seats[app] = s.Placement, true, s.Seat
	return nil
}

func (f *Fake) Start(ctx context.Context, app string, placement int64, trial time.Duration) error {
	leave, err := f.enter(ctx)
	if err != nil {
		return err
	}
	defer leave()
	if trial < 0 || trial > run.MaxTrial {
		return run.ErrInvalid
	}
	a, err := f.find(app, placement)
	if err != nil {
		return err
	}
	if err := f.ready(f.seats[app]); err != nil {
		return err
	}
	if a.emptied {
		return run.ErrGone
	}
	if a.state == run.Healthy {
		if hash(*a.runs) != hash(a.next) || a.runsAt != a.address || a.added != a.made {
			return run.ErrState
		}
	} else {
		plan := a.next
		a.runs, a.runsAt, a.added, a.state, a.since = &plan, a.address, a.made, run.Healthy, f.now()
	}
	a.until = time.Time{}
	if trial > 0 {
		a.until = f.now().Add(trial)
	}
	return nil
}

func (f *Fake) Confirm(ctx context.Context, app string, placement int64) error {
	leave, err := f.enter(ctx)
	if err != nil {
		return err
	}
	defer leave()
	a, err := f.find(app, placement)
	if err != nil {
		return err
	}
	if a.state != run.Healthy {
		return run.ErrState
	}
	a.until = time.Time{}
	return nil
}

func (f *Fake) Stop(ctx context.Context, app string, placement int64) error {
	leave, err := f.enter(ctx)
	if err != nil {
		return err
	}
	defer leave()
	a, err := f.find(app, placement)
	if err != nil {
		return err
	}
	a.resumes = false
	if a.state == run.Healthy {
		a.state, a.since, a.until = run.Stopped, f.now(), time.Time{}
	}
	return nil
}

func (f *Fake) Remove(ctx context.Context, app string, placement int64, data bool) error {
	leave, err := f.enter(ctx)
	if err != nil {
		return err
	}
	defer leave()
	if placement < f.last[app] {
		return run.ErrPlacement
	}
	a := f.apps[app]
	if a != nil && a.placement != placement || a == nil && placement != f.last[app] {
		return run.ErrNotFound
	}
	if data {
		if a != nil && a.state == run.Healthy {
			return run.ErrState
		}
		if err := f.ready(f.seats[app]); err != nil {
			return err
		}
		delete(f.seats, app)
		delete(f.data, app)
		f.folders.mu.Lock()
		delete(f.folders.text, app)
		f.folders.mu.Unlock()
	}
	delete(f.apps, app)
	delete(f.files, app)
	return nil
}

func (f *Fake) State(ctx context.Context) ([]run.AppState, error) {
	leave, err := f.enter(ctx)
	if err != nil {
		return nil, err
	}
	defer leave()
	out := []run.AppState{}
	for _, name := range slices.Sorted(maps.Keys(f.apps)) {
		a := f.apps[name]
		plan := a.next
		if a.runs != nil {
			plan = *a.runs
		}
		s := run.AppState{App: name, Placement: a.placement, Plan: hash(plan), State: a.state, AllShared: int64(len(f.Text(SharedText(".")))), Trial: !a.until.IsZero(), Before: a.before, Seat: f.seats[name], Services: []run.ServiceState{}}
		if next := hash(a.next); next != s.Plan || a.runs != nil && a.added != a.made {
			s.Next = next
		}
		if a.state == run.Healthy {
			s.Memory = plan.Memory()
		}
		if f.ready(s.Seat) != nil {
			s.Why = run.WhyAway
		} else if a.emptied {
			s.Why = run.WhyGone
		}
		for _, x := range plan.Services {
			st := a.state
			if st == run.Healthy && a.broken[x.Name] {
				if st = run.Failing; plan.Web == nil || plan.WebAt(x.Name) != nil {
					s.State = run.Failing
				}
			}
			s.Services = append(s.Services, run.ServiceState{Service: x.Name, State: st, Since: a.since})
		}
		out = append(out, s)
	}
	return out, nil
}

func (f *Fake) service(app, name string) error {
	a := f.apps[app]
	if a == nil {
		return run.ErrNotFound
	}
	if _, ok := a.next.Service(name); !ok && name != "" {
		return run.ErrNotFound
	}
	return nil
}

func (f *Fake) Logs(ctx context.Context, app, service string, since time.Time, most int) ([]run.Line, error) {
	leave, err := f.enter(ctx)
	if err != nil {
		return nil, err
	}
	defer leave()
	if err := f.service(app, service); err != nil {
		return nil, err
	}
	out := []run.Line{}
	a := f.apps[app]
	if a.runs == nil || a.since.Before(since) {
		return out, nil
	}
	for _, x := range a.runs.Services {
		if service == "" || service == x.Name {
			out = append(out, run.Line{Service: x.Name, At: a.since, Text: "started"})
		}
	}
	return out[max(0, len(out)-max(0, min(most, run.MaxLines))):], nil
}

func (f *Fake) Dump(ctx context.Context, app string, placement int64, d spec.Database) error {
	leave, err := f.enter(ctx)
	if err != nil {
		return err
	}
	defer leave()
	a, err := f.find(app, placement)
	if err != nil {
		return err
	}
	if err := f.service(app, d.Service); err != nil || d.Service == "" {
		return run.ErrNotFound
	}
	if err := f.ready(f.seats[app]); err != nil {
		return err
	}
	if a.state != run.Healthy {
		return run.ErrState
	}
	return nil
}

func hash(p spec.Plan) string {
	h, _ := spec.Hash(p)
	return h
}

// Plan is what an app here runs, or what it runs once it starts.
func (f *Fake) Plan(ctx context.Context, app string) (spec.Plan, error) {
	leave, err := f.enter(ctx)
	if err != nil {
		return spec.Plan{}, err
	}
	defer leave()
	a := f.apps[app]
	switch {
	case a == nil || a.before:
		return spec.Plan{}, run.ErrNotFound
	case a.runs != nil:
		return *a.runs, nil
	}
	return a.next, nil
}

// Has says whether an image is here.
func (f *Fake) Has(i spec.Image) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.images[i.String()]
}

func (f *Fake) Sweep(ctx context.Context, keep []spec.Image) error {
	leave, err := f.enter(ctx)
	if err != nil {
		return err
	}
	defer leave()
	used := map[string]bool{}
	for _, i := range keep {
		used[i.String()] = true
	}
	for _, a := range f.apps {
		for _, x := range a.next.Services {
			used[x.Image.String()] = true
		}
		if a.runs != nil {
			for _, x := range a.runs.Services {
				used[x.Image.String()] = true
			}
		}
	}
	maps.DeleteFunc(f.images, func(i string, _ bool) bool { return !used[i] })
	return nil
}

func (f *Fake) Erase(ctx context.Context) error {
	leave, err := f.enter(ctx)
	if err != nil {
		return err
	}
	defer leave()
	clear(f.images)
	clear(f.last)
	clear(f.apps)
	maps.DeleteFunc(f.data, func(app string, _ bool) bool { return f.seats[app] == "" })
	clear(f.seats)
	clear(f.files)
	return nil
}
