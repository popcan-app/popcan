package ical

import (
	"cmp"
	"errors"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/contentline"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	MaxBytes    = 4 << 20
	MaxEvents   = 5000
	maxProps    = 100
	maxField    = 500
	maxNote     = 4000
	maxLineSize = 16 << 10
	maxSpan     = 400 * 24 * time.Hour
)

var (
	ErrTooLarge = errors.New("ical: input over its limits")
	ErrEmpty    = errors.New("ical: no events")
)

type Event struct {
	UID      string
	Title    string
	Location string
	Note     string
	Start    time.Time
	End      time.Time
	AllDay   bool
	RRule    string
	// Zone is where a repeating event keeps its time of day, empty for UTC.
	Zone string
	// Changed is when the event was last changed, its start when that is not known.
	Changed time.Time
}

type Calendar struct {
	// Maker is the PRODID of a file that Encode writes, by default Popcan's.
	Maker  string
	Name   string
	Events []Event
}

type Zones func(name string) (*time.Location, error)

func Parse(data []byte, zones Zones) (Calendar, error) {
	lines, err := contentline.Parse(data, contentline.Limits{Bytes: MaxBytes, Lines: MaxEvents * 30, LineBytes: maxLineSize})
	if err != nil {
		return Calendar{}, ErrTooLarge
	}
	var cal Calendar
	var cur *Event
	var dur time.Duration
	depth, props := 0, 0
	for _, l := range lines {
		switch l.Name {
		case "BEGIN":
			depth++
			if depth > 8 {
				return Calendar{}, ErrTooLarge
			}
			if strings.EqualFold(l.Value, "VEVENT") && cur == nil {
				cur, dur, props = &Event{}, 0, 0
			}
			continue
		case "END":
			depth--
			if strings.EqualFold(l.Value, "VEVENT") && cur != nil {
				if e, ok := finish(*cur, dur); ok {
					if len(cal.Events) == MaxEvents {
						return Calendar{}, ErrTooLarge
					}
					cal.Events = append(cal.Events, e)
				}
				cur = nil
			}
			continue
		}
		if cur == nil {
			if l.Name == "X-WR-CALNAME" && cal.Name == "" {
				cal.Name = textcap.Line(contentline.Unescape(l.Value), 100)
			}
			continue
		}
		props++
		if props > maxProps {
			continue
		}
		switch l.Name {
		case "UID":
			cur.UID = textcap.Line(contentline.Unescape(l.Value), 200)
		case "SUMMARY":
			cur.Title = textcap.Line(contentline.Unescape(l.Value), maxField)
		case "LOCATION":
			cur.Location = textcap.Line(contentline.Unescape(l.Value), maxField)
		case "DESCRIPTION":
			cur.Note = textcap.Clean(contentline.Unescape(l.Value), maxNote)
		case "DTSTART":
			if t, allDay, ok := parseTime(l, zones); ok {
				cur.Start, cur.AllDay, cur.Zone = t.UTC(), allDay, ""
				if z := t.Location().String(); z != "UTC" && z != "Local" {
					cur.Zone = z
				}
			}
		case "DTEND":
			if t, _, ok := parseTime(l, zones); ok {
				cur.End = t.UTC()
			}
		case "DURATION":
			if d, ok := ParseDuration(l.Value); ok {
				dur = d
			}
		case "RRULE":
			if _, err := ParseRule(l.Value); err == nil {
				cur.RRule = strings.ToUpper(l.Value)
			}
		}
	}
	if len(cal.Events) == 0 {
		return Calendar{}, ErrEmpty
	}
	return cal, nil
}

func finish(e Event, dur time.Duration) (Event, bool) {
	if e.Start.IsZero() {
		return Event{}, false
	}
	if e.End.IsZero() || !e.End.After(e.Start) {
		switch {
		case dur > 0:
			e.End = e.Start.Add(dur)
		case e.AllDay:
			e.End = e.Start.AddDate(0, 0, 1)
		default:
			e.End = e.Start
		}
	}
	if e.End.Sub(e.Start) > maxSpan {
		e.End = e.Start.Add(maxSpan)
	}
	if e.Title == "" {
		e.Title = "Event"
	}
	return e, true
}

func parseTime(l contentline.Line, zones Zones) (time.Time, bool, bool) {
	v := strings.TrimSpace(l.Value)
	if strings.EqualFold(l.Param("VALUE"), "DATE") || len(v) == 8 {
		t, err := time.ParseInLocation("20060102", v, time.UTC)
		return t, true, err == nil && sane(t)
	}
	loc := time.UTC
	if rest, ok := strings.CutSuffix(v, "Z"); ok {
		v = rest
	} else if tz := l.Param("TZID"); tz != "" && zones != nil && len(tz) <= 64 {
		if z, err := zones(strings.Trim(tz, "/")); err == nil {
			loc = z
		}
	}
	t, err := time.ParseInLocation("20060102T150405", v, loc)
	return t, false, err == nil && sane(t)
}

func sane(t time.Time) bool { return t.Year() >= 1900 && t.Year() <= 2200 }

// ParseDuration also reads P3600S, which Android's calendar apps write for repeating events.
func ParseDuration(v string) (time.Duration, bool) {
	v = strings.TrimPrefix(strings.TrimSpace(strings.ToUpper(v)), "+")
	if !strings.HasPrefix(v, "P") || len(v) > 32 {
		return 0, false
	}
	v = v[1:]
	var d time.Duration
	inTime := false
	n := 0
	digits := false
	for _, c := range v {
		switch {
		case c >= '0' && c <= '9':
			n = n*10 + int(c-'0')
			digits = true
			if n > 100000 {
				return 0, false
			}
			continue
		case c == 'T':
			inTime = true
			continue
		}
		if !digits {
			return 0, false
		}
		switch {
		case c == 'W' && !inTime:
			d += time.Duration(n) * 7 * 24 * time.Hour
		case c == 'D' && !inTime:
			d += time.Duration(n) * 24 * time.Hour
		case c == 'H' && inTime:
			d += time.Duration(n) * time.Hour
		case c == 'M' && inTime:
			d += time.Duration(n) * time.Minute
		case c == 'S':
			d += time.Duration(n) * time.Second
		default:
			return 0, false
		}
		n, digits = 0, false
	}
	return d, !digits && d > 0
}

// ParseDates reads the dates left out of a series as Android stores them: lines of dates behind the zone they are in, UTC when none is
// named. What it cannot read is not in the answer.
func ParseDates(text string, zones Zones) []time.Time {
	var out []time.Time
	for line := range strings.SplitSeq(text, "\n") {
		zone, dates, named := strings.Cut(line, ";")
		if !named {
			zone, dates = "", line
		}
		zone = strings.TrimPrefix(strings.TrimSpace(zone), "TZID=")
		if zone != "" {
			if _, err := zones(zone); err != nil {
				continue
			}
		}
		for d := range strings.SplitSeq(dates, ",") {
			if t, _, ok := parseTime(contentline.Line{Params: map[string][]string{"TZID": {zone}}, Value: d}, zones); ok {
				out = append(out, t)
			}
		}
	}
	return out
}

func zoneOf(e Event, zones Zones) (*time.Location, bool) {
	if e.RRule == "" || e.Zone == "" || zones == nil {
		return nil, false
	}
	z, err := zones(e.Zone)
	return z, err == nil
}

const (
	utcStamp  = "20060102T150405Z"
	wallStamp = "20060102T150405"
	dayStamp  = "20060102"
)

// Encode writes a file as RFC 5545 asks. A repeating event with a zone stands in its own time; the names are those of the IANA
// database, and the file holds the zone's changes of the clock.
func Encode(cal Calendar, zones Zones) []byte {
	var b strings.Builder
	b.WriteString("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:" + cmp.Or(cal.Maker, "-//Popcan//Calendar//EN") + "\r\n")
	if cal.Name != "" {
		b.WriteString(contentline.Fold("X-WR-CALNAME:" + contentline.Escape(cal.Name)))
	}
	if len(cal.Events) == 0 {
		// RFC 5545 allows no calendar without a component.
		writeZone(&b, time.UTC, time.Unix(0, 0), time.Unix(0, 0))
	}
	writeZones(&b, cal.Events, zones)
	for _, e := range cal.Events {
		if e.Changed.IsZero() {
			e.Changed = e.Start
		}
		z, zoned := zoneOf(e, zones)
		ends := e.End.After(e.Start)
		b.WriteString("BEGIN:VEVENT\r\n")
		b.WriteString(contentline.Fold("UID:" + contentline.Escape(e.UID)))
		b.WriteString("DTSTAMP:" + e.Changed.UTC().Format(utcStamp) + "\r\n")
		at := func(t time.Time) string { return ":" + t.UTC().Format(utcStamp) }
		switch {
		case e.AllDay:
			at = func(t time.Time) string { return ";VALUE=DATE:" + t.UTC().Format(dayStamp) }
		case zoned:
			at = func(t time.Time) string { return ";TZID=" + z.String() + ":" + t.In(z).Format(wallStamp) }
		}
		b.WriteString("DTSTART" + at(e.Start) + "\r\n")
		if ends {
			b.WriteString("DTEND" + at(e.End) + "\r\n")
		}
		b.WriteString(contentline.Fold("SUMMARY:" + contentline.Escape(e.Title)))
		if e.Location != "" {
			b.WriteString(contentline.Fold("LOCATION:" + contentline.Escape(e.Location)))
		}
		if e.Note != "" {
			b.WriteString(contentline.Fold("DESCRIPTION:" + contentline.Escape(e.Note)))
		}
		if e.RRule != "" {
			b.WriteString(contentline.Fold("RRULE:" + untilLike(e, z)))
		}
		b.WriteString("END:VEVENT\r\n")
	}
	b.WriteString("END:VCALENDAR\r\n")
	return []byte(b.String())
}
