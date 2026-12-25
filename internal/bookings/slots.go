package bookings

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/calendar"
)

const (
	MaxAheadDays = 180
	// MaxFree is how many free times one answer names, the nearest first.
	MaxFree = 1000

	defaultAhead = 30
	dayMinutes   = 24 * 60
	maxOptions   = 4 << 10
)

// Options say when bookings are open. They are written out in the page or skill.
type Options struct {
	Zone        string   `json:"zone"`
	Days        []string `json:"days"`
	From        string   `json:"from"`
	To          string   `json:"to"`
	Minutes     int      `json:"minutes"`
	GapMinutes  int      `json:"gapMinutes"`
	NoticeHours int      `json:"noticeHours"`
	AheadDays   int      `json:"aheadDays"`
	PerDay      int      `json:"perDay"`
	Confirm     *bool    `json:"confirm"`
	AllDayFree  bool     `json:"allDayFree"`
}

var weekdays = map[string]time.Weekday{"sun": time.Sunday, "mon": time.Monday, "tue": time.Tuesday, "wed": time.Wednesday, "thu": time.Thursday, "fri": time.Friday, "sat": time.Saturday}

type plan struct {
	Options
	zone       *time.Location
	days       []time.Weekday
	first, end int
	confirm    bool
}

// ParseOptions reads options and says what is wrong with them.
func ParseOptions(raw []byte) (Options, error) {
	var o Options
	if len(raw) > maxOptions {
		return o, invalid("the options are too long")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&o); err != nil {
		return o, invalid("the options must be { zone, days, from, to, minutes, gapMinutes?, noticeHours?, aheadDays?, perDay?, confirm?, allDayFree? }")
	}
	_, err := o.plan(time.LoadLocation)
	return o, err
}

func invalid(text string) error { return fmt.Errorf("%w: %s", ErrInvalid, text) }

func minuteOf(s string) (int, bool) {
	h, m, ok := strings.Cut(s, ":")
	hours, herr := strconv.ParseUint(h, 10, 8)
	minutes, merr := strconv.ParseUint(m, 10, 8)
	at := int(hours)*60 + int(minutes)
	return at, ok && herr == nil && merr == nil && len(h) == 2 && len(m) == 2 && minutes < 60 && at <= dayMinutes
}

func (o Options) plan(zones func(string) (*time.Location, error)) (plan, error) {
	p := plan{Options: o, confirm: o.Confirm == nil || *o.Confirm}
	z, err := zones(o.Zone)
	if err != nil || o.Zone == "" || o.Zone == "Local" {
		return p, invalid("zone is a time zone such as Europe/Berlin")
	}
	p.zone = z
	for _, d := range o.Days {
		wd, ok := weekdays[d]
		if !ok {
			return p, invalid("days are mon, tue, wed, thu, fri, sat and sun")
		}
		p.days = append(p.days, wd)
	}
	if len(p.days) == 0 || len(p.days) > 7 {
		return p, invalid("days names at least one day, each once")
	}
	var fok, tok bool
	p.first, fok = minuteOf(o.From)
	p.end, tok = minuteOf(o.To)
	if !fok || !tok || p.first >= p.end {
		return p, invalid("from and to are times of one day such as 09:00 and 17:30, from before to")
	}
	if p.AheadDays == 0 {
		p.AheadDays = defaultAhead
	}
	switch {
	case o.Minutes < 5 || o.Minutes > p.end-p.first:
		return p, invalid("minutes is at least 5 and fits between from and to")
	case o.GapMinutes < 0 || o.GapMinutes > 240:
		return p, invalid("gapMinutes is 0 to 240")
	case o.NoticeHours < 0 || o.NoticeHours > 24*30:
		return p, invalid("noticeHours is 0 to 720")
	case p.AheadDays < 1 || p.AheadDays > MaxAheadDays:
		return p, invalid(fmt.Sprintf("aheadDays is 1 to %d", MaxAheadDays))
	case o.PerDay < 0 || o.PerDay > 100:
		return p, invalid("perDay is 1 to 100")
	}
	return p, nil
}

// Free lists the starts these options leave open beside what is busy, for a calendar that is not the owner's.
func (o Options) Free(now time.Time, busy []calendar.Busy) ([]int64, error) {
	p, err := o.plan(time.LoadLocation)
	if err != nil {
		return nil, err
	}
	return p.free(now, busy, nil), nil
}

func clock(t time.Time) int { return t.Hour()*60 + t.Minute() }

// at is the first moment of a day at which its clocks show the minute or, when they skip it, a later one.
func at(y int, m time.Month, d, minute int, zone *time.Location) time.Time {
	t := time.Date(y, m, d, 0, minute, 0, 0, zone)
	from, to := t.ZoneBounds()
	date := time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
	if got, on := clock(t), t.Format(time.DateOnly); got != minute || on != date {
		if on > date || on == date && got > minute {
			return from
		}
		return to
	}
	if from.IsZero() {
		return t
	}
	_, before := from.Add(-time.Second).Zone()
	_, now := t.Zone()
	if earlier := t.Add(-time.Duration(before-now) * time.Second); before > now && earlier.Before(from) {
		return earlier
	}
	return t
}

func overlaps(start, end, gap int64, b calendar.Busy) bool {
	return b.Start < end+gap && b.End > start-gap
}

// local turns the days of all-day events into those of the zone, or leaves them out when they keep nobody busy.
func (p plan) local(busy []calendar.Busy) []calendar.Busy {
	out := make([]calendar.Busy, 0, len(busy))
	day := func(unix int64) int64 {
		y, m, d := time.Unix(unix, 0).UTC().Date()
		return at(y, m, d, 0, p.zone).Unix()
	}
	for _, b := range busy {
		if b.AllDay {
			if p.AllDayFree {
				continue
			}
			b.Start, b.End = day(b.Start), day(b.End)
		}
		out = append(out, b)
	}
	return out
}

// span is what of the calendar matters for the plan at a moment.
func (p plan) span(now time.Time) (from, to int64) {
	const edge = 2 * 24 * 3600
	return now.Unix() - edge, now.AddDate(0, 0, p.AheadDays).Unix() + edge
}

// free lists the starts that can be booked, in order. mine are the starts of bookings that already count for a day.
func (p plan) free(now time.Time, busy []calendar.Busy, mine []int64) []int64 {
	out := []int64{}
	busy = p.local(busy)
	count := map[string]int{}
	for _, m := range mine {
		count[time.Unix(m, 0).In(p.zone).Format(time.DateOnly)]++
	}
	earliest := now.Add(time.Duration(p.NoticeHours) * time.Hour)
	length, step := time.Duration(p.Minutes)*time.Minute, time.Duration(p.Minutes+p.GapMinutes)*time.Minute
	y, m, d := now.In(p.zone).Date()
	for i := range p.AheadDays + 1 {
		date := time.Date(y, m, d+i, 0, 0, 0, 0, time.UTC)
		name := date.Format(time.DateOnly)
		if !slices.Contains(p.days, date.Weekday()) || p.PerDay > 0 && count[name] >= p.PerDay {
			continue
		}
		for t := at(date.Year(), date.Month(), date.Day(), p.first, p.zone); t.Format(time.DateOnly) == name; t = t.Add(step) {
			stop := t.Add(length)
			till := clock(stop)
			if stop.Format(time.DateOnly) != name {
				if till != 0 {
					break
				}
				till = dayMinutes
			}
			if clock(t) >= p.end {
				break
			}
			if clock(t) < p.first || till > p.end || till <= p.first || !t.After(now) || t.Before(earliest) {
				continue
			}
			if slices.ContainsFunc(busy, func(b calendar.Busy) bool {
				return overlaps(t.Unix(), stop.Unix(), int64(p.GapMinutes)*60, b)
			}) {
				continue
			}
			if out = append(out, t.Unix()); len(out) == MaxFree {
				return out
			}
		}
	}
	return out
}
