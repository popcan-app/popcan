package ical

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/contentline"
)

// ErrTime is a time the series does not have, or a change this event cannot take.
var ErrTime = errors.New("ical: no such time")

// maxMapped is how many times of a series are looked through to see where its exceptions go when it moves.
const maxMapped = 20_000

// companions say the same as a property in another way. They would contradict a changed one.
var companions = map[string][]string{
	"DESCRIPTION": {"X-ALT-DESC"},
	"LOCATION":    {"X-APPLE-STRUCTURED-LOCATION", "GEO"},
}

// ofSeries belong to a series as a whole.
var ofSeries = []string{"RRULE", "EXRULE", "RDATE", "EXDATE"}

func (o *Object) setText(c *component, name, value string) {
	c.drop(companions[name]...)
	p, ok := c.get(name)
	switch {
	case value == "":
		c.drop(name)
	case ok:
		c.put(p.With(contentline.Escape(value), []string{"ALTREP", "ENCODING", "CHARSET"}))
	default:
		c.put(contentline.NewProp(name, contentline.Escape(value)))
	}
}

type field struct {
	name     string
	old, now string
}

func fieldsOf(old, now Event) []field {
	all := []field{{"SUMMARY", old.Title, now.Title}, {"LOCATION", old.Location, now.Location}, {"DESCRIPTION", old.Note, now.Note}}
	return slices.DeleteFunc(all, func(f field) bool { return f.old == f.now })
}

func timed(old, now Event) bool {
	return !old.Start.Equal(now.Start) || !old.End.Equal(now.End) || old.AllDay != now.AllDay || old.Zone != now.Zone
}

func (o *Object) touch(c *component, at time.Time) {
	for _, name := range []string{"DTSTAMP", "LAST-MODIFIED"} {
		if p, ok := c.get(name); ok {
			c.put(p.With(at.UTC().Format(utcStamp), nil))
		}
	}
}

// Set changes an event with every time it repeats. Only what differs between old and now is written. A changed time follows where it still
// was like its series.
func (o *Object) Set(old, now Event, at time.Time) error {
	base := o.main()
	if base == nil {
		return o.setLone(old, now, at)
	}
	changed := o.changed()
	for _, f := range fieldsOf(old, now) {
		o.setText(base, f.name, f.now)
		for _, c := range changed {
			if e, _ := o.event(c); textOf(e, f.name) == f.old {
				o.setText(c, f.name, f.now)
				o.touch(c, at)
			}
		}
	}
	if old.RRule != now.RRule {
		base.drop("EXRULE")
		if now.RRule == "" {
			base.drop(ofSeries...)
			o.root.parts = slices.DeleteFunc(o.root.parts, func(p part) bool { return p.sub != nil && p.sub.name == event && p.sub != base })
			changed = nil
		} else {
			i := base.index("RRULE")
			base.drop("RRULE")
			z, _ := zoneOf(now, o.zones)
			p := part{prop: contentline.NewProp("RRULE", untilLike(now, z))}
			if i >= 0 {
				base.parts = slices.Insert(base.parts, i, p)
			} else {
				base.add(p.prop, "DTSTART", "DTEND", "DURATION")
			}
		}
	}
	if timed(old, now) {
		o.moveSeries(base, changed, old, now, at)
	}
	o.touch(base, at)
	return nil
}

func textOf(e Event, name string) string {
	switch name {
	case "SUMMARY":
		return e.Title
	case "LOCATION":
		return e.Location
	}
	return e.Note
}

// setLone changes times of a series whose own event is not here.
func (o *Object) setLone(old, now Event, at time.Time) error {
	if old.RRule != now.RRule || old.AllDay != now.AllDay || old.Zone != now.Zone {
		return ErrTime
	}
	for _, c := range o.root.subs(event) {
		e, ok := o.event(c)
		if !ok {
			continue
		}
		for _, f := range fieldsOf(old, now) {
			if textOf(e, f.name) == f.old {
				o.setText(c, f.name, f.now)
			}
		}
		to := e
		to.Start = e.Start.Add(now.Start.Sub(old.Start))
		to.End = e.End.Add(now.End.Sub(old.End))
		if timed(e, to) && !to.End.Before(to.Start) {
			o.move(c, e, to)
		}
		o.touch(c, at)
	}
	return nil
}

// formFor is how the start of an event is written from now on.
func (o *Object) formFor(c *component, old, now Event) form {
	start, _ := c.get("DTSTART")
	was := o.clock.form(start.Line)
	switch {
	case now.AllDay:
		return form{day: true, loc: time.UTC}
	case old.AllDay == now.AllDay && old.Zone == now.Zone:
		return was
	case now.Zone == "":
		return form{utc: true, loc: time.UTC}
	}
	f := form{zone: now.Zone, loc: o.clock.zone(now.Zone)}
	if f.loc == nil {
		return form{utc: true, loc: time.UTC}
	}
	o.needZone(f, now.Start)
	return f
}

func (o *Object) needZone(f form, from time.Time) {
	if _, ok := zoneBlocks(o.root)[f.zone]; ok {
		return
	}
	var b strings.Builder
	writeZone(&b, f.loc, from, from.AddDate(zoneYears, 0, 0))
	props, err := contentline.Read([]byte(b.String()), limits())
	if err != nil {
		return
	}
	t, err := tree(props)
	if err != nil {
		return
	}
	i := slices.IndexFunc(o.root.parts, func(p part) bool { return p.sub != nil && p.sub.name == event })
	o.root.parts = slices.Insert(o.root.parts, max(i, 0), t.parts...)
}

func (o *Object) setTime(c *component, name string, f form, t time.Time, after ...string) {
	p, ok := c.get(name)
	if !ok {
		p = contentline.NewProp(name, "")
	}
	c.put(p.With(o.clock.text(f, t), []string{"VALUE", "TZID"}, f.params()...), after...)
}

// move writes the start and the end of one event.
func (o *Object) move(c *component, old, now Event) {
	start, _ := c.get("DTSTART")
	was, f := o.clock.form(start.Line), o.formFor(c, old, now)
	same := was.day == f.day && was.utc == f.utc && was.zone == f.zone
	if !same || !old.Start.Equal(now.Start) {
		o.setTime(c, "DTSTART", f, now.Start)
	}
	length := now.End.Sub(now.Start)
	grown := length != old.End.Sub(old.Start) || old.AllDay != now.AllDay
	end, ends := c.get("DTEND")
	switch {
	case ends && grown && length == 0:
		c.drop("DTEND")
	case ends && grown:
		if same {
			f = o.clock.form(end.Line)
		}
		o.setTime(c, "DTEND", f, now.End)
	case ends:
		// The end moves by as much as the start, also one that is too far away to be shown.
		if t, ef, ok := o.clock.read(end.Line); ok && (!same || !old.Start.Equal(now.Start)) {
			if same {
				f = ef
			}
			o.setTime(c, "DTEND", f, now.Start.Add(t.Sub(old.Start)))
		}
	case grown && c.index("DURATION") >= 0:
		c.drop("DURATION")
		if length > 0 {
			c.add(contentline.NewProp("DURATION", duration(length, now.AllDay)), "DTSTART")
		}
	case grown && length > 0:
		o.setTime(c, "DTEND", f, now.End, "DTSTART")
	}
}

func duration(d time.Duration, days bool) string {
	if days {
		return "P" + strconv.Itoa(int((d+24*time.Hour-1)/(24*time.Hour))) + "D"
	}
	s := int64(d / time.Second)
	var out strings.Builder
	out.WriteString("PT")
	for _, u := range []struct {
		n    int64
		name string
	}{{3600, "H"}, {60, "M"}, {1, "S"}} {
		if n := s / u.n; n > 0 {
			out.WriteString(strconv.FormatInt(n, 10) + u.name)
		}
		s %= u.n
	}
	return out.String()
}

// moveSeries moves the rule with what belongs to single times of it: those left out stay left out, and changed ones stay changed.
func (o *Object) moveSeries(base *component, changed map[int64]*component, old, now Event, at time.Time) {
	start, _ := base.get("DTSTART")
	was := o.clock.form(start.Line)
	dates := map[string][]contentline.Prop{}
	for _, p := range base.parts {
		if p.sub == nil && (p.prop.Name == "EXDATE" || p.prop.Name == "RDATE") {
			dates[p.prop.Name] = append(dates[p.prop.Name], p.prop)
		}
	}
	lone := base.index("RRULE") < 0
	o.move(base, old, now)
	start, _ = base.get("DTSTART")
	f := o.clock.form(start.Line)
	to := o.follow(was, f, old, now, lone, dates, changed)
	for i, p := range base.parts {
		if p.sub == nil && (p.prop.Name == "EXDATE" || p.prop.Name == "RDATE") {
			base.parts[i].prop = o.moveDates(p.prop, old, was, f, to)
		}
	}
	for t, c := range changed {
		e, ok := o.event(c)
		when := to(time.Unix(t, 0))
		p, _ := c.get("RECURRENCE-ID")
		c.put(p.With(o.clock.text(f, when), []string{"VALUE", "TZID"}, f.params()...))
		if ok && e.Start.Unix() == t {
			next := now
			next.Start, next.End = when, when.Add(e.End.Sub(e.Start))
			if e.End.Sub(e.Start) == old.End.Sub(old.Start) {
				next.End = when.Add(now.End.Sub(now.Start))
			}
			e.Zone = old.Zone
			o.move(c, e, next)
		}
		o.touch(c, at)
	}
}

func onDay(day, clock time.Time) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), clock.Hour(), clock.Minute(), clock.Second(), 0, time.UTC)
}

// follow says where a time of the old series is in the new one: on the same day when the series still has it, else as many days away as
// the series moved.
func (o *Object) follow(was, f form, old, now Event, lone bool, dates map[string][]contentline.Prop, changed map[int64]*component) func(time.Time) time.Time {
	from, to := o.clock.wall(was, old.Start), o.clock.wall(f, now.Start)
	days := int(onDay(to, time.Time{}).Sub(onDay(from, time.Time{})) / (24 * time.Hour))
	hours := to.Sub(onDay(to, time.Time{})) - from.Sub(onDay(from, time.Time{}))
	has := map[int64]bool{}
	if rule, err := ParseRule(now.RRule); err == nil && len(dates)+len(changed) > 0 {
		for _, t := range rule.Occurrences(to, to.AddDate(0, 0, -1), to.AddDate(50, 0, 0), time.Second, maxMapped) {
			has[onDay(t, time.Time{}).Unix()] = true
		}
	}
	return func(t time.Time) time.Time {
		w := o.clock.wall(was, t).Add(hours)
		if shifted := w.AddDate(0, 0, days); lone || !has[onDay(w, time.Time{}).Unix()] && has[onDay(shifted, time.Time{}).Unix()] {
			w = shifted
		}
		return o.clock.moment(f, w)
	}
}

func (o *Object) moveDates(p contentline.Prop, old Event, was, f form, to func(time.Time) time.Time) contentline.Prop {
	var out []string
	spans := strings.EqualFold(p.Param("VALUE"), "PERIOD")
	for v := range strings.SplitSeq(p.Value, ",") {
		from, end, _ := strings.Cut(v, "/")
		l := p.Line
		l.Value = from
		t, tf, ok := o.clock.read(l)
		if !ok {
			out = append(out, v)
			continue
		}
		if tf.day && !was.day {
			w := o.clock.wall(was, old.Start)
			t = o.clock.moment(was, onDay(t, w))
		}
		next := to(t)
		text := o.clock.text(f, next)
		if end != "" && !f.day {
			if l.Value = end; !strings.HasPrefix(end, "P") {
				if stop, _, ok := o.clock.read(l); ok {
					end = o.clock.text(f, next.Add(stop.Sub(t)))
				}
			}
			text += "/" + end
		}
		out = append(out, text)
	}
	params := f.params()
	if spans && !f.day {
		params = append(params, "VALUE=PERIOD")
	}
	return p.With(strings.Join(out, ","), []string{"VALUE", "TZID"}, params...)
}

// Lone says that the event of the series itself is not here, only times of it.
func (o *Object) Lone() bool { return o.main() == nil }

// Add takes over the changed times of another object of the same series, with the zones they are in.
func (o *Object) Add(times *Object) {
	blocks := zoneBlocks(o.root)
	at := slices.IndexFunc(o.root.parts, func(p part) bool { return p.sub != nil && p.sub.name == event })
	for id, z := range zoneBlocks(times.root) {
		if _, ok := blocks[id]; !ok {
			o.root.parts = slices.Insert(o.root.parts, max(at, 0), part{sub: z})
		}
	}
	o.clock = newClock(o.zones, zoneBlocks(o.root))
	changed := o.changed()
	for _, e := range times.root.subs(event) {
		p, _ := e.get("RECURRENCE-ID")
		if when, ok := o.instant(o.main(), p.Line); ok && changed[when.Unix()] != nil {
			old := changed[when.Unix()]
			o.root.parts = slices.DeleteFunc(o.root.parts, func(p part) bool { return p.sub == old })
		}
		o.root.parts = append(o.root.parts, part{sub: e})
	}
}

// SetOne changes one time of a series and leaves the others.
func (o *Object) SetOne(when time.Time, old, now Event, at time.Time) error {
	c := o.changed()[when.Unix()]
	base := o.main()
	if c == nil {
		if base == nil {
			return ErrTime
		}
		first, ok := o.event(base)
		if !ok {
			return ErrTime
		}
		start, _ := base.get("DTSTART")
		f := o.clock.form(start.Line)
		c = base.clone()
		c.drop(ofSeries...)
		c.add(contentline.NewProp(strings.Join(append([]string{"RECURRENCE-ID"}, f.params()...), ";"), o.clock.text(f, when)), "UID")
		one := first
		one.Start, one.End = old.Start, old.End
		o.move(c, first, one)
		last := 0
		for i, p := range o.root.parts {
			if p.sub != nil && p.sub.name == event {
				last = i
			}
		}
		o.root.parts = slices.Insert(o.root.parts, last+1, part{sub: c})
	}
	for _, f := range fieldsOf(old, now) {
		o.setText(c, f.name, f.now)
	}
	if timed(old, now) {
		o.move(c, old, now)
	}
	o.touch(c, at)
	return nil
}

// Cut takes one time out of a series. It says whether anything is left.
func (o *Object) Cut(when time.Time, at time.Time) (left bool) {
	if c := o.changed()[when.Unix()]; c != nil {
		o.root.parts = slices.DeleteFunc(o.root.parts, func(p part) bool { return p.sub == c })
	}
	if base := o.main(); base != nil {
		o.leaveOut(base, when)
		o.touch(base, at)
	}
	return len(o.root.subs(event)) > 0
}

func (o *Object) leaveOut(base *component, when ...time.Time) {
	if base == nil {
		return
	}
	start, _ := base.get("DTSTART")
	f := o.clock.form(start.Line)
	for _, t := range when {
		base.add(contentline.NewProp(strings.Join(append([]string{"EXDATE"}, f.params()...), ";"), o.clock.text(f, t)), "EXDATE", "RRULE", "RDATE", "DTSTART")
	}
}
