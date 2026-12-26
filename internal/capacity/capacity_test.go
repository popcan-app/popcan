package capacity_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/capacity"
)

func TestParallel(t *testing.T) {
	cases := []struct {
		name string
		h    capacity.Host
		want int
	}{
		{"2 GiB usable, 2 CPU", capacity.Host{MemMiB: 2048 + 1536, CPUs: 2}, 1},
		{"4 GiB usable, 4 CPU", capacity.Host{MemMiB: 4096 + 1536, CPUs: 4}, 2},
		{"8 GiB usable, 4 CPU", capacity.Host{MemMiB: 8192 + 1536, CPUs: 4}, 3},
		{"16 GiB usable, 8 CPU", capacity.Host{MemMiB: 16384 + 1536, CPUs: 8}, 5},
		{"a 2 GiB host never gets less than one", capacity.Host{MemMiB: 2048, CPUs: 2}, 1},
		{"one processor", capacity.Host{MemMiB: 64 << 10, CPUs: 1}, 1},
		{"memory decides", capacity.Host{MemMiB: 6 << 10, CPUs: 16}, 2},
		{"processors decide", capacity.Host{MemMiB: 64 << 10, CPUs: 3}, 2},
		{"never more than five", capacity.Host{MemMiB: 1 << 20, CPUs: 128}, 5},
		{"a phone with a limit leaves more", capacity.Host{MemMiB: 8 << 10, CPUs: 8, PhoneMiB: 1024}, 5},
		{"a phone with a larger limit leaves less", capacity.Host{MemMiB: 8 << 10, CPUs: 8, PhoneMiB: 4096}, 2},
		{"a part of a GiB counts for nothing", capacity.Host{MemMiB: 2048 + 1536 + 1023, CPUs: 8}, 1},
		{"unknown memory keeps four", capacity.Host{CPUs: 16}, 4},
		{"unknown memory on two processors", capacity.Host{CPUs: 2}, 1},
		{"nothing known", capacity.Host{}, 4},
	}
	for _, c := range cases {
		if got := capacity.Parallel(c.h); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
}

type probe struct {
	mu   sync.Mutex
	host capacity.Host
	p    capacity.HostPressure
	psi  bool
}

func (f *probe) Host() capacity.Host {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.host
}

func (f *probe) Pressure() (capacity.HostPressure, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.p, f.psi
}

func (f *probe) set(p capacity.HostPressure) {
	f.mu.Lock()
	f.p, f.psi = p, true
	f.mu.Unlock()
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func newService(f *probe, c *clock) *capacity.Service {
	return capacity.New(capacity.Options{Probe: f, Now: c.now})
}

func TestPressureBacksOffByOneAndComesBackAfterTwoCalmMinutes(t *testing.T) {
	ctx := t.Context()
	f := &probe{host: capacity.Host{MemMiB: 16 << 10, CPUs: 4}}
	c := &clock{t: time.Unix(1_800_000_000, 0)}
	s := newService(f, c)
	if s.Limit() != 3 {
		t.Fatalf("start %d", s.Limit())
	}
	steps := []struct {
		after time.Duration
		p     capacity.HostPressure
		want  int
	}{
		{0, capacity.HostPressure{Memory: 5, CPU: 10}, 3},
		{10 * time.Second, capacity.HostPressure{Memory: 20, CPU: 40}, 3},
		{10 * time.Second, capacity.HostPressure{Memory: 20.5}, 2},
		{10 * time.Second, capacity.HostPressure{CPU: 41}, 2},
		{10 * time.Second, capacity.HostPressure{}, 2},
		{time.Minute, capacity.HostPressure{}, 2},
		{50 * time.Second, capacity.HostPressure{Memory: 30}, 2},
		{10 * time.Second, capacity.HostPressure{}, 2},
		{119 * time.Second, capacity.HostPressure{}, 2},
		{time.Second, capacity.HostPressure{}, 3},
	}
	for i, st := range steps {
		c.t = c.t.Add(st.after)
		f.set(st.p)
		s.Check(ctx)
		if got := s.Limit(); got != st.want {
			t.Fatalf("step %d: %d, want %d", i, got, st.want)
		}
	}
}

func TestPressureNeverGoesBelowOne(t *testing.T) {
	f := &probe{host: capacity.Host{MemMiB: 4 << 10, CPUs: 2}}
	s := newService(f, &clock{t: time.Unix(1, 0)})
	f.set(capacity.HostPressure{Memory: 99, CPU: 99})
	s.Check(t.Context())
	if s.Limit() != 1 || !s.Status().Backoff {
		t.Fatalf("%d %+v", s.Limit(), s.Status())
	}
}

func TestAFailedReadKeepsTheBackOffUntilTwoMinutesWithoutFigures(t *testing.T) {
	ctx := t.Context()
	f := &probe{host: capacity.Host{MemMiB: 16 << 10, CPUs: 4}}
	c := &clock{t: time.Unix(1_800_000_000, 0)}
	s := newService(f, c)
	f.set(capacity.HostPressure{Memory: 50})
	s.Check(ctx)
	if s.Limit() != 2 {
		t.Fatal(s.Limit())
	}
	lost := func() {
		f.mu.Lock()
		f.psi = false
		f.mu.Unlock()
	}
	lost()
	c.t = c.t.Add(10 * time.Second)
	if s.Check(ctx); s.Limit() != 2 || !s.Status().Backoff {
		t.Fatalf("one failed read ended the back-off: %d", s.Limit())
	}
	f.set(capacity.HostPressure{Memory: 50})
	c.t = c.t.Add(10 * time.Second)
	s.Check(ctx)
	lost()
	c.t = c.t.Add(119 * time.Second)
	if s.Check(ctx); s.Limit() != 2 {
		t.Fatal(s.Limit())
	}
	c.t = c.t.Add(time.Second)
	if s.Check(ctx); s.Limit() != 3 || s.Status().Backoff {
		t.Fatalf("figures gone for good keep the back-off: %d", s.Limit())
	}
}

func TestHostsWithoutPressureFiguresKeepTheStaticValue(t *testing.T) {
	f := &probe{host: capacity.Host{MemMiB: 9 << 10, CPUs: 8}}
	s := newService(f, &clock{t: time.Unix(1, 0)})
	for range 3 {
		s.Check(t.Context())
	}
	st := s.Status()
	if s.Limit() != 5 || st.Pressure != nil || st.Backoff || st.Auto != 5 {
		t.Fatalf("%d %+v", s.Limit(), st)
	}
}

func TestTheOwnersChoiceWinsAndIgnoresPressure(t *testing.T) {
	f := &probe{host: capacity.Host{MemMiB: 4 << 10, CPUs: 2}}
	s := newService(f, &clock{t: time.Unix(1, 0)})
	s.Set("5")
	f.set(capacity.HostPressure{Memory: 90})
	s.Check(t.Context())
	if st := s.Status(); s.Limit() != 5 || st.Setting != "5" || st.Backoff || st.Auto != 1 {
		t.Fatalf("%d %+v", s.Limit(), st)
	}
	for _, v := range []string{"auto", "0", "6", "", "two"} {
		s.Set(v)
		if st := s.Status(); s.Limit() != 1 || st.Setting != capacity.Auto {
			t.Fatalf("%q: %d %+v", v, s.Limit(), st)
		}
	}
}

func TestThePhonesLimitIsReadAtEachCheck(t *testing.T) {
	phone := 0
	f := &probe{host: capacity.Host{MemMiB: 8 << 10, CPUs: 8}}
	s := capacity.New(capacity.Options{Probe: f, Phone: func(context.Context) int { return phone }})
	if s.Limit() != 4 || s.Status().PhoneMiB != capacity.PhoneMiB {
		t.Fatalf("%d %+v", s.Limit(), s.Status())
	}
	phone = 4096
	s.Check(t.Context())
	if s.Limit() != 2 || s.Status().PhoneMiB != 4096 {
		t.Fatalf("%d %+v", s.Limit(), s.Status())
	}
}

func TestARaisedLimitLetsWaitersIn(t *testing.T) {
	s := capacity.New(capacity.Options{Probe: capacity.Fixed{MemMiB: 64 << 10, CPUs: 64}})
	s.Set("1")
	m := s.Runs()
	if err := m.Acquire(t.Context()); err != nil {
		t.Fatal(err)
	}
	in := make(chan struct{})
	go func() {
		if m.Acquire(t.Context()) == nil {
			close(in)
		}
	}()
	waitFor(t, func() bool { return m.Waiting() == 1 })
	s.Set("2")
	select {
	case <-in:
	case <-time.After(5 * time.Second):
		t.Fatal("the waiter stayed out")
	}
	if s.Status().InUse.Runs != 2 {
		t.Fatalf("%+v", s.Status())
	}
}

func TestHalf(t *testing.T) {
	for n, want := range map[int]int{1: 1, 2: 1, 3: 1, 4: 2, 5: 2} {
		if got := capacity.Half(n); got != want {
			t.Errorf("Half(%d) = %d, want %d", n, got, want)
		}
	}
}

func TestOS(t *testing.T) {
	files := map[string]string{
		"/proc/meminfo":         "MemTotal:        8146932 kB\nMemFree:          123 kB\n",
		"/proc/pressure/memory": "some avg10=1.50 avg60=0.10 avg300=0.00 total=10\nfull avg10=0.00 avg60=0.00 avg300=0.00 total=0\n",
		"/proc/pressure/cpu":    "some avg10=45.00 avg60=0.10 avg300=0.00 total=10\n",
	}
	o := capacity.OS{Read: func(p string) ([]byte, error) {
		if v, ok := files[p]; ok {
			return []byte(v), nil
		}
		return nil, os.ErrNotExist
	}}
	if h := o.Host(); h.MemMiB != 7955 || h.CPUs < 1 {
		t.Fatalf("%+v", h)
	}
	if p, ok := o.Pressure(); !ok || p.Memory != 1.5 || p.CPU != 45 || !p.High() {
		t.Fatalf("%+v %v", p, ok)
	}
	files["/proc/pressure/io"] = "some avg10=75.00 avg60=0.10 avg300=0.00 total=10\n"
	if p, ok := o.Pressure(); !ok || p.Disk != 75 {
		t.Fatalf("%+v %v", p, ok)
	}
	delete(files, "/proc/pressure/cpu")
	if _, ok := o.Pressure(); ok {
		t.Fatal("half the figures count as none")
	}
	delete(files, "/proc/meminfo")
	if h := o.Host(); h.MemMiB != 0 {
		t.Fatalf("%+v", h)
	}
}

func TestParsePSI(t *testing.T) {
	cases := []struct {
		in   string
		want float64
		ok   bool
	}{
		{"some avg10=0.00 avg60=0.00 avg300=0.00 total=0\nfull avg10=0.00 avg60=0.00 avg300=0.00 total=0\n", 0, true},
		{"full avg10=9.00 avg60=0.00 avg300=0.00 total=0\nsome avg10=12.34 avg60=0.00 avg300=0.00 total=0\n", 12.34, true},
		{"some avg60=1.00 avg10=3.00", 3, true},
		{"some avg10=100.00", 100, true},
		{"some avg10=100.01", 0, false},
		{"some avg10=-1", 0, false},
		{"some avg10=NaN", 0, false},
		{"some avg10=x", 0, false},
		{"some avg60=1.00", 0, false},
		{"full avg10=1.00", 0, false},
		{"", 0, false},
	}
	for _, c := range cases {
		got, ok := capacity.ParsePSI([]byte(c.in))
		if got != c.want || ok != c.ok {
			t.Errorf("%q: %v %v, want %v %v", c.in, got, ok, c.want, c.ok)
		}
	}
}

func FuzzParsePSI(f *testing.F) {
	f.Add([]byte("some avg10=1.00 avg60=0.00 avg300=0.00 total=1\n"))
	f.Add([]byte("full avg10=1e309\nsome avg10=+Inf"))
	f.Fuzz(func(t *testing.T, b []byte) {
		v, ok := capacity.ParsePSI(b)
		if ok && (v < 0 || v > 100 || v != v) {
			t.Fatalf("%v", v)
		}
		if !ok && v != 0 {
			t.Fatalf("%v", v)
		}
		_ = capacity.MemTotalMiB(b)
	})
}

func TestAPI(t *testing.T) {
	e := apitest.New(t)
	s := capacity.New(capacity.Options{Probe: capacity.Fixed{MemMiB: 9 << 10, CPUs: 4}})
	capacity.Register(e.API, s)
	e.Start()
	if code, _ := e.Do(http.MethodGet, "/api/v1/system/parallel", ""); code != http.StatusUnauthorized {
		t.Fatalf("anonymous %d", code)
	}
	e.Owner()
	if err := s.Runs().Acquire(t.Context()); err != nil {
		t.Fatal(err)
	}
	code, body := e.Do(http.MethodGet, "/api/v1/system/parallel", "")
	var st capacity.ParallelJobs
	if code != 200 || json.Unmarshal([]byte(body), &st) != nil || st.Limit != 3 || st.Auto != 3 || st.Setting != "auto" || st.InUse.Runs != 1 || st.MemMiB != 9<<10 || st.CPUs != 4 {
		t.Fatalf("%d %s", code, body)
	}
	for scopes, want := range map[string]int{"settings.read": 200, "agent.chat": http.StatusForbidden} {
		_, tok, err := e.Auth.CreateAPIToken(t.Context(), scopes, []string{scopes})
		if err != nil {
			t.Fatal(err)
		}
		e.Token = tok
		if code, _ := e.Do(http.MethodGet, "/api/v1/system/parallel", ""); code != want {
			t.Errorf("a token with %s: %d", scopes, code)
		}
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for range 500 {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out")
}
