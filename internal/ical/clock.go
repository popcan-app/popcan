package ical

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/contentline"
)

const (
	maxZoneNames    = 500
	maxObservances  = 8
	maxObservations = 4000
)

// clock reads and writes the times of one file. It knows the zones by their names in the IANA database, by those Windows gives them, and
// else by what the file says about them.
type clock struct {
	zones Zones
	known map[string]*time.Location
	own   map[string][]observance
	turns map[turnsOf][]turn
	work  int
}

type turnsOf struct {
	list *observance
	year int
}

// turn is when a clock was set, and what it is ahead of UTC since then.
type turn struct {
	at     time.Time
	offset time.Duration
}

type observance struct {
	start time.Time
	rule  Rule
	// offset is what the clock is ahead of UTC.
	offset time.Duration
}

func newClock(zones Zones, blocks map[string]*component) *clock {
	k := &clock{zones: zones, known: map[string]*time.Location{}, own: map[string][]observance{}, turns: map[turnsOf][]turn{}}
	for id, z := range blocks {
		if list := observances(z); len(list) > 0 {
			k.own[id] = list
		}
	}
	return k
}

func observances(z *component) []observance {
	var out []observance
	for _, p := range z.parts {
		if p.sub == nil || p.sub.name != "STANDARD" && p.sub.name != "DAYLIGHT" {
			continue
		}
		start, err := time.Parse(wallStamp, strings.TrimSpace(p.sub.value("DTSTART")))
		offset, ok := parseOffset(p.sub.value("TZOFFSETTO"))
		if err != nil || !ok || len(out) == maxObservances {
			return nil
		}
		o := observance{start: start, offset: offset}
		if r, ok := p.sub.get("RRULE"); ok {
			if o.rule, err = ParseRule(r.Value); err != nil || o.rule.Freq != Yearly {
				return nil
			}
		}
		out = append(out, o)
	}
	return out
}

func parseOffset(s string) (time.Duration, bool) {
	s = strings.TrimSpace(s)
	if len(s) != 5 && len(s) != 7 {
		return 0, false
	}
	t, err := time.Parse("150405", (s[1:] + "00")[:6])
	d := time.Duration(t.Hour())*time.Hour + time.Duration(t.Minute())*time.Minute + time.Duration(t.Second())*time.Second
	if s[0] == '-' {
		d = -d
	}
	return d, err == nil && (s[0] == '-' || s[0] == '+')
}

func (k *clock) zone(id string) *time.Location {
	if z, ok := k.known[id]; ok || k.zones == nil || len(k.known) == maxZoneNames {
		return z
	}
	z := k.find(strings.Trim(id, "/ "))
	k.known[id] = z
	return z
}

func (k *clock) find(name string) *time.Location {
	if name == "" || len(name) > 128 {
		return nil
	}
	names := []string{name}
	// Thunderbird and Evolution put their own name in front: /mozilla.org/20050126_1/Europe/Berlin.
	if p := strings.Split(name, "/"); len(p) > 2 {
		names = append(names, strings.Join(p[len(p)-3:], "/"), strings.Join(p[len(p)-2:], "/"))
	}
	if w, ok := windowsZones()[name]; ok {
		names = []string{w}
	}
	for _, n := range names {
		if len(n) > 64 || strings.EqualFold(n, "local") {
			continue
		}
		if z, err := k.zones(n); err == nil && z != nil {
			return z
		}
	}
	return nil
}

// ahead is what the clock of a zone the file describes is ahead of UTC at a time on that clock.
func (k *clock) ahead(list []observance, wall time.Time) time.Duration {
	best, offset := time.Time{}, list[0].offset
	for _, t := range k.turnsIn(list, wall.Year()) {
		if !t.at.After(wall) && t.at.After(best) {
			best, offset = t.at, t.offset
		}
	}
	return offset
}

func (k *clock) turnsIn(list []observance, year int) []turn {
	key := turnsOf{&list[0], year}
	if all, ok := k.turns[key]; ok {
		return all
	}
	var out []turn
	for _, o := range list {
		if k.work++; k.work > maxObservations {
			return out
		}
		if o.rule.Freq == 0 {
			out = append(out, turn{o.start, o.offset})
			continue
		}
		from, to := time.Date(year-2, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(year+1, 1, 1, 0, 0, 0, 0, time.UTC)
		for _, at := range o.rule.Occurrences(o.start, from, to, time.Second, 4) {
			out = append(out, turn{at, o.offset})
		}
	}
	k.turns[key] = out
	return out
}

// form is how a time is written.
type form struct {
	day bool
	utc bool
	// zone is the parameter of the zone as it was written.
	zone string
	loc  *time.Location
	own  []observance
}

func (k *clock) form(l contentline.Line) form {
	v := strings.TrimSpace(l.Value)
	if strings.EqualFold(l.Param("VALUE"), "DATE") || len(v) == 8 {
		return form{day: true, loc: time.UTC}
	}
	if strings.HasSuffix(v, "Z") {
		return form{utc: true, loc: time.UTC}
	}
	id := l.Param("TZID")
	if id == "" {
		return form{loc: time.UTC}
	}
	f := form{zone: id, loc: k.zone(id)}
	if f.loc == nil {
		f.loc, f.own = time.UTC, k.own[id]
	}
	return f
}

// read gives the moment of a time. One without a zone counts as UTC.
func (k *clock) read(l contentline.Line) (time.Time, form, bool) {
	f := k.form(l)
	v := strings.TrimSuffix(strings.TrimSpace(l.Value), "Z")
	layout := wallStamp
	if f.day {
		layout = dayStamp
	}
	t, err := time.ParseInLocation(layout, v, f.loc)
	t = t.Truncate(time.Second)
	if err != nil || !sane(t) {
		return time.Time{}, f, false
	}
	if len(f.own) > 0 {
		t = t.Add(-k.ahead(f.own, t))
	}
	return t, f, true
}

// wall is what the clock of a form shows at a moment, as if it were UTC.
func (k *clock) wall(f form, t time.Time) time.Time {
	t = t.In(f.loc)
	if len(f.own) > 0 {
		for _, o := range f.own {
			if w := t.Add(o.offset); k.ahead(f.own, w) == o.offset {
				return w
			}
		}
	}
	y, m, d := t.Date()
	return time.Date(y, m, d, t.Hour(), t.Minute(), t.Second(), 0, time.UTC)
}

// moment is the reverse of wall.
func (k *clock) moment(f form, wall time.Time) time.Time {
	if len(f.own) > 0 {
		return wall.Add(-k.ahead(f.own, wall))
	}
	y, m, d := wall.Date()
	return time.Date(y, m, d, wall.Hour(), wall.Minute(), wall.Second(), 0, f.loc).UTC()
}

func (k *clock) text(f form, t time.Time) string {
	w := k.wall(f, t)
	switch {
	case f.day:
		return w.Format(dayStamp)
	case f.utc:
		return w.Format(utcStamp)
	}
	return w.Format(wallStamp)
}

func (f form) params() []string {
	switch {
	case f.day:
		return []string{"VALUE=DATE"}
	case f.zone != "":
		return []string{"TZID=" + contentline.Quote(f.zone)}
	}
	return nil
}

// zoneName is what the IANA database calls the zone of a form, empty for UTC and for a zone only the file knows.
func (f form) zoneName() string {
	if f.day || f.zone == "" {
		return ""
	}
	if z := f.loc.String(); z != "UTC" && z != "Local" {
		return z
	}
	return ""
}

func latest(all []time.Time, n int) []time.Time {
	slices.SortFunc(all, func(a, b time.Time) int { return cmp.Compare(a.Unix(), b.Unix()) })
	all = slices.CompactFunc(all, time.Time.Equal)
	return all[max(0, len(all)-n):]
}
