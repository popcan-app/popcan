package upkeep_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/upkeep"
)

func TestLast(t *testing.T) {
	t.Parallel()
	weekly := upkeep.Window{Every: upkeep.Weekly, Day: time.Sunday, Start: 3 * 60, Length: 2 * time.Hour}
	late := upkeep.Window{Every: upkeep.Daily, Start: 23 * 60, Length: 2 * time.Hour}
	for _, c := range []struct {
		w     upkeep.Window
		now   time.Time
		start time.Time
	}{
		{upkeep.Default(), at(16, 9, 0), at(16, 3, 0)},
		{upkeep.Default(), at(16, 5, 0), at(16, 3, 0)},
		{upkeep.Default(), at(16, 4, 0), at(15, 3, 0)},
		{upkeep.Default(), at(16, 1, 0), at(15, 3, 0)},
		{late, at(16, 0, 30), at(14, 23, 0)},
		{late, at(16, 1, 0), at(15, 23, 0)},
		{weekly, at(23, 12, 0), at(20, 3, 0)},
	} {
		if s, e := c.w.Last(c.now); !s.Equal(c.start) || !e.Equal(c.start.Add(2*time.Hour)) {
			t.Errorf("%+v at %v: %v-%v", c.w, c.now, s, e)
		}
	}
}

type sleeper struct {
	*fixture
	busy atomic.Bool
}

func newSleeper(t *testing.T, now time.Time) *sleeper {
	s := &sleeper{fixture: newFixture(t, now, upkeep.Default())}
	s.open()
	return s
}

// open makes the service anew from its file, as a restart does.
func (s *sleeper) open() {
	s.svc = upkeep.New(upkeep.Options{
		Clock: s.clk, File: s.file, Window: func(context.Context) (upkeep.Window, *time.Location) { return upkeep.Default(), zone },
		Idle: func(context.Context) bool { return !s.busy.Load() },
	})
	for _, name := range []string{"apps", "lists"} {
		j := s.job(name, upkeep.Outcome{}, nil, time.Minute)
		j.MakeUp = j.Run
		s.svc.Add(j)
	}
	image := s.job("image", upkeep.Outcome{}, nil, time.Minute)
	image.MakeUp = s.job("ask", upkeep.Outcome{}, nil, 0).Run
	s.svc.Add(image)
	s.svc.Add(s.job("copy", upkeep.Outcome{}, nil, time.Minute))
}

func (s *sleeper) sleepUntil(t *testing.T, to time.Time) {
	t.Helper()
	s.clk.sleeping(t)
	s.clk.set(to)
	s.clk.fire <- to
}

func (s *sleeper) quiet(t *testing.T) {
	t.Helper()
	select {
	case j := <-s.ran:
		t.Fatalf("%s ran", j)
	default:
	}
}

func TestWhatTheNightMissedIsMadeUpOneByOne(t *testing.T) {
	t.Parallel()
	s := newSleeper(t, at(16, 22, 0))
	s.start(t)
	s.busy.Store(true)
	s.sleepUntil(t, at(17, 9, 0))
	for range 4 {
		if d := s.clk.wake(t); d != 5*time.Minute {
			t.Fatalf("waits %v", d)
		}
	}
	d := s.clk.sleeping(t)
	s.quiet(t)
	s.busy.Store(false)
	s.clk.add(d)
	s.clk.fire <- s.clk.Now()
	s.got(t, "apps")
	s.clk.wake(t)
	s.got(t, "lists")
	s.clk.wake(t)
	s.got(t, "ask")
	if d := s.clk.wake(t); d != 5*time.Minute {
		t.Fatalf("waits %v", d)
	}
	if d := s.clk.wake(t); d != 10*time.Minute {
		t.Fatalf("still makes up: %v", d)
	}
	s.quiet(t)
	if st := s.svc.Status(t.Context()); st.Last == nil || !st.Last.MadeUp || len(st.Last.Entries) != 3 || st.Last.Ended == 0 || st.NextStart != at(18, 3, 0).Unix() {
		t.Fatalf("%+v %+v", st, st.Last)
	}
	for s.clk.Now().Before(at(18, 3, 0)) {
		s.clk.wake(t)
	}
	s.got(t, "apps", "lists", "image", "copy")
}

func TestASecondSleepInBetweenStartsNoStorm(t *testing.T) {
	t.Parallel()
	s := newSleeper(t, at(16, 22, 0))
	s.start(t)
	s.sleepUntil(t, at(17, 9, 0))
	s.clk.wake(t)
	s.got(t, "apps")
	s.sleepUntil(t, at(17, 12, 0))
	if d := s.clk.sleeping(t); d != 5*time.Minute {
		t.Fatalf("waits %v after the wake", d)
	}
	s.quiet(t)
}

func TestAServerThatWasOffAtNightMakesUpToo(t *testing.T) {
	t.Parallel()
	s := newSleeper(t, at(16, 22, 0))
	s.clk.set(at(17, 9, 0))
	s.open()
	s.start(t)
	s.clk.wake(t)
	s.got(t, "apps")
}

func TestAnotherWindowIsNoMissedOne(t *testing.T) {
	t.Parallel()
	f := newFixture(t, at(16, 22, 0), upkeep.Default())
	var moved atomic.Bool
	f.svc = upkeep.New(upkeep.Options{Clock: f.clk, File: f.file, Window: func(context.Context) (upkeep.Window, *time.Location) {
		w := upkeep.Default()
		if moved.Load() {
			w.Start = 20 * 60
		}
		return w, zone
	}})
	j := f.job("apps", upkeep.Outcome{}, nil, time.Minute)
	j.MakeUp = j.Run
	f.svc.Add(j)
	f.start(t)
	f.clk.sleeping(t)
	moved.Store(true)
	f.clk.set(at(16, 22, 1))
	f.svc.Changed()
	if d := f.clk.sleeping(t); d != 10*time.Minute {
		t.Fatalf("waits %v", d)
	}
	f.clk.set(at(16, 22, 2))
	if st := f.svc.Status(t.Context()); st.Last != nil {
		t.Fatalf("%+v", st.Last)
	}
}

func TestATimeThatPassedInSleepIsOver(t *testing.T) {
	t.Parallel()
	long, cancel := upkeep.JobContext(t.Context(), time.Hour, false)
	defer cancel()
	past, stop := upkeep.JobContext(t.Context(), -time.Second, false)
	defer stop()
	if upkeep.Over(long) || !upkeep.Over(past) || upkeep.Over(t.Context()) {
		t.Fatal("the end of the window is not seen")
	}
}
