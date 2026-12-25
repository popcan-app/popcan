package ical

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func written(e Event) []string {
	return strings.Split(strings.TrimSuffix(string(Encode(Calendar{Events: []Event{e}}, zones)), "\r\n"), "\r\n")
}

func TestAnEventHasWhatTheFormatRequires(t *testing.T) {
	start := time.Date(2027, 3, 18, 13, 0, 0, 0, time.UTC)
	got := written(Event{UID: "a", Title: "A", Start: start, End: start.Add(time.Hour), Changed: time.Date(2026, 12, 25, 6, 5, 4, 0, time.UTC)})
	want := []string{"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//Popcan//Calendar//EN", "BEGIN:VEVENT", "UID:a", "DTSTAMP:20261225T060504Z", "DTSTART:20270318T130000Z", "DTEND:20270318T140000Z", "SUMMARY:A", "END:VEVENT", "END:VCALENDAR"}
	if !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
	for _, e := range []Event{{UID: "a", Start: start, End: start}, {UID: "a", Start: start, End: start, AllDay: true}} {
		if s := strings.Join(written(e), "\n"); strings.Contains(s, "DTEND") || !strings.Contains(s, "\nDTSTAMP:20270318T130000Z\n") {
			t.Errorf("an end that is not later than the start: %s", s)
		}
	}
}

func TestAZoneAnEventNamesIsInTheFile(t *testing.T) {
	start := time.Date(2027, 3, 18, 13, 0, 0, 0, time.UTC)
	got := strings.Join(written(Event{UID: "a", Start: start, End: start.Add(time.Hour), RRule: "FREQ=WEEKLY", Zone: "Europe/Berlin"}), "\n")
	for _, part := range []string{
		"BEGIN:VTIMEZONE\nTZID:Europe/Berlin\nBEGIN:STANDARD\nDTSTART:20261025T030000\nTZOFFSETFROM:+0200\nTZOFFSETTO:+0100\nEND:STANDARD\n",
		"BEGIN:DAYLIGHT\nDTSTART:20270328T020000\nTZOFFSETFROM:+0100\nTZOFFSETTO:+0200\nEND:DAYLIGHT\n",
		"END:VTIMEZONE\nBEGIN:VEVENT\n", "\nDTSTART;TZID=Europe/Berlin:20270318T140000\n",
	} {
		if !strings.Contains(got, part) {
			t.Errorf("no %q in %.900s", part, got)
		}
	}
	if n := strings.Count(got, "BEGIN:DAYLIGHT"); n != zoneYears {
		t.Errorf("%d summers", n)
	}
}

func TestAZoneWithoutChangesHasOneOffset(t *testing.T) {
	var b strings.Builder
	at := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	writeZone(&b, time.FixedZone("Test/Fixed", -(3*3600+30*60)), at, at.AddDate(zoneYears, 0, 0))
	if got := b.String(); got != "BEGIN:VTIMEZONE\r\nTZID:Test/Fixed\r\nBEGIN:STANDARD\r\nDTSTART:19700101T000000\r\nTZOFFSETFROM:-0330\r\nTZOFFSETTO:-0330\r\nEND:STANDARD\r\nEND:VTIMEZONE\r\n" {
		t.Errorf("%q", got)
	}
}

func TestTheEndOfARuleHasTheFormOfTheStart(t *testing.T) {
	start := time.Date(2027, 3, 18, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		e    Event
		want string
	}{
		{Event{AllDay: true, RRule: "FREQ=DAILY;UNTIL=20270320T120000Z"}, "RRULE:FREQ=DAILY;UNTIL=20270320"},
		{Event{RRule: "FREQ=DAILY;UNTIL=20270320;INTERVAL=2"}, "RRULE:FREQ=DAILY;UNTIL=20270320T235959Z;INTERVAL=2"},
		{Event{RRule: "FREQ=DAILY;UNTIL=20270320", Zone: "Europe/Berlin"}, "RRULE:FREQ=DAILY;UNTIL=20270320T225959Z"},
		{Event{RRule: "FREQ=DAILY;UNTIL=20270320T120000Z"}, "RRULE:FREQ=DAILY;UNTIL=20270320T120000Z"},
		{Event{RRule: "FREQ=DAILY"}, "RRULE:FREQ=DAILY"},
	} {
		tc.e.UID, tc.e.Start, tc.e.End = "a", start, start.Add(24*time.Hour)
		if got := written(tc.e); !slices.Contains(got, tc.want) {
			t.Errorf("%s: %q", tc.want, got[len(got)-5:])
		}
	}
}
