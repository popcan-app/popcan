package schedule

import (
	"errors"
	"hash/fnv"
	"strings"
	"time"
)

var ErrEvery = errors.New("schedule: invalid every")

const (
	MaxEveryLen = 40
	// MinSourceGap is how often a widget source may run at most.
	MinSourceGap = 10 * time.Minute
	maxSpread    = 30 * time.Minute
	day          = 24 * time.Hour
	week         = 7 * day
)

// Periods are the written periods of Every, shortest first.
var Periods = []string{"10m", "15m", "30m", "hourly", "2h", "6h", "daily", "weekly"}

var periods = map[string]time.Duration{
	"10m": 10 * time.Minute, "15m": 15 * time.Minute, "30m": 30 * time.Minute, "hourly": time.Hour,
	"2h": 2 * time.Hour, "6h": 6 * time.Hour, "daily": day, "weekly": week,
}

var aliases = map[string]string{"1h": "hourly", "60m": "hourly", "24h": "daily", "1d": "daily", "7d": "weekly"}

// Every is a period with a phase of its own: "30m", "daily around 07:00", "weekly around mon 07:00", "daily window service".
type Every struct {
	name   string
	period time.Duration
	around int
	day    time.Weekday
	hasDay bool
	window bool
}

// Window answers the service window that holds t, or else the first one after it.
type Window func(t time.Time) (start, end time.Time)

func ParseEvery(spec string) (Every, error) {
	if len(spec) > MaxEveryLen {
		return Every{}, ErrEvery
	}
	f := strings.Fields(strings.ToLower(spec))
	if len(f) == 0 {
		return Every{}, ErrEvery
	}
	name := f[0]
	if a, ok := aliases[name]; ok {
		name = a
	}
	p, ok := periods[name]
	if !ok {
		return Every{}, ErrEvery
	}
	e := Every{name: name, period: p, around: -1}
	rest := f[1:]
	if len(rest) == 0 {
		return e, nil
	}
	if p < day {
		return Every{}, ErrEvery
	}
	switch rest[0] {
	case "window":
		if len(rest) != 2 || rest[1] != "service" {
			return Every{}, ErrEvery
		}
		e.window = true
	case "around":
		at := rest[1:]
		if p == week && len(at) == 2 {
			d := dayIndex(at[0])
			if d < 0 {
				return Every{}, ErrEvery
			}
			e.day, e.hasDay, at = time.Weekday(d), true, at[1:]
		}
		if len(at) != 1 {
			return Every{}, ErrEvery
		}
		m, ok := clock(at[0])
		if !ok {
			return Every{}, ErrEvery
		}
		e.around = m
	default:
		return Every{}, ErrEvery
	}
	return e, nil
}

func dayIndex(s string) int {
	for i, n := range fields[4].names {
		if n == s {
			return i
		}
	}
	return -1
}

func clock(s string) (int, bool) {
	h, m, ok := strings.Cut(s, ":")
	if !ok || len(h) != 2 || len(m) != 2 {
		return 0, false
	}
	hh, err1 := value(h, fields[1])
	mm, err2 := value(m, fields[0])
	if err1 != nil || err2 != nil {
		return 0, false
	}
	return hh*60 + mm, true
}

func (e Every) String() string {
	switch {
	case e.window:
		return e.name + " window service"
	case e.around >= 0:
		at := ""
		if e.hasDay {
			at = fields[4].names[e.day] + " "
		}
		return e.name + " around " + at + pad(e.around/60) + ":" + pad(e.around%60)
	}
	return e.name
}

func pad(n int) string { return string([]byte{byte('0' + n/10), byte('0' + n%10)}) }

func (e Every) Period() time.Duration { return e.period }

// Gap is the shortest time between two runs.
func (e Every) Gap() time.Duration { return e.period }

// Spread is how far the phase of a job may move it from the start of its period.
func Spread(period time.Duration) time.Duration { return min(period/6, maxSpread) }

// Hash is the deterministic hash of a job: the server's seed and the job's ref.
func Hash(seed, ref string) uint64 {
	h := fnv.New64a()
	h.Write([]byte(seed))
	h.Write([]byte{0})
	h.Write([]byte(ref))
	return h.Sum64()
}

func (e Every) offset(h uint64, spread time.Duration) time.Duration {
	if spread <= 0 {
		return 0
	}
	if e.around >= 0 {
		return time.Duration(h%uint64(2*spread/time.Second))*time.Second - spread
	}
	return time.Duration(h%uint64(spread/time.Second)) * time.Second
}

func (e Every) weekday(h uint64) time.Weekday {
	if e.hasDay {
		return e.day
	}
	if e.window || e.around < 0 {
		return time.Weekday((h >> 32) % 7)
	}
	return time.Monday
}

// Next is the first time after after, in its zone. Runs missed before after collapse into this one.
func (e Every) Next(after time.Time, seed, ref string, w Window) time.Time {
	h := Hash(seed, ref)
	loc := after.Location()
	spread := Spread(e.period)
	if e.period < day {
		_, off := after.Zone()
		p, ph := int64(e.period/time.Second), int64(e.offset(h, spread)/time.Second)
		u := after.Unix() + int64(off)
		n := floorDiv(u-ph, p)*p + p + ph
		return time.Unix(n-int64(off), 0).In(loc)
	}
	anchor := max(e.around, 0)
	off := e.offset(h, spread)
	switch {
	case e.window && w != nil:
		if t, start, ok := e.inWindow(after, h, w); ok {
			if e.period == week || t.Sub(after) <= e.period+e.period/2 {
				return t
			}
			s := start.In(loc)
			anchor = s.Hour()*60 + s.Minute()
		}
	case !e.window && e.around < 0:
		off = time.Duration(h%uint64(day/time.Second)) * time.Second
	}
	target := e.weekday(h)
	local := after.In(loc)
	for d := -1; d <= 8; d++ {
		if e.period == week && time.Date(local.Year(), local.Month(), local.Day()+d, 0, 0, 0, 0, loc).Weekday() != target {
			continue
		}
		t := time.Date(local.Year(), local.Month(), local.Day()+d, anchor/60, anchor%60, int(off/time.Second), 0, loc)
		if t.After(after) {
			return t
		}
	}
	return after.Add(e.period)
}

func (e Every) inWindow(after time.Time, h uint64, w Window) (time.Time, time.Time, bool) {
	target := e.weekday(h)
	var first, firstStart time.Time
	cur := after
	for range 16 {
		start, end := w(cur)
		if !end.After(start) || !end.After(cur) {
			break
		}
		t := start
		if s := min(Spread(e.period), end.Sub(start)/2); s >= time.Second {
			t = start.Add(time.Duration(h%uint64(s/time.Second)) * time.Second)
		}
		if t.After(after) {
			if e.period != week || start.In(after.Location()).Weekday() == target {
				return t, start, true
			}
			if first.IsZero() {
				first, firstStart = t, start
			}
		}
		cur = end.Add(time.Second)
	}
	return first, firstStart, !first.IsZero()
}

func floorDiv(a, b int64) int64 {
	q := a / b
	if a%b != 0 && (a < 0) != (b < 0) {
		q--
	}
	return q
}
