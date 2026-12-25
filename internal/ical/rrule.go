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

// all goes through the occurrences in order, as they come in the periods that begin before until, the first of which are at most steps.
// complete says that the rule itself ended.
func (r Rule) all(start, until time.Time, steps int, yield func(time.Time) bool) (complete bool) {
	const zonesAhead = 14 * time.Hour
	emitted := 0
	for i := range steps {
		first := r.period(start, i)
		if !until.IsZero() && !first.Add(-zonesAhead).Before(until) {
			return false
		}
		for _, n := range r.days(start, first) {
			c := time.Date(first.Year(), first.Month(), first.Day()+n, start.Hour(), start.Minute(), start.Second(), 0, start.Location())
			if c.Before(start) {
				continue
			}
			if r.over(c) || r.Count > 0 && emitted == r.Count {
				return true
			}
			emitted++
			if !yield(c) {
				return false
			}
		}
	}
	return false
}

// Occurrences repeat at the same time of day in the location of start, across changes of its clocks.
func (r Rule) Occurrences(start time.Time, from, to time.Time, dur time.Duration, limit int) []time.Time {
	const maxSteps = 200000
	var out []time.Time
	r.all(start, to, maxSteps, func(c time.Time) bool {
		if c.Add(dur).After(from) && c.Before(to) {
			out = append(out, c)
		}
		return len(out) < limit
	})
	return out
}

// Ends says when the last occurrence is over or, of a rule with a last date, a moment soon after. ok is false for a rule that goes on, or
// goes on for longer than it is worth to count.
func (r Rule) Ends(start time.Time, dur time.Duration) (end time.Time, ok bool) {
	const maxSteps = 5000
	if !r.Until.IsZero() {
		return r.Until.Add(48*time.Hour + dur), true
	}
	if r.Count == 0 {
		return time.Time{}, false
	}
	var last time.Time
	ok = r.all(start, time.Time{}, maxSteps, func(c time.Time) bool { last = c; return true })
	return last.Add(dur), ok
}
