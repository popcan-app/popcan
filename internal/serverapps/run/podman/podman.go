// Package podman runs server apps in an engine of their own, a rootless Podman beside the one of the phone.
package podman

import (
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	backup "github.com/popcan-app/popcan/internal/backup/engine"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/engine"
	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/serverapps/folders"
	"github.com/popcan-app/popcan/internal/serverapps/pipe"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/textcap"
)

// What host/ sets up on the machine.
const (
	DefaultRun     = "/run/popcan-apps"
	DefaultDoors   = "/run/popcan-doors"
	DefaultWays    = "/run/popcan-ways"
	DefaultFolders = "/var/lib/popcan-apps"
	DefaultMemory  = "/run/popcan-host/apps"
	DefaultCgroups = "/run/popcan-cgroups"
	DefaultOwner   = 2100

	maxLogLine = 4000
	maxLogs    = 8 << 20
)

type Code string

const (
	// Memory: a service, or a process in it, was ended by the kernel because the limit was reached.
	Memory Code = "memory"
	// Crashed: a service ended too often, so its app was stopped.
	Crashed Code = "crashed"
	// Unready: a service others wait for did not become ready after a restart of the machine.
	Unready Code = "unready"
	// DiskLow: no images and no new apps until there is room.
	DiskLow Code = "disk-low"
	// DiskFull: the app that grew most was stopped.
	DiskFull Code = "disk-full"
	// NoRoom: the app did not come back with the machine, because the limits of all are more than there is.
	NoRoom Code = "no-room"
	// LocksLow: the engine has room for few more containers and volumes. App is the one that keeps most of the nameless
	// volumes, if any does.
	LocksLow Code = "locks-low"
)

type Event struct {
	Code Code
	// Seat is the further disk that is full, empty for the main one.
	Seat    string
	App     string
	Service string
	Bytes   int64
}

type Config struct {
	// Dir keeps what should run, in the server's own data.
	Dir   string
	Image Image
	// Said hears what the owner should know. It must not wait.
	Said func(Event)
	Log  *slog.Logger
	Now  func() time.Time

	// Empty ones are what host/ sets up.
	Run, Doors, Ways, Folders, Memory string
	// Cgroups is where the machine's cgroups can be read.
	Cgroups string
	Owner   uint32
	// Dial replaces the way to the engine in tests.
	Dial func(ctx context.Context) (net.Conn, error)

	// Restic is the program of the backups on a runner, Backups the way to where they lie. Without one of them no app is
	// copied or put back.
	Restic  func(backup.Runner) backup.Engine
	Backups func(ctx context.Context, address string) (net.Conn, error)
	// Inward takes what apps open to spec.Host. Without it no app reaches Popcan.
	Inward objects.Inward
	// Disks are the further disks of this machine as they are now, also those that are away. Without it there is only the
	// main one.
	Disks func() []Disk
	// Popcan is the id a card on a further disk names as its owner.
	Popcan func() string
}

// Disk is a further disk. Only one that is Ready has a Folder and a Device, the number of its file system as mountinfo has
// it. Free is -1 while nobody knows.
type Disk struct {
	ID         string
	Ready      bool
	Folder     string
	Device     string
	Free, Size int64
}

type Runtime struct {
	c     Config
	e     *engine.Engine
	log   *slog.Logger
	f     files
	carry sync.Mutex
	// patience is how long a program in an app may take.
	patience time.Duration
	// admit lets one app at a time ask for room and take it.
	admit sync.Mutex
	// images is held for reading while images are fetched and containers made, for writing while images go.
	images sync.RWMutex

	ways ways

	mu   sync.Mutex
	kept kept
	apps map[string]*app
	away bool
	// levels is how full each disk is, by seat. While one is empty not even a start is allowed there.
	levels map[string]level
	// tight is true while few locks are free.
	tight bool
	sizes map[string]int64
	// layers is the part of sizes that the containers of an app take, always on the main disk.
	layers map[string]int64
	// beside is what else a move of an app takes along.
	beside map[string]besideSize
	pulls  map[int]context.CancelFunc
	last   int
	// boot tells the containers of copies from those an earlier run left.
	boot string
	// dumps are those written since the last copy of an app.
	dumps map[string]note
}

// app is what is known while the server runs.
type app struct {
	turn chan struct{}
	// copying is held by whoever works on the dumps of the app or on what lies beside it.
	copying chan struct{}
	// doing is held by a program in a container of the app until it ends.
	doing chan struct{}
	// cancel ends the work that has the turn.
	cancel   context.CancelFunc
	services map[string]*service
	// later holds back the next try to bring the app up after one that failed.
	later time.Time
	// turned is when the app got its turn to come up after a restart of the machine.
	turned time.Time
	// fault is why the last try to bring the app up failed.
	fault error
	// missing says that its folders were not on its disk.
	missing bool
}

type service struct {
	seen    bool
	started time.Time
	since   time.Time
	state   run.State
	exit    int
	memory  bool
	// fault is why it could not be started again.
	fault error
	// blind says that the program of its check is not in its image, asked the address its page was asked at.
	blind   bool
	asked   string
	ends    []time.Time
	again   time.Time
	checked time.Time
	fails   int
	// events is the file that counts the processes the kernel ended for want of memory, killed how many there were, -1
	// when that is not known yet.
	events  string
	killed  int64
	starved time.Time
	// said is when that was told last.
	said time.Time
}

// finished says that it ended with 0 by itself and is not to be started again.
func (s *service) finished() bool { return s.seen && s.state == run.Stopped && s.exit == 0 }

type found struct {
	Names     []string
	State     string
	ExitCode  int
	Created   time.Time
	StartedAt int64
	Pid       int
	ImageID   string
	Networks  []string
	Labels    map[string]string
}

func (f found) runs() bool { return f.State == "running" }

var _ run.Runtime = (*Runtime)(nil)

func New(c Config) (*Runtime, error) {
	c.Run, c.Doors, c.Ways, c.Folders = or(c.Run, DefaultRun), or(c.Doors, DefaultDoors), or(c.Ways, DefaultWays), or(c.Folders, DefaultFolders)
	c.Memory, c.Owner, c.Cgroups = or(c.Memory, DefaultMemory), or(c.Owner, DefaultOwner), or(c.Cgroups, DefaultCgroups)
	if c.Now == nil {
		c.Now = time.Now
	}
	if c.Said == nil {
		c.Said = func(Event) {}
	}
	if c.Dial == nil {
		c.Dial = func(ctx context.Context) (net.Conn, error) { return open(ctx, c.Run, "podman.sock", c.Owner) }
	}
	r := &Runtime{c: c, e: engine.Over(c.Dial), log: or(c.Log, slog.Default()), f: files{c.Dir}, apps: map[string]*app{}, pulls: map[int]context.CancelFunc{}, boot: rand.Text(), dumps: map[string]note{}, levels: map[string]level{}, patience: run.CommandTime}
	var err error
	if r.kept, err = r.f.load(); err != nil {
		return nil, err
	}
	if r.kept.Broken {
		r.log.Error("the list of server apps could not be read and began anew")
	}
	if r.kept.Salt == "" {
		r.kept.Salt = rand.Text()
		if err := r.f.save(r.kept); err != nil {
			return nil, err
		}
	}
	return r, nil
}

// blame finds out whether the engine refuses everything: then it starts nothing of ours either.
func (r *Runtime) blame(ctx context.Context, err error) error {
	if !errors.Is(err, run.ErrRefused) {
		return err
	}
	if _, own := r.folders(ctx, r.main(), folders.Job{}, nil, 0); errors.Is(own, run.ErrRefused) {
		return run.ErrEngine
	}
	return err
}

// mapErr turns an error of the engine into one of the contract. Its words are only for the log.
func (r *Runtime) mapErr(what string, err error) error {
	if e, ok := errors.AsType[*engine.Error](err); ok {
		r.log.Warn("the engine for server apps refused", "what", what, "said", e.Message)
	}
	switch e, _ := errors.AsType[*engine.Error](err); {
	case err == nil, errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return err
	case e != nil && strings.Contains(e.Message, "no space left"):
		return run.ErrDisk
	case errors.Is(err, engine.ErrMissing):
		return run.ErrNotFound
	case e != nil:
		return run.ErrRefused
	}
	return run.ErrUnavailable
}

// memory is what all apps together may take, as root's script last said. Without it the engine is not to be used.
func (r *Runtime) memory() (int64, bool) {
	b, err := os.ReadFile(r.c.Memory)
	if err != nil {
		return 0, false
	}
	v, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "memory=")
	n, err := strconv.ParseInt(v, 10, 64)
	return n, ok && err == nil && n > 0
}

func (r *Runtime) ready() error {
	if _, ok := r.memory(); !ok {
		return run.ErrUnavailable
	}
	return nil
}

func (r *Runtime) record(name string) record {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.kept.Apps[name]
}

// put changes what is kept of an app, on the disk first.
func (r *Runtime) put(name string, change func(*record)) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	x := r.kept.Apps[name]
	change(&x)
	next := r.kept
	next.Apps = maps.Clone(r.kept.Apps)
	next.Apps[name] = x
	if err := r.f.save(next); err != nil {
		return err
	}
	r.kept = next
	return nil
}

func (r *Runtime) live(name string) *app {
	r.mu.Lock()
	defer r.mu.Unlock()
	a := r.apps[name]
	if a == nil {
		a = &app{turn: make(chan struct{}, 1), copying: make(chan struct{}, 1), doing: make(chan struct{}, 1), services: map[string]*service{}}
		r.apps[name] = a
	}
	return a
}

// take waits for the turn of an app. A stop does not wait for a start: it ends it.
func (r *Runtime) take(ctx context.Context, name string, now bool) (context.Context, *app, func(), error) {
	a := r.live(name)
	if now {
		r.mu.Lock()
		if a.cancel != nil {
			a.cancel()
		}
		r.mu.Unlock()
	}
	select {
	case a.turn <- struct{}{}:
	case <-ctx.Done():
		return nil, nil, nil, ctx.Err()
	}
	ctx, done := r.begin(ctx, a)
	return ctx, a, done, nil
}

func (r *Runtime) begin(ctx context.Context, a *app) (context.Context, func()) {
	ctx, cancel := context.WithCancel(ctx)
	r.mu.Lock()
	a.cancel = cancel
	r.mu.Unlock()
	return ctx, func() {
		r.mu.Lock()
		a.cancel = nil
		r.mu.Unlock()
		cancel()
		<-a.turn
	}
}

func (r *Runtime) set(s *service, change func(*service)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	was := s.state
	change(s)
	if s.state != was {
		s.since = r.c.Now()
	}
}

func (r *Runtime) one(a *app, name string) *service {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := a.services[name]
	if s == nil {
		s = &service{since: r.c.Now()}
		a.services[name] = s
	}
	return s
}

func (r *Runtime) find(name string, placement int64) (record, error) {
	x := r.record(name)
	if placement < x.Placement {
		return x, run.ErrPlacement
	}
	if x.Removed || x.Before || x.Placement != placement || x.Next == "" {
		return x, run.ErrNotFound
	}
	return x, nil
}

func (r *Runtime) list(ctx context.Context) (map[string]found, error) {
	if err := r.ready(); err != nil {
		return nil, err
	}
	var all []found
	q := engine.Filters(map[string][]string{"label": {labelRole}})
	q.Set("all", "true")
	if err := r.e.Do(ctx, http.MethodGet, "/libpod/containers/json", q, nil, &all); err != nil {
		return nil, r.mapErr("list", err)
	}
	out := make(map[string]found, len(all))
	for _, c := range all {
		if len(c.Names) > 0 {
			out[c.Names[0]] = c
		}
	}
	return out, nil
}

func (r *Runtime) Pull(ctx context.Context, images []spec.Image, said func(devices.Fetched)) error {
	for _, i := range images {
		if i.Digest == "" || i.Source == "" {
			return run.ErrInvalid
		}
	}
	if err := r.ready(); err != nil {
		return err
	}
	r.images.RLock()
	defer r.images.RUnlock()
	ctx, done := r.pull(ctx)
	defer done()
	var before devices.Fetched
	for _, i := range images {
		if _, err := r.image(ctx, i); err == nil {
			continue
		} else if !errors.Is(err, run.ErrMissing) {
			return err
		}
		if r.full("") {
			return run.ErrDisk
		}
		var last devices.Fetched
		err := r.e.PullQuietly(ctx, i.Source+"@"+i.Digest, func(f engine.Fetched) {
			last = devices.Fetched{Bytes: before.Bytes + f.Bytes, Total: before.Total + f.Total, Unpacking: f.Unpacking}
			if said != nil {
				said(last)
			}
		})
		switch {
		case errors.Is(err, engine.ErrFull):
			return run.ErrDisk
		case errors.Is(err, engine.ErrDownload):
			return r.undelivered(i, err)
		case err != nil:
			return r.mapErr("pull", err)
		}
		before.Bytes, before.Total = last.Bytes, last.Total
	}
	return nil
}

// undelivered tells a registry that refuses from a way to it that is cut.
func (r *Runtime) undelivered(i spec.Image, err error) error {
	e, _ := errors.AsType[*engine.DownloadError](err)
	if e == nil {
		return devices.ErrDownload
	}
	said := strings.ToLower(e.Said)
	r.log.Warn("an image of a server app was not downloaded", "image", i.String(), "status", e.Status, "said", textcap.Line(e.Said, maxLogLine))
	has := func(words ...string) bool {
		return slices.ContainsFunc(words, func(w string) bool { return strings.Contains(said, w) })
	}
	switch {
	case e.Status == http.StatusTooManyRequests, has("toomanyrequests", "too many requests"):
		return run.ErrRegistryLimit
	case e.Status > 0 && e.Status < http.StatusInternalServerError, has("unexpected http status", "invalid status code", "manifest unknown", "name unknown", "unauthorized"), has("denied") && !has("permission denied"):
		return run.ErrRegistry
	}
	return devices.ErrDownload
}

func (r *Runtime) full(seat string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.levels[seat].low
}

func (r *Runtime) almostFull(seat string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.levels[seat].empty
}

func (r *Runtime) Prepare(ctx context.Context, s run.Slot) error {
	if err := s.Check(); err != nil {
		return err
	}
	if spec.Check(s.Plan) != nil {
		return run.ErrInvalid
	}
	if s.Seat != "" && r.c.Disks == nil {
		return errors.ErrUnsupported
	}
	hash, err := spec.Hash(s.Plan)
	if err != nil {
		return run.ErrInvalid
	}
	name := s.Plan.App
	ctx, a, done, err := r.take(ctx, name, false)
	if err != nil {
		return err
	}
	defer done()
	r.images.RLock()
	defer r.images.RUnlock()
	was := r.record(name)
	if was.Before {
		return run.ErrBefore
	}
	if s.Placement < was.Placement {
		return run.ErrPlacement
	}
	there, err := r.list(ctx)
	if err != nil {
		return err
	}
	if s.Seat != was.Seat && (s.Placement == was.Placement && !was.Empty || was.Wanted || r.running(there, name, was.RunsMark)) {
		return run.ErrState
	}
	g, err := r.ground(s.Seat)
	if err != nil {
		return err
	}
	if err := r.strange(g, name, was, s.Came); err != nil {
		return err
	}
	if before, bad := r.f.plan(name, was.Next); bad == nil && was.Laid == s.Placement {
		err := r.still(ctx, g, before, s.Placement)
		if r.missed(a, err); err != nil {
			return err
		}
	}
	images := make([]imageConfig, len(s.Plan.Services))
	for i, x := range s.Plan.Services {
		if images[i], err = r.image(ctx, x.Image); err != nil {
			return err
		}
	}
	if r.tooFull(ctx, r.main()) || r.tooFull(ctx, g) {
		return run.ErrDisk
	}
	kept, err := r.keeps(ctx, g, s.Plan, was, images, s.Came)
	if err != nil {
		return err
	}
	for _, f := range s.Plan.Files {
		if _, err := r.f.own(name, f.Sum); err != nil {
			return err
		}
	}
	plan := s.Plan
	s.Plan = plan.Keeping(kept)
	m := mark(r.kept.Salt, hash, s)
	if err := r.put(name, func(x *record) {
		if x.Removed {
			*x = record{Volumes: x.Volumes}
		}
		x.Placement, x.Seat = s.Placement, s.Seat
	}); err != nil {
		return err
	}
	if err := r.blame(ctx, r.ownVersion(ctx, g, s.Plan, was, "")); err != nil {
		return err
	}
	if err := r.blame(ctx, r.build(ctx, g, s, m, images, there)); err != nil {
		return err
	}
	if err := r.putCard(g, plan, hash, s.Placement); err != nil {
		return err
	}
	if err := r.f.putPlan(plan, hash, s.Plan.Kept()); err != nil {
		return err
	}
	if err := r.put(name, func(x *record) {
		x.Next, x.NextMark, x.Address = hash, m, s.Address
		if x.Seat != "" {
			x.Laid = s.Placement
		}
		if x.Since.IsZero() {
			x.Since = r.c.Now()
		}
	}); err != nil {
		return err
	}
	r.missed(a, nil)
	x := r.record(name)
	keep := []string{x.NextMark}
	if r.running(there, name, x.RunsMark) {
		keep = append(keep, x.RunsMark)
	}
	r.f.keepPlans(name, x.Next, x.Runs)
	if err := r.f.keepOwn(name, r.plans(x, name)...); err != nil {
		return err
	}
	return r.sweep(ctx, name, there, keep...)
}

func (r *Runtime) running(there map[string]found, app, mark string) bool {
	for _, c := range there {
		if mark != "" && c.Labels[labelApp] == app && c.Labels[labelMark] == mark && c.Labels[labelRole] == roleService && c.runs() {
			return true
		}
	}
	return false
}

func (r *Runtime) Start(ctx context.Context, name string, placement int64, trial time.Duration) error {
	if trial < 0 || trial > run.MaxTrial {
		return run.ErrInvalid
	}
	var until time.Time
	if trial > 0 {
		// Without the reading of the clock that stands still while the machine sleeps. Waiting for the turn counts: the
		// main machine does not know of it.
		until = r.c.Now().Round(0).Add(trial)
	}
	ctx, a, done, err := r.take(ctx, name, false)
	if err != nil {
		return err
	}
	defer done()
	if r.expired(record{Until: until}) {
		return run.ErrNeeds
	}
	x, err := r.find(name, placement)
	if err != nil {
		return err
	}
	there, err := r.list(ctx)
	if err != nil {
		return err
	}
	if x.Wanted || r.running(there, name, x.RunsMark) {
		if x.RunsMark != x.NextMark {
			return run.ErrState
		}
	}
	p, err := r.f.plan(name, x.Next)
	if err != nil {
		return run.ErrNotFound
	}
	g, err := r.ground(x.Seat)
	if err == nil {
		err = r.still(ctx, g, p, x.Placement)
		r.missed(a, err)
	}
	if err != nil {
		return err
	}
	// Nothing may still write into the folders of an app that runs.
	if err := r.dropCarries(ctx, there, func(app, side string) bool { return app == name && side == string(run.Take) }); err != nil {
		return err
	}
	if !x.Wanted {
		if err := r.blame(ctx, r.ownVersion(ctx, g, p, x, x.NextMark)); err != nil {
			return err
		}
		if err := r.blame(ctx, r.fill(ctx, g, p, x, there)); err != nil {
			return err
		}
	}
	if err := r.want(name, p, x.Wanted, until); err != nil {
		return err
	}
	if !x.Wanted || x.idle(p) {
		r.mu.Lock()
		clear(a.services)
		a.later, a.fault = time.Time{}, nil
		r.mu.Unlock()
	}
	if !x.Wanted {
		if err := r.part(ctx, name, p.Connect...); err != nil && ctx.Err() == nil {
			return errors.Join(err, r.off(ctx, a, name, p, x.NextMark, ""))
		}
	}
	within, stop := r.within(ctx, r.record(name))
	defer stop()
	if err := r.blame(within, r.up(within, a, p, x.NextMark, x.Wanted)); err != nil {
		if !r.record(name).Wanted {
			return err
		}
		if within.Err() != nil && ctx.Err() == nil {
			err = run.ErrNeeds
		} else if x.Wanted || ctx.Err() != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
		defer cancel()
		return errors.Join(err, r.off(ctx, a, name, p, x.NextMark, ""))
	}
	return nil
}

func (r *Runtime) want(name string, p spec.Plan, already bool, until time.Time) error {
	r.admit.Lock()
	defer r.admit.Unlock()
	if !already {
		if err := r.room(p); err != nil {
			return err
		}
	}
	return r.put(name, func(x *record) {
		if !x.Wanted {
			x.Since = r.c.Now()
		}
		if !x.Wanted || x.idle(p) {
			x.Done, x.Lost = "", ""
		}
		if x.Runs != x.Next {
			x.Host = ""
		}
		x.Memory = p.Memory()
		x.Runs, x.RunsMark, x.Wanted, x.GaveUp, x.Until = x.Next, x.NextMark, true, "", until
	})
}

// takes is the room of an app that should run.
func (r *Runtime) takes(name string, x record) int64 {
	if p, err := r.f.plan(name, x.Runs); err == nil {
		return p.Memory()
	}
	return x.Memory
}

// room refuses an app when the limits of all that should run would pass what all may take.
func (r *Runtime) room(p spec.Plan) error {
	most, ok := r.memory()
	if !ok {
		return run.ErrUnavailable
	}
	sum := p.Memory()
	r.mu.Lock()
	others := maps.Clone(r.kept.Apps)
	r.mu.Unlock()
	for name, x := range others {
		if name == p.App || !x.Wanted {
			continue
		}
		sum += r.takes(name, x)
	}
	if sum > most {
		return run.Short{Missing: sum - most}
	}
	return nil
}

func (r *Runtime) Confirm(ctx context.Context, name string, placement int64) error {
	_, _, done, err := r.take(ctx, name, false)
	if err != nil {
		return err
	}
	defer done()
	x, err := r.find(name, placement)
	if err != nil {
		return err
	}
	if !x.Wanted || r.expired(x) {
		return run.ErrState
	}
	return r.put(name, func(x *record) { x.Until = time.Time{} })
}

func (r *Runtime) expired(x record) bool { return !x.Until.IsZero() && !r.c.Now().Before(x.Until) }

// within ends with the trial of an app: whoever has its turn that long would keep it from being stopped.
func (r *Runtime) within(ctx context.Context, x record) (context.Context, context.CancelFunc) {
	if x.Until.IsZero() {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, x.Until.Sub(r.c.Now()))
}

func (r *Runtime) Stop(ctx context.Context, name string, placement int64) error {
	if x, err := r.find(name, placement); err != nil {
		if errors.Is(err, run.ErrNotFound) && x == (record{}) {
			return r.stray(ctx, name)
		}
		return err
	}
	ctx, a, done, err := r.take(ctx, name, true)
	if err != nil {
		return err
	}
	defer done()
	x, err := r.find(name, placement)
	if err != nil || x.Runs == "" {
		return err
	}
	p, err := r.planOf(ctx, name, x.Runs, x.RunsMark)
	if err != nil {
		return err
	}
	return r.off(ctx, a, name, p, x.RunsMark, "")
}

// planOf is a plan as it is kept, or as much of it as its containers tell when it cannot be read: enough to stop the app
// and to show its log.
func (r *Runtime) planOf(ctx context.Context, name, hash, mark string) (spec.Plan, error) {
	if p, err := r.f.plan(name, hash); err == nil {
		return p, nil
	}
	there, err := r.list(ctx)
	return rough(there, name, mark), err
}

func rough(there map[string]found, name, mark string) spec.Plan {
	p := spec.Plan{App: name}
	for _, n := range slices.Sorted(maps.Keys(there)) {
		c := there[n]
		if c.Labels[labelApp] != name || c.Labels[labelMark] != mark {
			continue
		}
		switch c.Labels[labelRole] {
		case rolePipe:
			p.Web = &spec.Web{}
		case roleService:
			s := c.Labels[labelService]
			p.Services, p.Order = append(p.Services, spec.Service{Name: s}), append(p.Order, s)
		}
	}
	return p
}

// stray stops what runs of an app nobody here knows, after its list was lost.
func (r *Runtime) stray(ctx context.Context, name string) error {
	there, err := r.list(ctx)
	if err != nil {
		return err
	}
	err = run.ErrNotFound
	for n, c := range there {
		if c.Labels[labelApp] == name && c.runs() {
			if err = r.act(ctx, n, "stop", nil); err != nil {
				return err
			}
		}
	}
	return err
}

// Belong says what this machine is called by the Popcan it works for. What was here for another one runs no more: it stays
// until somebody removes it, and its placements hold back nobody.
func (r *Runtime) Belong(machine string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.kept.Owner == machine {
		return nil
	}
	next := r.kept
	next.Owner, next.Apps = machine, map[string]record{}
	for name, x := range r.kept.Apps {
		if x.Removed && x.Empty {
			continue
		}
		x.Before, x.Wanted, x.Until, x.GaveUp = true, false, time.Time{}, ""
		next.Apps[name] = x
	}
	if err := r.f.save(next); err != nil {
		return err
	}
	r.kept = next
	return nil
}

// off notes first that the app should not run, so that nothing starts it again, and then stops it.
func (r *Runtime) off(ctx context.Context, a *app, name string, p spec.Plan, mark string, why Code) error {
	if err := r.put(name, func(x *record) {
		if x.Wanted {
			x.Since = r.c.Now()
		}
		x.Wanted, x.Until = false, time.Time{}
		x.GaveUp = why
	}); err != nil {
		return err
	}
	var q url.Values
	if why == DiskFull {
		q = url.Values{"timeout": {"10"}}
	}
	return r.down(ctx, a, p, mark, q)
}

func (r *Runtime) Remove(ctx context.Context, name string, placement int64, data bool) error {
	x := r.record(name)
	if placement < x.Placement {
		return run.ErrPlacement
	}
	if x.Placement != placement {
		return run.ErrNotFound
	}
	ctx, a, done, err := r.take(ctx, name, !data)
	if err != nil {
		return err
	}
	defer done()
	if x = r.record(name); x.Placement != placement {
		return run.ErrPlacement
	}
	there, err := r.list(ctx)
	if err != nil {
		return err
	}
	if data && (x.Wanted || r.running(there, name, x.RunsMark)) {
		return run.ErrState
	}
	g, away := r.ground(x.Seat)
	if data && !x.Empty && away != nil {
		return away
	}
	if x.Runs != "" && !x.Removed {
		p, err := r.planOf(ctx, name, x.Runs, x.RunsMark)
		if err != nil {
			return err
		}
		if err := r.off(ctx, a, name, p, x.RunsMark, ""); err != nil {
			return err
		}
	}
	if err := r.dropCarries(ctx, there, func(app, _ string) bool { return app == name }); err != nil {
		return err
	}
	if err := r.sweep(ctx, name, there); err != nil {
		return err
	}
	r.dropWays(name)
	if err := r.part(ctx, name); err != nil {
		return err
	}
	for _, n := range networks(name) {
		if err := r.dropNetwork(ctx, n, url.Values{"force": {"true"}}); err != nil {
			return err
		}
	}
	if err := r.dropOwn(ctx, name); err != nil {
		return err
	}
	if data {
		if away == nil {
			if _, err := r.folders(ctx, g, folders.Job{Remove: name}, nil, 0); err != nil {
				return folderErr(err)
			}
			if err := r.dropCard(g, name); err != nil {
				return err
			}
		}
		if err := r.dropLeft(ctx, name, strings.Fields(r.record(name).Volumes)); err != nil {
			return err
		}
	}
	if x.Before && data {
		err = r.forget(name)
	} else {
		err = r.put(name, func(x *record) {
			left := x.Volumes
			if data {
				left = ""
			}
			*x = record{Placement: placement, Removed: true, Empty: data, Before: x.Before, Seat: x.Seat, Laid: x.Laid, Volumes: left}
		})
	}
	if err != nil {
		return err
	}
	r.mu.Lock()
	clear(a.services)
	delete(r.sizes, name)
	delete(r.layers, name)
	r.mu.Unlock()
	r.f.keepPlans(name)
	return nil
}

func (r *Runtime) forget(name string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	next := r.kept
	next.Apps = maps.Clone(r.kept.Apps)
	delete(next.Apps, name)
	if err := r.f.save(next); err != nil {
		return err
	}
	r.kept = next
	return nil
}

// Plan is what an app here runs, or what it runs once it starts.
func (r *Runtime) Plan(_ context.Context, app string) (spec.Plan, error) {
	x := r.record(app)
	hash := x.Runs
	if hash == "" {
		hash = x.Next
	}
	if x.Removed || x.Before || hash == "" {
		return spec.Plan{}, run.ErrNotFound
	}
	p, err := r.f.raw(app, hash)
	if errors.Is(err, os.ErrNotExist) {
		err = run.ErrNotFound
	}
	return p, err
}

func (r *Runtime) State(ctx context.Context) ([]run.AppState, error) {
	there, err := r.list(ctx)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	records, sizes := maps.Clone(r.kept.Apps), maps.Clone(r.sizes)
	others := maps.Clone(r.beside)
	r.mu.Unlock()
	names := map[string]bool{}
	for n, x := range records {
		names[n] = !x.Removed && x.Next != "" || x.Before
	}
	for _, c := range there {
		if n := c.Labels[labelApp]; n != "" {
			names[n] = true
		}
	}
	out, gone := []run.AppState{}, r.gone(records)
	for _, n := range slices.Sorted(maps.Keys(names)) {
		if names[n] {
			s := r.state(n, records[n], there)
			if s.Seat = records[n].Seat; gone[n] {
				withoutDisk(&s, run.WhyAway, records[n], r.running(there, n, records[n].RunsMark))
			} else if !r.running(there, n, records[n].RunsMark) && r.emptied(n, records[n]) {
				withoutDisk(&s, run.WhyGone, records[n], false)
			}
			s.Disk, s.Shared, s.Images, s.AllShared = sizes[n], others[n].shared, others[n].images, others[n].all
			if x := records[n]; x.Wanted {
				s.Memory = r.takes(n, x)
			}
			out = append(out, s)
		}
	}
	return out, nil
}

// withoutDisk is an app without its folders. One that should run is off until they are back, and failing while it still has
// to end.
func withoutDisk(s *run.AppState, why run.Why, x record, runs bool) {
	s.Why = why
	if !x.Wanted {
		return
	}
	if s.State = run.Stopped; runs {
		s.State = run.Failing
	}
	for i := range s.Services {
		s.Services[i].State = s.State
	}
}

func (r *Runtime) state(name string, x record, there map[string]found) run.AppState {
	s := run.AppState{App: name, Placement: x.Placement, Plan: or(x.Runs, x.Next), State: run.Prepared, Trial: !x.Until.IsZero(), Before: x.Before, Services: []run.ServiceState{}}
	if x.Next != s.Plan || x.Runs != "" && x.RunsMark != x.NextMark {
		s.Next = x.Next
	}
	p, err := r.f.plan(name, s.Plan)
	if err != nil {
		// Something of this name is here that nobody prepared, or it is half removed, or its plan cannot be read.
		s.State = run.Stopped
		if s.Plan != "" && !x.Removed {
			s.Why = run.WhyPlan
		}
		if x.Wanted {
			s.State = run.Failing
		}
		for _, c := range there {
			if c.Labels[labelApp] == name && c.runs() {
				s.State = run.Failing
			}
		}
		for _, v := range rough(there, name, x.RunsMark).Services {
			one := run.ServiceState{Service: v.Name, State: run.Stopped, Since: x.Since}
			if there[named(name, x.RunsMark, v.Name)].runs() {
				one.State = run.Starting
			}
			s.Services = append(s.Services, one)
		}
		return s
	}
	s.Kept = p.Kept()
	switch {
	case x.GaveUp != "":
		s.State, s.Why = run.Failing, map[Code]run.Why{DiskFull: run.WhyDisk, NoRoom: run.WhyRoom, Crashed: run.WhyEnded}[x.GaveUp]
	case x.Wanted:
		s.State = run.Healthy
	case x.Runs != "":
		s.State = run.Stopped
	}
	if p.Web != nil && p.Web.Host == "" {
		s.Host = x.Host
	}
	a := r.live(name)
	r.mu.Lock()
	defer r.mu.Unlock()
	fault := a.fault
	var page run.State
	var gone bool
	var ended, failing, starting, again bool
	for _, v := range p.Services {
		k := a.services[v.Name]
		if x.Wanted && k != nil && k.finished() {
			// It may have ended after x was read.
			x.setDone(v.Name, true)
		}
		one, done := run.ServiceState{Service: v.Name, State: s.State, Since: x.Since}, x.Wanted && x.done(v.Name)
		runs := there[named(name, x.RunsMark, v.Name)].runs()
		switch {
		case done:
			one.State = run.Stopped
		case x.Wanted && x.lost(v.Name):
			if one.State = run.Failing; k != nil && k.state != "" {
				one.Exit, one.Memory, one.Since = k.exit, k.memory, k.since
			}
		case x.Wanted && (k == nil || !k.seen || k.state == run.Healthy && !runs):
			// It waits for its turn, or what is known of it is from before.
			if one.State = run.Starting; a.fault != nil && !runs {
				one.State = run.Failing
			}
		case k != nil && k.state != "" && x.Runs != "":
			one.State, one.Exit, one.Memory, one.Since = k.state, k.exit, k.memory, k.since
			if x.Wanted && k.fault != nil {
				one.State, fault = run.Failing, k.fault
			}
		}
		s.Services = append(s.Services, one)
		web := p.Web != nil && p.WebAt(v.Name) != nil
		if web {
			page = worse(page, one.State)
			gone = gone || one.State == run.Stopped || x.Wanted && x.lost(v.Name)
		}
		if done && !web {
			continue
		}
		ended = ended || one.State == run.Stopped
		failing = failing || one.State == run.Failing
		if one.State == run.Starting {
			back := !web && k != nil && len(k.ends) > 0
			again, starting = again || back, starting || !back
		}
	}
	switch {
	case !x.Wanted:
	case page == run.Healthy && !starting:
		// What else ended or fails is told by its service alone.
	case gone, page == "" && ended:
		s.State, s.Why = run.Failing, run.WhyEnded
	case page == run.Failing, page == "" && failing:
		s.State = run.Failing
	case starting || again:
		s.State = run.Starting
	}
	switch {
	case x.Wanted && x.idle(p):
		s.State, s.Why = run.Failing, run.WhyEnded
	case x.Wanted && s.State == run.Failing && errors.Is(fault, run.ErrDisk):
		s.Why = run.WhyDisk
	case x.Wanted && s.State == run.Failing && errors.Is(fault, run.ErrEngine):
		s.Why = run.WhyEngine
	case x.Wanted && s.State == run.Failing && errors.Is(fault, run.ErrHost):
		s.Why = run.WhyHost
	}
	return s
}

// worse keeps the state that says more against an app with several pages.
func worse(a, b run.State) run.State {
	order := []run.State{"", run.Healthy, run.Starting, run.Failing, run.Stopped}
	if slices.Index(order, b) > slices.Index(order, a) {
		return b
	}
	return a
}

func (r *Runtime) Logs(ctx context.Context, name, service string, since time.Time, most int) ([]run.Line, error) {
	x := r.record(name)
	if x.Removed || x.Next == "" {
		return nil, run.ErrNotFound
	}
	p, err := r.planOf(ctx, name, or(x.Runs, x.Next), or(x.RunsMark, x.NextMark))
	if err != nil {
		return nil, err
	}
	if _, ok := p.Service(service); !ok && service != "" {
		return nil, run.ErrNotFound
	}
	most = max(0, min(most, run.MaxLines))
	out := []run.Line{}
	if err := r.ready(); err != nil || most == 0 {
		return out, err
	}
	for _, v := range p.Services {
		if service != "" && service != v.Name {
			continue
		}
		q := url.Values{"stdout": {"true"}, "stderr": {"true"}, "timestamps": {"true"}, "tail": {strconv.Itoa(most)}}
		if !since.IsZero() {
			q.Set("since", strconv.FormatInt(since.Unix(), 10))
		}
		lines, err := r.logs(ctx, named(name, or(x.RunsMark, x.NextMark), v.Name), v, q)
		if errors.Is(err, run.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, lines...)
	}
	slices.SortStableFunc(out, func(a, b run.Line) int { return a.At.Compare(b.At) })
	return out[max(0, len(out)-most):], nil
}

const (
	tornTries = 4
	tornWait  = 100 * time.Millisecond
)

// askLogs asks again when Podman met a line that the app was just writing. Its words then hold a piece of that line.
func (r *Runtime) askLogs(ctx context.Context, container string, q url.Values) (*http.Response, error) {
	for try := 1; ; try++ {
		res, err := r.e.Request(ctx, http.MethodGet, at(container, "logs"), q, nil, "")
		if err == nil {
			return res, nil
		}
		if e, ok := errors.AsType[*engine.Error](err); !ok || !strings.Contains(e.Message, "is not a valid container log line") {
			return nil, r.mapErr("logs", err)
		}
		if try == tornTries {
			return nil, run.ErrUnavailable
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(tornWait):
		}
	}
}

func (r *Runtime) logs(ctx context.Context, container string, v spec.Service, q url.Values) ([]run.Line, error) {
	res, err := r.askLogs(ctx, container, q)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var out []run.Line
	err = engine.Frames(res.Body, v.TTY, maxLogs, func(failed bool, line string) {
		when, text, _ := strings.Cut(line, " ")
		t, err := time.Parse(time.RFC3339Nano, when)
		if err != nil {
			t, text = time.Time{}, line
		}
		out = append(out, run.Line{Service: v.Name, At: t, Error: failed, Text: textcap.Line(text, maxLogLine)})
	})
	if err != nil {
		return nil, run.ErrUnavailable
	}
	return out, nil
}

// Here says whether the engine may be used now.
func (r *Runtime) Here() bool { return r.ready() == nil }

// Known says whether any app was ever here since the last Erase.
func (r *Runtime) Known() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.kept.Apps) > 0 || r.kept.Broken
}

// Room is the memory all apps together may take and the free disk, zeros when the engine is away.
func (r *Runtime) Room(ctx context.Context) (memory, disk int64) {
	memory, _ = r.memory()
	if memory > 0 {
		disk, _, _ = r.disk(ctx)
	}
	return memory, disk
}

// Disk is what is free on the disk of the apps and how large it is, 0 when the engine does not say.
func (r *Runtime) Disk(ctx context.Context) (free, all int64) {
	free, all, _ = r.disk(ctx)
	return free, all
}

// Dial opens a connection to a port of an app that its page uses. The first byte written goes to the app.
func (r *Runtime) Dial(ctx context.Context, name, service string, port int) (net.Conn, error) {
	x := r.record(name)
	if x.Removed || !x.Wanted {
		return nil, run.ErrNotFound
	}
	c, err := open(ctx, r.c.Doors, name+"/pipe", r.c.Owner)
	if err != nil {
		return nil, err
	}
	if err := pipe.Ask(ctx, c, net.JoinHostPort(service, strconv.Itoa(port))); err != nil {
		_ = c.Close()
		return nil, run.ErrUnavailable
	}
	return c, nil
}
