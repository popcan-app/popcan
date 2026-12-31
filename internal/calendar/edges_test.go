package calendar

import (
	"strings"
	"testing"
)

func file(s string) []byte {
	return []byte(strings.ReplaceAll("BEGIN:VCALENDAR\nVERSION:2.0\n"+s+"END:VCALENDAR\n", "\n", "\r\n"))
}

const choir = "BEGIN:VEVENT\nUID:choir\nDTSTART:20270104T190000Z\nDTEND:20270104T200000Z\nRRULE:FREQ=WEEKLY;COUNT=3\nSUMMARY:Choir\nX-ROOM:7\nEND:VEVENT\n"

func TestAnInvitationToOneTimeKeepsTheSeries(t *testing.T) {
	t.Parallel()
	s := svc(t)
	take := func(text string) {
		t.Helper()
		if _, err := s.Import(t.Context(), file(text), "Work"); err != nil {
			t.Fatal(err)
		}
	}
	take(choir)
	const one = "BEGIN:VEVENT\nUID:choir\nRECURRENCE-ID:20270111T190000Z\nDTSTART:20270111T210000Z\nDTEND:20270111T220000Z\nSUMMARY:Choir late\nEND:VEVENT\n"
	for range 2 {
		take(one)
		if got := starts(find(t, s, "2027-01-01 00:00", "2027-03-01 00:00", "Choir")); got != "0104T1900 0111T2100 0118T1900" {
			t.Fatal(got)
		}
	}
	take(strings.ReplaceAll(one, "T210000Z", "T213000Z"))
	all := find(t, s, "2027-01-01 00:00", "2027-03-01 00:00", "Choir")
	if got := starts(all); got != "0104T1900 0111T2130 0118T1900" {
		t.Fatal(got)
	}
	if raw, _, err := s.Object(t.Context(), all[0].EventID); err != nil || !strings.Contains(string(raw), "X-ROOM:7") || strings.Count(string(raw), "BEGIN:VEVENT") != 2 {
		t.Errorf("%s %v", raw, err)
	}
}

func TestTheLastTimeOfASeriesTakesTheSeriesWithIt(t *testing.T) {
	t.Parallel()
	s := svc(t)
	if _, err := s.Import(t.Context(), file(choir), ""); err != nil {
		t.Fatal(err)
	}
	for left := 3; left > 0; left-- {
		all := find(t, s, "2027-01-01 00:00", "2027-03-01 00:00", "Choir")
		if len(all) != left || s.Count(t.Context()) != 1 {
			t.Fatal(left, len(all), s.Count(t.Context()))
		}
		if err := s.Delete(t.Context(), all[0].ID); err != nil {
			t.Fatal(err)
		}
	}
	if n := s.Count(t.Context()); n != 0 {
		t.Errorf("%d events nobody sees", n)
	}
}

func TestAMovedSeriesKeepsItsLastTime(t *testing.T) {
	t.Parallel()
	s := svc(t)
	if _, err := s.Import(t.Context(), file(strings.Replace(choir, "COUNT=3", "UNTIL=20270118T190000Z", 1)), ""); err != nil {
		t.Fatal(err)
	}
	ev, err := s.Get(t.Context(), find(t, s, "2027-01-01 00:00", "2027-03-01 00:00", "Choir")[0].EventID)
	if err != nil {
		t.Fatal(err)
	}
	in := CalendarInput{Calendar: ev.Calendar, Title: ev.Title, Start: ev.Start + 3600, End: ev.End + 3600, RRule: ev.RRule, Zone: ev.Zone}
	if _, err := s.Update(t.Context(), ev.ID, CalendarChange{CalendarInput: in, ETag: ev.ETag}); err != nil {
		t.Fatal(err)
	}
	if got := starts(find(t, s, "2027-01-01 00:00", "2027-03-01 00:00", "Choir")); got != "0104T2000 0111T2000 0118T2000" {
		t.Error(got)
	}
}

func TestAnEventThatCannotBeReadAgainIsNotTaken(t *testing.T) {
	t.Parallel()
	s := svc(t)
	deep := "BEGIN:VEVENT\nUID:deep\nDTSTART:20270104T190000Z\n" + strings.Repeat("BEGIN:A\n", 7) + strings.Repeat("END:A\n", 7) + "END:VEVENT\n"
	fine := "BEGIN:VEVENT\nUID:fine\nDTSTART:20270104T190000Z\nSUMMARY:Fine\nEND:VEVENT\n"
	r, err := s.Import(t.Context(), []byte(strings.ReplaceAll(deep+fine, "\n", "\r\n")), "")
	if err != nil || r.Added != 1 || r.Skipped != 1 {
		t.Fatalf("%+v %v", r, err)
	}
	if out, err := s.Export(t.Context()); err != nil || !strings.Contains(string(out), "SUMMARY:Fine") {
		t.Errorf("%s %v", out, err)
	}
}

func TestACancelledSeriesTakesNoTime(t *testing.T) {
	t.Parallel()
	s := svc(t)
	if _, err := s.Import(t.Context(), file("BEGIN:VEVENT\nUID:a\nDTSTART:20270104T190000Z\nDTEND:20270104T200000Z\nRDATE:20270105T190000Z\nSTATUS:CANCELLED\nSUMMARY:Off\nEND:VEVENT\n"), ""); err != nil {
		t.Fatal(err)
	}
	busy, err := s.BusyIn(t.Context(), s.st.Q, unix("2027-01-01 00:00"), unix("2027-02-01 00:00"))
	if err != nil || len(busy) != 0 {
		t.Error(busy, err)
	}
}

func TestEveryTimeOfEveryProgramCanBeMoved(t *testing.T) {
	t.Parallel()
	const from, to = "2026-06-01 00:00", "2027-07-01 00:00"
	for _, name := range []string{"google", "apple", "outlook", "nextcloud", "thunderbird"} {
		s := svc(t)
		imported(t, s, name)
		for _, e := range find(t, s, from, to, "") {
			before := find(t, s, from, to, "")
			was, err := s.Get(t.Context(), e.ID)
			if err != nil {
				t.Fatal(name, e.ID, err)
			}
			in := CalendarInput{Calendar: was.Calendar, Title: was.Title, Location: was.Location, Note: was.Note, Start: was.Start + 86400, End: was.End + 86400, AllDay: was.AllDay, RRule: was.RRule, Zone: was.Zone}
			now, err := s.Update(t.Context(), e.ID, CalendarChange{CalendarInput: in, ETag: was.ETag})
			if err != nil {
				t.Fatal(name, e.ID, err)
			}
			if now.Start != was.Start+86400 || now.End != was.End+86400 || len(now.Alarms) != len(was.Alarms) || len(now.People) != len(was.People) {
				t.Errorf("%s %s: %+v became %+v", name, e.ID, was, now)
			}
			after := find(t, s, from, to, "")
			if len(after) != len(before) {
				t.Errorf("%s %s: %d times became %d", name, e.ID, len(before), len(after))
			}
			others := map[string]CalendarEventItem{}
			for _, x := range before {
				others[x.ID] = x
			}
			for _, x := range after {
				if o := others[x.ID]; x.ID != e.ID && (o.Start != x.Start || o.End != x.End || o.Title != x.Title) {
					t.Errorf("%s %s: another one changed: %+v, %+v", name, e.ID, o, x)
				}
			}
		}
	}
}
