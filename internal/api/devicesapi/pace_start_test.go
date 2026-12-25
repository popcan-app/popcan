package devicesapi

import (
	"slices"
	"testing"
	"time"
)

func TestPaceNoticesANarrowLineAtTheStart(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		bits        int
		worst, most time.Duration
	}{
		{800_000, 3 * time.Second, 2 * time.Second},
		{1.5e6, 1500 * time.Millisecond, time.Second},
		{3e6, 650 * time.Millisecond, 600 * time.Millisecond},
	} {
		l := &paceLine{p: newPace(4e6), delay: 20 * time.Millisecond, bits: steadyBits(tc.bits)}
		l.run(10 * time.Second)
		worst, p95 := slices.Max(l.late[:5*30]), l.p95(0, 5*time.Second)
		t.Logf("%d bit/s: the first 5 s are at most %v late, 95%% within %v", tc.bits, worst, p95)
		if worst > tc.worst || p95 > tc.most {
			t.Errorf("%d bit/s: at most %v and %v are fine", tc.bits, tc.worst, tc.most)
		}
	}
}

func TestPaceStartsAtFullQualityOnALineThatCarriesIt(t *testing.T) {
	t.Parallel()
	for _, delay := range []time.Duration{5 * time.Millisecond, 150 * time.Millisecond, 400 * time.Millisecond} {
		for _, stall := range []time.Duration{0, 75 * time.Millisecond} {
			l := &paceLine{p: newPace(4e6), delay: delay, bits: steadyBits(12e6), stall: func(at time.Duration) time.Duration {
				if at == 0 {
					return stall
				}
				return 0
			}}
			l.run(20 * time.Second)
			if n := l.changes(0, 20*time.Second); n != 0 || l.skipped != 0 {
				t.Errorf("%v away, %v lost: %d changes, %d frames left out", delay, stall, n, l.skipped)
			}
		}
	}
}

func TestPaceForgivesAHiccupWithTheFirstFrame(t *testing.T) {
	t.Parallel()
	for _, lost := range []time.Duration{100 * time.Millisecond, 200 * time.Millisecond} {
		for _, share := range []int{1, 10} {
			l := &paceLine{p: newPace(4e6), delay: 20 * time.Millisecond, bits: steadyBits(12e6), share: share}
			frames := 0
			l.stall = func(time.Duration) time.Duration {
				if l.p.sent > 0 {
					frames++
				}
				if frames == 1 {
					return lost
				}
				return 0
			}
			l.run(20 * time.Second)
			if n := l.changes(0, 20*time.Second); n != 0 || l.skipped > 10 {
				t.Errorf("%v lost, 1/%d of the bit rate: %d changes, %d frames left out", lost, share, n, l.skipped)
			}
		}
	}
}
