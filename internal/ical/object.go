package ical

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/contentline"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	event = "VEVENT"
	zone  = "VTIMEZONE"
	// MaxTimes is how many further or changed times of one series are read, the latest ones.
	MaxTimes = 1000
	// MaxSkips is how many times that do not take place are read, the latest ones.
	MaxSkips = 4000
)

// ErrObject is a file that does not hold one event.
var ErrObject = errors.New("ical: not one event")

// Object is one event with all that belongs to it, as it was written: a series with its changed times, alarms, people and zones.
type Object struct {
	root  *component
	clock *clock
	zones Zones
}

// Time is one time of a series that its rule does not give.
type Time struct {
	Event
	// At is when it would have been. It names the time also after it was moved.
	At time.Time
	// Changed has words and a length of its own.
	Changed bool
}

// Series is what Popcan understands of an object.
type Series struct {
	Event
	// Odd says that it repeats in a way Popcan cannot work out. Only its first time is known.
	Odd bool
	// Listed says that Times are all its times, the first one too.
	Listed bool
	Times  []Time
	// Skips are the starts of the rule that do not take place, because they were left out or changed.
	Skips []time.Time
	loc   *time.Location
}

type File struct {
	Name    string
	Objects []*Object
	// Skipped is how many entries were not taken: without a start, over the size of an object, twice in the file, or a task.
	Skipped int
}

func limits() contentline.Limits {
	return contentline.Limits{Bytes: MaxBytes, Lines: maxLines, LineBytes: MaxObject}
}

// Read takes a file apart into its events. room is how many bytes they may have together.
func Read(data []byte, zones Zones, room int) (File, error) {
	props, err := contentline.Read(data, limits())
	if err != nil {
		return File{}, ErrTooLarge
	}
	root, err := tree(props)
	if err != nil {
		return File{}, err
	}
	var f File
	blocks := zoneBlocks(root)
	texts := map[string]string{}
	k := newClock(zones, blocks)
	for _, set := range group(root, k, &f.Skipped) {
		size := 0
		for _, e := range set.events {
			size += len(e.text())
		}
		o := &Object{root: newComponent("VCALENDAR"), clock: k, zones: zones}
		for _, p := range set.from.parts {
			if p.sub == nil && p.prop.Name != "METHOD" {
				o.root.parts = append(o.root.parts, p)
				size += len(p.prop.Raw())
			}
		}
		for _, id := range zonesOf(set.events) {
			z, ok := blocks[id]
			if !ok {
				continue
			}
			if _, ok := texts[id]; !ok {
				texts[id] = z.text()
			}
			size += len(texts[id])
			o.root.parts = append(o.root.parts, part{sub: z})
		}
		o.settle()
		if size > MaxObject-1000 {
			f.Skipped++
			continue
		}
		if room -= size; room < 0 {
			return File{}, ErrTooLarge
		}
		for _, e := range set.events {
			o.root.parts = append(o.root.parts, part{sub: e})
		}
		f.Objects = append(f.Objects, o)
	}
	if len(f.Objects) == 0 {
		return File{}, ErrEmpty
	}
	for _, c := range append([]*component{root}, root.subs("VCALENDAR")...) {
		if n := c.value("X-WR-CALNAME"); f.Name == "" && n != "" {
			f.Name = textcap.Line(contentline.Unescape(n), 100)
		}
	}
	return f, nil
}

// settle adds what a file has to have.
func (o *Object) settle() {
	if o.root.index("PRODID") < 0 {
		o.root.parts = slices.Insert(o.root.parts, 0, part{prop: contentline.NewProp("PRODID", maker)})
	}
	if o.root.index("VERSION") < 0 {
		o.root.parts = slices.Insert(o.root.parts, 0, part{prop: contentline.NewProp("VERSION", "2.0")})
	}
}

func zoneBlocks(root *component) map[string]*component {
	out := map[string]*component{}
	root.walk(func(c *component) {
		if id := c.value("TZID"); c.name == zone && !c.unfinished && id != "" {
			if _, known := out[id]; !known {
				out[id] = c
			}
		}
	})
	return out
}

func zonesOf(events []*component) []string {
	var out []string
	seen := map[string]bool{}
	for _, e := range events {
		e.walk(func(c *component) {
			for _, p := range c.parts {
				if p.sub != nil {
					continue
				}
				for _, id := range p.prop.Params["TZID"] {
					if !seen[id] {
						seen[id] = true
						out = append(out, id)
					}
				}
			}
		})
	}
	return out
}

type set struct {
	from   *component
	events []*component
	times  map[string]int
}

// group puts the changed times of a series beside it. Of two whole events with one UID the later version stays.
func group(root *component, k *clock, skipped *int) []*set {
	var out []*set
	byUID := map[string]*set{}
	visit := func(from *component) {
		for _, p := range from.parts {
			if p.sub == nil {
				continue
			}
			switch p.sub.name {
			case "VTODO", "VJOURNAL":
				*skipped++
				continue
			case event:
			default:
				continue
			}
			e := p.sub
			first, _ := e.get("DTSTART")
			if _, _, ok := k.read(first.Line); !ok || e.unfinished {
				*skipped++
				continue
			}
			uid := nameEvent(e)
			s := byUID[uid]
			if s == nil {
				s = &set{from: from, times: map[string]int{}}
				byUID[uid] = s
				out = append(out, s)
			}
			time := e.value("RECURRENCE-ID")
			same, twice := s.times[time]
			if !twice {
				s.times[time] = len(s.events)
				s.events = append(s.events, e)
				continue
			}
			if s.events[same].text() != e.text() {
				*skipped++
			}
			if sequence(e) >= sequence(s.events[same]) {
				s.events[same] = e
			}
		}
	}
	visit(root)
	for _, c := range root.subs("VCALENDAR") {
		visit(c)
	}
	return out
}

func sequence(e *component) string {
	v := strings.TrimLeft(strings.TrimSpace(e.value("SEQUENCE")), "0")
	v = v[:min(len(v), 20)]
	return strings.Repeat("0", 20-len(v)) + v
}

// nameEvent gives an event without a UID one that is the same whenever the file is read again.
func nameEvent(e *component) string {
	uid := uidOf(e)
	if uid == "" {
		sum := sha256.Sum256([]byte(e.value("DTSTART") + "\x00" + e.value("SUMMARY")))
		uid = "popcan-" + hex.EncodeToString(sum[:16])
		e.drop("UID")
		e.parts = slices.Insert(e.parts, 0, part{prop: contentline.NewProp("UID", uid)})
	}
	return uid
}

func uidOf(e *component) string { return textcap.Line(contentline.Unescape(e.value("UID")), 200) }

// Open reads an object that was kept before.
func Open(raw []byte, zones Zones) (*Object, error) {
	props, err := contentline.Read(raw, limits())
	if err != nil {
		return nil, ErrTooLarge
	}
	root, err := tree(props)
	if err != nil {
		return nil, err
	}
	all := root.subs("VCALENDAR")
	if len(all) != 1 || len(all[0].subs(event)) == 0 {
		return nil, ErrObject
	}
	return &Object{root: all[0], clock: newClock(zones, zoneBlocks(root)), zones: zones}, nil
}

// New makes the object of an event that has none.
func New(e Event, except []time.Time, zones Zones) *Object {
	o, err := Open(Encode(Calendar{Events: []Event{e}}, zones), zones)
	if err != nil {
		return &Object{root: newComponent("VCALENDAR"), clock: newClock(zones, nil), zones: zones}
	}
	if len(except) > 0 {
		o.leaveOut(o.main(), except...)
	}
	return o
}

func (o *Object) Bytes() []byte { return []byte(o.root.text()) }

func (o *Object) UID() string {
	if all := o.root.subs(event); len(all) > 0 {
		return uidOf(all[0])
	}
	return ""
}

// main is the event that repeats, or the only one. An invitation to one time of a series may come without it.
func (o *Object) main() *component {
	for _, e := range o.root.subs(event) {
		if e.index("RECURRENCE-ID") < 0 {
			return e
		}
	}
	return nil
}

// changed are the times that differ from their series, by when they would have been.
func (o *Object) changed() map[int64]*component {
	out := map[int64]*component{}
	base := o.main()
	for _, e := range o.root.subs(event) {
		if p, ok := e.get("RECURRENCE-ID"); ok {
			if at, ok := o.instant(base, p.Line); ok {
				out[at.Unix()] = e
			}
		}
	}
	return out
}

// instant reads a time that names one of a series. Where a series has hours, a mere day means the time of that day.
func (o *Object) instant(base *component, l contentline.Line) (time.Time, bool) {
	t, f, ok := o.clock.read(l)
	if !ok || base == nil || !f.day {
		return t.UTC(), ok
	}
	start, _ := base.get("DTSTART")
	first, bf, ok := o.clock.read(start.Line)
	if !ok || bf.day {
		return t.UTC(), ok
	}
	w := o.clock.wall(bf, first)
	return o.clock.moment(bf, time.Date(t.Year(), t.Month(), t.Day(), w.Hour(), w.Minute(), w.Second(), 0, time.UTC)).UTC(), true
}

func (o *Object) event(c *component) (Event, bool) {
	text := func(name string, n int) string { return textcap.Line(contentline.Unescape(c.value(name)), n) }
	e := Event{
		UID: uidOf(c), Title: text("SUMMARY", maxField), Location: text("LOCATION", maxField),
		Note: textcap.Clean(contentline.Unescape(c.value("DESCRIPTION")), maxNote),
		Free: strings.EqualFold(strings.TrimSpace(c.value("TRANSP")), "TRANSPARENT"), Cancelled: strings.EqualFold(strings.TrimSpace(c.value("STATUS")), "CANCELLED"),
	}
	if p, ok := c.get("DTSTART"); ok {
		if t, f, ok := o.clock.read(p.Line); ok {
			e.Start, e.AllDay, e.Zone = t.UTC(), f.day, f.zoneName()
		}
	}
	if p, ok := c.get("DTEND"); ok {
		if t, _, ok := o.clock.read(p.Line); ok {
			e.End = t.UTC()
		}
	}
	dur, _ := ParseDuration(c.value("DURATION"))
	if v := strings.TrimSpace(c.value("RRULE")); v != "" && !several(c, "RRULE") && c.index("EXRULE") < 0 {
		if _, err := ParseRule(v); err == nil {
			e.RRule = strings.ToUpper(v)
		}
	}
	return finish(e, dur)
}

func several(c *component, name string) bool {
	i := c.index(name)
	return i >= 0 && slices.ContainsFunc(c.parts[i+1:], func(p part) bool { return p.sub == nil && p.prop.Name == name })
}

// dates reads EXDATE or RDATE. A span has a length of its own.
func (o *Object) dates(c *component, name string, f func(at time.Time, length time.Duration)) {
	for _, p := range c.parts {
		if p.sub != nil || p.prop.Name != name {
			continue
		}
		for v := range strings.SplitSeq(p.prop.Value, ",") {
			from, to, _ := strings.Cut(v, "/")
			l := p.prop.Line
			l.Value = from
			at, ok := o.instant(c, l)
			if !ok {
				continue
			}
			length, _ := ParseDuration(to)
			if l.Value = to; length == 0 && to != "" {
				if end, _, ok := o.clock.read(l); ok {
					length = end.Sub(at)
				}
			}
			f(at, min(max(length, 0), maxSpan))
		}
	}
}

func (o *Object) Series() (Series, error) {
	base := o.main()
	changed := o.changed()
	lone := base == nil
	if lone {
		for _, e := range o.root.subs(event) {
			base = cmp.Or(base, e)
		}
	}
	if base == nil {
		return Series{}, ErrObject
	}
	first, ok := o.event(base)
	if !ok {
		return Series{}, ErrObject
	}
	s := Series{Event: first}
	if first.Zone != "" {
		s.loc = o.clock.zone(first.Zone)
	}
	if lone {
		s.Zone, s.RRule, first.RRule = "", "", ""
	}
	first.Free = first.Free || first.Cancelled
	s.Odd = !lone && first.RRule == "" && (strings.TrimSpace(base.value("RRULE")) != "" || base.index("EXRULE") >= 0)
	times := map[int64]Time{}
	var skips []time.Time
	if !lone {
		o.dates(base, "RDATE", func(at time.Time, length time.Duration) {
			t := Time{Event: first, At: at}
			if length == 0 {
				length = first.End.Sub(first.Start)
			}
			t.Start, t.End = at, at.Add(length)
			times[at.Unix()] = t
			skips = append(skips, at)
		})
		s.Listed = first.RRule == "" && (s.Odd || len(times)+len(changed) > 0)
		if s.Listed {
			times[first.Start.Unix()] = Time{Event: first, At: first.Start}
		}
		o.dates(base, "EXDATE", func(at time.Time, _ time.Duration) {
			skips = append(skips, at)
			delete(times, at.Unix())
		})
	}
	s.Listed = s.Listed || lone
	for at, c := range changed {
		when := time.Unix(at, 0).UTC()
		skips = append(skips, when)
		delete(times, at)
		if e, ok := o.event(c); ok && !e.Cancelled {
			e.RRule = ""
			times[at] = Time{Event: e, At: when, Changed: true}
		}
	}
	for _, t := range times {
		s.Times = append(s.Times, t)
	}
	slices.SortFunc(s.Times, func(a, b Time) int { return cmp.Compare(a.At.Unix(), b.At.Unix()) })
	s.Times = s.Times[max(0, len(s.Times)-MaxTimes):]
	if first.RRule != "" {
		s.Skips = latest(skips, MaxSkips)
	}
	return s, nil
}

// Empty says that no time of the series is left to show.
func (s Series) Empty() bool {
	if len(s.Times) > 0 || s.RRule == "" {
		return s.Listed && len(s.Times) == 0
	}
	rule, err := ParseRule(s.RRule)
	if err != nil {
		return false
	}
	start := s.Start
	if s.loc != nil {
		start = start.In(s.loc)
	}
	gone := map[int64]bool{}
	for _, t := range s.Skips {
		gone[t.Unix()] = true
	}
	all := rule.Occurrences(start, start.Add(-time.Second), start.AddDate(300, 0, 0), time.Second, len(s.Skips)+1)
	return !slices.ContainsFunc(all, func(t time.Time) bool { return !gone[t.Unix()] })
}
