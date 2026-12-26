package capacity

import (
	"context"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

const (
	Min = 1
	Max = 5
	// Unknown is the share of memory when the host does not say how much it has: today's fixed pool.
	Unknown  = 4
	PhoneMiB = 1536
	BaseMiB  = 2048
	UnitMiB  = 1024
	// MemoryPressure and CPUPressure are the PSI "some avg10" percentages above which one job fewer runs.
	MemoryPressure = 20
	CPUPressure    = 40
	Calm           = 2 * time.Minute
	CheckEvery     = 10 * time.Second
	Auto           = "auto"
	Setting        = "limits.parallel"
)

var Settings = []string{Auto, "1", "2", "3", "4", "5"}

type Host struct {
	MemMiB   int
	CPUs     int
	PhoneMiB int
}

// Parallel is how many jobs a host runs at once: a GiB each above the phone and 2 GiB for the server, and a processor
// each but one, between Min and Max.
func Parallel(h Host) int {
	phone := h.PhoneMiB
	if phone <= 0 {
		phone = PhoneMiB
	}
	n := Unknown
	if h.MemMiB > 0 {
		n = (h.MemMiB - phone - BaseMiB) / UnitMiB
	}
	if h.CPUs > 0 {
		n = min(n, h.CPUs-1)
	}
	return clamp(n)
}

func clamp(n int) int { return max(Min, min(Max, n)) }

type HostPressure struct {
	Memory float64 `json:"memory" doc:"Memory PSI some avg10, in percent"`
	CPU    float64 `json:"cpu" doc:"Processor PSI some avg10, in percent"`
	Disk   float64 `json:"disk" doc:"Disk PSI some avg10, in percent. It holds back no job"`
}

func (p HostPressure) High() bool { return p.Memory > MemoryPressure || p.CPU > CPUPressure }

// Probe tells what the host has. Pressure is false where the kernel keeps no PSI.
type Probe interface {
	Host() Host
	Pressure() (HostPressure, bool)
}

type Options struct {
	Probe Probe
	// Phone is the memory the phone may use, in MiB; 0 when it has no limit.
	Phone func(context.Context) int
	Now   func() time.Time
}

type ParallelJobs struct {
	Limit    int           `json:"limit" doc:"Jobs that run at once now"`
	Auto     int           `json:"auto" doc:"What the host's memory and processors allow"`
	Setting  string        `json:"setting" enum:"auto,1,2,3,4,5" doc:"The owner's choice; auto follows the host"`
	Backoff  bool          `json:"backoff" doc:"One job fewer runs while the host is under pressure"`
	Pressure *HostPressure `json:"pressure,omitempty" doc:"Missing where the kernel keeps no pressure figures"`
	MemMiB   int           `json:"memoryMiB" doc:"The host's memory; 0 when unknown"`
	CPUs     int           `json:"cpus"`
	PhoneMiB int           `json:"phoneMiB" doc:"Memory left for the phone"`
	InUse    JobsInUse     `json:"inUse"`
}

type JobsInUse struct {
	Runs  int `json:"runs" doc:"Skill runs going on now"`
	Views int `json:"views" doc:"Views being drawn now"`
}

type Service struct {
	o      Options
	limit  atomic.Int32
	mu     sync.Mutex
	host   Host
	set    int
	press  *HostPressure
	back   bool
	calm   time.Time
	read   time.Time
	sems   []*Sem
	runs   *Sem
	views  *Sem
	checks sync.Mutex
}

func New(o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	s := &Service{o: o}
	s.limit.Store(Unknown)
	s.runs, s.views = s.Sem(nil), s.Sem(nil)
	s.Check(context.Background())
	return s
}

func (s *Service) Limit() int { return int(s.limit.Load()) }

// Set takes the owner's choice: auto, or a number of jobs between Min and Max.
func (s *Service) Set(v string) {
	n, err := strconv.Atoi(v)
	if err != nil || n < Min || n > Max {
		n = 0
	}
	s.mu.Lock()
	s.set = n
	s.mu.Unlock()
	s.apply()
}

// Check reads the host and its pressure again.
func (s *Service) Check(ctx context.Context) {
	s.checks.Lock()
	defer s.checks.Unlock()
	var h Host
	var p HostPressure
	ok := false
	if s.o.Probe != nil {
		h = s.o.Probe.Host()
		p, ok = s.o.Probe.Pressure()
	}
	if s.o.Phone != nil {
		h.PhoneMiB = s.o.Phone(ctx)
	}
	now := s.o.Now()
	s.mu.Lock()
	s.host = h
	s.press = nil
	switch {
	case !ok:
		if s.back && now.Sub(s.read) >= Calm {
			s.back = false
		}
	case p.High():
		s.press, s.back, s.calm, s.read = &p, true, time.Time{}, now
	default:
		s.press, s.read = &p, now
		if s.back && s.calm.IsZero() {
			s.calm = now
		}
		if s.back && now.Sub(s.calm) >= Calm {
			s.back = false
		}
	}
	s.mu.Unlock()
	s.apply()
}

func (s *Service) Run(ctx context.Context) {
	t := time.NewTicker(CheckEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.Check(ctx)
		}
	}
}

func (s *Service) apply() {
	s.mu.Lock()
	n := s.set
	if n == 0 {
		n = Parallel(s.host)
		if s.back {
			n = clamp(n - 1)
		}
	}
	old := int(s.limit.Swap(int32(n)))
	sems := s.sems
	s.mu.Unlock()
	if n > old {
		for _, m := range sems {
			m.Wake()
		}
	}
}

// Sem is a semaphore that follows the limit, scaled by scale when it is not nil.
func (s *Service) Sem(scale func(int) int) *Sem {
	limit := s.Limit
	if scale != nil {
		limit = func() int { return scale(s.Limit()) }
	}
	m := NewSem(limit)
	s.mu.Lock()
	s.sems = append(s.sems, m)
	s.mu.Unlock()
	return m
}

// Runs is the semaphore of skill runs, Views the one of views being drawn.
func (s *Service) Runs() *Sem  { return s.runs }
func (s *Service) Views() *Sem { return s.views }

// Half is the share of jobs that may wait for an event, at least one.
func Half(n int) int { return max(1, n/2) }

func (s *Service) Status() ParallelJobs {
	s.mu.Lock()
	h, set, back, press := s.host, s.set, s.back, s.press
	s.mu.Unlock()
	out := ParallelJobs{Limit: s.Limit(), Auto: Parallel(h), Setting: Auto, Backoff: back && set == 0, MemMiB: h.MemMiB, CPUs: h.CPUs, PhoneMiB: h.PhoneMiB}
	if out.PhoneMiB <= 0 {
		out.PhoneMiB = PhoneMiB
	}
	if set > 0 {
		out.Setting = strconv.Itoa(set)
	}
	if press != nil {
		p := *press
		out.Pressure = &p
	}
	out.InUse.Runs, out.InUse.Views = s.runs.InUse(), s.views.InUse()
	return out
}
