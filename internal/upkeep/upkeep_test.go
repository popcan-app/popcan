package upkeep_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/upkeep"
)

var zone = time.FixedZone("Test", 2*3600)

func at(day, hour, minute int) time.Time { return time.Date(2026, 12, day, hour, minute, 0, 0, zone) }

func TestParse(t *testing.T) {
	w, err := upkeep.Parse("weekly", "sun", "23:30", "3")
	if err != nil || w.Every != upkeep.Weekly || w.Day != time.Sunday || w.Start != 23*60+30 || w.Length != 3*time.Hour {
		t.Fatalf("%+v %v", w, err)
	}
	for _, c := range [][4]string{
		{"hourly", "sun", "03:00", "2"},
		{"daily", "sunday", "03:00", "2"},
		{"daily", "sun", "3:00", "2"},
		{"daily", "sun", "24:00", "2"},
		{"daily", "sun", "03:60", "2"},
		{"daily", "sun", "03:00", "0"},
		{"daily", "sun", "03:00", "13"},
		{"daily", "sun", "03:00", "7"},
		{"daily", "sun", "03:00", "x"},
		{"daily", "sun", "", "2"},
	} {
		if _, err := upkeep.Parse(c[0], c[1], c[2], c[3]); !errors.Is(err, upkeep.ErrWindow) {
			t.Errorf("%v accepted", c)
		}
	}
}

func TestNext(t *testing.T) {
	daily := upkeep.Default()
	late := upkeep.Window{Every: upkeep.Daily, Start: 23 * 60, Length: 2 * time.Hour}
	weekly := upkeep.Window{Every: upkeep.Weekly, Day: time.Sunday, Start: 3 * 60, Length: 2 * time.Hour}
	cases := []struct {
		name       string
		w          upkeep.Window
		now        time.Time
		start, end time.Time
		holds      bool
	}{
		{"before today's", daily, at(16, 1, 0), at(16, 3, 0), at(16, 5, 0), false},
		{"at its start", daily, at(16, 3, 0), at(16, 3, 0), at(16, 5, 0), true},
		{"inside", daily, at(16, 4, 59), at(16, 3, 0), at(16, 5, 0), true},
		{"at its end", daily, at(16, 5, 0), at(17, 3, 0), at(17, 5, 0), false},
		{"across midnight, after it", late, at(17, 0, 30), at(16, 23, 0), at(17, 1, 0), true},
		{"across midnight, before it", late, at(16, 22, 0), at(16, 23, 0), at(17, 1, 0), false},
		{"weekly, mid-week", weekly, at(16, 12, 0), at(20, 3, 0), at(20, 5, 0), false},
		{"weekly, inside", weekly, at(20, 4, 0), at(20, 3, 0), at(20, 5, 0), true},
		{"weekly, just after", weekly, at(20, 5, 0), at(27, 3, 0), at(27, 5, 0), false},
	}
	for _, c := range cases {
		s, e := c.w.Next(c.now)
		if !s.Equal(c.start) || !e.Equal(c.end) || c.w.Holds(c.now) != c.holds {
			t.Errorf("%s: %v-%v holds %v", c.name, s, e, c.w.Holds(c.now))
		}
	}
}

type clock struct {
	mu    sync.Mutex
	now   time.Time
	waits chan time.Duration
	fire  chan time.Time
}

func newClock(now time.Time) *clock {
	return &clock{now: now, waits: make(chan time.Duration, 16), fire: make(chan time.Time)}
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *clock) After(d time.Duration) <-chan time.Time {
	c.waits <- d
	return c.fire
}

func (c *clock) set(t time.Time) {
	c.mu.Lock()
	c.now = t
	c.mu.Unlock()
}

func (c *clock) add(d time.Duration) { c.set(c.Now().Add(d)) }

// wake waits until the service sleeps, moves the clock to the time it waited for and lets it go on.
func (c *clock) wake(t *testing.T) time.Duration {
	t.Helper()
	select {
	case d := <-c.waits:
		c.add(d)
		c.fire <- c.Now()
		return d
	case <-time.After(5 * time.Second):
		t.Fatal("the service never slept")
		return 0
	}
}

func (c *clock) sleeping(t *testing.T) time.Duration {
	t.Helper()
	select {
	case d := <-c.waits:
		return d
	case <-time.After(5 * time.Second):
		t.Fatal("the service never slept")
		return 0
	}
}

type fixture struct {
	clk  *clock
	svc  *upkeep.Service
	ran  chan string
	file string
}

func newFixture(t *testing.T, now time.Time, w upkeep.Window) *fixture {
	f := &fixture{clk: newClock(now), ran: make(chan string, 64), file: filepath.Join(t.TempDir(), "upkeep.json")}
	f.svc = upkeep.New(upkeep.Options{Clock: f.clk, File: f.file, Window: func(context.Context) (upkeep.Window, *time.Location) { return w, zone }})
	return f
}

func (f *fixture) start(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		f.svc.Run(ctx)
		close(done)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
}

func (f *fixture) job(name string, out upkeep.Outcome, err error, took time.Duration) upkeep.Job {
	return upkeep.Job{Name: name, Run: func(ctx context.Context) (upkeep.Outcome, error) {
		f.clk.add(took)
		f.ran <- name
		return out, err
	}}
}

func (f *fixture) got(t *testing.T, want ...string) {
	t.Helper()
	for _, w := range want {
		select {
		case g := <-f.ran:
			if g != w {
				t.Fatalf("ran %s, want %s", g, w)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s never ran", w)
		}
	}
}

func TestRunsOncePerWindowInOrder(t *testing.T) {
	f := newFixture(t, at(16, 1, 0), upkeep.Default())
	f.svc.Add(f.job("apps", upkeep.Outcome{Count: 3}, nil, time.Minute))
	f.svc.Add(f.job("cleanup", upkeep.Outcome{Status: upkeep.Nothing}, nil, time.Minute))
	f.svc.Add(f.job("image", upkeep.Outcome{}, errors.New("pull"), time.Minute))
	if f.svc.Open(t.Context()) {
		t.Fatal("open before the window")
	}
	f.start(t)
	if d := f.clk.wake(t); d != 10*time.Minute {
		t.Fatalf("first wait %v, want a look again in 10 minutes", d)
	}
	for f.clk.Now().Before(at(16, 3, 0)) {
		f.clk.wake(t)
	}
	f.got(t, "apps", "cleanup", "image")
	if d := f.clk.sleeping(t); f.clk.Now().Add(d).After(at(17, 3, 0)) {
		t.Fatalf("slept past the next window: %v", d)
	}
	st := f.svc.Status(t.Context())
	if st.Running || st.Last == nil || len(st.Last.Entries) != 3 || st.NextStart != at(17, 3, 0).Unix() || st.NextEnd != at(17, 5, 0).Unix() {
		t.Fatalf("%+v", st)
	}
	e := st.Last.Entries
	if e[0].Status != upkeep.Done || e[0].Count != 3 || e[1].Status != upkeep.Nothing || e[2].Status != upkeep.Failed || e[2].Code != upkeep.CodeError {
		t.Fatalf("%+v", e)
	}
	if !st.Open || st.Last.ByOwner {
		t.Fatalf("still in the window: %+v", st)
	}
	select {
	case j := <-f.ran:
		t.Fatalf("%s ran twice in one window", j)
	default:
	}
}

func TestRestartDoesNotRunTheWindowAgain(t *testing.T) {
	f := newFixture(t, at(16, 3, 10), upkeep.Default())
	f.svc.Add(f.job("apps", upkeep.Outcome{}, nil, time.Minute))
	f.start(t)
	f.got(t, "apps")
	f.clk.sleeping(t)
	again := upkeep.New(upkeep.Options{Clock: f.clk, File: f.file, Window: func(context.Context) (upkeep.Window, *time.Location) { return upkeep.Default(), zone }})
	st := again.Status(t.Context())
	if st.Last == nil || len(st.Last.Entries) != 1 || st.NextStart != at(17, 3, 0).Unix() {
		t.Fatalf("%+v", st)
	}
}

func TestLateJobsAndRoom(t *testing.T) {
	f := newFixture(t, at(16, 4, 0), upkeep.Default())
	f.svc.Add(f.job("long", upkeep.Outcome{}, nil, 50*time.Minute))
	f.svc.Add(upkeep.Job{Name: "image", Room: 15 * time.Minute, Run: func(context.Context) (upkeep.Outcome, error) {
		t.Error("the restart started with too little time left")
		return upkeep.Outcome{}, nil
	}})
	f.svc.Add(f.job("quick", upkeep.Outcome{}, nil, 0))
	f.start(t)
	f.got(t, "long", "quick")
	f.clk.sleeping(t)
	e := f.svc.Status(t.Context()).Last.Entries
	if len(e) != 3 || e[1].Status != upkeep.Late || e[2].Status != upkeep.Done {
		t.Fatalf("%+v", e)
	}
}

func TestRunNowAndBusy(t *testing.T) {
	f := newFixture(t, at(16, 12, 0), upkeep.Default())
	gate := make(chan struct{})
	f.svc.Add(upkeep.Job{Name: "slow", Run: func(ctx context.Context) (upkeep.Outcome, error) {
		f.ran <- "slow"
		<-gate
		return upkeep.Outcome{}, nil
	}})
	f.start(t)
	f.clk.sleeping(t)
	if f.svc.Open(t.Context()) {
		t.Fatal("open at noon")
	}
	if err := f.svc.RunNow(t.Context(), ""); err != nil {
		t.Fatal(err)
	}
	f.got(t, "slow")
	if !f.svc.Open(t.Context()) || !f.svc.Status(t.Context()).Running || f.svc.Status(t.Context()).Job != "slow" {
		t.Fatal("service now is not open")
	}
	if err := f.svc.RunNow(t.Context(), ""); !errors.Is(err, upkeep.ErrBusy) {
		t.Fatalf("second run: %v", err)
	}
	close(gate)
	f.clk.sleeping(t)
	st := f.svc.Status(t.Context())
	if st.Running || st.Last == nil || !st.Last.ByOwner || st.NextStart != at(17, 3, 0).Unix() {
		t.Fatalf("%+v", st)
	}
}

func TestHold(t *testing.T) {
	f := newFixture(t, at(16, 12, 0), upkeep.Default())
	a, b := f.svc.Hold(), f.svc.Hold()
	a()
	a()
	if !f.svc.Holding() {
		t.Fatal("one hold is left")
	}
	b()
	if f.svc.Holding() {
		t.Fatal("still holding")
	}
}

func TestTimeoutIsACode(t *testing.T) {
	f := newFixture(t, at(16, 4, 59), upkeep.Default())
	f.svc.Add(upkeep.Job{Name: "stuck", Run: func(ctx context.Context) (upkeep.Outcome, error) {
		if _, ok := ctx.Deadline(); !ok {
			t.Error("a job has no deadline")
		}
		return upkeep.Outcome{}, fmt.Errorf("pull: %w", context.DeadlineExceeded)
	}})
	f.svc.Add(f.job("after", upkeep.Outcome{}, nil, 0))
	f.start(t)
	f.got(t, "after")
	f.clk.sleeping(t)
	e := f.svc.Status(t.Context()).Last.Entries
	if e[0].Status != upkeep.Failed || e[0].Code != upkeep.CodeTimeout {
		t.Fatalf("%+v", e)
	}
}

func TestSettingsChangeIsSeen(t *testing.T) {
	var mu sync.Mutex
	w := upkeep.Default()
	clk := newClock(at(16, 12, 0))
	svc := upkeep.New(upkeep.Options{Clock: clk, Window: func(context.Context) (upkeep.Window, *time.Location) {
		mu.Lock()
		defer mu.Unlock()
		return w, zone
	}})
	ran := make(chan struct{}, 1)
	svc.Add(upkeep.Job{Name: "x", Run: func(context.Context) (upkeep.Outcome, error) {
		ran <- struct{}{}
		return upkeep.Outcome{}, nil
	}})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { svc.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	clk.sleeping(t)
	mu.Lock()
	w.Start = 11 * 60
	mu.Unlock()
	svc.Changed()
	select {
	case <-ran:
	case <-time.After(5 * time.Second):
		t.Fatal("the new window did not start")
	}
}

func TestAPI(t *testing.T) {
	e := apitest.New(t)
	f := newFixture(t, at(16, 12, 0), upkeep.Default())
	upkeep.Register(e.API, f.svc)
	e.Start()
	if code, _ := e.Do(http.MethodGet, "/api/v1/upkeep", ""); code != http.StatusUnauthorized {
		t.Fatalf("anonymous %d", code)
	}
	e.Owner()
	code, body := e.Do(http.MethodGet, "/api/v1/upkeep", "")
	var st upkeep.ServiceTime
	if code != 200 || json.Unmarshal([]byte(body), &st) != nil || st.NextStart != at(17, 3, 0).Unix() {
		t.Fatalf("%d %s", code, body)
	}
	if code, body := e.Do(http.MethodPost, "/api/v1/upkeep/run", ""); code != http.StatusNoContent {
		t.Fatalf("run %d %s", code, body)
	}
	if code, _ := e.Do(http.MethodPost, "/api/v1/upkeep/run", ""); code != http.StatusConflict {
		t.Fatalf("second run %d", code)
	}
	_, tok, _ := e.Auth.CreateAPIToken(t.Context(), "ro", []string{"settings.read"})
	e.Token = tok
	if code, _ := e.Do(http.MethodPost, "/api/v1/upkeep/run", ""); code != http.StatusForbidden {
		t.Fatalf("read-only token %d", code)
	}
	_, e.Token, _ = e.Auth.CreateAPIToken(t.Context(), "all", []string{"*"})
	if code, _ := e.Do(http.MethodPost, "/api/v1/upkeep/run", ""); code != http.StatusForbidden {
		t.Fatalf("a token with every scope %d", code)
	}
}

func TestAScheduledPassWaitsForThePhone(t *testing.T) {
	for _, c := range []struct {
		name  string
		upAt  int
		waits int
	}{{"up after a minute", 2, 2}, {"never up", -1, 30}} {
		t.Run(c.name, func(t *testing.T) {
			f := &fixture{clk: newClock(at(16, 3, 0)), ran: make(chan string, 64)}
			var mu sync.Mutex
			asked := 0
			f.svc = upkeep.New(upkeep.Options{Clock: f.clk, Window: func(context.Context) (upkeep.Window, *time.Location) { return upkeep.Default(), zone }, Ready: func(context.Context) bool {
				mu.Lock()
				defer mu.Unlock()
				asked++
				return asked-1 == c.upAt
			}})
			f.svc.Add(f.job("apps", upkeep.Outcome{}, nil, 0))
			f.start(t)
			for range c.waits {
				if d := f.clk.wake(t); d != 30*time.Second {
					t.Fatalf("waited %v for the phone", d)
				}
			}
			f.got(t, "apps")
			if f.clk.Now().Sub(at(16, 3, 0)) > 15*time.Minute {
				t.Fatalf("waited until %v", f.clk.Now())
			}
		})
	}
}

func TestBeyondOutlivesTheWindowButNotTheServer(t *testing.T) {
	parent, stop := context.WithCancel(t.Context())
	ctx, cancel := upkeep.JobContext(parent, time.Hour, true)
	if !upkeep.ByOwner(ctx) || upkeep.ByOwner(t.Context()) {
		t.Fatal("by owner")
	}
	cancel()
	beyond := upkeep.Beyond(ctx)
	if ctx.Err() == nil || beyond.Err() != nil {
		t.Fatal("the end of the window reached past it")
	}
	if _, ok := beyond.Deadline(); ok {
		t.Fatal("beyond has the window's deadline")
	}
	stop()
	if beyond.Err() == nil {
		t.Fatal("beyond outlived the server")
	}
	if upkeep.Beyond(t.Context()) != t.Context() {
		t.Fatal("outside a job")
	}
}

func TestOwnerPassesDoNotForgetTheServedWindow(t *testing.T) {
	f := newFixture(t, at(16, 3, 0), upkeep.Default())
	f.svc.Add(f.job("apps", upkeep.Outcome{}, nil, time.Minute))
	f.start(t)
	f.got(t, "apps")
	f.clk.sleeping(t)
	for range 6 {
		if err := f.svc.RunNow(t.Context(), ""); err != nil {
			t.Fatal(err)
		}
		f.got(t, "apps")
		f.clk.sleeping(t)
		f.clk.fire <- f.clk.Now()
		f.clk.sleeping(t)
	}
	for _, svc := range []*upkeep.Service{f.svc, upkeep.New(upkeep.Options{Clock: f.clk, File: f.file, Window: func(context.Context) (upkeep.Window, *time.Location) { return upkeep.Default(), zone }})} {
		if st := svc.Status(t.Context()); st.NextStart != at(17, 3, 0).Unix() || !st.Last.ByOwner {
			t.Fatalf("the window counts as not served after owner passes: %+v", st)
		}
	}
	select {
	case j := <-f.ran:
		t.Fatalf("%s ran again", j)
	default:
	}
}

func TestAnOwnerPassBeforeTheWindowDoesNotServeIt(t *testing.T) {
	f := newFixture(t, at(16, 2, 50), upkeep.Default())
	f.svc.Add(f.job("apps", upkeep.Outcome{}, nil, 20*time.Minute))
	f.start(t)
	f.clk.sleeping(t)
	if err := f.svc.RunNow(t.Context(), ""); err != nil {
		t.Fatal(err)
	}
	f.clk.fire <- f.clk.Now()
	f.got(t, "apps", "apps")
	f.clk.sleeping(t)
	st := f.svc.Status(t.Context())
	if st.Last == nil || st.Last.ByOwner || st.NextStart != at(17, 3, 0).Unix() {
		t.Fatalf("%+v", st)
	}
}

func TestAPassCutOffByARestartCountsAsServed(t *testing.T) {
	f := newFixture(t, at(16, 3, 0), upkeep.Default())
	gate := make(chan struct{})
	f.svc.Add(f.job("apps", upkeep.Outcome{Count: 2}, nil, time.Minute))
	f.svc.Add(upkeep.Job{Name: "image", Run: func(ctx context.Context) (upkeep.Outcome, error) {
		f.ran <- "image"
		<-gate
		return upkeep.Outcome{}, nil
	}})
	f.start(t)
	f.got(t, "apps", "image")
	again := upkeep.New(upkeep.Options{Clock: f.clk, File: f.file, Window: func(context.Context) (upkeep.Window, *time.Location) { return upkeep.Default(), zone }})
	st := again.Status(t.Context())
	close(gate)
	if st.NextStart != at(17, 3, 0).Unix() || st.Last == nil || len(st.Last.Entries) != 1 || st.Last.Entries[0].Count != 2 || st.Last.Ended == 0 {
		t.Fatalf("after a restart in the middle of a pass: %+v", st)
	}
}
