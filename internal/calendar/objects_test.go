package calendar

import (
	"errors"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/changes"
	"github.com/popcan-app/popcan/internal/ical"
)

func sample(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("../ical/testdata/" + name + ".ics")
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(b), "\n", "\r\n")
}

func imported(t *testing.T, s *Service, name string) CalendarImportResult {
	t.Helper()
	r, err := s.Import(t.Context(), []byte(sample(t, name)), "")
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func unix(text string) int64 {
	v, err := time.Parse("2006-01-02 15:04", text)
	if err != nil {
		panic(err)
	}
	return v.Unix()
}

func events(text string) []string {
	var out []string
	for _, p := range strings.Split(text, "BEGIN:VEVENT\r\n")[1:] {
		body, _, _ := strings.Cut(p, "END:VEVENT\r\n")
		out = append(out, body)
	}
	slices.Sort(out)
	return out
}

func find(t *testing.T, s *Service, from, to, title string) []CalendarEventItem {
	t.Helper()
	r, err := s.Range(t.Context(), unix(from), unix(to))
	if err != nil {
		t.Fatal(err)
	}
	return slices.DeleteFunc(r.Events, func(e CalendarEventItem) bool { return !strings.Contains(e.Title, title) })
}

func starts(all []CalendarEventItem) string {
	var out []string
	for _, e := range all {
		out = append(out, time.Unix(e.Start, 0).UTC().Format("0102T1504"))
	}
	return strings.Join(out, " ")
}

func TestAFileLosesNothingWhenAFieldIsChanged(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"google", "apple", "outlook", "nextcloud", "thunderbird"} {
		s := svc(t)
		if r := imported(t, s, name); r.Skipped != 0 || r.Added == 0 {
			t.Fatalf("%s: %+v", name, r)
		}
		out, err := s.Export(t.Context())
		if err != nil || !slices.Equal(events(string(out)), events(sample(t, name))) {
			t.Fatalf("%s: export differs (%v)\n%s", name, err, out)
		}
		ids, _ := s.st.Q.EventIDs(t.Context(), 10)
		it, err := s.Get(t.Context(), ids[0])
		if err != nil {
			t.Fatal(err)
		}
		in := CalendarInput{Calendar: it.Calendar, Title: it.Title, Location: "Changed place", Note: it.Note, Start: it.Start, End: it.End, AllDay: it.AllDay, RRule: it.RRule, Zone: it.Zone}
		up, err := s.Update(t.Context(), ids[0], CalendarChange{CalendarInput: in, ETag: it.ETag})
		if err != nil || up.ETag == it.ETag || up.Location != "Changed place" {
			t.Fatalf("%s: %+v %v", name, up, err)
		}
		if !slices.Equal(up.Alarms, it.Alarms) || !slices.Equal(up.People, it.People) {
			t.Errorf("%s: alarms or people are lost", name)
		}
		out, _ = s.Export(t.Context())
		before, after := strings.SplitAfter(sample(t, name), "\r\n"), strings.SplitAfter(string(out), "\r\n")
		var lost []string
		for _, l := range before {
			if !slices.Contains(after, l) && !strings.HasPrefix(l, "METHOD") {
				lost = append(lost, strings.SplitN(l, ":", 2)[0])
			}
		}
		for _, l := range lost {
			if n, _, _ := strings.Cut(l, ";"); !slices.Contains([]string{"LOCATION", "DTSTAMP", "LAST-MODIFIED", "X-APPLE-STRUCTURED-LOCATION", " X-APPLE-RADIUS=70"}, n) {
				t.Errorf("%s: lost %s", name, l)
			}
		}
		if _, err := s.Update(t.Context(), ids[0], CalendarChange{CalendarInput: in, ETag: it.ETag}); !errors.Is(err, ErrChanged) {
			t.Errorf("%s: an older state wrote over a newer one: %v", name, err)
		}
	}
}

func TestTheSameFileAgainChangesNothing(t *testing.T) {
	t.Parallel()
	s := svc(t)
	imported(t, s, "google")
	state, _ := changes.State(t.Context(), s.st.Q, changes.Calendar("import", "Family"))
	if r := imported(t, s, "google"); r.Added != 0 || r.Updated != 2 {
		t.Fatalf("%+v", r)
	}
	if again, _ := changes.State(t.Context(), s.st.Q, changes.Calendar("import", "Family")); again != state || state == 0 {
		t.Errorf("%d then %d", state, again)
	}
}

func TestASeriesShowsItsExceptions(t *testing.T) {
	t.Parallel()
	s := svc(t)
	imported(t, s, "google")
	imported(t, s, "nextcloud")
	got := find(t, s, "2027-01-01 00:00", "2027-02-09 00:00", "Weekly")
	if starts(got) != "0104T0800 0111T0800 0126T1300 0201T0800 0208T0800" {
		t.Fatal(starts(got))
	}
	if m := got[2]; !m.Changed || !m.Repeats || m.Location != "Room 5" || m.ID != timeID(m.EventID, unix("2027-01-25 08:00")) {
		t.Errorf("%+v", m)
	}
	if got := find(t, s, "2027-02-01 00:00", "2027-02-28 00:00", "Medicine"); starts(got) != "0201T0600 0202T0600 0204T0600 0205T0600 0206T0600 0207T0600 0208T0600 0209T0600 0210T0600 0220T0800 0221T0800" {
		t.Error(starts(got))
	}
	odd := find(t, s, "2027-01-01 00:00", "2027-06-01 00:00", "Last working")
	if len(odd) != 1 || !odd[0].Odd || !odd[0].Repeats || odd[0].RRule != "" {
		t.Errorf("%+v", odd)
	}
	busy, err := s.BusyIn(t.Context(), s.st.Q, unix("2027-01-25 00:00"), unix("2027-01-27 00:00"))
	if err != nil || len(busy) != 1 || busy[0].Start != unix("2027-01-26 13:00") {
		t.Errorf("%+v %v", busy, err)
	}
	if busy, _ := s.BusyIn(t.Context(), s.st.Q, unix("2027-05-01 00:00"), unix("2027-05-02 00:00")); len(busy) != 0 {
		t.Error("a day marked as free takes time")
	}
}

func TestThisOneOrAll(t *testing.T) {
	t.Parallel()
	s := svc(t)
	ctx := t.Context()
	imported(t, s, "google")
	list := func() []CalendarEventItem {
		return slices.Concat(find(t, s, "2027-01-01 00:00", "2027-02-16 00:00", "lanning"), find(t, s, "2027-01-01 00:00", "2027-02-16 00:00", "Budget"))
	}
	one := list()[3]
	change := func(id string, f func(*CalendarInput)) error {
		it, err := s.Get(ctx, id)
		if err != nil {
			return err
		}
		in := CalendarInput{Calendar: it.Calendar, Title: it.Title, Location: it.Location, Note: it.Note, Start: it.Start, End: it.End, AllDay: it.AllDay, RRule: it.RRule, Zone: it.Zone}
		f(&in)
		_, err = s.Update(ctx, id, CalendarChange{CalendarInput: in, ETag: it.ETag})
		return err
	}
	if err := change(one.ID, func(in *CalendarInput) { in.Title, in.Start, in.End = "Budget", in.Start+7200, in.End+7200 }); err != nil {
		t.Fatal(err)
	}
	if got := starts(list()); got != "0104T0800 0111T0800 0126T1300 0208T0800 0215T0800 0201T1000" {
		t.Error(got)
	}
	if it, err := s.Get(ctx, one.ID); err != nil || it.Title != "Budget" || !it.Changed || len(it.People) != 2 || len(it.Alarms) != 2 {
		t.Errorf("%+v %v", it, err)
	}
	if err := change(one.EventID, func(in *CalendarInput) { in.Title, in.Start, in.End = "Big planning", in.Start+1800, in.End+1800 }); err != nil {
		t.Fatal(err)
	}
	if got := starts(list()); got != "0104T0830 0111T0830 0126T1300 0208T0830 0215T0830 0201T1000" {
		t.Error(got)
	}
	last := find(t, s, "2027-02-15 00:00", "2027-02-16 00:00", "Big")[0]
	if err := s.Delete(ctx, last.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, find(t, s, "2027-02-01 00:00", "2027-02-02 00:00", "Budget")[0].ID); err != nil {
		t.Fatal(err)
	}
	if got := starts(list()); got != "0104T0830 0111T0830 0126T1300 0208T0830" {
		t.Error(got)
	}
	for _, id := range []string{last.ID, timeID(one.EventID, unix("2027-01-05 08:30")), one.EventID + "@x", one.EventID + "@", "ev_x@1"} {
		if _, err := s.Get(ctx, id); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: %v", id, err)
		}
		if err := s.Delete(ctx, id); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: %v", id, err)
		}
	}
	for _, f := range []func(*CalendarInput){func(in *CalendarInput) { in.Calendar = "Other" }, func(in *CalendarInput) { in.RRule = "FREQ=DAILY" }} {
		if err := change(list()[1].ID, f); !errors.Is(err, ErrInvalid) {
			t.Error("one time left its series:", err)
		}
	}
	if err := s.Delete(ctx, one.EventID); err != nil || len(list()) != 0 {
		t.Error("the whole series stays", err)
	}
}

func TestChangesSinceAState(t *testing.T) {
	t.Parallel()
	s := svc(t)
	ctx := t.Context()
	home, work := changes.Calendar("local", "Home"), changes.Calendar("local", "Work")
	add := func(cal, title string) CalendarEventItem {
		it, err := s.Create(ctx, CalendarInput{Calendar: cal, Title: title, Start: day, End: day + 60})
		if err != nil {
			t.Fatal(err)
		}
		return it
	}
	since := func(c string, state int64) changes.Page {
		p, err := changes.Since(ctx, s.st.Q, c, state, 100)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	a, b := add("Home", "A"), add("Home", "B")
	first := since(home, 0)
	if len(first.Objects) != 2 || first.State == 0 {
		t.Fatalf("%+v", first)
	}
	in := CalendarInput{Calendar: "Work", Title: "A", Start: day, End: day + 60}
	if _, err := s.Update(ctx, a.ID, CalendarChange{CalendarInput: in}); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	next := since(home, first.State)
	if want := []changes.Object{{ID: a.ID, Gone: true}, {ID: b.ID, Gone: true}}; !slices.Equal(next.Objects, want) {
		t.Errorf("%+v", next)
	}
	if p := since(work, 0); !slices.Equal(p.Objects, []changes.Object{{ID: a.ID}}) {
		t.Errorf("%+v", p)
	}
	if p := since(home, next.State); len(p.Objects) != 0 || p.State != next.State {
		t.Errorf("%+v", p)
	}
	it, _ := s.Get(ctx, a.ID)
	if up, err := s.Update(ctx, a.ID, CalendarChange{CalendarInput: in}); err != nil || up.ETag == "" {
		t.Errorf("%+v %v", up, err)
	} else if raw, etag, err := s.Object(ctx, a.ID); err != nil || etag != up.ETag || !strings.Contains(string(raw), "SUMMARY:A\r\n") || it.ID != up.ID {
		t.Errorf("%s %s %v", raw, etag, err)
	}
}

func TestPhoneEventsAreCountedToo(t *testing.T) {
	t.Parallel()
	s := svc(t)
	when := time.Unix(day, 0).UTC()
	fake := &FakeSync{Calendars: []DeviceCalendar{{Key: "k", Name: "Phone", Events: []DeviceEvent{{UID: "l:1", Title: "Gym", Start: when, End: when.Add(time.Hour), LocalID: "1", RRule: "FREQ=DAILY", Except: []time.Time{when.AddDate(0, 0, 1)}}}}}}
	s.SetSync(fake)
	state := func() int64 {
		if _, err := s.SyncNow(t.Context()); err != nil {
			t.Fatal(err)
		}
		n, err := changes.State(t.Context(), s.st.Q, changes.Calendar("device", "Phone"))
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	first := state()
	if first == 0 || state() != first {
		t.Error("a read that found nothing new counts as a change")
	}
	fake.Calendars[0].Events[0].Free = true
	if second := state(); second <= first {
		t.Error("a change on the phone is not counted")
	}
	id := find(t, s, "2026-12-07 00:00", "2026-12-07 12:00", "Gym")[0].EventID
	if raw, etag, err := s.Object(t.Context(), id); err != nil || etag == "" || !strings.Contains(string(raw), "EXDATE:20261208T000000Z\r\n") || !strings.Contains(string(raw), "TRANSP:TRANSPARENT") {
		t.Errorf("%s %v", raw, err)
	}
	if err := s.Delete(t.Context(), timeID(id, day)); !errors.Is(err, ErrInvalid) {
		t.Error("one time of a phone's series is deleted here:", err)
	}
}

func TestAnExportComesBackToItsEvents(t *testing.T) {
	t.Parallel()
	s := svc(t)
	ctx := t.Context()
	it, _ := s.Create(ctx, CalendarInput{Calendar: "Home", Title: "Dentist", Start: day, End: day + 60})
	out, _ := s.Export(ctx)
	r, err := s.Import(ctx, []byte(strings.Replace(string(out), "SUMMARY:Dentist", "SUMMARY:Dentist\r\nX-A:kept", 1)), "")
	if err != nil || r.Added != 0 || r.Updated != 1 || s.Count(ctx) != 1 {
		t.Fatalf("%+v %v", r, err)
	}
	got, _ := s.Get(ctx, it.ID)
	if raw, _, _ := s.Object(ctx, it.ID); got.Calendar != "Home" || got.Source != "local" || !strings.Contains(string(raw), "X-A:kept") {
		t.Errorf("%+v %s", got, raw)
	}
}

func TestTheRoomForEventsEnds(t *testing.T) {
	t.Parallel()
	for name, r := range map[string]room{"events": {events: MaxEvents}, "bytes": {bytes: MaxBytes}, "times": {times: MaxTimes}} {
		if err := r.take(1, 1, 1); !errors.Is(err, ErrFull) {
			t.Errorf("%s: %v", name, err)
		}
	}
	full := room{events: MaxEvents, bytes: MaxBytes + 5}
	if err := full.take(0, -1, 0); err != nil {
		t.Error("an event cannot get smaller when it is full:", err)
	}
	s := svc(t)
	var b strings.Builder
	b.WriteString("BEGIN:VCALENDAR\nBEGIN:VTIMEZONE\nTZID:Big\nX-A:" + strings.Repeat("x", 900_000) + "\nEND:VTIMEZONE\n")
	for i := range 200 {
		b.WriteString("BEGIN:VEVENT\nUID:" + strings.Repeat("u", i+1) + "\nDTSTART;TZID=Big:20270201T090000\nEND:VEVENT\n")
	}
	b.WriteString("END:VCALENDAR\n")
	if _, err := s.Import(t.Context(), []byte(b.String()), ""); !errors.Is(err, ical.ErrTooLarge) || s.Count(t.Context()) != 0 {
		t.Errorf("%v, %d kept", err, s.Count(t.Context()))
	}
}

func TestAChangedSeriesDoesNotCountItsOldTimes(t *testing.T) {
	t.Parallel()
	s := svc(t)
	ctx := t.Context()
	file := func(title string) []byte {
		return []byte("BEGIN:VCALENDAR\nBEGIN:VEVENT\nUID:a\nSUMMARY:" + title + "\nDTSTART:20270201T090000Z\nRDATE:20270203T090000Z,20270207T090000Z\nEND:VEVENT\nEND:VCALENDAR\n")
	}
	if _, err := s.Import(ctx, file("One"), ""); err != nil {
		t.Fatal(err)
	}
	full, err := s.room(ctx, s.st.Q)
	if err != nil || full.times == 0 {
		t.Fatal(full, err)
	}
	want := full.times
	full.times = MaxTimes
	f, err := ical.Read(file("Two"), s.zones, MaxBytes)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.take(ctx, s.st.Q, f.Objects[0], "", full, &CalendarImportResult{}); err != nil || full.times != MaxTimes {
		t.Errorf("%d %v", full.times, err)
	}
	if after, _ := s.room(ctx, s.st.Q); after.times != want {
		t.Errorf("%d times, want %d", after.times, want)
	}
}

func TestOneTimeOverTheAPI(t *testing.T) {
	t.Parallel()
	e := apitest.New(t)
	s := New(e.Store, time.Now, time.LoadLocation)
	Register(e.API, s)
	e.Start()
	e.Owner()
	imported(t, s, "google")
	one := find(t, s, "2027-01-11 00:00", "2027-01-12 00:00", "Weekly")[0]
	c, b := e.Do(http.MethodGet, "/api/v1/calendar/"+one.ID, "")
	if c != 200 || !strings.Contains(b, `"before":600`) || !strings.Contains(b, `"answer":"waiting"`) {
		t.Fatalf("%d %s", c, b)
	}
	if c, b := e.Do(http.MethodPut, "/api/v1/calendar/"+strings.Replace(one.ID, "@", "%40", 1), `{"title":"Alone","start":1799740800,"end":1799744400,"etag":"old"}`); c != http.StatusConflict {
		t.Errorf("%d %s", c, b)
	}
	if c, b := e.Do(http.MethodPut, "/api/v1/calendar/"+one.ID, `{"title":"Alone","start":1799740800,"end":1799744400,"etag":"`+one.ETag+`"}`); c != 200 || !strings.Contains(b, `"changed":true`) {
		t.Errorf("%d %s", c, b)
	}
	if c, _ := e.Do(http.MethodDelete, "/api/v1/calendar/"+one.ID, ""); c != http.StatusNoContent {
		t.Errorf("delete %d", c)
	}
	if got := find(t, s, "2027-01-01 00:00", "2027-01-20 00:00", ""); len(got) != 1 {
		t.Errorf("%+v", got)
	}
}
