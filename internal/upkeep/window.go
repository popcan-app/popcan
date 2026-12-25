package upkeep

import (
	"errors"
	"strconv"
	"strings"
	"time"
)

var ErrWindow = errors.New("upkeep: invalid service window")

const (
	Daily  = "daily"
	Weekly = "weekly"

	MaxLength = 6 * time.Hour
)

var Days = []string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}

// Window is a span of time that repeats every day or every week, in the zone of the time it is asked about.
type Window struct {
	Every  string
	Day    time.Weekday
	Start  int
	Length time.Duration
}

func Default() Window { return Window{Every: Daily, Start: 3 * 60, Length: 2 * time.Hour} }

// CheckStart accepts a time of day as HH:MM.
func CheckStart(v string) error {
	_, err := parseStart(v)
	return err
}

func parseStart(v string) (int, error) {
	h, m, ok := strings.Cut(v, ":")
	if !ok || len(h) != 2 || len(m) != 2 {
		return 0, ErrWindow
	}
	hh, err1 := strconv.Atoi(h)
	mm, err2 := strconv.Atoi(m)
	if err1 != nil || err2 != nil || hh < 0 || hh > 23 || mm < 0 || mm > 59 {
		return 0, ErrWindow
	}
	return hh*60 + mm, nil
}

// Parse reads a window from the values of its settings.
func Parse(every, day, start, hours string) (Window, error) {
	w := Window{Every: every}
	if every != Daily && every != Weekly {
		return Window{}, ErrWindow
	}
	d := -1
	for i, n := range Days {
		if n == day {
			d = i
		}
	}
	if d < 0 {
		return Window{}, ErrWindow
	}
	w.Day = time.Weekday(d)
	s, err := parseStart(start)
	if err != nil {
		return Window{}, err
	}
	w.Start = s
	h, err := strconv.Atoi(hours)
	if err != nil || h < 1 || time.Duration(h)*time.Hour > MaxLength {
		return Window{}, ErrWindow
	}
	w.Length = time.Duration(h) * time.Hour
	return w, nil
}

// Next is the window that holds now, or else the first one after it.
func (w Window) Next(now time.Time) (start, end time.Time) {
	y, m, d := now.Date()
	for i := -8; i <= 8; i++ {
		s := time.Date(y, m, d+i, w.Start/60, w.Start%60, 0, 0, now.Location())
		if w.Every == Weekly && s.Weekday() != w.Day {
			continue
		}
		if e := s.Add(w.Length); e.After(now) {
			return s, e
		}
	}
	return time.Time{}, time.Time{}
}

// Last is the newest window that is over by now.
func (w Window) Last(now time.Time) (start, end time.Time) {
	next, _ := w.Next(now)
	y, m, d := next.Date()
	if w.Every == Weekly {
		d -= 7
	} else {
		d--
	}
	start = time.Date(y, m, d, w.Start/60, w.Start%60, 0, 0, now.Location())
	return start, start.Add(w.Length)
}

func (w Window) Holds(now time.Time) bool {
	s, _ := w.Next(now)
	return !s.IsZero() && !s.After(now)
}
