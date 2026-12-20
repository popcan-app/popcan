package schedule

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"strconv"
	"testing"
	"time"
)

func TestParseEvery(t *testing.T) {
	cases := map[string]string{
		"10m":                       "10m",
		"1h":                        "hourly",
		" HOURLY ":                  "hourly",
		"24h":                       "daily",
		"daily around 07:30":        "daily around 07:30",
		"weekly around Mon 07:00":   "weekly around mon 07:00",
		"weekly around 23:59":       "weekly around 23:59",
		"daily window service":      "daily window service",
		"weekly   window   service": "weekly window service",
		"7d":                        "weekly",
	}
	for in, want := range cases {
		e, err := ParseEvery(in)
		if err != nil {
			t.Fatalf("%q: %v", in, err)
		}
		if e.String() != want {
			t.Fatalf("%q: %q, want %q", in, e.String(), want)
		}
		if again, err := ParseEvery(e.String()); err != nil || again != e {
			t.Fatalf("%q does not read back: %v", e.String(), err)
		}
	}
}

func TestParseEveryRejects(t *testing.T) {
	for _, in := range []string{
		"", "5m", "3h", "monthly", "hourly around 07:00", "30m window service", "daily around", "daily around 7:00",
		"daily around 24:00", "daily around 07:60", "daily around mon 07:00", "weekly around xyz 07:00", "daily window",
		"daily window upkeep", "daily around 07:00 extra", "daily soon", "daily around 07:00 window service",
		"weekly around mon tue 07:00", "daily around 0700",
	} {
		if _, err := ParseEvery(in); !errors.Is(err, ErrEvery) {
			t.Errorf("%q accepted", in)
		}
	}
}

func mustEvery(t *testing.T, s string) Every {
	t.Helper()
	e, err := ParseEvery(s)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestHourlySpreadsOut(t *testing.T) {
	e := mustEvery(t, "hourly")
	base := time.Date(2026, 12, 20, 12, 59, 59, 0, time.UTC)
	for seed := range 20 {
		var buckets [60]int
		for i := range 100 {
			next := e.Next(base, fmt.Sprintf("seed-%d", seed), fmt.Sprintf("task_%04d", i), nil)
			if next.Hour() != 13 || next.Minute() >= 10 {
				t.Fatalf("seed %d job %d at %v, outside the first 10 minutes", seed, i, next)
			}
			buckets[next.Minute()]++
		}
		mean := 100.0 / 10
		for m, n := range buckets {
			if float64(n) > 2*mean {
				t.Fatalf("seed %d: minute %d holds %d jobs, mean %.0f", seed, m, n, mean)
			}
		}
	}
}

func TestNextIsDeterministicAndPeriodic(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Skip("no tzdata")
	}
	r := rand.New(rand.NewPCG(1, 2))
	for _, spec := range []string{"10m", "15m", "30m", "hourly", "2h", "6h", "daily", "weekly", "daily around 07:00", "weekly around fri 18:30"} {
		e := mustEvery(t, spec)
		for i := range 200 {
			after := time.Unix(1_790_000_000+r.Int64N(400*86400), 0).In(loc)
			ref := fmt.Sprint("ref-", i)
			a := e.Next(after, "s", ref, nil)
			if b := e.Next(after, "s", ref, nil); !a.Equal(b) {
				t.Fatalf("%s: %v then %v", spec, a, b)
			}
			if !a.After(after) {
				t.Fatalf("%s: %v not after %v", spec, a, after)
			}
			if a.Sub(after) > e.Period()+2*time.Hour {
				t.Fatalf("%s: %v is more than a period after %v", spec, a, after)
			}
			b := e.Next(a, "s", ref, nil)
			if d := b.Sub(a); d < e.Period()-time.Hour || d > e.Period()+time.Hour {
				t.Fatalf("%s: runs %v apart", spec, d)
			}
			if c := e.Next(a.Add(-time.Second), "s", ref, nil); !c.Equal(a) {
				t.Fatalf("%s: a second before %v answers %v", spec, a, c)
			}
		}
	}
}

func TestMissedRunsCollapse(t *testing.T) {
	e := mustEvery(t, "30m")
	start := time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC)
	first := e.Next(start, "s", "job", nil)
	back := first.Add(5*time.Hour + 7*time.Minute)
	next := e.Next(back, "s", "job", nil)
	if !next.After(back) || next.Sub(back) > 30*time.Minute {
		t.Fatalf("after five hours down the next run is %v, from %v", next, back)
	}
	if next.Sub(first)%(30*time.Minute) != 0 {
		t.Fatalf("the phase moved: %v then %v", first, next)
	}
}

func TestAround(t *testing.T) {
	e := mustEvery(t, "daily around 07:00")
	after := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	for i := range 300 {
		n := e.Next(after, "s", strconv.Itoa(i), nil)
		at := time.Date(2026, 12, 21, 7, 0, 0, 0, time.UTC)
		if d := n.Sub(at); d < -30*time.Minute || d >= 30*time.Minute {
			t.Fatalf("job %d at %v", i, n)
		}
	}
	w := mustEvery(t, "weekly around sat 10:00")
	if n := w.Next(after, "s", "x", nil); n.Weekday() != time.Saturday && n.Weekday() != time.Friday {
		t.Fatalf("weekly on %v", n.Weekday())
	}
}

func TestServiceWindow(t *testing.T) {
	window := func(t time.Time) (time.Time, time.Time) {
		s := time.Date(t.Year(), t.Month(), t.Day(), 3, 0, 0, 0, t.Location())
		if !t.Before(s.Add(2 * time.Hour)) {
			s = s.AddDate(0, 0, 1)
		}
		return s, s.Add(2 * time.Hour)
	}
	e := mustEvery(t, "daily window service")
	after := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	for i := range 100 {
		n := e.Next(after, "s", strconv.Itoa(i), window)
		if n.Day() != 21 || n.Hour() != 3 || n.Minute() >= 30 {
			t.Fatalf("job %d at %v", i, n)
		}
	}
	wk := mustEvery(t, "weekly window service")
	days := map[time.Weekday]int{}
	for i := range 100 {
		n := wk.Next(after, "s", strconv.Itoa(i), window)
		if n.Hour() != 3 || n.Sub(after) > 8*24*time.Hour {
			t.Fatalf("job %d at %v", i, n)
		}
		if again := wk.Next(n, "s", strconv.Itoa(i), window); again.Sub(n) != 7*24*time.Hour {
			t.Fatalf("job %d weekly gap %v", i, again.Sub(n))
		}
		days[n.Weekday()]++
	}
	if len(days) < 5 {
		t.Fatalf("weekly service jobs land on %d weekdays", len(days))
	}
	if n := e.Next(after, "s", "x", nil); n.Day() != 21 || n.Hour() != 0 {
		t.Fatalf("without a window: %v", n)
	}
}

func FuzzParseEvery(f *testing.F) {
	for _, s := range []string{"10m", "daily around 07:00", "weekly around mon 07:00", "daily window service", "x", ""} {
		f.Add(s)
	}
	at := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	f.Fuzz(func(t *testing.T, s string) {
		e, err := ParseEvery(s)
		if err != nil {
			return
		}
		again, err := ParseEvery(e.String())
		if err != nil || again != e {
			t.Fatalf("%q -> %q does not read back", s, e.String())
		}
		if n := e.Next(at, "seed", s, nil); !n.After(at) {
			t.Fatalf("%q: %v", s, n)
		}
	})
}

func TestUnanchoredDailyAndWeeklySpreadOverTheWholePeriod(t *testing.T) {
	after := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	d := mustEvery(t, "daily")
	hours := map[int]int{}
	for i := range 240 {
		n := d.Next(after, "s", strconv.Itoa(i), nil)
		if n.Sub(after) > 24*time.Hour {
			t.Fatalf("job %d at %v", i, n)
		}
		hours[n.Hour()]++
	}
	for h := range 24 {
		if hours[h] == 0 || hours[h] > 20 {
			t.Fatalf("daily jobs by hour: %v", hours)
		}
	}
	w := mustEvery(t, "weekly")
	days := map[time.Weekday]int{}
	for i := range 140 {
		n := w.Next(after, "s", strconv.Itoa(i), nil)
		if again := w.Next(n, "s", strconv.Itoa(i), nil); again.Sub(n) != 7*24*time.Hour {
			t.Fatalf("job %d weekly gap %v", i, again.Sub(n))
		}
		days[n.Weekday()]++
	}
	if len(days) != 7 {
		t.Fatalf("weekly jobs by day: %v", days)
	}
}

func TestDailyServiceTimeAmongWeeklyWindows(t *testing.T) {
	window := func(t time.Time) (time.Time, time.Time) {
		s := time.Date(t.Year(), t.Month(), t.Day(), 3, 0, 0, 0, t.Location())
		for s.Weekday() != time.Sunday || !t.Before(s.Add(2*time.Hour)) {
			s = s.AddDate(0, 0, 1)
		}
		return s, s.Add(2 * time.Hour)
	}
	e := mustEvery(t, "daily window service")
	for i := range 50 {
		ref := strconv.Itoa(i)
		at := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
		for range 10 {
			n := e.Next(at, "s", ref, window)
			if gap := n.Sub(at); gap > 24*time.Hour {
				t.Fatalf("job %d: %v then %v", i, at, n)
			}
			if n.Hour() != 3 || n.Minute() >= 30 {
				t.Fatalf("job %d at %v, away from the window's time", i, n)
			}
			at = n
		}
	}
}
