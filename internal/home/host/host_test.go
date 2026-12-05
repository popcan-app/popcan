package host

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/home"
)

type fake struct {
	files       map[string]string
	total, free uint64
	statErr     error
}

func (f *fake) ReadFile(p string) ([]byte, error) {
	if v, ok := f.files[p]; ok {
		return []byte(v), nil
	}
	return nil, errors.New("missing")
}

func (f *fake) Statfs(string) (uint64, uint64, error) { return f.total, f.free, f.statErr }

func TestParseCPU(t *testing.T) {
	cases := []struct {
		in          string
		idle, total uint64
		ok          bool
	}{
		{"cpu  10 0 10 70 10 0 0 0 0 0\ncpu0 1 1 1 1\n", 80, 100, true},
		{"cpu 1 2 3\n", 0, 0, false},
		{"cpu0 1 2 3 4 5\n", 0, 0, false},
		{"cpu 1 x 3 4 5\n", 0, 0, false},
		{"cpu 18446744073709551615 1 0 0 0\n", 0, 0, false},
		{"", 0, 0, false},
	}
	for _, c := range cases {
		idle, total, ok := ParseCPU([]byte(c.in))
		if idle != c.idle || total != c.total || ok != c.ok {
			t.Errorf("%q: %d %d %v", c.in, idle, total, ok)
		}
	}
}

func TestParseMem(t *testing.T) {
	cases := []struct {
		in           string
		total, avail int64
		ok           bool
	}{
		{"MemTotal: 1000 kB\nMemFree: 1 kB\nMemAvailable: 400 kB\n", 1024000, 409600, true},
		{"MemTotal: 1000 kB\n", 0, 0, false},
		{"MemTotal: 100 kB\nMemAvailable: 400 kB\n", 0, 0, false},
		{"MemTotal: -5 kB\nMemAvailable: 1 kB\n", 0, 0, false},
		{"MemTotal: 99999999999999999999 kB\nMemAvailable: 1 kB\n", 0, 0, false},
	}
	for _, c := range cases {
		total, avail, ok := ParseMem([]byte(c.in))
		if total != c.total || avail != c.avail || ok != c.ok {
			t.Errorf("%q: %d %d %v", c.in, total, avail, ok)
		}
	}
}

func TestParseUptimeAndTemp(t *testing.T) {
	for in, want := range map[string]int64{"3600.5 100.0\n": 3600, "": 0, "-1 2": 0, "NaN 1": 0, "1e20 0": 0} {
		if got := ParseUptime([]byte(in)); got != want {
			t.Errorf("uptime %q: %d", in, got)
		}
	}
	for in, want := range map[string]float64{"54123\n": 54.1, "0": 0, "abc": 0, "999999999": 0} {
		if got := ParseTemp([]byte(in)); got != want {
			t.Errorf("temp %q: %v", in, got)
		}
	}
}

func TestSampler(t *testing.T) {
	now := time.Unix(1000, 0)
	f := &fake{files: map[string]string{
		"/proc/meminfo":                         "MemTotal: 2000 kB\nMemAvailable: 500 kB\n",
		"/proc/uptime":                          "86400.2 1\n",
		"/sys/class/thermal/thermal_zone0/temp": "47000\n",
	}, total: 1000, free: 250}
	s := New(f, "/data", func() time.Time { return now })
	if st := s.Server(t.Context()); st.Available || len(st.CPU) != 0 || st.MemoryUsed != 1500*1024 || st.DiskUsed != 750 || st.DiskTotal != 1000 || st.UptimeSec != 86400 || st.TempC != 47 {
		t.Fatalf("without /proc/stat %+v", st)
	}
	busy, idle := uint64(0), uint64(0)
	for i := range 20 {
		busy += 30
		idle += 70
		f.files["/proc/stat"] = fmt.Sprintf("cpu %d 0 0 %d 0\n", busy, idle)
		now = now.Add(MinGap)
		st := s.Server(t.Context())
		if !st.Available || len(st.CPU) != min(i, home.MaxCPUSamples) {
			t.Fatalf("step %d: %+v", i, st)
		}
		if i > 0 && st.CPUNow != 30 {
			t.Fatalf("cpu now %v", st.CPUNow)
		}
	}
	f.files["/proc/stat"] = "cpu 999999 0 0 0 0\n"
	if st := s.Server(t.Context()); len(st.CPU) != home.MaxCPUSamples {
		t.Fatalf("sampled inside the gap %+v", st.CPU)
	}
	f.files["/proc/stat"] = "cpu 1 0 0 1 0\n"
	now = now.Add(MinGap)
	if st := s.Server(t.Context()); st.CPUNow != 30 {
		t.Fatalf("counter went back %+v", st.CPU)
	}
	f.statErr = errors.New("no")
	f.free = 2000
	if st := s.Server(t.Context()); st.DiskTotal != 0 {
		t.Fatal(st)
	}
}
