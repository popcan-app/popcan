package ical

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func crlf(s string) []byte {
	return []byte(strings.ReplaceAll("BEGIN:VCALENDAR\nVERSION:2.0\nPRODID:x\n"+s+"END:VCALENDAR\n", "\n", "\r\n"))
}

func TestAZoneOfTheFileHoldsForEveryEvent(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	b.WriteString("BEGIN:VTIMEZONE\nTZID:Customized\nBEGIN:STANDARD\nDTSTART:16010101T030000\nTZOFFSETFROM:+0200\nTZOFFSETTO:+0100\nRRULE:FREQ=YEARLY;BYDAY=-1SU;BYMONTH=10\nEND:STANDARD\n" +
		"BEGIN:DAYLIGHT\nDTSTART:16010101T020000\nTZOFFSETFROM:+0100\nTZOFFSETTO:+0200\nRRULE:FREQ=YEARLY;BYDAY=-1SU;BYMONTH=3\nEND:DAYLIGHT\nEND:VTIMEZONE\n")
	for i := range MaxEvents - 1 {
		fmt.Fprintf(&b, "BEGIN:VEVENT\nUID:%d\nDTSTART;TZID=Customized:20270704T190000\nDTEND;TZID=Customized:20270704T200000\nEND:VEVENT\n", i)
	}
	f, err := Read(crlf(b.String()), zones, 64<<20)
	if err != nil || len(f.Objects) != MaxEvents-1 {
		t.Fatal(len(f.Objects), err)
	}
	for i, o := range f.Objects {
		if s, err := o.Series(); err != nil || s.Start.Format("15:04")+"-"+s.End.Format("15:04") != "17:00-18:00" {
			t.Fatal(i, s.Start, s.End, err)
		}
	}
}

func TestTheEndOfARuleMovesWithItsSeries(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		rule, want string
		by         time.Duration
	}{
		{"FREQ=WEEKLY;UNTIL=20270118T190000Z", "FREQ=WEEKLY;UNTIL=20270118T200000Z", time.Hour},
		{"FREQ=DAILY;UNTIL=20270118;INTERVAL=2", "FREQ=DAILY;UNTIL=20270119;INTERVAL=2", 24 * time.Hour},
		{"FREQ=DAILY;UNTIL=20270118", "FREQ=DAILY;UNTIL=20270118", time.Hour},
		{"FREQ=DAILY;COUNT=3", "FREQ=DAILY;COUNT=3", time.Hour},
		{"", "", time.Hour},
	} {
		if got := MoveEnd(c.rule, c.by); got != c.want {
			t.Errorf("%s became %s", c.rule, got)
		}
	}
}

func TestASeriesWithoutATimeIsEmpty(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		lines string
		want  bool
	}{
		{"RRULE:FREQ=DAILY;COUNT=2\nEXDATE:20270104T190000Z,20270105T190000Z\n", true},
		{"RRULE:FREQ=DAILY;COUNT=3\nEXDATE:20270104T190000Z,20270105T190000Z\n", false},
		{"RRULE:FREQ=DAILY\nEXDATE:20270104T190000Z\n", false},
		{"RRULE:FREQ=DAILY;COUNT=1\nEXDATE:20270104T190000Z\nRDATE:20270109T190000Z\n", false},
		{"RDATE:20270105T190000Z\nEXDATE:20270104T190000Z,20270105T190000Z\n", true},
		{"", false},
	} {
		f, err := Read(crlf("BEGIN:VEVENT\nUID:a\nDTSTART:20270104T190000Z\n"+c.lines+"END:VEVENT\n"), zones, 1<<20)
		if err != nil {
			t.Fatal(err)
		}
		if s, err := f.Objects[0].Series(); err != nil || s.Empty() != c.want {
			t.Errorf("%q: %v %v", c.lines, s.Empty(), err)
		}
	}
}
