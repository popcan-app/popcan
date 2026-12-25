package ical

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
)

var ErrRule = errors.New("ical: unsupported recurrence rule")

type Freq int

const (
	Daily Freq = iota + 1
	Weekly
	Monthly
	Yearly
)

type Rule struct {
	Freq     Freq
	Interval int
	Count    int
	Until    time.Time
	// WholeDay says that Until names a day, which still counts whatever the hour.
	WholeDay   bool
	ByDay      []Day
	ByMonthDay int
	ByMonth    time.Month
	WeekStart  time.Weekday
}

// Day is a weekday; with N it is the Nth of its month, counted from the end when negative.
type Day struct {
	N  int
	On time.Weekday
}

var weekdays = map[string]time.Weekday{"SU": time.Sunday, "MO": time.Monday, "TU": time.Tuesday, "WE": time.Wednesday, "TH": time.Thursday, "FR": time.Friday, "SA": time.Saturday}

func ParseRule(s string) (Rule, error) {
	if len(s) > 300 {
		return Rule{}, ErrRule
	}
	r := Rule{Interval: 1, WeekStart: time.Monday}
	pos := 0
	for part := range strings.SplitSeq(strings.ToUpper(strings.TrimSpace(s)), ";") {
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			return Rule{}, ErrRule
		}
		switch k {
		case "FREQ":
			r.Freq = map[string]Freq{"DAILY": Daily, "WEEKLY": Weekly, "MONTHLY": Monthly, "YEARLY": Yearly}[v]
		case "INTERVAL":
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > 1000 {
				return Rule{}, ErrRule
			}
			r.Interval = n
		case "COUNT":
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > 100000 {
				return Rule{}, ErrRule
			}
			r.Count = n
		case "UNTIL":
			t, err := time.Parse("20060102T150405Z", v)
			if err != nil {
				t, err = time.Parse("20060102", v)
				r.WholeDay = true
			}
			if err != nil {
				return Rule{}, ErrRule
			}
			r.Until = t
		case "BYDAY":
			for d := range strings.SplitSeq(v, ",") {
				day, ok := parseDay(d)
				if !ok {
					return Rule{}, ErrRule
				}
				if !slices.Contains(r.ByDay, day) {
					r.ByDay = append(r.ByDay, day)
				}
			}
		case "BYMONTHDAY":
			n, err := strconv.Atoi(v)
			if err != nil || n == 0 || n < -31 || n > 31 {
				return Rule{}, ErrRule
			}
			r.ByMonthDay = n
		case "BYMONTH":
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > 12 {
				return Rule{}, ErrRule
			}
			r.ByMonth = time.Month(n)
		case "BYSETPOS":
			n, err := strconv.Atoi(v)
			if err != nil || n == 0 || n < -5 || n > 5 {
				return Rule{}, ErrRule
			}
			pos = n
		case "WKST":
			wd, ok := weekdays[v]
			if !ok {
				return Rule{}, ErrRule
			}
			r.WeekStart = wd
		default:
			return Rule{}, ErrRule
		}
	}
	return r.settle(pos)
}

func parseDay(s string) (Day, bool) {
	if len(s) < 2 {
		return Day{}, false
	}
	wd, ok := weekdays[s[len(s)-2:]]
	n := 0
	if num := s[:len(s)-2]; ok && num != "" {
		var err error
		n, err = strconv.Atoi(num)
		ok = err == nil && n != 0 && n >= -5 && n <= 5
	}
	return Day{N: n, On: wd}, ok
}

// settle refuses combinations that would repeat on other days than the rule says.
func (r Rule) settle(pos int) (Rule, error) {
	if pos != 0 {
		if len(r.ByDay) != 1 || r.ByDay[0].N != 0 {
			return Rule{}, ErrRule
		}
		r.ByDay[0].N = pos
	}
	numbered := slices.ContainsFunc(r.ByDay, func(d Day) bool { return d.N != 0 })
	plain := slices.ContainsFunc(r.ByDay, func(d Day) bool { return d.N == 0 })
	ok := r.Freq != 0
	switch r.Freq {
	case Daily:
		ok = len(r.ByDay) == 0 && r.ByMonthDay == 0 && r.ByMonth == 0
	case Weekly:
		ok = !numbered && r.ByMonthDay == 0 && r.ByMonth == 0
	case Monthly:
		ok = !plain && r.ByMonth == 0 && (len(r.ByDay) == 0 || r.ByMonthDay == 0)
	case Yearly:
		ok = !plain && (len(r.ByDay) == 0 && r.ByMonthDay == 0 || r.ByMonth != 0) && (len(r.ByDay) == 0 || r.ByMonthDay == 0)
	}
	if !ok {
		return Rule{}, ErrRule
	}
	if r.Freq == Weekly {
		slices.SortFunc(r.ByDay, func(a, b Day) int { return r.offset(a.On) - r.offset(b.On) })
	}
	return r, nil
}

func (r Rule) offset(d time.Weekday) int { return (int(d) - int(r.WeekStart) + 7) % 7 }

// period is the date the nth period of the rule begins at: a day, or the first day of a week, month or year.
func (r Rule) period(start time.Time, n int) time.Time {
	y, m, d := start.Date()
	at := func(y int, m time.Month, d int) time.Time {
		return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	}
	switch r.Freq {
	case Daily:
		return at(y, m, d+n*r.Interval)
	case Weekly:
		return at(y, m, d-r.offset(start.Weekday())+7*n*r.Interval)
	case Monthly:
		return at(y, m+time.Month(n*r.Interval), 1)
	}
	if r.ByMonth != 0 {
		m = r.ByMonth
	}
	return at(y+n*r.Interval, m, 1)
}

// days are the days of a period the rule falls on, as days after its first.
func (r Rule) days(start, first time.Time) []int {
	if r.Freq == Daily {
		return []int{0}
	}
	if r.Freq == Weekly {
		if len(r.ByDay) == 0 {
			return []int{r.offset(start.Weekday())}
		}
		out := make([]int, 0, len(r.ByDay))
		for _, d := range r.ByDay {
			out = append(out, r.offset(d.On))
		}
		return out
	}
	last := time.Date(first.Year(), first.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
	var out []int
	for _, d := range r.ByDay {
		n := (int(d.On)-int(first.Weekday())+7)%7 + 7*(d.N-1)
		if d.N < 0 {
			end := (int(first.Weekday()) + last - 1) % 7
			n = last - 1 - (end-int(d.On)+7)%7 + 7*(d.N+1)
		}
		if n >= 0 && n < last {
			out = append(out, n)
		}
	}
	if len(r.ByDay) > 0 {
		slices.Sort(out)
		return slices.Compact(out)
	}
	day := r.ByMonthDay
	if day == 0 {
		day = start.Day()
	}
	if day < 0 {
		day += last + 1
	}
	if day < 1 || day > last {
		return nil
	}
	return []int{day - 1}
}

func (r Rule) over(t time.Time) bool {
	if r.Until.IsZero() {
		return false
	}
	if r.WholeDay {
		return t.Format("20060102") > r.Until.Format("20060102")
	}
	return t.After(r.Until)
}

// Occurrences repeat at the same time of day in the location of start, across changes of its clocks.
func (r Rule) Occurrences(start time.Time, from, to time.Time, dur time.Duration, limit int) []time.Time {
	var out []time.Time
	emitted := 0
	const (
		maxSteps   = 200000
		zonesAhead = 14 * time.Hour
	)
	for i := range maxSteps {
		first := r.period(start, i)
		if !first.Add(-zonesAhead).Before(to) {
			return out
		}
		for _, n := range r.days(start, first) {
			c := time.Date(first.Year(), first.Month(), first.Day()+n, start.Hour(), start.Minute(), start.Second(), 0, start.Location())
			if c.Before(start) {
				continue
			}
			if r.over(c) {
				return out
			}
			emitted++
			if r.Count > 0 && emitted > r.Count {
				return out
			}
			if c.Add(dur).After(from) && c.Before(to) {
				out = append(out, c)
				if len(out) >= limit {
					return out
				}
			}
		}
	}
	return out
}

// Ends says by when a series is over, without counting it: every period holds at least as many occurrences as the rule is sure of. ok is
// false for a rule that goes on, and for one that skips months or years without its day.
func (r Rule) Ends(start time.Time, dur time.Duration) (end time.Time, ok bool) {
	if !r.Until.IsZero() {
		return r.Until.Add(48*time.Hour + dur), true
	}
	if r.Count == 0 || !r.everyPeriod(start) {
		return time.Time{}, false
	}
	each := 1
	if r.Freq == Weekly {
		each = max(1, len(r.ByDay))
	}
	return r.period(start, (r.Count+each-1)/each+1).Add(24*time.Hour + dur), true
}

func (r Rule) everyPeriod(start time.Time) bool {
	if r.Freq == Daily || r.Freq == Weekly {
		return true
	}
	if len(r.ByDay) > 0 {
		return slices.ContainsFunc(r.ByDay, func(d Day) bool { return d.N >= -4 && d.N <= 4 })
	}
	day := r.ByMonthDay
	if day == 0 {
		day = start.Day()
	}
	return day >= -28 && day <= 28
}
