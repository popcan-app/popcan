package ical

import (
	"fmt"
	"strings"
	"time"
)

// zoneYears is how far ahead a file tells the changes of a clock. Calendar programs that know the zone by its name go on from there.
const zoneYears = 20

// writeZones writes a VTIMEZONE for every zone the events name, from the first of them on.
func writeZones(b *strings.Builder, events []Event, zones Zones) {
	first, last := map[string]time.Time{}, map[string]time.Time{}
	var order []*time.Location
	for _, e := range events {
		z, ok := zoneOf(e, zones)
		if !ok || e.AllDay {
			continue
		}
		name := z.String()
		if _, known := first[name]; !known {
			order = append(order, z)
			first[name], last[name] = e.Start, e.Start
		}
		if e.Start.Before(first[name]) {
			first[name] = e.Start
		}
		if e.Start.After(last[name]) {
			last[name] = e.Start
		}
	}
	for _, z := range order {
		writeZone(b, z, first[z.String()], last[z.String()].AddDate(zoneYears, 0, 0))
	}
}

func writeZone(b *strings.Builder, z *time.Location, from, to time.Time) {
	b.WriteString("BEGIN:VTIMEZONE\r\nTZID:" + z.String() + "\r\n")
	for at := from.In(z); ; {
		start, end := at.ZoneBounds()
		_, offset := at.Zone()
		before, onset := offset, time.Unix(0, 0).UTC()
		if !start.IsZero() {
			_, before = start.Add(-time.Second).Zone()
			onset = start.UTC().Add(time.Duration(before) * time.Second)
		}
		kind := "STANDARD"
		if at.IsDST() {
			kind = "DAYLIGHT"
		}
		b.WriteString("BEGIN:" + kind + "\r\nDTSTART:" + onset.Format(wallStamp) + "\r\nTZOFFSETFROM:" + utcOffset(before) + "\r\nTZOFFSETTO:" + utcOffset(offset) + "\r\nEND:" + kind + "\r\n")
		if end.IsZero() || end.After(to) {
			break
		}
		at = end
	}
	b.WriteString("END:VTIMEZONE\r\n")
}

func utcOffset(seconds int) string {
	sign := '+'
	if seconds < 0 {
		sign, seconds = '-', -seconds
	}
	out := fmt.Sprintf("%c%02d%02d", sign, seconds/3600, seconds/60%60)
	if s := seconds % 60; s != 0 {
		out += fmt.Sprintf("%02d", s)
	}
	return out
}

// untilLike gives the end of a rule the form of the event's start: a day for a whole day, else a time in UTC.
// MoveEnd moves the end of a rule along with a series, which would else lose its last time or get one more.
func MoveEnd(rule string, by time.Duration) string {
	r, err := ParseRule(rule)
	if err != nil || r.Until.IsZero() {
		return rule
	}
	layout := utcStamp
	if r.WholeDay {
		layout, by = dayStamp, by.Round(24*time.Hour)
	}
	parts := strings.Split(rule, ";")
	for i, p := range parts {
		if strings.HasPrefix(p, "UNTIL=") {
			parts[i] = "UNTIL=" + r.Until.Add(by).Format(layout)
		}
	}
	return strings.Join(parts, ";")
}

func untilLike(e Event, z *time.Location) string {
	r, err := ParseRule(e.RRule)
	if err != nil || r.Until.IsZero() || r.WholeDay == e.AllDay {
		return e.RRule
	}
	until := r.Until.Format(dayStamp)
	if !e.AllDay {
		if z == nil {
			z = time.UTC
		}
		y, m, d := r.Until.Date()
		until = time.Date(y, m, d, 23, 59, 59, 0, z).UTC().Format(utcStamp)
	}
	parts := strings.Split(e.RRule, ";")
	for i, p := range parts {
		if strings.HasPrefix(p, "UNTIL=") {
			parts[i] = "UNTIL=" + until
		}
	}
	return strings.Join(parts, ";")
}
