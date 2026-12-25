package calendar

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/store"
)

const workKey = "0123456789abcdef0123456789abcdef"

func phoneSvc(t *testing.T) (*Service, *FakeSync, *time.Time) {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	now := time.Unix(day, 0).UTC()
	s := New(st, func() time.Time { return now }, time.LoadLocation)
	f := &FakeSync{Calendars: []DeviceCalendar{{Key: workKey, Name: "Work", Account: "ada@example.com", Events: []DeviceEvent{at(1, now.Add(time.Hour))}}}}
	s.SetSync(f)
	return s, f, &now
}

func at(id int64, start time.Time) DeviceEvent {
	return DeviceEvent{UID: "l:" + itoa(id), Title: "Dentist", Start: start, End: start.Add(time.Hour), LocalID: itoa(id)}
}

func (s *Service) gapNow(t *testing.T) string {
	t.Helper()
	gap, _, err := s.Gap(t.Context(), s.st.Q)
	if err != nil {
		t.Fatal(err)
	}
	return gap
}

func TestACopyOfThePhoneCountsForAWhile(t *testing.T) {
	t.Parallel()
	s, f, now := phoneSvc(t)
	if gap := s.gapNow(t); gap != GapUnread {
		t.Fatalf("a phone that was never read: %q", gap)
	}
	if err := s.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	f.Err = ErrAsleep
	*now = now.Add(CopyLasts)
	if err := s.Refresh(t.Context()); !errors.Is(err, ErrUnavailable) || s.gapNow(t) != "" {
		t.Fatalf("%v %q", err, s.gapNow(t))
	}
	*now = now.Add(time.Second)
	if gap := s.gapNow(t); gap != GapUnread || s.Count(t.Context()) != 1 {
		t.Fatalf("%q", gap)
	}
	for err, want := range map[error]string{ErrOldPhone: GapUpdate, ErrFull: GapFull} {
		f.Err = err
		if err := s.Refresh(t.Context()); !errors.Is(err, ErrUnavailable) || s.gapNow(t) != want {
			t.Errorf("%v %q, want %q", err, s.gapNow(t), want)
		}
	}
	f.Err = nil
	if err := s.Refresh(t.Context()); err != nil || s.gapNow(t) != "" {
		t.Fatal(err)
	}
}

func TestWithoutAPhoneNothingIsMissing(t *testing.T) {
	t.Parallel()
	s := svc(t)
	if gap := s.gapNow(t); gap != "" {
		t.Fatal(gap)
	}
}

func TestLeavingACalendarOutTakesItsEventsAway(t *testing.T) {
	t.Parallel()
	s, f, now := phoneSvc(t)
	f.Calendars = append(f.Calendars, DeviceCalendar{Key: "home", Name: "Home", Events: []DeviceEvent{at(2, now.Add(time.Hour))}})
	if err := s.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	v, err := s.LeaveOut(t.Context(), workKey, true)
	if err != nil || len(v.Calendars) != 2 || s.Count(t.Context()) != 1 {
		t.Fatalf("%+v %v", v, err)
	}
	if err := s.Refresh(t.Context()); err != nil || s.Count(t.Context()) != 1 {
		t.Fatalf("it came back: %v", err)
	}
	f.Err = ErrAsleep
	if v, err = s.LeaveOut(t.Context(), workKey, false); err != nil || v.Gap != GapCalendars {
		t.Fatalf("a calendar taken in while the phone is away: %+v %v", v, err)
	}
	f.Err = nil
	if err := s.Refresh(t.Context()); err != nil || s.Count(t.Context()) != 2 {
		t.Fatal(err)
	}
	if _, err := s.LeaveOut(t.Context(), "nothing", true); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	f.Calendars = f.Calendars[1:]
	if err := s.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	if v, err := s.PhoneCalendars(t.Context()); err != nil || len(v.Calendars) != 1 {
		t.Fatalf("a calendar the phone no longer has stays: %+v %v", v, err)
	}
}

func TestACalendarThatWasNotReadKeepsItsEvents(t *testing.T) {
	t.Parallel()
	s, f, _ := phoneSvc(t)
	if err := s.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	f.Calendars[0].Gap, f.Calendars[0].Events = GapUnread, nil
	if err := s.Refresh(t.Context()); !errors.Is(err, ErrUnavailable) || s.gapNow(t) != GapCalendars || s.Count(t.Context()) != 1 {
		t.Fatalf("%v %q %d", err, s.gapNow(t), s.Count(t.Context()))
	}
}

func TestAnEventPopcanCannotPlaceIsAGap(t *testing.T) {
	t.Parallel()
	s, f, now := phoneSvc(t)
	start := now.Add(-48 * time.Hour)
	for name, x := range map[string]struct {
		change func(*DeviceEvent)
		gap    string
	}{
		"a plain one":               {func(*DeviceEvent) {}, ""},
		"a rule Popcan reads":       {func(e *DeviceEvent) { e.RRule, e.Zone = "FREQ=WEEKLY", "Europe/Berlin" }, ""},
		"another rule":              {func(e *DeviceEvent) { e.RRule = "FREQ=HOURLY" }, GapCalendars},
		"another rule that is over": {func(e *DeviceEvent) { e.RRule = "FREQ=HOURLY;UNTIL=20200101T000000Z" }, ""},
		"another rule that goes on": {func(e *DeviceEvent) { e.RRule = "FREQ=HOURLY;UNTIL=20300101T000000Z" }, GapCalendars},
		"a zone nobody knows":       {func(e *DeviceEvent) { e.RRule, e.Zone = "FREQ=WEEKLY", "My/Office" }, GapCalendars},
		"a zone nobody knows, once": {func(e *DeviceEvent) { e.Zone = "My/Office" }, ""},
		"more dates":                {func(e *DeviceEvent) { e.Dates = "20300101T090000Z" }, GapCalendars},
		"more dates that are over":  {func(e *DeviceEvent) { e.Dates = "20200101T090000Z,20200102T090000Z" }, ""},
		"dates that cannot be read": {func(e *DeviceEvent) { e.Dates = "TOO-LONG" }, GapCalendars},
		"no end":                    {func(e *DeviceEvent) { e.NoEnd = true }, GapCalendars},
		"longer than Popcan keeps":  {func(e *DeviceEvent) { e.End = e.Start.Add(500 * 24 * time.Hour) }, GapCalendars},
		"longer, but over": {func(e *DeviceEvent) {
			e.Start = e.Start.Add(-600 * 24 * time.Hour)
			e.End = e.Start.Add(500 * 24 * time.Hour)
		}, ""},
		"an end before its start":        {func(e *DeviceEvent) { e.End = e.Start.Add(-time.Hour) }, ""},
		"in a year Popcan does not know": {func(e *DeviceEvent) { e.Start = time.Unix(1<<40, 0); e.End = time.Unix(1<<40+60, 0) }, ""},
	} {
		e := at(1, start)
		x.change(&e)
		f.Calendars[0].Events = []DeviceEvent{e}
		if _, err := s.SyncNow(t.Context()); err != nil {
			t.Fatal(name, err)
		}
		if gap := s.gapNow(t); gap != x.gap {
			t.Errorf("%s: %q, want %q", name, gap, x.gap)
		}
	}
}

func TestOnlyTheOwnerSeesAndChoosesThePhonesCalendars(t *testing.T) {
	t.Parallel()
	e := apitest.New(t)
	s := New(e.Store, time.Now, time.LoadLocation)
	s.SetSync(&FakeSync{Calendars: []DeviceCalendar{{Key: workKey, Name: "Work", Account: "ada@example.com"}}})
	Register(e.API, s)
	e.Start()
	if _, err := s.SyncNow(t.Context()); err != nil {
		t.Fatal(err)
	}
	owner := e.Owner()
	_, token, err := e.Auth.CreateAPIToken(t.Context(), "agent", []string{"*"})
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range [][3]string{{http.MethodGet, "", ""}, {http.MethodPut, "/" + workKey, `{"leftOut":true}`}} {
		e.Token = token
		if c, b := e.Do(x[0], "/api/v1/calendar-phone"+x[1], x[2]); c != http.StatusForbidden || strings.Contains(b, "ada@") {
			t.Errorf("a token, %s: %d %s", x[0], c, b)
		}
	}
	e.Token = owner
	if c, b := e.Do(http.MethodPut, "/api/v1/calendar-phone/"+workKey, `{"leftOut":true}`); c != 200 || !strings.Contains(b, `"leftOut":true`) {
		t.Errorf("%d %s", c, b)
	}
	if c, b := e.Do(http.MethodGet, "/api/v1/calendar-phone", ""); c != 200 || !strings.Contains(b, "ada@example.com") {
		t.Errorf("%d %s", c, b)
	}
	if c, _ := e.Do(http.MethodPut, "/api/v1/calendar-phone/"+strings.Repeat("0", 32), `{"leftOut":true}`); c != 404 {
		t.Error(c)
	}
}
