package calendar

import (
	"errors"
	"testing"
	"time"
)

func (s *Service) starts(t *testing.T, from, to time.Time) []int64 {
	t.Helper()
	busy, err := s.BusyIn(t.Context(), s.st.Q, from.Unix(), to.Unix())
	if err != nil {
		t.Fatal(err)
	}
	out := []int64{}
	for _, b := range busy {
		out = append(out, (b.Start-from.Unix())/3600)
	}
	return out
}

func TestSeriesThatEndedDoNotCount(t *testing.T) {
	t.Parallel()
	s, f, now := phoneSvc(t)
	f.Calendars[0].Events = nil
	for i := range int64(maxRecurring + 50) {
		e := at(i+1, now.AddDate(-1, 0, 0))
		if e.RRule = "FREQ=WEEKLY;COUNT=4"; i%2 == 0 {
			e.RRule = "FREQ=WEEKLY;UNTIL=" + now.AddDate(0, -6, 0).Format("20060102")
		}
		f.Calendars[0].Events = append(f.Calendars[0].Events, e)
	}
	going := at(9000, now.AddDate(0, 0, -7).Add(3*time.Hour))
	going.RRule = "FREQ=WEEKLY;COUNT=2"
	f.Calendars[0].Events = append(f.Calendars[0].Events, going)
	if err := s.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := s.starts(t, *now, now.AddDate(0, 0, 1)); len(got) != 1 || got[0] != 3 {
		t.Fatal(got)
	}
	if got := s.starts(t, now.AddDate(0, 0, 1), now.AddDate(0, 0, 30)); len(got) != 0 {
		t.Fatal(got)
	}
	old, err := s.Range(t.Context(), now.AddDate(-1, 0, 0).Unix(), now.AddDate(-1, 0, 1).Unix())
	if err != nil || !old.Truncated {
		t.Fatalf("a look at that time still finds them: %d %v", len(old.Events), err)
	}
	if _, err := s.st.DB.ExecContext(t.Context(), "UPDATE calendar_events SET over_at = 0"); err != nil {
		t.Fatal(err)
	}
	if err := s.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := s.starts(t, *now, now.AddDate(0, 0, 1)); len(got) != 1 {
		t.Fatalf("rows from before are not looked at again: %v", got)
	}
	if res, err := s.SyncNow(t.Context()); err != nil || res != (CalendarSyncResult{}) {
		t.Fatalf("a read without changes writes: %+v %v", res, err)
	}
}

func TestAnEventMarkedAsFreeTakesNoTime(t *testing.T) {
	t.Parallel()
	s, f, now := phoneSvc(t)
	odd := at(2, now.Add(2*time.Hour))
	odd.RRule = "FREQ=HOURLY"
	f.Calendars[0].Events = append(f.Calendars[0].Events, odd)
	for i := range f.Calendars[0].Events {
		f.Calendars[0].Events[i].Free = true
	}
	if err := s.Refresh(t.Context()); err != nil {
		t.Fatalf("a free event Popcan cannot place closes bookings: %v", err)
	}
	if got := s.starts(t, *now, now.AddDate(0, 0, 1)); len(got) != 0 {
		t.Fatal(got)
	}
	r, err := s.Range(t.Context(), now.Unix(), now.AddDate(0, 0, 1).Unix())
	if err != nil || len(r.Events) != 2 || !r.Events[0].Free {
		t.Fatalf("%+v %v", r, err)
	}
	f.Calendars[0].Events = f.Calendars[0].Events[:1]
	f.Calendars[0].Events[0].Free = false
	if err := s.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := s.starts(t, *now, now.AddDate(0, 0, 1)); len(got) != 1 {
		t.Fatalf("busy again: %v", got)
	}
}

func TestAnOccurrenceThatWasMovedLeavesItsOldTime(t *testing.T) {
	t.Parallel()
	s, f, now := phoneSvc(t)
	series := at(1, now.Add(time.Hour))
	series.RRule = "FREQ=DAILY;COUNT=4"
	series.Except = []time.Time{now.Add(25 * time.Hour), now.Add(50 * time.Hour)}
	f.Calendars[0].Events = []DeviceEvent{series}
	for range 2 {
		if err := s.Refresh(t.Context()); err != nil {
			t.Fatal(err)
		}
		if got := s.starts(t, *now, now.AddDate(0, 0, 10)); len(got) != 3 || got[0] != 1 || got[1] != 49 || got[2] != 73 {
			t.Fatal(got)
		}
	}
	f.Calendars[0].Events[0].Except = nil
	if err := s.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := s.starts(t, *now, now.AddDate(0, 0, 10)); len(got) != 4 {
		t.Fatal(got)
	}
	f.Calendars[0].Events[0].Except = nil
	for i := range 3 * maxSkips {
		f.Calendars[0].Events[0].Except = append(f.Calendars[0].Events[0].Except, now.Add(time.Duration(i-3*maxSkips+26)*time.Hour))
	}
	if err := s.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := s.starts(t, *now, now.AddDate(0, 0, 10)); len(got) != 2 {
		t.Fatalf("the latest ones count when there are too many: %v", got)
	}
}

func TestWhoseDaysAreTooFullIsSaidUntilTheyAreNot(t *testing.T) {
	t.Parallel()
	s, f, now := phoneSvc(t)
	for i := range int64(maxOccur + 1) {
		f.Calendars[0].Events = append(f.Calendars[0].Events, at(i+10, now.AddDate(0, 0, 20)))
	}
	if err := s.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	s.Crowded("page:month", 30*24*3600)
	s.Crowded("page:week", 7*24*3600)
	v, err := s.PhoneCalendars(t.Context())
	if err != nil || v.Gap != GapFull || len(v.Crowded) != 1 || v.Crowded[0] != "page:month" {
		t.Fatalf("%q %v %v", v.Gap, v.Crowded, err)
	}
	if gap := s.gapNow(t); gap != "" {
		t.Fatalf("one page closes the others: %q", gap)
	}
	f.Calendars[0].Events = nil
	if err := s.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	if v, err := s.PhoneCalendars(t.Context()); err != nil || v.Gap != "" || len(v.Crowded) != 0 {
		t.Fatalf("%+v %v", v, err)
	}
	f.Err = ErrFull
	if err := s.Refresh(t.Context()); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	if v, err := s.PhoneCalendars(t.Context()); err != nil || v.Gap != GapFull || len(v.Crowded) != 0 {
		t.Fatalf("%+v %v", v, err)
	}
}
