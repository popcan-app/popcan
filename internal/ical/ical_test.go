package ical

import (
	"errors"
	"strings"
	"testing"
	"time"
)

const sample = "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nX-WR-CALNAME:Family\r\nBEGIN:VTIMEZONE\r\nTZID:Europe/Berlin\r\nEND:VTIMEZONE\r\n" +
	"BEGIN:VEVENT\r\nUID:e1@example.com\r\nSUMMARY:Dentist\\, checkup\r\nLOCATION:Main St 1\r\nDTSTART;TZID=Europe/Berlin:20261207T090000\r\nDTEND;TZID=Europe/Berlin:20261207T093000\r\nEND:VEVENT\r\n" +
	"BEGIN:VEVENT\r\nUID:e2\r\nSUMMARY:Holiday\r\nDTSTART;VALUE=DATE:20261224\r\nEND:VEVENT\r\n" +
	"BEGIN:VEVENT\r\nUID:e3\r\nSUMMARY:Standup\r\nDTSTART:20261201T080000Z\r\nDURATION:PT15M\r\nRRULE:FREQ=WEEKLY;BYDAY=MO,WE,FR;COUNT=6\r\nBEGIN:VALARM\r\nTRIGGER:-PT5M\r\nEND:VALARM\r\nEND:VEVENT\r\n" +
	"BEGIN:VEVENT\r\nSUMMARY:No start\r\nEND:VEVENT\r\n" +
	"BEGIN:VEVENT\r\nUID:e5\r\nDTSTART:20261201T080000Z\r\nRRULE:FREQ=SECONDLY\r\nEND:VEVENT\r\n" +
	"END:VCALENDAR\r\n"

func zones(name string) (*time.Location, error) { return time.LoadLocation(name) }

func TestParse(t *testing.T) {
	cal, err := Parse([]byte(sample), zones)
	if err != nil {
		t.Fatal(err)
	}
	if cal.Name != "Family" || len(cal.Events) != 4 {
		t.Fatalf("%q %d", cal.Name, len(cal.Events))
	}
	e := cal.Events[0]
	if e.Title != "Dentist, checkup" || !e.Start.Equal(time.Date(2026, 12, 7, 8, 0, 0, 0, time.UTC)) || e.End.Sub(e.Start) != 30*time.Minute {
		t.Fatalf("%+v", e)
	}
	h := cal.Events[1]
	if !h.AllDay || h.End.Sub(h.Start) != 24*time.Hour {
		t.Fatalf("%+v", h)
	}
	s := cal.Events[2]
	if s.RRule == "" || s.End.Sub(s.Start) != 15*time.Minute {
		t.Fatalf("%+v", s)
	}
	if cal.Events[3].RRule != "" || cal.Events[3].Title != "Event" {
		t.Fatalf("unsupported rule kept: %+v", cal.Events[3])
	}
}

func TestOccurrences(t *testing.T) {
	start := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	tests := []struct {
		rule string
		from time.Time
		to   time.Time
		want []string
	}{
		{"FREQ=WEEKLY;BYDAY=MO,WE,FR;COUNT=6", start, start.AddDate(0, 1, 0), []string{"12-02", "12-04", "12-07", "12-09", "12-11", "12-14"}},
		{"FREQ=DAILY;INTERVAL=2", start.AddDate(0, 0, 3), start.AddDate(0, 0, 9), []string{"12-05", "12-07", "12-09"}},
		{"FREQ=DAILY;UNTIL=20261203T235959Z", start, start.AddDate(1, 0, 0), []string{"12-01", "12-02", "12-03"}},
		{"FREQ=MONTHLY;COUNT=3", start, start.AddDate(1, 0, 0), []string{"12-01", "01-01", "02-01"}},
		{"FREQ=YEARLY", start, start.AddDate(2, 0, 1), []string{"12-01", "12-01", "12-01"}},
	}
	for _, tt := range tests {
		r, err := ParseRule(tt.rule)
		if err != nil {
			t.Fatal(tt.rule, err)
		}
		var got []string
		for _, o := range r.Occurrences(start, tt.from, tt.to, time.Minute, 100) {
			got = append(got, o.Format("01-02"))
		}
		if strings.Join(got, ",") != strings.Join(tt.want, ",") {
			t.Errorf("%s: %v", tt.rule, got)
		}
	}
	jan31 := time.Date(2027, 1, 31, 9, 0, 0, 0, time.UTC)
	r, _ := ParseRule("FREQ=MONTHLY;COUNT=3")
	if got := r.Occurrences(jan31, jan31, jan31.AddDate(1, 0, 0), time.Hour, 10); len(got) != 3 || got[1].Month() != time.March || got[2].Month() != time.May {
		t.Fatalf("month skipping %v", got)
	}
	d, _ := ParseRule("FREQ=DAILY")
	if got := d.Occurrences(start, start, start.AddDate(10, 0, 0), time.Hour, 50); len(got) != 50 {
		t.Fatalf("limit %d", len(got))
	}
}

func TestBadRules(t *testing.T) {
	for _, s := range []string{"", "FREQ=SECONDLY", "FREQ=DAILY;BYDAY=MO", "FREQ=WEEKLY;BYDAY=XX", "FREQ=DAILY;INTERVAL=0", "FREQ=DAILY;BYMONTH=1", "FREQ=DAILY;UNTIL=x", strings.Repeat("A", 400)} {
		if _, err := ParseRule(s); err == nil {
			t.Errorf("%q accepted", s)
		}
	}
}

func TestDurations(t *testing.T) {
	for in, want := range map[string]time.Duration{"PT15M": 15 * time.Minute, "P3600S": time.Hour, "P1D": 24 * time.Hour, "P1W": 7 * 24 * time.Hour, "P1DT2H": 26 * time.Hour, "PT1H30M5S": time.Hour + 30*time.Minute + 5*time.Second} {
		if d, ok := ParseDuration(in); !ok || d != want {
			t.Errorf("%s: %v %v", in, d, ok)
		}
	}
	for _, in := range []string{"", "P", "PT", "15M", "PT5", "P1H", "PTM", "P99999999D"} {
		if _, ok := ParseDuration(in); ok {
			t.Errorf("%q accepted", in)
		}
	}
}

func TestLimitsAndRoundTrip(t *testing.T) {
	if _, err := Parse([]byte("BEGIN:VCALENDAR\nEND:VCALENDAR"), nil); !errors.Is(err, ErrEmpty) {
		t.Fatal(err)
	}
	if _, err := Parse([]byte(strings.Repeat("BEGIN:X\n", 10)), nil); !errors.Is(err, ErrTooLarge) {
		t.Fatal("depth")
	}
	if _, err := Parse([]byte(strings.Repeat("BEGIN:VEVENT\nDTSTART:20260101T000000Z\nEND:VEVENT\n", MaxEvents+1)), nil); !errors.Is(err, ErrTooLarge) {
		t.Fatal("events")
	}
	long := "BEGIN:VEVENT\nDTSTART;VALUE=DATE:20260101\nDTEND;VALUE=DATE:20300101\nEND:VEVENT\n"
	cal, _ := Parse([]byte(long), nil)
	if cal.Events[0].End.Sub(cal.Events[0].Start) != maxSpan {
		t.Fatal("span not capped")
	}
	orig, _ := Parse([]byte(sample), zones)
	again, err := Parse(Encode(orig, zones), nil)
	if err != nil || len(again.Events) != len(orig.Events) || again.Name != orig.Name {
		t.Fatal(err)
	}
	for i := range orig.Events {
		a, b := orig.Events[i], again.Events[i]
		if !a.Start.Equal(b.Start) || !a.End.Equal(b.End) || a.Title != b.Title || a.RRule != b.RRule || a.AllDay != b.AllDay {
			t.Fatalf("%+v\n%+v", a, b)
		}
	}
}

func FuzzParse(f *testing.F) {
	f.Add([]byte(sample))
	f.Add([]byte("BEGIN:VEVENT\nDTSTART;TZID=../../etc:20260101T000000\nRRULE:FREQ=DAILY;COUNT=1\nEND:VEVENT"))
	f.Fuzz(func(t *testing.T, b []byte) {
		cal, err := Parse(b, nil)
		if err != nil {
			return
		}
		from := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		for _, e := range cal.Events {
			if e.End.Before(e.Start) || e.End.Sub(e.Start) > maxSpan {
				t.Fatalf("%+v", e)
			}
			if e.RRule != "" {
				r, err := ParseRule(e.RRule)
				if err != nil {
					t.Fatal("stored rule does not parse")
				}
				_ = r.Occurrences(e.Start, from, from.AddDate(0, 1, 0), e.End.Sub(e.Start), 100)
			}
		}
	})
}

func FuzzRule(f *testing.F) {
	f.Add("FREQ=WEEKLY;BYDAY=MO,FR;INTERVAL=2;COUNT=5")
	f.Fuzz(func(t *testing.T, s string) {
		r, err := ParseRule(s)
		if err != nil {
			return
		}
		start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		got := r.Occurrences(start, start, start.AddDate(1, 0, 0), time.Hour, 50)
		if len(got) > 50 {
			t.Fatal("limit")
		}
	})
}

func TestRepeatsKeepTheirTimeOfDayAndTheirDays(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	at := func(s string, z *time.Location) time.Time {
		d, err := time.ParseInLocation("2006-01-02 15:04", s, z)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	for _, tt := range []struct {
		rule, start string
		want        string
	}{
		{"FREQ=WEEKLY;COUNT=3", "2027-03-18 14:00", "03-18 13:00,03-25 13:00,04-01 12:00"},
		{"FREQ=WEEKLY;BYDAY=TU;UNTIL=20270330", "2027-03-23 23:30", "03-23 22:30,03-30 21:30"},
		{"FREQ=WEEKLY;INTERVAL=2;BYDAY=SU,MO;COUNT=4", "2027-01-04 09:00", "01-04 08:00,01-10 08:00,01-18 08:00,01-24 08:00"},
		{"FREQ=WEEKLY;INTERVAL=2;WKST=SU;BYDAY=SU,MO;COUNT=4", "2027-01-04 09:00", "01-04 08:00,01-17 08:00,01-18 08:00,01-31 08:00"},
		{"FREQ=MONTHLY;BYDAY=2TU;COUNT=3", "2027-01-12 09:00", "01-12 08:00,02-09 08:00,03-09 08:00"},
		{"FREQ=MONTHLY;BYDAY=-1FR;COUNT=3", "2027-01-29 09:00", "01-29 08:00,02-26 08:00,03-26 08:00"},
		{"FREQ=MONTHLY;BYDAY=TU;BYSETPOS=2;COUNT=2", "2027-01-12 09:00", "01-12 08:00,02-09 08:00"},
		{"FREQ=MONTHLY;BYMONTHDAY=-1;COUNT=3", "2027-01-31 09:00", "01-31 08:00,02-28 08:00,03-31 07:00"},
		{"FREQ=YEARLY;BYMONTH=1;BYMONTHDAY=12;COUNT=2", "2027-01-12 09:00", "01-12 08:00,01-12 08:00"},
	} {
		r, err := ParseRule(tt.rule)
		if err != nil {
			t.Errorf("%s: %v", tt.rule, err)
			continue
		}
		start := at(tt.start, berlin)
		var got []string
		for _, o := range r.Occurrences(start, start, start.AddDate(3, 0, 0), time.Hour, 100) {
			got = append(got, o.UTC().Format("01-02 15:04"))
		}
		if strings.Join(got, ",") != tt.want {
			t.Errorf("%s: %v", tt.rule, got)
		}
	}
	for _, bad := range []string{"FREQ=WEEKLY;BYDAY=2TU", "FREQ=MONTHLY;BYDAY=TU", "FREQ=DAILY;BYMONTH=3", "FREQ=MONTHLY;BYDAY=9TU", "FREQ=MONTHLY;BYMONTHDAY=0", "FREQ=MONTHLY;BYSETPOS=1", "FREQ=WEEKLY;WKST=XX"} {
		if _, err := ParseRule(bad); err == nil {
			t.Errorf("%s is taken", bad)
		}
	}
}

func TestARepeatingEventKeepsItsZoneInAFile(t *testing.T) {
	in := "BEGIN:VEVENT\r\nUID:a\r\nSUMMARY:A\r\nDTSTART;TZID=Europe/Berlin:20270318T140000\r\nDTEND;TZID=Europe/Berlin:20270318T150000\r\nRRULE:FREQ=WEEKLY\r\nEND:VEVENT\r\n"
	cal, err := Parse([]byte(in), zones)
	if err != nil || cal.Events[0].Zone != "Europe/Berlin" || cal.Events[0].Start.Location() != time.UTC {
		t.Fatalf("%+v %v", cal, err)
	}
	again, err := Parse(Encode(cal, zones), zones)
	if err != nil || again.Events[0] != cal.Events[0] {
		t.Fatalf("%+v %v", again, err)
	}
}
