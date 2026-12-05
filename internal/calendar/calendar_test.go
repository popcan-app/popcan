package calendar

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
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
	cal, err := ical.Parse(out, nil)
	if err != nil || len(cal.Events) != 1 || cal.Events[0].Title != "Party" {
		t.Fatal(err)
	}
	if _, err := s.SyncNow(ctx); !errors.Is(err, ErrUnavailable) {
		t.Fatal("nil sync")
	}
	at := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	fake := &FakeSync{Calendars: []DeviceCalendar{
		{Device: "pixel", Name: "Personal", Events: []ical.Event{{UID: "a", Title: "Gym", Start: at, End: at.Add(time.Hour)}, {UID: "b", Title: "Call", Start: at, End: at}}},
		{Device: "pixel", Name: "Work", Events: []ical.Event{{UID: "c", Title: "Review", Start: at, End: at.Add(time.Hour)}}},
	}}
	s.SetSync(fake)
	sr, err := s.SyncNow(ctx)
	if err != nil || sr.Added != 3 || sr.Devices != 1 {
		t.Fatalf("%+v %v", sr, err)
	}
	fake.Calendars = fake.Calendars[:1]
	fake.Calendars[0].Events = fake.Calendars[0].Events[:1]
	sr, _ = s.SyncNow(ctx)
	if sr.Updated != 1 || sr.Removed != 2 {
		t.Fatalf("mirror %+v", sr)
	}
	rg, _ := s.Range(ctx, at.Unix()-60, at.Unix()+7200)
	if len(rg.Events) != 1 || rg.Events[0].Source != "device" {
		t.Fatalf("%+v", rg.Events)
	}
	if _, err := s.Update(ctx, rg.Events[0].ID, CalendarInput{Title: "x", Start: 1, End: 2}); !errors.Is(err, ErrInvalid) {
		t.Fatal("device events are read-only")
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
}

func itoa(n int64) string { b, _ := json.Marshal(n); return string(b) }
