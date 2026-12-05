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
	ByDay    []time.Weekday
}

var weekdays = map[string]time.Weekday{"SU": time.Sunday, "MO": time.Monday, "TU": time.Tuesday, "WE": time.Wednesday, "TH": time.Thursday, "FR": time.Friday, "SA": time.Saturday}

func ParseRule(s string) (Rule, error) {
	if len(s) > 300 {
		return Rule{}, ErrRule
	}
	r := Rule{Interval: 1}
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
			}
			if err != nil {
				return Rule{}, ErrRule
			}
			r.Until = t
		case "BYDAY":
			for d := range strings.SplitSeq(v, ",") {
				wd, ok := weekdays[d]
				if !ok {
					return Rule{}, ErrRule
				}
				if !slices.Contains(r.ByDay, wd) {
					r.ByDay = append(r.ByDay, wd)
				}
			}
			slices.Sort(r.ByDay)
		case "WKST":
		default:
			return Rule{}, ErrRule
		}
	}
	if r.Freq == 0 || (len(r.ByDay) > 0 && r.Freq != Weekly) {
		return Rule{}, ErrRule
	}
	return r, nil
}

func (r Rule) step(t time.Time, n int) time.Time {
	switch r.Freq {
	case Daily:
		return t.AddDate(0, 0, n*r.Interval)
	case Weekly:
		return t.AddDate(0, 0, 7*n*r.Interval)
	case Monthly:
		return t.AddDate(0, n*r.Interval, 0)
	}
	return t.AddDate(n*r.Interval, 0, 0)
}

func (r Rule) Occurrences(start time.Time, from, to time.Time, dur time.Duration, limit int) []time.Time {
	var out []time.Time
	emitted := 0
	const maxSteps = 200000
	for i := range maxSteps {
		base := r.step(start, i)
		if r.Freq == Monthly && base.Day() != start.Day() {
			continue
		}
		cands := []time.Time{base}
		if len(r.ByDay) > 0 {
			cands = cands[:0]
			weekStart := base.AddDate(0, 0, -int(base.Weekday()))
			for _, wd := range r.ByDay {
				cands = append(cands, weekStart.AddDate(0, 0, int(wd)))
			}
		}
		for _, c := range cands {
			if c.Before(start) {
				continue
			}
			if !r.Until.IsZero() && c.After(r.Until) {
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
		if !base.Before(to) {
			return out
		}
	}
	return out
}
