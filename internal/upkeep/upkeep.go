package upkeep

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"
)

var ErrBusy = errors.New("upkeep: service time is running")

const (
	Done    = "done"
	Nothing = "nothing"
	Skipped = "skipped"
	Failed  = "failed"
	Late    = "late"

	CodeTimeout = "timeout"
	CodeError   = "error"

	maxPasses  = 5
	maxEntries = 32
	maxFile    = 64 << 10
	lookAgain  = 10 * time.Minute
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
	Entries []ServiceJob `json:"entries"`
}

type ServiceTime struct {
	NextStart int64        `json:"nextStart"`
	NextEnd   int64        `json:"nextEnd"`
	Open      bool         `json:"open" doc:"Now is inside the window or service time runs"`
	Running   bool         `json:"running"`
	Job       string       `json:"job,omitempty" doc:"The job running now"`
	Holding   bool         `json:"holding" doc:"Automations wait while a job restarts the phone"`
	Last      *ServicePass `json:"last,omitempty"`
}

type Options struct {
	Clock Clock
	// Window answers the owner's window and the zone it is in.
	Window func(ctx context.Context) (Window, *time.Location)
	// File keeps the last passes across restarts; empty keeps them in memory only.
	File string
	Log  *slog.Logger
}

// Service runs its jobs once in every window, one after another, and when the owner asks.
type Service struct {
	o    Options
	jobs []Job
	kick chan struct{}
	now  chan time.Duration

	mu      sync.Mutex
	running bool
	job     string
	holds   int
	passes  []ServicePass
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
	s := &Service{o: o, kick: make(chan struct{}, 1), now: make(chan time.Duration, 1)}
	s.load()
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

// RunNow starts service time at once, for as long as the window lasts.
func (s *Service) RunNow(ctx context.Context) error {
	s.mu.Lock()
	busy := s.running
	s.mu.Unlock()
	if busy {
		return ErrBusy
	}
	w, _ := s.o.Window(ctx)
	select {
	case s.now <- w.Length:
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
	if n := len(s.passes); n > 0 {
		p := s.passes[n-1]
		p.Entries = append([]ServiceJob(nil), p.Entries...)
		st.Last = &p
	}
	return st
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
		if !p.ByOwner && p.Started >= start.Unix() {
			return true
		}
	}
	return false
}

func (s *Service) Run(ctx context.Context) {
	for ctx.Err() == nil {
		w, loc := s.o.Window(ctx)
		now := s.o.Clock.Now().In(loc)
		start, end := s.upcoming(w, now)
		if !start.After(now) {
			s.pass(ctx, false, end)
			continue
		}
		wait := min(start.Sub(now), lookAgain)
		select {
		case <-ctx.Done():
			return
		case <-s.kick:
		case <-s.o.Clock.After(wait):
		case d := <-s.now:
			s.pass(ctx, true, s.o.Clock.Now().Add(d))
		}
	}
}

func (s *Service) pass(ctx context.Context, byOwner bool, end time.Time) {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return
	}
	s.running = true
	jobs := append([]Job(nil), s.jobs...)
	p := ServicePass{Started: s.o.Clock.Now().Unix(), ByOwner: byOwner}
	s.passes = append(s.passes, p)
	if len(s.passes) > maxPasses {
		s.passes = s.passes[len(s.passes)-maxPasses:]
	}
	s.mu.Unlock()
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
		e := s.one(ctx, j, end)
		s.mu.Lock()
		last := &s.passes[len(s.passes)-1]
		last.Entries = append(last.Entries, e)
		s.mu.Unlock()
	}
}

func (s *Service) one(ctx context.Context, j Job, end time.Time) ServiceJob {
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
	jctx, cancel := context.WithTimeout(ctx, left)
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
	var ps []ServicePass
	if json.NewDecoder(io.LimitReader(f, maxFile)).Decode(&ps) != nil {
		return
	}
	if len(ps) > maxPasses {
		ps = ps[len(ps)-maxPasses:]
	}
	for i := range ps {
		if len(ps[i].Entries) > maxEntries {
			ps[i].Entries = ps[i].Entries[:maxEntries]
		}
	}
	s.passes = ps
}

func (s *Service) save() {
	if s.o.File == "" {
		return
	}
	s.mu.Lock()
	b, err := json.Marshal(s.passes)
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
