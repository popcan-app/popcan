package coldmem

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// phone is locked by the test but while it waits.
type phone struct {
	mu          sync.Mutex
	quiet, calm bool
	alive       chan struct{}
	left        int
	end         string
	err         error
	during      func(step int)

	asked  int
	passes []int
}

func (p *phone) keeper() *Keeper {
	return New(Options{
		Quiet: func(context.Context) bool { p.mu.Lock(); defer p.mu.Unlock(); return p.quiet },
		Calm:  func(context.Context) bool { p.mu.Lock(); defer p.mu.Unlock(); p.asked++; return p.calm },
		Events: func(context.Context) (<-chan struct{}, func(), error) {
			p.mu.Lock()
			defer p.mu.Unlock()
			p.alive = make(chan struct{})
			return p.alive, func() {}, nil
		},
		Pass: func(_ context.Context, more func() bool) (string, error) {
			p.mu.Lock()
			defer p.mu.Unlock()
			if p.err != nil {
				p.passes = append(p.passes, 0)
				return Failed, p.err
			}
			n := 0
			defer func() { p.passes = append(p.passes, n) }()
			for p.unlocked(more) {
				n++
				if p.during != nil {
					p.during(n)
				}
				if n == p.left {
					return p.end, nil
				}
			}
			return Whole, nil
		},
		Log: slog.New(slog.DiscardHandler),
	})
}

func (p *phone) unlocked(more func() bool) bool {
	p.mu.Unlock()
	defer p.mu.Lock()
	return more()
}

func run(t *testing.T, p *phone, f func(wait func(time.Duration))) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		p.mu.Lock()
		go func() { defer close(done); p.keeper().Run(ctx) }()
		f(func(d time.Duration) {
			p.mu.Unlock()
			time.Sleep(d)
			synctest.Wait()
			p.mu.Lock()
		})
		p.mu.Unlock()
		cancel()
		<-done
	})
}

func TestOnePassEachTimeThePhoneWasUsed(t *testing.T) {
	p := &phone{quiet: true, calm: true}
	run(t, p, func(wait func(time.Duration)) {
		wait(After - time.Second)
		if len(p.passes) != 0 {
			t.Fatal("too early", p.passes)
		}
		wait(time.Minute)
		if len(p.passes) != 1 || p.passes[0] != MaxSteps {
			t.Fatal(p.passes)
		}
		wait(24 * time.Hour)
		if len(p.passes) != 1 || p.asked != 1 {
			t.Fatalf("%v, and the phone was asked %d times though nobody used it", p.passes, p.asked)
		}
		p.quiet = false
		wait(Look)
		p.quiet = true
		wait(After - Look)
		if len(p.passes) != 1 {
			t.Fatal("too early after a use", p.passes)
		}
		wait(time.Hour)
		if len(p.passes) != 2 {
			t.Fatal(p.passes)
		}
	})
}

func TestAPassStopsWhenAnythingBegins(t *testing.T) {
	for name, begin := range map[string]func(p *phone){
		"somebody needs the phone": func(p *phone) { p.quiet = false },
		"the phone says something": func(p *phone) { close(p.alive) },
	} {
		t.Run(name, func(t *testing.T) {
			p := &phone{quiet: true, calm: true}
			p.during = func(step int) {
				if step == 3 && len(p.passes) == 0 {
					begin(p)
				}
			}
			run(t, p, func(wait func(time.Duration)) {
				wait(After + 3*Pause)
				if len(p.passes) != 1 || p.passes[0] != 3 {
					t.Fatal("it went on:", p.passes)
				}
				p.quiet = true
				wait(After - time.Second)
				if len(p.passes) != 1 {
					t.Fatal("too early:", p.passes)
				}
				wait(time.Hour)
				if len(p.passes) != 2 || p.passes[1] != MaxSteps {
					t.Fatal("the rest is left for good:", p.passes)
				}
			})
		})
	}
}

func TestACallOnThePhoneHoldsThePassBack(t *testing.T) {
	p := &phone{quiet: true}
	run(t, p, func(wait func(time.Duration)) {
		wait(time.Hour)
		if len(p.passes) != 0 || p.asked > int(time.Hour/After) {
			t.Fatal(p.passes, p.asked)
		}
		p.calm = true
		wait(2 * After)
		if len(p.passes) != 1 {
			t.Fatal(p.passes)
		}
	})
}

func TestHowAPassEndsSaysWhatFollows(t *testing.T) {
	for name, c := range map[string]struct {
		end         string
		err         error
		alone, used int
	}{
		"nothing cold is left":           {Nothing, nil, 1, 2},
		"the machine is short of memory": {Pressure, nil, 12, 23},
		"a machine that cannot":          {Unsupported, nil, 1, 2},
		"an engine that fails":           {Failed, errors.New("no"), 1, 2},
	} {
		t.Run(name, func(t *testing.T) {
			p := &phone{quiet: true, calm: true, left: 1, end: c.end, err: c.err}
			run(t, p, func(wait func(time.Duration)) {
				wait(time.Hour)
				if len(p.passes) != c.alone {
					t.Fatal("left alone:", len(p.passes))
				}
				p.quiet = false
				wait(Look)
				p.quiet = true
				wait(time.Hour)
				if len(p.passes) != c.used {
					t.Fatal("used once more:", len(p.passes))
				}
			})
		})
	}
}
