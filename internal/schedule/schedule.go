package schedule

import (
	"errors"
	"strconv"
	"strings"
	"time"
)

var ErrCron = errors.New("schedule: invalid cron expression")

const (
	MaxCronLen = 120
	// MinAgentGap is how often what an agent scheduled may run at most.
	MinAgentGap = 15 * time.Minute
)

type Cron struct {
	minute, hour, dom, month, dow uint64
	domAny, dowAny                bool
	expr                          string
}

type field struct {
	min, max int
	names    []string
}

var fields = [5]field{
	{0, 59, nil},
	{0, 23, nil},
	{1, 31, nil},
	{1, 12, []string{"jan", "feb", "mar", "apr", "may", "jun", "jul", "aug", "sep", "oct", "nov", "dec"}},
	{0, 7, []string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}},
}

var macros = map[string]string{
	"@hourly":  "0 * * * *",
	"@daily":   "0 0 * * *",
	"@weekly":  "0 0 * * 0",
	"@monthly": "0 0 1 * *",
	"@yearly":  "0 0 1 1 *",
}

func ParseCron(expr string) (Cron, error) {
	if len(expr) > MaxCronLen {
		return Cron{}, ErrCron
	}
	norm := strings.ToLower(strings.Join(strings.Fields(expr), " "))
	if m, ok := macros[norm]; ok {
		norm = m
	}
	parts := strings.Split(norm, " ")
	if len(parts) != 5 {
		return Cron{}, ErrCron
	}
	var sets [5]uint64
	for i, p := range parts {
		set, err := parseField(p, fields[i])
		if err != nil {
			return Cron{}, err
		}
		sets[i] = set
	}
	if sets[4]&(1<<7) != 0 {
		sets[4] = sets[4]&^(1<<7) | 1
	}
	c := Cron{minute: sets[0], hour: sets[1], dom: sets[2], month: sets[3], dow: sets[4], domAny: parts[2] == "*", dowAny: parts[4] == "*", expr: norm}
	if !c.possible() {
		return Cron{}, ErrCron
	}
	return c, nil
}

func (c Cron) String() string { return c.expr }

func (c Cron) possible() bool {
	if !c.domAny && c.dowAny {
		days := [13]int{0, 31, 29, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31}
		for m := 1; m <= 12; m++ {
			if c.month&(1<<m) == 0 {
				continue
			}
			for d := 1; d <= days[m]; d++ {
				if c.dom&(1<<d) != 0 {
					return true
				}
			}
		}
		return false
	}
	return true
}

func parseField(s string, f field) (uint64, error) {
	if s == "" || len(s) > 60 {
		return 0, ErrCron
	}
	var set uint64
	for item := range strings.SplitSeq(s, ",") {
		lo, hi, step := f.min, f.max, 1
		rng := item
		if before, after, ok := strings.Cut(item, "/"); ok {
			n, err := strconv.Atoi(after)
			if err != nil || n < 1 || n > f.max-f.min+1 {
				return 0, ErrCron
			}
			step, rng = n, before
		}
		switch {
		case rng == "*":
		case strings.Contains(rng, "-"):
			a, b, _ := strings.Cut(rng, "-")
			var err error
			if lo, err = value(a, f); err != nil {
				return 0, err
			}
			if hi, err = value(b, f); err != nil {
				return 0, err
			}
			if lo > hi {
				return 0, ErrCron
			}
		default:
			v, err := value(rng, f)
			if err != nil {
				return 0, err
			}
			lo = v
			if step == 1 {
				hi = v
			}
		}
		for v := lo; v <= hi; v += step {
			set |= 1 << v
		}
	}
	return set, nil
}

func value(s string, f field) (int, error) {
	for i, n := range f.names {
		if s == n {
			return f.min + i, nil
		}
	}
	if s == "" || len(s) > 2 {
		return 0, ErrCron
	}
	v, err := strconv.Atoi(s)
	if err != nil || v < f.min || v > f.max {
		return 0, ErrCron
	}
	return v, nil
}

func (c Cron) dayMatches(t time.Time) bool {
	dom := c.dom&(1<<t.Day()) != 0
	dow := c.dow&(1<<int(t.Weekday())) != 0
	switch {
	case c.domAny && c.dowAny:
		return true
	case c.domAny:
		return dow
	case c.dowAny:
		return dom
	}
	return dom || dow
}

func (c Cron) Next(after time.Time) (time.Time, bool) {
	t := after.Truncate(time.Minute).Add(time.Minute)
	limit := after.AddDate(5, 0, 0)
	for range 200000 {
		if t.After(limit) {
			break
		}
		loc := t.Location()
		if c.month&(1<<int(t.Month())) == 0 {
			t = time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, loc)
			continue
		}
		if !c.dayMatches(t) {
			t = time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, loc)
			continue
		}
		if c.hour&(1<<t.Hour()) == 0 {
			next := time.Date(t.Year(), t.Month(), t.Day(), t.Hour()+1, 0, 0, 0, loc)
			if !next.After(t) {
				next = t.Add(time.Hour).Truncate(time.Hour)
			}
			t = next
			continue
		}
		if c.minute&(1<<t.Minute()) == 0 {
			t = t.Add(time.Minute)
			continue
		}
		return t, true
	}
	return time.Time{}, false
}

func (c Cron) NextN(after time.Time, n int) []time.Time {
	out := make([]time.Time, 0, n)
	for range n {
		t, ok := c.Next(after)
		if !ok {
			break
		}
		out = append(out, t)
		after = t
	}
	return out
}

// Gap is the shortest time between two runs; an hour stands for any schedule that runs at most once an hour.
func (c Cron) Gap() time.Duration {
	var mins []int
	for m := range 60 {
		if c.minute&(1<<m) != 0 {
			mins = append(mins, m)
		}
	}
	if len(mins) < 2 {
		return time.Hour
	}
	gap := 60
	for i := 1; i < len(mins); i++ {
		gap = min(gap, mins[i]-mins[i-1])
	}
	for h := range 24 {
		if c.hour&(1<<h) != 0 && c.hour&(1<<((h+1)%24)) != 0 {
			gap = min(gap, 60-mins[len(mins)-1]+mins[0])
			break
		}
	}
	return time.Duration(gap) * time.Minute
}
