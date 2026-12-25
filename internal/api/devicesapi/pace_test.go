package devicesapi

import (
	"math/rand/v2"
	"slices"
	"testing"
	"time"
)

type paceLine struct {
	p       *pace
	delay   time.Duration
	bits    func(at time.Duration) int
	stall   func(at time.Duration) time.Duration
	still   func(at time.Duration) bool
	silent  bool
	free    time.Duration
	answers []paceMark
	rates   []int
	late    []time.Duration
	skipped int
	share   int
	key     bool
}

func (l *paceLine) send(now time.Duration, size int, mark int64) time.Duration {
	l.free = max(l.free, now)
	if l.stall != nil {
		l.free += l.stall(now)
	}
	l.free += time.Duration(size) * 8 * time.Second / time.Duration(l.bits(now))
	if mark != 0 && !l.silent {
		l.answers = append(l.answers, paceMark{id: mark, at: l.free + 2*l.delay})
	}
	return l.free + l.delay - now
}

func (l *paceLine) run(length time.Duration) {
	const tick = time.Second / 30
	l.send(0, 20, l.p.first(0))
	for i := range int(length / tick) {
		now := time.Duration(i) * tick
		for len(l.answers) > 0 && l.answers[0].at <= now {
			if l.p.answered(l.answers[0].at, l.answers[0].id) {
				l.key = true
			}
			l.answers = l.answers[1:]
		}
		if l.still != nil && l.still(now) {
			l.rates, l.late = append(l.rates, l.p.rate), append(l.late, 0)
			continue
		}
		rate := l.p.decide(now)
		l.rates = append(l.rates, rate)
		if l.p.full(now) {
			l.skipped++
			l.late = append(l.late, 0)
			continue
		}
		size := rate / 8 / 30 / max(l.share, 1)
		if i%300 == 0 || l.key {
			size, l.key = 8*size, false
		}
		l.late = append(l.late, l.send(now, size, l.p.frame(now, size)))
	}
}

func (l *paceLine) changes(from, to time.Duration) int {
	r := l.rates[int(from.Seconds()*30):int(to.Seconds()*30)]
	return len(slices.Compact(slices.Clone(r))) - 1
}

func (l *paceLine) at(d time.Duration) int { return l.rates[int(d.Seconds()*30)] }

func (l *paceLine) p95(from, to time.Duration) time.Duration {
	s := slices.Sorted(slices.Values(l.late[int(from.Seconds()*30):int(to.Seconds()*30)]))
	return s[len(s)*95/100]
}

func steadyBits(n int) func(time.Duration) int { return func(time.Duration) int { return n } }

func TestPaceLeavesAGoodLineAlone(t *testing.T) {
	t.Parallel()
	for _, delay := range []time.Duration{5 * time.Millisecond, 150 * time.Millisecond} {
		l := &paceLine{p: newPace(8e6), delay: delay, bits: steadyBits(12e6)}
		l.run(2 * time.Minute)
		if n := l.changes(0, 2*time.Minute); n != 0 {
			t.Errorf("%v: %d changes on a line that carries everything", delay, n)
		}
	}
}

func TestPaceFitsANarrowLineAndStaysThere(t *testing.T) {
	t.Parallel()
	for _, bits := range []int{800_000, 1.5e6, 3e6, 5e6} {
		l := &paceLine{p: newPace(8e6), delay: 20 * time.Millisecond, bits: steadyBits(bits)}
		l.run(5 * time.Minute)
		if late := l.p95(10*time.Second, 5*time.Minute); late > 450*time.Millisecond {
			t.Errorf("%d bit/s: 95%% of the frames within %v", bits, late)
		}
		if l.skipped > 15*30 {
			t.Errorf("%d bit/s: %d frames of 5 minutes left out", bits, l.skipped)
		}
		if n := l.changes(3*time.Minute, 5*time.Minute); n > 8 {
			t.Errorf("%d bit/s: %d changes in two minutes", bits, n)
		}
		rates := slices.Sorted(slices.Values(l.rates[30*30:]))
		if mid := rates[len(rates)/2]; mid < bits/2 || mid > bits {
			t.Errorf("%d bit/s: the picture is usually asked for with %d", bits, mid)
		}
	}
}

func TestPaceComesBackWhenTheLineDoes(t *testing.T) {
	t.Parallel()
	bits := func(at time.Duration) int {
		if at > 20*time.Second && at < 50*time.Second {
			return 1e6
		}
		return 50e6
	}
	l := &paceLine{p: newPace(4e6), delay: 20 * time.Millisecond, bits: bits}
	l.run(4 * time.Minute)
	if r := l.at(19 * time.Second); r != 4e6 {
		t.Errorf("before: %d", r)
	}
	if r := l.at(40 * time.Second); r > 1.3e6 {
		t.Errorf("on the narrow line: %d", r)
	}
	if r := l.at(2 * time.Minute); r != 4e6 {
		t.Errorf("70 s after the line came back: %d", r)
	}
	if n := l.changes(2*time.Minute, 4*time.Minute); n != 0 {
		t.Errorf("%d changes afterwards", n)
	}
}

func TestPaceForgivesOneHiccup(t *testing.T) {
	t.Parallel()
	done := false
	l := &paceLine{p: newPace(4e6), delay: 20 * time.Millisecond, bits: steadyBits(50e6), stall: func(at time.Duration) time.Duration {
		if done || at < 20*time.Second {
			return 0
		}
		done = true
		return 600 * time.Millisecond
	}}
	l.run(2 * time.Minute)
	if r := l.at(time.Minute); r != 4e6 {
		t.Errorf("40 s after a hiccup: %d", r)
	}
}

func TestPaceComesBackOnAQuietScreen(t *testing.T) {
	t.Parallel()
	done := false
	l := &paceLine{p: newPace(4e6), share: 20, delay: 20 * time.Millisecond, bits: steadyBits(50e6), stall: func(at time.Duration) time.Duration {
		if done || at < 20*time.Second {
			return 0
		}
		done = true
		return 600 * time.Millisecond
	}}
	l.run(6 * time.Minute)
	if r := l.at(22 * time.Second); r == 4e6 {
		t.Error("the hiccup went unseen")
	}
	if r := l.at(5 * time.Minute); r != 4e6 {
		t.Errorf("a picture that needs little stays at %d", r)
	}
}

func TestPaceTakesNoSilenceForAnAnswer(t *testing.T) {
	t.Parallel()
	still := func(at time.Duration) bool { return at > 10*time.Second && at < time.Minute }
	l := &paceLine{p: newPace(4e6), delay: 20 * time.Millisecond, bits: steadyBits(1e6), still: still}
	l.run(61 * time.Second)
	if a, b := l.at(11*time.Second), l.at(60*time.Second+100*time.Millisecond); a > 1e6 || a != b {
		t.Errorf("a still screen says nothing about the line: %d, then %d", a, b)
	}
	quiet := &paceLine{p: newPace(4e6), delay: 20 * time.Millisecond, bits: steadyBits(1e6), silent: true}
	quiet.run(10 * time.Second)
	if n := quiet.changes(0, 10*time.Second); n != 0 {
		t.Errorf("%d changes for a viewer that never answers", n)
	}
}

func TestPaceStaysWithinTheChosenQuality(t *testing.T) {
	t.Parallel()
	rnd := rand.New(rand.NewPCG(7, 7)) //nolint:gosec // a repeatable line
	for _, top := range []int{100_000, 250_000, 4e6, 20e6} {
		for range 20 {
			p := newPace(top)
			now := time.Duration(0)
			p.first(0)
			for range 2000 {
				now += time.Duration(rnd.IntN(200)) * time.Millisecond
				switch rnd.IntN(6) {
				case 0:
					p.dropped()
				case 1, 2:
					p.answered(now, rnd.Int64N(p.id+3)-1)
				default:
					p.frame(now, rnd.IntN(300_000))
				}
				p.full(now)
				if r := p.decide(now); r > top || r < min(paceFloor, top) {
					t.Fatalf("%d asked for, %d the most", r, top)
				}
				if len(p.pending) > paceMarks || len(p.arrivals) > paceMarks {
					t.Fatalf("%d marks and %d answers kept", len(p.pending), len(p.arrivals))
				}
			}
		}
	}
}

func TestPaceGoesDownWhenFramesAreDropped(t *testing.T) {
	t.Parallel()
	p := newPace(4e6)
	p.dropped()
	if r := p.decide(time.Second); r >= 4e6 {
		t.Errorf("%d", r)
	}
}
