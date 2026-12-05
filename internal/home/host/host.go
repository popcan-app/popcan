package host

import (
	"bytes"
	"context"
	"math"
	"os"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/popcan-app/popcan/internal/home"
)

const (
	MinGap   = 10 * time.Second
	maxBytes = 64 << 10
)

type Probe interface {
	ReadFile(path string) ([]byte, error)
	Statfs(path string) (total, free uint64, err error)
}

type OS struct{}

func (OS) ReadFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	b := make([]byte, maxBytes)
	n, _ := f.Read(b)
	return b[:n], nil
}

func (OS) Statfs(path string) (total, free uint64, err error) {
	var fs syscall.Statfs_t
	if err := syscall.Statfs(path, &fs); err != nil {
		return 0, 0, err
	}
	return fs.Blocks * uint64(fs.Bsize), fs.Bavail * uint64(fs.Bsize), nil
}

type Sampler struct {
	probe   Probe
	dataDir string
	now     func() time.Time

	mu       sync.Mutex
	last     time.Time
	idle     uint64
	total    uint64
	samples  []float64
	hasFirst bool
}

func New(p Probe, dataDir string, now func() time.Time) *Sampler {
	return &Sampler{probe: p, dataDir: dataDir, now: now}
}

func (s *Sampler) Server(context.Context) home.ServerStats {
	out := home.ServerStats{CPU: []float64{}}
	if b, err := s.probe.ReadFile("/proc/stat"); err == nil {
		if idle, total, ok := ParseCPU(b); ok {
			out.Available = true
			s.sample(idle, total)
		}
	}
	s.mu.Lock()
	out.CPU = append(out.CPU, s.samples...)
	s.mu.Unlock()
	if n := len(out.CPU); n > 0 {
		out.CPUNow = out.CPU[n-1]
	}
	if b, err := s.probe.ReadFile("/proc/meminfo"); err == nil {
		if total, avail, ok := ParseMem(b); ok {
			out.MemoryTotal, out.MemoryUsed = total, total-avail
		}
	}
	if s.dataDir != "" {
		if total, free, err := s.probe.Statfs(s.dataDir); err == nil && total >= free {
			out.DiskTotal = clamp(total)
			out.DiskUsed = clamp(total - free)
		}
	}
	if b, err := s.probe.ReadFile("/proc/uptime"); err == nil {
		out.UptimeSec = ParseUptime(b)
	}
	if b, err := s.probe.ReadFile("/sys/class/thermal/thermal_zone0/temp"); err == nil {
		out.TempC = ParseTemp(b)
	}
	return out
}

func clamp(v uint64) int64 { return int64(min(v, math.MaxInt64)) }

func (s *Sampler) sample(idle, total uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if s.hasFirst && now.Sub(s.last) < MinGap {
		return
	}
	if s.hasFirst && total > s.total && idle >= s.idle {
		dt, di := total-s.total, idle-s.idle
		busy := 100 * float64(dt-min(di, dt)) / float64(dt)
		s.samples = append(s.samples, math.Round(busy*10)/10)
		if len(s.samples) > home.MaxCPUSamples {
			s.samples = s.samples[len(s.samples)-home.MaxCPUSamples:]
		}
	}
	s.last, s.idle, s.total, s.hasFirst = now, idle, total, true
}

func ParseCPU(b []byte) (idle, total uint64, ok bool) {
	line, _, _ := bytes.Cut(b, []byte("\n"))
	f := bytes.Fields(line)
	if len(f) < 5 || string(f[0]) != "cpu" {
		return 0, 0, false
	}
	for i, v := range f[1:min(len(f), 11)] {
		n, err := strconv.ParseUint(string(v), 10, 64)
		if err != nil || total+n < total {
			return 0, 0, false
		}
		total += n
		if i == 3 || i == 4 {
			idle += n
		}
	}
	return idle, total, total > 0
}

func ParseMem(b []byte) (total, avail int64, ok bool) {
	var haveT, haveA bool
	for line := range bytes.SplitSeq(b, []byte("\n")) {
		f := bytes.Fields(line)
		if len(f) < 2 {
			continue
		}
		n, err := strconv.ParseInt(string(f[1]), 10, 64)
		if err != nil || n < 0 || n > math.MaxInt64/1024 {
			continue
		}
		switch string(f[0]) {
		case "MemTotal:":
			total, haveT = n*1024, true
		case "MemAvailable:":
			avail, haveA = n*1024, true
		}
	}
	if !haveT || !haveA || avail > total {
		return 0, 0, false
	}
	return total, avail, true
}

func ParseUptime(b []byte) int64 {
	f := bytes.Fields(b)
	if len(f) == 0 {
		return 0
	}
	v, err := strconv.ParseFloat(string(f[0]), 64)
	if err != nil || v < 0 || v > 1e12 || math.IsNaN(v) {
		return 0
	}
	return int64(v)
}

func ParseTemp(b []byte) float64 {
	v, err := strconv.ParseInt(string(bytes.TrimSpace(b)), 10, 64)
	if err != nil || v <= 0 || v > 200_000 {
		return 0
	}
	return math.Round(float64(v)/100) / 10
}
