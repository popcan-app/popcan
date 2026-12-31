package ical

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

var made = time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)

func sampleFile(t testing.TB, name string) (File, string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name+".ics"))
	if err != nil {
		t.Fatal(err)
	}
	f, err := Read(b, zones, 1<<30)
	if err != nil {
		t.Fatal(err)
	}
	return f, strings.ReplaceAll(string(b), "\n", "\r\n")
}

func object(t testing.TB, file, uid string) (*Object, Series) {
	t.Helper()
	f, _ := sampleFile(t, file)
	for _, o := range f.Objects {
		if strings.Contains(o.UID(), uid) {
			again, err := Open(o.Bytes(), zones)
			if err != nil {
				t.Fatal(err)
			}
			s, err := again.Series()
			if err != nil {
				t.Fatal(err)
			}
			return again, s
		}
	}
	t.Fatal("no such event")
	return nil, Series{}
}

// differs are the lines only one of two texts has, without the stamps of the change.
func differs(a, b string) (gone, come []string) {
	x, y := strings.SplitAfter(a, "\r\n"), strings.SplitAfter(b, "\r\n")
	stamp := func(l string) bool { return strings.HasPrefix(l, "DTSTAMP") || strings.HasPrefix(l, "LAST-MODIFIED") }
	only := func(x, y []string) []string {
		count := map[string]int{}
		for _, l := range y {
			count[l]++
		}
		var out []string
		for _, l := range x {
			if count[l]--; count[l] < 0 && !stamp(l) {
				out = append(out, strings.TrimSuffix(l, "\r\n"))
			}
		}
		return out
	}
	return only(x, y), only(y, x)
}

func blocks(text, name string) []string {
	var out []string
	for _, p := range strings.Split(text, "BEGIN:"+name+"\r\n")[1:] {
		body, _, _ := strings.Cut(p, "END:"+name+"\r\n")
		out = append(out, body)
	}
	slices.Sort(out)
	return out
}

var programs = []string{"google", "apple", "outlook", "nextcloud", "thunderbird"}

func TestAFileComesBackAsItWas(t *testing.T) {
	t.Parallel()
	for _, name := range programs {
		f, want := sampleFile(t, name)
		var j Join
		for _, o := range f.Objects {
			kept, err := Open(o.Bytes(), zones)
			if err != nil {
				t.Fatal(name, err)
			}
			if !bytes.Equal(kept.Bytes(), o.Bytes()) {
				t.Errorf("%s: an object changes when it is read again", name)
			}
			j.Add(kept)
		}
		got := string(j.Bytes(f.Name))
		for _, b := range []string{"VEVENT", "VTIMEZONE"} {
			if !slices.Equal(blocks(got, b), blocks(want, b)) {
				t.Errorf("%s: other %s\n%s", name, b, got)
			}
		}
		gone, come := differs(want, got)
		gone = slices.DeleteFunc(gone, func(l string) bool { return l == "METHOD:PUBLISH" })
		come = slices.DeleteFunc(come, func(l string) bool { return l == "X-WR-CALNAME:" })
		if len(gone)+len(come) > 0 || f.Skipped != 0 {
			t.Errorf("%s: gone %q, come %q, skipped %d", name, gone, come, f.Skipped)
		}
	}
}

func TestOneFieldChangesOneLine(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		file, uid  string
		change     func(*Event)
		gone, come []string
	}{
		{"google", "5q1", func(e *Event) { e.Location = "Room 7; east" }, []string{"LOCATION:Room 2"}, []string{`LOCATION:Room 7\; east`}},
		{"google", "5q1", func(e *Event) { e.Title = "Planning" }, []string{"SUMMARY:Weekly planning", "SUMMARY:Weekly planning"}, []string{"SUMMARY:Planning", "SUMMARY:Planning"}},
		{"google", "holiday", func(e *Event) { e.Note = "Free" }, nil, []string{"DESCRIPTION:Free"}},
		{"apple", "A002", func(e *Event) { e.End = e.End.AddDate(0, 0, 1) }, []string{"DTEND;VALUE=DATE:20270408"}, []string{"DTEND;VALUE=DATE:20270409"}},
		{"outlook", "0001", func(e *Event) { e.Title = "Review" }, []string{"SUMMARY;LANGUAGE=en-us:Draft review"}, []string{"SUMMARY;LANGUAGE=en-us:Review"}},
		{
			"outlook", "0001", func(e *Event) { e.Start, e.End = e.Start.Add(time.Hour), e.End.Add(time.Hour) },
			[]string{`DTEND;TZID="W. Europe Standard Time":20270610T113000`, `DTSTART;TZID="W. Europe Standard Time":20270610T103000`},
			[]string{`DTEND;TZID="W. Europe Standard Time":20270610T123000`, `DTSTART;TZID="W. Europe Standard Time":20270610T113000`},
		},
		{
			"outlook", "0002", func(e *Event) { e.Start = e.Start.Add(30 * time.Minute) },
			[]string{`DTSTART;TZID="Customized Time Zone":20270610T103000`},
			[]string{`DTSTART;TZID="Customized Time Zone":20270610T110000`},
		},
		{"nextcloud", "666", func(e *Event) { e.End = e.End.Add(30 * time.Minute) }, []string{"DURATION:PT45M"}, []string{"DURATION:PT1H15M"}},
		{"nextcloud", "666", func(e *Event) { e.Title = "Pay day" }, []string{"SUMMARY:Last working day"}, []string{"SUMMARY:Pay day"}},
		{"thunderbird", "aaa", func(e *Event) { e.Location = "New hall" }, []string{`LOCATION;ALTREP="https://maps.example.com/hall":Old hall`}, []string{"LOCATION:New hall"}},
		{"thunderbird", "aaa", func(e *Event) { e.RRule = "FREQ=MONTHLY;BYDAY=3WE" }, []string{"RRULE:FREQ=MONTHLY;BYDAY=2WE"}, []string{"RRULE:FREQ=MONTHLY;BYDAY=3WE"}},
	} {
		o, s := object(t, tt.file, tt.uid)
		before := string(o.Bytes())
		now := s.Event
		tt.change(&now)
		if err := o.Set(s.Event, now, made); err != nil {
			t.Fatal(err)
		}
		gone, come := differs(before, string(o.Bytes()))
		if !slices.Equal(gone, tt.gone) || !slices.Equal(come, tt.come) {
			t.Errorf("%s: gone %q come %q", tt.file, gone, come)
		}
		again, err := Open(o.Bytes(), zones)
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := again.Series(); got.Event != now {
			t.Errorf("%s: read back %+v, want %+v", tt.file, got.Event, now)
		}
	}
}

func TestWordsInAnotherFormGoWithTheOldText(t *testing.T) {
	t.Parallel()
	o, s := object(t, "outlook", "0001")
	now := s.Event
	now.Note = "Read it"
	_ = o.Set(s.Event, now, made)
	if strings.Contains(string(o.Bytes()), "X-ALT-DESC") {
		t.Error("Outlook would still show the old text")
	}
	o, s = object(t, "apple", "A001")
	now = s.Event
	now.Location = "Lake"
	_ = o.Set(s.Event, now, made)
	if got := string(o.Bytes()); strings.Contains(got, "STRUCTURED-LOCATION") || !strings.Contains(got, "LOCATION:Other Pool") {
		t.Error("the old place stays on the map, or a time with a place of its own lost it")
	}
}

func times(s Series) string {
	var out []string
	for _, t := range s.Times {
		out = append(out, t.At.Format("0102T1504")+">"+t.Start.Format("0102T1504")+" "+t.Title)
	}
	return strings.Join(out, ", ")
}

func skips(s Series) string {
	var out []string
	for _, t := range s.Skips {
		out = append(out, t.Format("0102T1504"))
	}
	return strings.Join(out, " ")
}

func TestASeriesHasItsExceptions(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		file, uid, times, skips string
		odd, listed             bool
	}{
		{"google", "5q1", "0125T0800>0126T1300 Weekly planning", "0118T0800 0125T0800", false, false},
		{"apple", "A001", "0202T2300>0203T0000 Swimming with Ada", "0119T2300 0126T2300 0202T2300", false, false},
		{"nextcloud", "111", "0220T0800>0220T0800 Medicine, 0221T0800>0221T0800 Medicine", "0203T0600 0220T0800 0221T0800", false, false},
		{"nextcloud", "666", "0129T1400>0129T1400 Last working day", "", true, true},
		{"thunderbird", "aaa", "", "0210T1800 0310T1800", false, false},
	} {
		if _, s := object(t, tt.file, tt.uid); times(s) != tt.times || skips(s) != tt.skips || s.Odd != tt.odd || s.Listed != tt.listed {
			t.Errorf("%s: times %q skips %q odd %v listed %v", tt.file, times(s), skips(s), s.Odd, s.Listed)
		}
	}
}

func TestZonesOfOtherPrograms(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ file, uid, start, zone string }{
		{"outlook", "0001", "2027-06-10 08:30", "Europe/Berlin"},
		{"outlook", "0002", "2027-06-10 14:30", ""},
		{"thunderbird", "aaa", "2027-01-13 18:00", "Europe/Paris"},
	} {
		if _, s := object(t, tt.file, tt.uid); !s.Start.Equal(when(t, tt.start, "UTC")) || s.Zone != tt.zone {
			t.Errorf("%s: %v %q", tt.file, s.Start, s.Zone)
		}
	}
	for name, zone := range windowsZones() {
		if _, err := time.LoadLocation(zone); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAlarmsAndPeople(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		file, uid string
		alarms    []Alarm
		people    []Person
	}{
		{"google", "5q1", []Alarm{{Before: 10 * time.Minute}, {Before: 24 * time.Hour, Email: true}}, []Person{
			{Name: "Mara Example", Address: "mara@example.com", Organizer: true, Answer: AnswerYes},
			{Name: "Jon Sample", Address: "jon@example.org", Optional: true, Answer: AnswerWaiting},
		}},
		{"apple", "A001", []Alarm{{Before: 30 * time.Minute}}, nil},
		{"outlook", "0001", []Alarm{{Before: 15 * time.Minute}}, []Person{
			{Name: "Example, Rita", Address: "rita@example.com", Answer: AnswerWaiting},
			{Name: "Meeting Room 4", Address: "room4@example.com", Answer: AnswerWaiting},
			{Name: "Sam Sample", Address: "sam@example.com", Organizer: true},
		}},
		{"nextcloud", "111", []Alarm{{}, {Before: 5 * time.Minute, FromEnd: true}}, nil},
		{"thunderbird", "aaa", []Alarm{{Before: 26 * time.Hour}, {At: when(t, "2027-01-12 17:00", "UTC")}}, nil},
	} {
		o, _ := object(t, tt.file, tt.uid)
		if d := o.Detail(nil); !slices.Equal(d.Alarms, tt.alarms) || !slices.Equal(d.People, tt.people) {
			t.Errorf("%s: %+v", tt.file, d)
		}
	}
	o, _ := object(t, "google", "5q1")
	at := when(t, "2027-01-25 09:00", "Europe/Berlin")
	if d := o.Detail(&at); len(d.Alarms) != 0 || len(d.People) != 1 {
		t.Errorf("a changed time has its own: %+v", d)
	}
}

func TestOneTimeOfASeriesChanges(t *testing.T) {
	t.Parallel()
	o, s := object(t, "google", "5q1")
	before := string(o.Bytes())
	at := when(t, "2027-02-01 09:00", "Europe/Berlin")
	old := s.Event
	old.Start, old.End = at, at.Add(30*time.Minute)
	now := old
	now.Title, now.Start, now.End = "Budget", at.Add(26*time.Hour), at.Add(28*time.Hour)
	if err := o.SetOne(at, old, now, made); err != nil {
		t.Fatal(err)
	}
	after := string(o.Bytes())
	gone, _ := differs(before, after)
	if len(gone) != 0 {
		t.Errorf("the series lost %q", gone)
	}
	one := blocks(after, "VEVENT")
	i := slices.IndexFunc(one, func(b string) bool { return strings.Contains(b, "SUMMARY:Budget\r\n") })
	if i < 0 {
		t.Fatal(after)
	}
	for _, want := range []string{
		"RECURRENCE-ID;TZID=Europe/Berlin:20270201T090000\r\n", "DTSTART;TZID=Europe/Berlin:20270202T110000\r\n", "DTEND;TZID=Europe/Berlin:20270202T130000\r\n",
		"TRIGGER:-P0DT0H10M0S\r\n", "jon@example.org", "X-GOOGLE-CONFERENCE:", "ATTACH;",
	} {
		if !strings.Contains(one[i], want) {
			t.Errorf("no %q in %s", want, one[i])
		}
	}
	if strings.Contains(one[i], "RRULE") || strings.Contains(one[i], "EXDATE") {
		t.Error("one time repeats by itself")
	}
	again, _ := Open(o.Bytes(), zones)
	if s, _ := again.Series(); times(s) != "0125T0800>0126T1300 Weekly planning, 0201T0800>0202T1000 Budget" {
		t.Error(times(s))
	}
	if !o.Cut(at, made) || strings.Contains(string(o.Bytes()), "Budget") || !strings.Contains(string(o.Bytes()), "EXDATE;TZID=Europe/Berlin:20270201T090000\r\n") {
		t.Errorf("one time was not taken out: %s", o.Bytes())
	}
}

func TestExceptionsMoveWithTheirSeries(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name, file, uid string
		change          func(*Event)
		times, skips    string
	}{
		{"an hour later", "google", "5q1", func(e *Event) { e.Start, e.End = e.Start.Add(time.Hour), e.End.Add(time.Hour) }, "0125T0900>0126T1300 Weekly planning", "0118T0900 0125T0900"},
		{"two days on without a named day", "apple", "A001", func(e *Event) { e.Start, e.End = e.Start.AddDate(0, 0, 2), e.End.AddDate(0, 0, 2) }, "0204T2300>0203T0000 Swimming with Ada", "0121T2300 0128T2300 0204T2300"},
		{"a week on", "apple", "A001", func(e *Event) { e.Start, e.End = e.Start.AddDate(0, 0, 7), e.End.AddDate(0, 0, 7) }, "0202T2300>0203T0000 Swimming with Ada", "0119T2300 0126T2300 0202T2300"},
		{"a day on every day", "nextcloud", "111", func(e *Event) { e.Start, e.End = e.Start.AddDate(0, 0, 1), e.End.AddDate(0, 0, 1) }, "0220T0800>0220T0800 Medicine, 0221T0800>0221T0800 Medicine", "0203T0600 0220T0800 0221T0800"},
		{"in another zone", "google", "5q1", func(e *Event) { e.Zone = "America/New_York" }, "0125T0800>0126T1300 Weekly planning", "0118T0800 0125T0800"},
		{"whole days", "google", "5q1", func(e *Event) {
			e.Start, e.End, e.AllDay, e.Zone = time.Date(2027, 1, 4, 0, 0, 0, 0, time.UTC), time.Date(2027, 1, 5, 0, 0, 0, 0, time.UTC), true, ""
		}, "0125T0000>0126T1300 Weekly planning", "0118T0000 0125T0000"},
		{"no longer", "google", "5q1", func(e *Event) { e.RRule = "" }, "", ""},
	} {
		o, s := object(t, tt.file, tt.uid)
		now := s.Event
		tt.change(&now)
		if err := o.Set(s.Event, now, made); err != nil {
			t.Fatal(err)
		}
		again, err := Open(o.Bytes(), zones)
		if err != nil {
			t.Fatal(err)
		}
		got, _ := again.Series()
		if times(got) != tt.times || skips(got) != tt.skips || got.Event != now {
			t.Errorf("%s: times %q skips %q\n%+v\n%s", tt.name, times(got), skips(got), got.Event, o.Bytes())
		}
	}
}

func TestATimeThatWasNotMovedFollows(t *testing.T) {
	t.Parallel()
	o, s := object(t, "google", "5q1")
	at := when(t, "2027-02-01 09:00", "Europe/Berlin")
	old := s.Event
	old.Start, old.End = at, at.Add(30*time.Minute)
	now := old
	now.Title = "Budget"
	_ = o.SetOne(at, old, now, made)
	all := s.Event
	all.Start, all.End = all.Start.Add(time.Hour), all.End.Add(2*time.Hour)
	_ = o.Set(s.Event, all, made)
	again, _ := Open(o.Bytes(), zones)
	got, _ := again.Series()
	if want := "0125T0900>0126T1300 Weekly planning, 0201T0900>0201T0900 Budget"; times(got) != want || got.Times[1].End.Sub(got.Times[1].Start) != 90*time.Minute {
		t.Error(times(got))
	}
}

func TestAnInvitationToOneTimeAlone(t *testing.T) {
	t.Parallel()
	f, err := Read([]byte("BEGIN:VCALENDAR\nBEGIN:VEVENT\nUID:a\nRECURRENCE-ID:20270201T090000Z\nDTSTART:20270201T100000Z\nDTEND:20270201T110000Z\nSUMMARY:Guest\nEND:VEVENT\nEND:VCALENDAR\n"), zones, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	o := f.Objects[0]
	s, _ := o.Series()
	if !s.Listed || times(s) != "0201T0900>0201T1000 Guest" {
		t.Fatalf("%+v", s)
	}
	if o.Cut(s.Times[0].At, made) {
		t.Error("nothing is left of it")
	}
}

func TestTwoClocksWithOneNameStayApart(t *testing.T) {
	t.Parallel()
	file := func(uid, offset string) string {
		return "BEGIN:VCALENDAR\nBEGIN:VTIMEZONE\nTZID:Mine\nBEGIN:STANDARD\nDTSTART:19700101T000000\nTZOFFSETFROM:" + offset + "\nTZOFFSETTO:" + offset + "\nEND:STANDARD\nEND:VTIMEZONE\nBEGIN:VEVENT\nUID:" + uid + "\nDTSTART;TZID=Mine:20270201T090000\nEND:VEVENT\nEND:VCALENDAR\n"
	}
	var j Join
	for _, s := range []string{file("a", "+0100"), file("b", "+0500"), file("c", "+0100")} {
		f, err := Read([]byte(s), zones, 1<<20)
		if err != nil {
			t.Fatal(err)
		}
		j.Add(f.Objects[0])
	}
	cal, err := Parse(j.Bytes("x"), zones)
	if err != nil || cal.Events[0].Start.Hour() != 8 || cal.Events[1].Start.Hour() != 4 || cal.Events[2].Start.Hour() != 8 {
		t.Fatalf("%+v %v\n%s", cal.Events, err, j.Bytes("x"))
	}
}

func TestWhatIsNotTakenIsCounted(t *testing.T) {
	t.Parallel()
	one := "BEGIN:VEVENT\nUID:a\nDTSTART:20270201T090000Z\nSUMMARY:A\nEND:VEVENT\n"
	for name, tt := range map[string]struct {
		in      string
		skipped int
	}{
		"no start":         {one + "BEGIN:VEVENT\nUID:b\nEND:VEVENT\n", 1},
		"a task":           {one + "BEGIN:VTODO\nUID:b\nEND:VTODO\n", 1},
		"cut off":          {one + "BEGIN:VEVENT\nUID:b\nDTSTART:20270201T090000Z\n", 1},
		"the same twice":   {one + one, 0},
		"two with one UID": {one + strings.Replace(one, "SUMMARY:A", "SUMMARY:B", 1), 1},
		"too large":        {one + "BEGIN:VEVENT\nUID:b\nDTSTART:20270201T090000Z\n" + strings.Repeat("X-A:"+strings.Repeat("x", 1000)+"\n", 1100) + "END:VEVENT\n", 1},
	} {
		f, err := Read([]byte("BEGIN:VCALENDAR\n"+tt.in+"END:VCALENDAR\n"), zones, 1<<30)
		if err != nil || f.Skipped != tt.skipped || len(f.Objects) != 1 {
			t.Errorf("%s: %v skipped %d of %d", name, err, f.Skipped, len(f.Objects))
		}
	}
}

func TestAHostileFileStaysSmall(t *testing.T) {
	t.Parallel()
	zone := "BEGIN:VTIMEZONE\nTZID:Big\nX-A:" + strings.Repeat("x", 900_000) + "\nEND:VTIMEZONE\n"
	var many strings.Builder
	for i := range 3000 {
		many.WriteString("BEGIN:VEVENT\nUID:" + strings.Repeat("u", i%200) + string(rune('a'+i%26)) + "\nDTSTART;TZID=Big:20270201T090000\nEND:VEVENT\n")
	}
	began := time.Now()
	if _, err := Read([]byte("BEGIN:VCALENDAR\n"+zone+many.String()+"END:VCALENDAR\n"), zones, 64<<20); !errors.Is(err, ErrTooLarge) {
		t.Error("one zone was copied into every event:", err)
	}
	dates := strings.TrimSuffix(strings.Repeat("20270201T090000Z,20270202T090000Z,", 28_000), ",")
	f, err := Read([]byte("BEGIN:VCALENDAR\nBEGIN:VEVENT\nUID:a\nDTSTART:20270101T090000Z\nRRULE:FREQ=DAILY\nEXDATE:"+dates+"\nRDATE:20270301T100000Z\nEND:VEVENT\nEND:VCALENDAR\n"), zones, 64<<20)
	if err != nil {
		t.Fatal(err)
	}
	s, _ := f.Objects[0].Series()
	now := s.Event
	now.Start, now.End = now.Start.Add(time.Hour), now.End.Add(time.Hour)
	if err := f.Objects[0].Set(s.Event, now, made); err != nil || len(s.Skips) > MaxSkips {
		t.Error(err, len(s.Skips))
	}
	if took := time.Since(began); took > 10*time.Second {
		t.Errorf("took %v", took)
	}
}

func FuzzRead(f *testing.F) {
	for _, name := range programs {
		b, err := os.ReadFile(filepath.Join("testdata", name+".ics"))
		if err != nil {
			f.Fatal(err)
		}
		f.Add(b, int64(3600))
	}
	f.Add([]byte("BEGIN:VEVENT\nDTSTART;TZID=../../etc:20260101T000000\nRRULE:FREQ=DAILY;COUNT=1\nEND:VEVENT"), int64(86400))
	f.Add([]byte("BEGIN:VEVENT\nDTSTART:20260101T000000\nRDATE;VALUE=PERIOD:20260102T000000/PT1H,20260103T000000/20260103T020000\nRECURRENCE-ID:1\nEND:VEVENT"), int64(-1))
	f.Fuzz(func(t *testing.T, b []byte, by int64) {
		file, err := Read(b, zones, 1<<24)
		if err != nil {
			return
		}
		by %= 40 * 86400
		for _, o := range file.Objects[:min(len(file.Objects), 20)] {
			raw := o.Bytes()
			kept, err := Open(raw, zones)
			if err != nil {
				t.Fatalf("a kept object does not open: %v", err)
			}
			if !bytes.Equal(kept.Bytes(), raw) {
				t.Fatal("an object changes when it is read")
			}
			s, err := kept.Series()
			if err != nil {
				t.Fatal(err)
			}
			if s.End.Before(s.Start) || s.End.Sub(s.Start) > maxSpan || len(s.Times) > MaxTimes || len(s.Skips) > MaxSkips {
				t.Fatalf("%+v", s.Event)
			}
			kept.Detail(nil)
			now := s.Event
			now.Title = "Changed"
			now.Start, now.End = now.Start.Add(time.Duration(by)*time.Second), now.End.Add(time.Duration(by)*time.Second)
			if !sane(now.Start) || now.AllDay && by%86400 != 0 {
				now.Start, now.End = s.Start, s.End
			}
			if err := kept.Set(s.Event, now, made); err != nil {
				t.Fatal(err)
			}
			again, err := Open(kept.Bytes(), zones)
			if err != nil {
				if errors.Is(err, ErrTooLarge) {
					return
				}
				t.Fatal(err)
			}
			got, err := again.Series()
			if err != nil {
				t.Fatal(err)
			}
			if got.Title != "Changed" || !s.Listed && !got.Start.Equal(now.Start) && now.Start.Year() > 1971 {
				t.Fatalf("%+v\nwant %+v\n%s", got.Event, now, kept.Bytes())
			}
			var j Join
			j.Add(again)
			if _, err := Read(j.Bytes("x"), zones, 1<<24); err != nil && !errors.Is(err, ErrTooLarge) {
				t.Fatal(err)
			}
		}
	})
}
