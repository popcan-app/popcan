package calendar

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/ical"
	"github.com/popcan-app/popcan/internal/store"
)

func svc(t *testing.T) *Service {
	st, err := store.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return New(st, func() time.Time { return time.Unix(1_800_000_000, 0) }, time.LoadLocation)
}

var day = time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC).Unix()

func TestRangeAndRecurrence(t *testing.T) {
	s := svc(t)
	ctx := context.Background()
	bad := []CalendarInput{{}, {Title: "x", Start: 10, End: 5}, {Title: "x", Start: 0, End: int64(500 * 24 * 3600)}, {Title: "x", Start: day, End: day + 60, RRule: "FREQ=SECONDLY"}}
	for _, in := range bad {
		if _, err := s.Create(ctx, in); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%+v: %v", in, err)
		}
	}
	a, _ := s.Create(ctx, CalendarInput{Title: "Dentist", Start: day + 9*3600, End: day + 10*3600})
	_, _ = s.Create(ctx, CalendarInput{Title: "Standup", Calendar: "Work", Start: day - 7*86400 + 8*3600, End: day - 7*86400 + 8*3600 + 900, RRule: "FREQ=DAILY"})
	_, _ = s.Create(ctx, CalendarInput{Title: "Later", Start: day + 30*86400, End: day + 30*86400 + 60})
	r, err := s.Range(ctx, day, day+2*86400)
	if err != nil {
		t.Fatal(err)
	}
	var titles []string
	for _, e := range r.Events {
		titles = append(titles, e.Title)
	}
	if strings.Join(titles, ",") != "Standup,Dentist,Standup" {
		t.Fatalf("%v", titles)
	}
	if r.Events[0].ID == r.Events[2].ID || r.Events[0].EventID != r.Events[2].EventID || !strings.Contains(r.Events[0].ID, "@") {
		t.Fatalf("occurrence ids %+v", r.Events)
	}
	if r.Events[1].ID != a.ID || r.Events[1].Calendar != "Popcan" {
		t.Fatalf("%+v", r.Events[1])
	}
	if _, err := s.Range(ctx, day, day-1); !errors.Is(err, ErrInvalid) {
		t.Fatal("reversed range")
	}
	if _, err := s.Range(ctx, day, day+500*86400); !errors.Is(err, ErrInvalid) {
		t.Fatal("huge range")
	}
	src, _ := s.Sources(ctx)
	if len(src) != 2 || src[0].Name != "Popcan" || src[0].Count != 2 || src[1].Name != "Work" {
		t.Fatalf("%+v", src)
	}
	if src[0].Tone != toneOf("Popcan") {
		t.Fatal("tone not stable")
	}
}

const ics = "BEGIN:VCALENDAR\nX-WR-CALNAME:Family\nBEGIN:VEVENT\nUID:1\nSUMMARY:Party\nDTSTART:20261212T180000Z\nDTEND:20261212T220000Z\nEND:VEVENT\nEND:VCALENDAR\n"

func TestImportExportSync(t *testing.T) {
	s := svc(t)
	ctx := context.Background()
	r, err := s.Import(ctx, []byte(ics), "")
	if err != nil || r.Added != 1 || r.Calendar != "Family" {
		t.Fatalf("%+v %v", r, err)
	}
	r, _ = s.Import(ctx, []byte(ics), "")
	if r.Updated != 1 || r.Added != 0 {
		t.Fatalf("reimport %+v", r)
	}
	out, _ := s.Export(ctx)
	f, err := ical.Read(out, nil, 1<<20)
	if err != nil || len(f.Objects) != 1 || !strings.Contains(string(out), "\r\nUID:1\r\nSUMMARY:Party\r\n") {
		t.Fatalf("%v %s", err, out)
	}
	if _, err := s.SyncNow(ctx); !errors.Is(err, ErrUnavailable) {
		t.Fatal("nil sync")
	}
	at := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	fake := &FakeSync{Calendars: []DeviceCalendar{
		{Key: "personal", Name: "Personal", Events: []DeviceEvent{{UID: "a", Title: "Gym", Start: at, End: at.Add(time.Hour), LocalID: "41"}, {UID: "b", Title: "Call", Start: at, End: at, LocalID: "42"}}},
		{Key: "work", Name: "Work", Events: []DeviceEvent{{UID: "c", Title: "Review", Start: at, End: at.Add(time.Hour)}}},
	}}
	s.SetSync(fake)
	sr, err := s.SyncNow(ctx)
	if err != nil || sr.Added != 3 {
		t.Fatalf("%+v %v", sr, err)
	}
	fake.Calendars = fake.Calendars[:1]
	fake.Calendars[0].Events = fake.Calendars[0].Events[:1]
	sr, _ = s.SyncNow(ctx)
	if sr.Updated != 0 || sr.Removed != 2 {
		t.Fatalf("mirror %+v", sr)
	}
	rg, _ := s.Range(ctx, at.Unix()-60, at.Unix()+7200)
	if len(rg.Events) != 1 || rg.Events[0].Source != "device" || !rg.Events[0].OnDevice {
		t.Fatalf("%+v", rg.Events)
	}
	if _, err := s.Update(ctx, rg.Events[0].ID, CalendarChange{Title: "x", Start: 1, End: 2}); !errors.Is(err, ErrInvalid) {
		t.Fatal("device events are read-only")
	}
}

type fakeOpener struct {
	local string
	err   error
}

func (f *fakeOpener) Open(_ context.Context, local string) error {
	f.local = local
	return f.err
}

func TestOpenOnDevice(t *testing.T) {
	s := svc(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	s.SetSync(&FakeSync{Calendars: []DeviceCalendar{{Key: "personal", Name: "Personal", Events: []DeviceEvent{
		{UID: "a", Title: "Gym", Start: at, End: at.Add(time.Hour), RRule: "FREQ=DAILY", LocalID: "17"},
		{UID: "b", Title: "Hostile ref", Start: at, End: at.Add(time.Hour), LocalID: "17/../../1"},
		{UID: "c", Title: "Huge ref", Start: at, End: at.Add(time.Hour), LocalID: strings.Repeat("9", 40)},
	}}}})
	if _, err := s.SyncNow(ctx); err != nil {
		t.Fatal(err)
	}
	local, _ := s.Create(ctx, CalendarInput{Title: "Mine", Start: at.Unix(), End: at.Unix() + 60})
	rg, _ := s.Range(ctx, at.Unix(), at.Unix()+86400*2)
	byTitle := map[string]CalendarEventItem{}
	for _, e := range rg.Events {
		byTitle[e.Title] = e
	}
	if err := s.OpenOnDevice(ctx, byTitle["Gym"].ID); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("no opener %v", err)
	}
	op := &fakeOpener{}
	s.SetOpener(op)
	if err := s.OpenOnDevice(ctx, byTitle["Gym"].ID); err != nil || op.local != "17" {
		t.Fatalf("%v %+v", err, op)
	}
	for _, title := range []string{"Hostile ref", "Huge ref"} {
		if byTitle[title].OnDevice {
			t.Fatalf("%s offered to open", title)
		}
		if err := s.OpenOnDevice(ctx, byTitle[title].ID); !errors.Is(err, ErrNotOnDevice) {
			t.Fatalf("%s %v", title, err)
		}
	}
	if err := s.OpenOnDevice(ctx, local.ID); !errors.Is(err, ErrNotOnDevice) {
		t.Fatal("a local event has nothing to open")
	}
	for _, bad := range []string{"", "ev_", "../x", "ev_missing@1"} {
		if err := s.OpenOnDevice(ctx, bad); !errors.Is(err, ErrNotFound) {
			t.Fatalf("%q %v", bad, err)
		}
	}
	op.err = ErrAsleep
	if err := s.OpenOnDevice(ctx, byTitle["Gym"].ID); !errors.Is(err, ErrAsleep) {
		t.Fatal(err)
	}
	src, _ := s.Sources(ctx)
	if len(src) != 2 || src[0].Name != "Personal" || src[1].Name != "Popcan" {
		t.Fatalf("%+v", src)
	}
}

func TestAPI(t *testing.T) {
	e := apitest.New(t)
	Register(e.API, New(e.Store, time.Now, nil))
	e.Start()
	e.Owner()
	b, _ := json.Marshal(map[string]string{"ics": ics})
	if c, body := e.Do(http.MethodPost, "/api/v1/calendar-import", string(b)); c != 200 || !strings.Contains(body, `"added":1`) {
		t.Fatalf("%d %s", c, body)
	}
	from := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC).Unix()
	if c, body := e.Do(http.MethodGet, "/api/v1/calendar?from="+itoa(from)+"&to="+itoa(from+86400), ""); c != 200 || !strings.Contains(body, "Party") {
		t.Fatalf("%d %s", c, body)
	}
	if c, _ := e.Do(http.MethodGet, "/api/v1/calendar?from=10&to=5", ""); c != 422 {
		t.Fatalf("bad range %d", c)
	}
	if c, body := e.Do(http.MethodGet, "/api/v1/calendar-export", ""); c != 200 || !strings.HasPrefix(body, "BEGIN:VCALENDAR") {
		t.Fatalf("export %d", c)
	}
	if c, _ := e.Do(http.MethodPost, "/api/v1/calendar-sync", ""); c != 503 {
		t.Fatalf("sync %d", c)
	}
	if c, _ := e.Do(http.MethodPost, "/api/v1/calendar/ev_missing/open", ""); c != 404 {
		t.Fatalf("open %d", c)
	}
}

func itoa(n int64) string { b, _ := json.Marshal(n); return string(b) }

func TestSyncWritesOnlyChanges(t *testing.T) {
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	at := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	now := at
	s := New(st, func() time.Time { return now }, nil)
	events := make([]DeviceEvent, 300)
	for i := range events {
		n := strconv.Itoa(i)
		events[i] = DeviceEvent{UID: "l:" + n, Title: "Event " + n, Start: at, End: at.Add(time.Hour), LocalID: n}
	}
	s.SetSync(&FakeSync{Calendars: []DeviceCalendar{{Key: "work", Name: "Work", Events: events}}})
	written := func() int {
		var n int
		if err := st.DB.QueryRowContext(t.Context(), "SELECT total_changes()").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	sync := func(want CalendarSyncResult) int {
		t.Helper()
		before := written()
		if got, err := s.SyncNow(t.Context()); err != nil || got != want {
			t.Fatalf("got %+v %v, want %+v", got, err, want)
		}
		return written() - before
	}
	sync(CalendarSyncResult{Added: 300})
	now = now.Add(5 * time.Minute)
	if n := sync(CalendarSyncResult{}); n != 0 {
		t.Fatalf("a sync without changes wrote %d rows", n)
	}
	events[7].Title = "Moved"
	events[8].LocalID = "9008"
	events[9].End = at.Add(2 * time.Hour)
	// An event and its place on the phone, and three rows that count a changed one.
	if n := sync(CalendarSyncResult{Updated: 3}); n > 12 {
		t.Fatalf("three changes wrote %d rows", n)
	}
	rg, err := s.Range(t.Context(), at.Unix(), at.Unix()+60)
	if err != nil || len(rg.Events) != 300 || !slices.ContainsFunc(rg.Events, func(e CalendarEventItem) bool { return e.Title == "Moved" }) {
		t.Fatal("the change did not arrive", len(rg.Events), err)
	}
	if n := sync(CalendarSyncResult{}); n != 0 {
		t.Fatalf("the sync after the change wrote %d rows", n)
	}
}
