package upkeep

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

var (
	ErrBusy  = errors.New("upkeep: service time is running")
	ErrNoJob = errors.New("upkeep: there is no such job")
)

const (
	Done    = "done"
	Nothing = "nothing"
	Skipped = "skipped"
	Failed  = "failed"
	Late    = "late"

	CodeTimeout = "timeout"
	CodeError   = "error"
	CodeNoSpace = "no-space"

	maxPasses  = 5
	maxEntries = 32
	maxFile    = 64 << 10
	lookAgain  = 10 * time.Minute
	readyPoll  = 30 * time.Second
	readyWait  = 15 * time.Minute
	// makeUpGap stands before every job that is made up, also after a wake.
	makeUpGap = 5 * time.Minute
	overslept = time.Minute
)

type Clock interface {
	Now() time.Time
	After(d time.Duration) <-chan time.Time
}

type wallClock struct{}

func (wallClock) Now() time.Time                         { return time.Now() }
func (wallClock) After(d time.Duration) <-chan time.Time { return time.After(d) }

// Outcome is what a job did. Count means what the job says it means (updates found, bytes freed, lists fetched).
type Outcome struct {
	Status string
	Count  int64
	Code   string
}

type Job struct {
	Name string
	// Room is the time the job needs; it does not start when less is left of the window.
	Room time.Duration
	Run  func(ctx context.Context) (Outcome, error)
	// MakeUp is what happens after a window the job had no part in, once the phone is idle. Without one it waits for the next window.
	MakeUp func(ctx context.Context) (Outcome, error)
}

type ServiceJob struct {
	Job     string `json:"job"`
	Status  string `json:"status" enum:"done,nothing,skipped,failed,late"`
	Count   int64  `json:"count,omitempty"`
	Code    string `json:"code,omitempty"`
	Started int64  `json:"started"`
	Ended   int64  `json:"ended"`
}

type ServicePass struct {
	Started int64        `json:"started"`
	Ended   int64        `json:"ended,omitempty"`
	ByOwner bool         `json:"byOwner,omitempty"`
	MadeUp  bool         `json:"madeUp,omitempty" doc:"What a window missed, made up later while nobody used the phone"`
	Entries []ServiceJob `json:"entries"`
}

type ServiceTry struct {
	Job  string      `json:"job"`
	Last *ServiceJob `json:"last,omitempty"`
}

func (t ServiceTry) bad() bool {
	return t.Last != nil && (t.Last.Status == Failed || t.Last.Status == Late || t.Last.Status == Skipped && t.Last.Code == CodeNoSpace)
}

type ServiceTime struct {
	NextStart int64        `json:"nextStart"`
	NextEnd   int64        `json:"nextEnd"`
	Open      bool         `json:"open" doc:"Now is inside the window or service time runs"`
	Running   bool         `json:"running"`
	Job       string       `json:"job,omitempty" doc:"The job running now"`
	Holding   bool         `json:"holding" doc:"Automations wait while a job restarts the phone"`
	Last      *ServicePass `json:"last,omitempty"`
	Jobs      []ServiceTry `json:"jobs" doc:"Every job in its order, with how it ended last, whichever pass that was in"`
	Failed    int          `json:"failed" doc:"Jobs that did not do their work last time: failed, late, or skipped for want of space"`
}

type Options struct {
	Clock Clock
	// Window answers the owner's window and the zone it is in.
	Window func(ctx context.Context) (Window, *time.Location)
	// File keeps the last passes across restarts; empty keeps them in memory only.
	File string
	Log  *slog.Logger
	// Ready says whether what the jobs work on is up; a scheduled pass waits for it, at most readyWait.
	Ready func(ctx context.Context) bool
	// Idle says whether missed work may be made up now; nil is always.
	Idle func(ctx context.Context) bool
}

// Service runs its jobs once in every window, one after another, and when the owner asks.
type Service struct {
	o    Options
	jobs []Job
	kick chan struct{}
	now  chan request

	mu      sync.Mutex
	running bool
	job     string
	holds   int
	passes  []ServicePass
	// since is from when on a window counts as missed: the first start, or the last change of the window.
	since time.Time

	notReady time.Time
	seen     string
	// makeUpAt is when the next missed job may run, planned when the service meant to look again.
	makeUpAt, planned time.Time
}

type kept struct {
	Since  int64         `json:"since"`
	Passes []ServicePass `json:"passes"`
}

type request struct {
	length time.Duration
	job    string
}

type passKey struct{}

type passInfo struct {
	base    context.Context
	byOwner bool
	end     time.Time
}

// JobContext is what a job runs with: it ends after left, and Beyond and ByOwner read it.
func JobContext(ctx context.Context, left time.Duration, byOwner bool) (context.Context, context.CancelFunc) {
	info := &passInfo{byOwner: byOwner, end: time.Now().Round(0).Add(left)}
	info.base = context.WithValue(ctx, passKey{}, info)
	return context.WithTimeout(info.base, left)
}

// Beyond is a job's context without the end of the window, for work that must not be cut off once begun.
func Beyond(ctx context.Context) context.Context {
	if p, ok := ctx.Value(passKey{}).(*passInfo); ok {
		return p.base
	}
	return ctx
}

// Over says that a job's time is over by the wall clock. The context does not know that after the machine slept.
func Over(ctx context.Context) bool {
	p, ok := ctx.Value(passKey{}).(*passInfo)
	return ctx.Err() != nil || ok && time.Now().Round(0).After(p.end)
}

// ByOwner says whether the job runs in a pass the owner started.
func ByOwner(ctx context.Context) bool {
	p, ok := ctx.Value(passKey{}).(*passInfo)
	return ok && p.byOwner
}

func New(o Options) *Service {
	if o.Clock == nil {
		o.Clock = wallClock{}
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.Window == nil {
		o.Window = func(context.Context) (Window, *time.Location) { return Default(), time.Local }
	}
	s := &Service{o: o, kick: make(chan struct{}, 1), now: make(chan request, 1)}
	s.load()
	if s.since.IsZero() {
		s.since = o.Clock.Now()
		s.save()
	}
	return s
}

// Add puts a job at the end of the list. Jobs that restart something go last.
func (s *Service) Add(j Job) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.jobs = append(s.jobs, j)
}

// Changed makes the service read the window again.
func (s *Service) Changed() {
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

// RunNow starts service time at once, for as long as the window lasts, with every job or with one.
func (s *Service) RunNow(ctx context.Context, job string) error {
	s.mu.Lock()
	busy := s.running
	known := job == "" || slices.ContainsFunc(s.jobs, func(j Job) bool { return j.Name == job })
	s.mu.Unlock()
	if !known {
		return ErrNoJob
	}
	if busy {
		return ErrBusy
	}
	w, _ := s.o.Window(ctx)
	select {
	case s.now <- request{w.Length, job}:
		return nil
	default:
		return ErrBusy
	}
}

// Hold pauses automations until the returned function is called. A job calls it only for the part that restarts.
func (s *Service) Hold() func() {
	s.mu.Lock()
	s.holds++
	s.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			s.mu.Lock()
			s.holds--
			s.mu.Unlock()
		})
	}
}

func (s *Service) Holding() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.holds > 0
}

// Open says whether heavy work may run now: inside the window or while service time runs.
func (s *Service) Open(ctx context.Context) bool {
	s.mu.Lock()
	running := s.running
	s.mu.Unlock()
	if running {
		return true
	}
	w, loc := s.o.Window(ctx)
	return w.Holds(s.o.Clock.Now().In(loc))
}

func (s *Service) Status(ctx context.Context) ServiceTime {
	w, loc := s.o.Window(ctx)
	now := s.o.Clock.Now().In(loc)
	start, end := s.upcoming(w, now)
	s.mu.Lock()
	defer s.mu.Unlock()
	st := ServiceTime{NextStart: start.Unix(), NextEnd: end.Unix(), Running: s.running, Job: s.job, Holding: s.holds > 0}
	st.Open = s.running || w.Holds(now)
	st.Jobs, st.Failed = s.tries()
	if n := len(s.passes); n > 0 {
		p := s.passes[n-1]
		p.Entries = append([]ServiceJob(nil), p.Entries...)
		st.Last = &p
	}
	return st
}

func (s *Service) tries() (list []ServiceTry, failed int) {
	list = []ServiceTry{}
	for _, j := range s.jobs {
		t := ServiceTry{Job: j.Name}
		for _, p := range s.passes {
			for _, e := range p.Entries {
				if e.Job == j.Name {
					t.Last = &e
				}
			}
		}
		if t.bad() {
			failed++
		}
		list = append(list, t)
	}
	return list, failed
}

func (p ServicePass) scheduled() bool { return !p.ByOwner && !p.MadeUp }

// missed lists the jobs the last window had no part of: the machine slept or was off, or their time was over.
func (s *Service) missed(w Window, now time.Time) []Job {
	start, _ := w.Last(now)
	s.mu.Lock()
	defer s.mu.Unlock()
	if start.Before(s.since) {
		return nil
	}
	var out []Job
	for _, j := range s.jobs {
		if j.MakeUp != nil && !slices.ContainsFunc(s.passes, func(p ServicePass) bool {
			return slices.ContainsFunc(p.Entries, func(e ServiceJob) bool {
				return e.Job == j.Name && e.Started >= start.Unix() && e.Status != Late
			})
		}) {
			out = append(out, j)
		}
	}
	return out
}

// makeUp runs one missed job when its time has come and the phone is idle, and says when to look again.
func (s *Service) makeUp(ctx context.Context, w Window, now time.Time) time.Duration {
	jobs := s.missed(w, now)
	if len(jobs) == 0 {
		s.makeUpAt = time.Time{}
		return lookAgain
	}
	if s.makeUpAt.IsZero() || now.After(s.planned.Add(overslept)) {
		s.makeUpAt = now.Add(makeUpGap)
	}
	if left := s.makeUpAt.Sub(now); left > 0 {
		return min(left, lookAgain)
	}
	if s.o.Ready != nil && !s.o.Ready(ctx) || s.o.Idle != nil && !s.o.Idle(ctx) {
		return makeUpGap
	}
	j := jobs[0]
	j.Run = j.MakeUp
	s.run(ctx, s.madeUp(w, now), now.Add(w.Length), []Job{j})
	s.makeUpAt = s.o.Clock.Now().Add(makeUpGap)
	return makeUpGap
}

// madeUp is the pass that already made up something of the last window, or a new one.
func (s *Service) madeUp(w Window, now time.Time) ServicePass {
	start, _ := w.Last(now)
	s.mu.Lock()
	defer s.mu.Unlock()
	if n := len(s.passes); n > 0 && s.passes[n-1].MadeUp && s.passes[n-1].Started >= start.Unix() {
		return s.passes[n-1]
	}
	return ServicePass{MadeUp: true}
}

// settle starts counting missed windows anew when the owner chose another window or zone.
func (s *Service) settle(w Window, loc *time.Location, now time.Time) {
	seen := fmt.Sprint(w, loc)
	if s.seen != "" && s.seen != seen {
		s.mu.Lock()
		s.since = now
		s.mu.Unlock()
		s.save()
	}
	s.seen = seen
}

// upcoming is the window still to be served: the one holding now unless a scheduled pass already ran in it.
func (s *Service) upcoming(w Window, now time.Time) (time.Time, time.Time) {
	start, end := w.Next(now)
	if s.served(start) {
		start, end = w.Next(end)
	}
	return start, end
}

func (s *Service) served(start time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.passes {
		if p.scheduled() && p.Started >= start.Unix() {
			return true
		}
	}
	return false
}

func (s *Service) Run(ctx context.Context) {
	for ctx.Err() == nil {
		w, loc := s.o.Window(ctx)
		now := s.o.Clock.Now().In(loc)
		s.settle(w, loc, now)
		start, end := s.upcoming(w, now)
		if !start.After(now) {
			if !s.waitReady(ctx, now) {
				s.pass(ctx, false, end, "")
			}
			continue
		}
		wait := s.makeUp(ctx, w, now)
		if now = s.o.Clock.Now(); !start.After(now) {
			continue
		}
		wait = min(start.Sub(now), wait)
		s.planned = now.Add(wait)
		select {
		case <-ctx.Done():
			return
		case <-s.kick:
		case <-s.o.Clock.After(wait):
		case r := <-s.now:
			s.pass(ctx, true, s.o.Clock.Now().Add(r.length), r.job)
		}
	}
}

// waitReady sleeps a little when what the jobs need is not up yet, and says whether it did.
func (s *Service) waitReady(ctx context.Context, now time.Time) bool {
	if s.o.Ready == nil || s.o.Ready(ctx) {
		s.notReady = time.Time{}
		return false
	}
	if s.notReady.IsZero() {
		s.notReady = now
	}
	if now.Sub(s.notReady) >= readyWait {
		s.notReady = time.Time{}
		return false
	}
	select {
	case <-ctx.Done():
	case <-s.kick:
	case <-s.o.Clock.After(readyPoll):
	case r := <-s.now:
		s.pass(ctx, true, s.o.Clock.Now().Add(r.length), r.job)
	}
	return true
}

// trim drops the oldest passes beyond maxPasses but keeps the newest scheduled one, which says what window was served,
// and those that say how a job ended last.
func trim(ps []ServicePass) []ServicePass {
	for i := 0; len(ps) > maxPasses && i < len(ps)-1; {
		if needed(ps[i], ps[i+1:]) {
			i++
			continue
		}
		ps = slices.Delete(ps, i, i+1)
	}
	return ps
}

func needed(p ServicePass, later []ServicePass) bool {
	if p.scheduled() && !slices.ContainsFunc(later, ServicePass.scheduled) {
		return true
	}
	return slices.ContainsFunc(p.Entries, func(e ServiceJob) bool {
		return !slices.ContainsFunc(later, func(l ServicePass) bool {
			return slices.ContainsFunc(l.Entries, func(x ServiceJob) bool { return x.Job == e.Job })
		})
	})
}

func (s *Service) pass(ctx context.Context, byOwner bool, end time.Time, only string) {
	s.mu.Lock()
	jobs := slices.Clone(s.jobs)
	s.mu.Unlock()
	if only != "" {
		jobs = slices.DeleteFunc(jobs, func(j Job) bool { return j.Name != only })
	}
	s.run(ctx, ServicePass{ByOwner: byOwner}, end, jobs)
}

func (s *Service) run(ctx context.Context, p ServicePass, end time.Time, jobs []Job) {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return
	}
	s.running = true
	if p.Started != 0 {
		s.passes[len(s.passes)-1].Ended = 0
	} else {
		p.Started = s.o.Clock.Now().Unix()
		s.passes = trim(append(s.passes, p))
	}
	s.mu.Unlock()
	s.save()
	defer func() {
		s.mu.Lock()
		s.running, s.job = false, ""
		s.passes[len(s.passes)-1].Ended = s.o.Clock.Now().Unix()
		s.mu.Unlock()
		s.save()
	}()
	for i, j := range jobs {
		if ctx.Err() != nil || i >= maxEntries {
			return
		}
		e := s.one(ctx, j, end, p.ByOwner)
		s.mu.Lock()
		last := &s.passes[len(s.passes)-1]
		last.Entries = append(last.Entries, e)
		s.mu.Unlock()
		s.save()
	}
}

func (s *Service) one(ctx context.Context, j Job, end time.Time, byOwner bool) ServiceJob {
	started := s.o.Clock.Now()
	e := ServiceJob{Job: j.Name, Started: started.Unix()}
	left := end.Sub(started)
	if left <= 0 || left < j.Room {
		e.Status, e.Ended = Late, e.Started
		return e
	}
	s.mu.Lock()
	s.job = j.Name
	s.mu.Unlock()
	jctx, cancel := JobContext(ctx, left, byOwner)
	out, err := j.Run(jctx)
	cancel()
	e.Ended = s.o.Clock.Now().Unix()
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		e.Status, e.Code = Failed, CodeTimeout
	case err != nil:
		e.Status, e.Code = Failed, out.Code
		if e.Code == "" {
			e.Code = CodeError
		}
		s.o.Log.Warn("service time job failed", "job", j.Name, "err", err)
	default:
		e.Status, e.Count, e.Code = out.Status, out.Count, out.Code
		if e.Status == "" {
			e.Status = Done
		}
	}
	return e
}

func (s *Service) load() {
	if s.o.File == "" {
		return
	}
	f, err := os.Open(s.o.File)
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()
	var k kept
	if json.NewDecoder(io.LimitReader(f, maxFile)).Decode(&k) != nil {
		return
	}
	if k.Since > 0 {
		s.since = time.Unix(k.Since, 0)
	}
	ps := trim(k.Passes)
	for i := range ps {
		if len(ps[i].Entries) > maxEntries {
			ps[i].Entries = ps[i].Entries[:maxEntries]
		}
		if ps[i].Ended == 0 {
			ps[i].Ended = ps[i].Started
			for _, e := range ps[i].Entries {
				ps[i].Ended = max(ps[i].Ended, e.Ended)
			}
		}
	}
	s.passes = ps
}

// Forget begins the history of service time anew.
func (s *Service) Forget() {
	s.mu.Lock()
	s.since, s.passes = s.o.Clock.Now(), nil
	s.mu.Unlock()
	s.save()
}

func (s *Service) save() {
	if s.o.File == "" {
		return
	}
	s.mu.Lock()
	b, err := json.Marshal(kept{s.since.Unix(), s.passes})
	s.mu.Unlock()
	if err != nil {
		return
	}
	dir := filepath.Dir(s.o.File)
	tmp, err := os.CreateTemp(dir, ".upkeep-*")
	if err != nil {
		return
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(b); err != nil {
		_ = tmp.Close()
		return
	}
	if tmp.Close() != nil {
		return
	}
	_ = os.Rename(tmp.Name(), s.o.File)
}
