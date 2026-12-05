package cron

import (
	"errors"
	"strconv"
	"strings"
	"time"
)

var ErrInvalid = errors.New("cron: invalid schedule")

type Schedule struct {
	minute, hour, dom, month, dow uint64
	domAny, dowAny                bool
}

type field struct{ min, max int }

var fields = [5]field{{0, 59}, {0, 23}, {1, 31}, {1, 12}, {0, 7}}

func Parse(spec string) (Schedule, error) {
	if len(spec) > 200 {
		return Schedule{}, ErrInvalid
	}
	parts := strings.Fields(spec)
	if len(parts) != 5 {
		return Schedule{}, ErrInvalid
	}
	var bits [5]uint64
	for i, p := range parts {
		b, err := parseField(p, fields[i])
		if err != nil {
			return Schedule{}, err
		}
		bits[i] = b
	}
	if bits[4]&(1<<7) != 0 {
		bits[4] |= 1
	}
	return Schedule{
		minute: bits[0], hour: bits[1], dom: bits[2], month: bits[3], dow: bits[4] &^ (1 << 7),
		domAny: parts[2] == "*", dowAny: parts[4] == "*",
	}, nil
}

func parseField(s string, f field) (uint64, error) {
	var out uint64
	items := strings.Split(s, ",")
	if len(items) > 60 {
		return 0, ErrInvalid
	}
	for _, item := range items {
		step := 1
		if base, st, ok := strings.Cut(item, "/"); ok {
			n, err := strconv.Atoi(st)
			if err != nil || n < 1 || n > f.max+1 {
				return 0, ErrInvalid
			}
			step, item = n, base
		}
		lo, hi := f.min, f.max
		switch {
		case item == "*":
		case strings.Contains(item, "-"):
			a, b, _ := strings.Cut(item, "-")
			x, err1 := strconv.Atoi(a)
			y, err2 := strconv.Atoi(b)
			if err1 != nil || err2 != nil || x > y {
				return 0, ErrInvalid
			}
			lo, hi = x, y
		default:
			n, err := strconv.Atoi(item)
			if err != nil {
				return 0, ErrInvalid
			}
			lo, hi = n, n
			if step > 1 {
				hi = f.max
			}
		}
		if lo < f.min || hi > f.max {
			return 0, ErrInvalid
		}
		for v := lo; v <= hi; v += step {
			out |= 1 << v
		}
	}
	return out, nil
}

func (s Schedule) dayMatches(t time.Time) bool {
	d := s.dom&(1<<t.Day()) != 0
	w := s.dow&(1<<int(t.Weekday())) != 0
	switch {
	case s.domAny && s.dowAny:
		return true
	case s.domAny:
		return w
	case s.dowAny:
		return d
	}
	return d || w
}

func (s Schedule) Next(after time.Time) time.Time {
	t := after.Truncate(time.Minute).Add(time.Minute)
	limit := t.AddDate(5, 0, 0)
	for t.Before(limit) {
		switch {
		case s.month&(1<<int(t.Month())) == 0:
			t = time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, t.Location())
		case !s.dayMatches(t):
			t = time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, t.Location())
		case s.hour&(1<<t.Hour()) == 0:
			t = time.Date(t.Year(), t.Month(), t.Day(), t.Hour()+1, 0, 0, 0, t.Location())
		case s.minute&(1<<t.Minute()) == 0:
			t = t.Add(time.Minute)
		default:
			return t
		}
	}
	return time.Time{}
}
