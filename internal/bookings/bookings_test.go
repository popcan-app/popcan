package bookings_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/bookings"
	"github.com/popcan-app/popcan/internal/calendar"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/storetest"
)

const (
	origin = "https://pages.example"
	owner  = "page:call"
)

type env struct {
	t   *testing.T
	st  *store.Store
	cal *calendar.Service
	svc *bookings.Service

	mu     sync.Mutex
	now    time.Time
	asked  []bookings.Request
	told   []string
	gone   []string
	full   bool
	events []calendar.DeviceEvent
	away   bool
	old    bool
	gap    string
	// gather runs right before a time is claimed.
	gather func()
}

func (e *env) Read(context.Context, map[string]bool) ([]calendar.DeviceCalendar, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.old {
		return nil, calendar.ErrOldPhone
	}
	if e.away {
		return nil, calendar.ErrAsleep
	}
	return []calendar.DeviceCalendar{{Key: "phone", Name: "Phone", Gap: e.gap, Events: append([]calendar.DeviceEvent{}, e.events...)}}, nil
}

func (e *env) Ask(_ context.Context, r bookings.Request) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.full {
		return "", errors.New("full")
	}
	e.asked = append(e.asked, r)
	return "inb_" + r.ID, nil
}

func (e *env) Withdraw(_ context.Context, item string) { e.gone = append(e.gone, item) }

func (e *env) Tell(_ context.Context, _ bookings.Request, title string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.told = append(e.told, title)
}

func (e *env) phone(at int64) {
	start := time.Unix(at, 0).UTC()
	e.events = append(e.events, calendar.DeviceEvent{UID: "l:" + start.Format("150405"), Title: "Secret dinner", Location: "Secret place", Start: start, End: start.Add(time.Hour), LocalID: "7"})
}

func newEnv(t *testing.T) *env {
	t.Helper()
	st, err := store.Open(t.Context(), storetest.File(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	e := &env{t: t, st: st, now: time.Date(2027, 1, 4, 6, 0, 0, 0, time.UTC)}
	clock := func() time.Time { e.mu.Lock(); defer e.mu.Unlock(); return e.now }
	e.cal = calendar.New(st, clock, time.LoadLocation)
	e.cal.SetSync(e)
	e.svc = bookings.New(bookings.Deps{
		Q: st.Q, Store: st, Calendar: e.cal, Desk: e, Now: clock,
		Title: func(context.Context, string) string {
			if e.gather != nil {
				e.gather()
			}
			return "Book a call"
		}, Origin: func(context.Context) string { return origin },
		LinkAt: func(context.Context, string) string { return origin },
	})
	e.tick()
	return e
}

func open(confirm bool) bookings.Options {
	return bookings.Options{Zone: "Europe/Berlin", Days: []string{"mon"}, From: "14:00", To: "18:00", Minutes: 60, AheadDays: 1, Confirm: &confirm}
}

// tick is what the server does every few minutes.
func (e *env) tick() {
	e.t.Helper()
	if _, err := e.cal.SyncNow(e.t.Context()); err != nil && !errors.Is(err, calendar.ErrOldPhone) {
		e.t.Fatal(err)
	}
}

func (e *env) free(o bookings.Options) []int64 {
	e.t.Helper()
	out, err := e.svc.Free(e.t.Context(), owner, o)
	if err != nil {
		e.t.Fatal(err)
	}
	return out
}

func (e *env) book(o bookings.Options, at int64) bookings.Result {
	e.t.Helper()
	r, err := e.svc.Book(e.t.Context(), owner, o, bookings.Input{Start: at, Name: "Ada <b>", Note: "ada@example.com"})
	if err != nil {
		e.t.Fatal(err)
	}
	return r
}

func (e *env) do(method, link, rest, from string) (int, string) {
	e.t.Helper()
	key, ok := strings.CutPrefix(link, origin+"/b/")
	if !ok {
		e.t.Fatalf("link %q", link)
	}
	r := httptest.NewRequestWithContext(e.t.Context(), method, link+rest, nil)
	r.Header.Set("Origin", from)
	w := httptest.NewRecorder()
	ok, err := e.svc.Serve(w, r, strings.TrimSuffix(key, "/"), rest)
	if err != nil {
		e.t.Fatal(err)
	}
	if !ok {
		return http.StatusNotFound, ""
	}
	return w.Code, w.Body.String()
}

func (e *env) titles() (out []string) {
	e.t.Helper()
	r, err := e.cal.Range(e.t.Context(), e.now.Unix(), e.now.Unix()+3*86400)
	if err != nil {
		e.t.Fatal(err)
	}
	for _, x := range r.Events {
		out = append(out, x.Title)
	}
	return out
}

func TestManyAtOnceGetOneTime(t *testing.T) {
	t.Parallel()
	for _, confirm := range []bool{true, false} {
		e := newEnv(t)
		o := open(confirm)
		// The second page overlaps the first one's times by half an hour.
		other := o
		other.From = "14:30"
		at := e.free(o)[0]
		var wg sync.WaitGroup
		var mu sync.Mutex
		won := 0
		const many = 12
		var here sync.WaitGroup
		here.Add(many)
		e.gather = func() { here.Done(); here.Wait() }
		for i := range many {
			wg.Go(func() {
				who, opts, start := owner, o, at
				if i%2 == 1 {
					who, opts, start = "page:other", other, at+1800
				}
				r, err := e.svc.Book(t.Context(), who, opts, bookings.Input{Start: start, Name: "Ada"})
				if err != nil {
					t.Error(err)
				}
				mu.Lock()
				defer mu.Unlock()
				if r.Status != bookings.Taken {
					won++
				}
			})
		}
		wg.Wait()
		if won != 1 {
			t.Errorf("confirm %v: %d visitors got the time", confirm, won)
		}
	}
}

func TestTheOwnerConfirmsByDefault(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	o := open(true)
	o.Confirm = nil
	free := e.free(o)
	r := e.book(o, free[0])
	if r.Status != bookings.Requested || len(e.asked) != 1 || len(e.titles()) != 0 || len(e.free(o)) != len(free)-1 {
		t.Fatalf("%+v %+v %v", r, e.asked, e.titles())
	}
	if a := e.asked[0]; a.When != "Monday, 4 January 2027, 14:00 to 15:00 (Europe/Berlin)" || a.TTL != 7*time.Hour || a.Name != "Ada <b>" {
		t.Errorf("%+v", a)
	}
	if code, body := e.do(http.MethodGet, r.Link, "", ""); code != 200 || !strings.Contains(body, "Waiting for confirmation") || strings.Contains(body, "Ada") || strings.Contains(body, "booking.ics") {
		t.Errorf("%d %s", code, body)
	}
	if code, _ := e.do(http.MethodGet, r.Link, "booking.ics", ""); code != 404 {
		t.Error("a file of what is not booked")
	}
	if err := e.svc.Answer(t.Context(), e.asked[0].ID, true); err != nil {
		t.Fatal(err)
	}
	if got := e.titles(); len(got) != 1 || got[0] != "Ada <b> - Book a call" {
		t.Fatalf("%v", got)
	}
	if err := e.svc.Answer(t.Context(), e.asked[0].ID, true); !errors.Is(err, bookings.ErrNotFound) {
		t.Errorf("a second answer: %v", err)
	}
	code, body := e.do(http.MethodGet, r.Link, "booking.ics", "")
	if code != 200 || !strings.Contains(body, "DTSTART:20270104T130000Z") || strings.Contains(body, "Ada") {
		t.Errorf("%d %s", code, body)
	}
	second := e.book(o, free[1])
	if err := e.svc.Answer(t.Context(), e.asked[1].ID, false); err != nil {
		t.Fatal(err)
	}
	if _, body := e.do(http.MethodGet, second.Link, "", ""); !strings.Contains(body, "Not confirmed") {
		t.Error(body)
	}
	if got := e.free(o); len(got) != len(free)-1 || got[0] != free[1] {
		t.Errorf("a refused time stays taken: %v", got)
	}
}

func TestThePhoneIsReadAgainBeforeATimeIsConfirmed(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	o := open(true)
	free := e.free(o)
	r := e.book(o, free[0])
	e.phone(free[0] + 1800)
	if err := e.svc.Answer(t.Context(), e.asked[0].ID, true); err != nil {
		t.Fatal(err)
	}
	if got := e.titles(); len(got) != 1 || got[0] != "Secret dinner" || len(e.told) != 1 || !strings.Contains(e.told[0], "something else") {
		t.Fatalf("%v %v", got, e.told)
	}
	if _, body := e.do(http.MethodGet, r.Link, "", ""); !strings.Contains(body, "Not confirmed") || strings.Contains(body, "Secret") {
		t.Error(body)
	}
	e.phone(free[3])
	if r := e.book(open(false), free[3]); r.Status != bookings.Taken || r.Link != "" {
		t.Errorf("%+v", r)
	}
	if r := e.book(open(false), free[2]); r.Status != bookings.Booked || !strings.HasPrefix(e.told[1], "Booked: Monday") {
		t.Errorf("%+v %v", r, e.told)
	}
}

func TestACalendarThatCannotBeReadInFullConfirmsNothing(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	o := open(true)
	start := e.free(o)[0]
	r, at := e.book(o, start), time.Unix(start, 0)
	for i := range 2100 {
		e.events = append(e.events, calendar.DeviceEvent{UID: "l:" + strconv.Itoa(i), Title: "x", Start: at.Add(-3 * time.Hour), End: at.Add(-2 * time.Hour), LocalID: strconv.Itoa(i)})
	}
	if err := e.svc.Answer(t.Context(), e.asked[0].ID, true); !errors.Is(err, calendar.ErrFull) || len(e.told) != 1 || !strings.HasPrefix(e.told[0], "Not booked") {
		t.Fatalf("%v %v", err, e.told)
	}
	if _, body := e.do(http.MethodGet, r.Link, "", ""); !strings.Contains(body, "Not confirmed") {
		t.Error(body)
	}
	if free, err := e.svc.Free(t.Context(), owner, o); !errors.Is(err, calendar.ErrFull) || len(free) != 0 {
		t.Errorf("%v %v", free, err)
	}
}

func TestWithoutThePhoneTheOwnerDecides(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	o := open(false)
	e.away = true
	if r := e.book(o, e.free(o)[0]); r.Status != bookings.Requested || len(e.asked) != 1 {
		t.Fatalf("%+v", r)
	}
	id := e.asked[0].ID
	if err := e.svc.Answer(t.Context(), id, true); err != nil || len(e.titles()) != 0 || len(e.asked) != 2 || !e.asked[1].Unread || e.asked[1].ID != id || e.asked[1].TTL <= 0 {
		t.Fatalf("booked without a second yes: %v %v %+v", err, e.titles(), e.asked)
	}
	if err := e.svc.Answer(t.Context(), id, true); err != nil || len(e.titles()) != 1 || len(e.asked) != 2 || len(e.told) != 1 || !strings.Contains(e.told[0], "could not be read") {
		t.Fatalf("%v %v", err, e.told)
	}
}

func TestOnlyTimesThatAreOpenCanBeBooked(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	o := open(false)
	at := e.free(o)[0]
	for _, start := range []int64{0, -1, at + 60, at - 3600, at + 86400, at + 7*86400, 1 << 62} {
		if r := e.book(o, start); r.Status != bookings.Taken {
			t.Errorf("%d: %+v", start, r)
		}
	}
	if _, err := e.svc.Book(t.Context(), owner, o, bookings.Input{Start: at, Name: " \n"}); !errors.Is(err, bookings.ErrInvalid) {
		t.Error(err)
	}
	o.PerDay = 1
	if r := e.book(o, at); r.Status != bookings.Booked {
		t.Fatalf("%+v", r)
	}
	if got := e.free(o); len(got) != 0 {
		t.Errorf("a full day is open: %v", got)
	}
}

func TestStrangersCannotFillTheInbox(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	o := open(true)
	o.Days, o.From, o.To, o.Minutes, o.AheadDays = []string{"mon", "tue", "wed", "thu", "fri"}, "08:00", "20:00", 30, 10
	first := e.free(o)[0]
	for range bookings.MaxWaiting {
		if r := e.book(o, e.free(o)[0]); r.Status != bookings.Requested {
			t.Fatalf("%+v", r)
		}
	}
	if free := e.free(o); len(free) != 0 {
		t.Errorf("%d times with a full desk", len(free))
	}
	if r, err := e.svc.Book(t.Context(), "page:other", o, bookings.Input{Start: first, Name: "Eve"}); err != nil || r.Status != bookings.Taken {
		t.Errorf("%+v %v", r, err)
	}
	for _, a := range e.asked {
		if err := e.svc.Answer(t.Context(), a.ID, false); err != nil {
			t.Fatal(err)
		}
	}
	made := bookings.MaxWaiting
	for ; made < bookings.MaxMade; made++ {
		r := e.book(o, e.free(o)[0])
		if code, _ := e.do(http.MethodPost, r.Link, "cancel", origin); code != http.StatusSeeOther {
			t.Fatalf("%d", code)
		}
	}
	if free := e.free(o); len(free) != 0 {
		t.Error("booking and cancelling goes on without an end")
	}
	e.now = e.now.Add(25 * time.Hour)
	e.tick()
	if len(e.free(o)) == 0 {
		t.Error("the next day is closed too")
	}
	e.full = true
	free := e.free(o)
	if r := e.book(o, free[0]); r.Status != bookings.Taken || len(e.free(o)) != len(free) {
		t.Errorf("a claim nobody was asked about stays: %+v", r)
	}
}

func TestAnUnansweredRequestGivesItsTimeBack(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	o := open(true)
	o.Days, o.AheadDays = []string{"mon", "tue", "wed", "thu"}, 5
	free := e.free(o)
	last := free[len(free)-1]
	r := e.book(o, last)
	e.now = e.now.Add(bookings.MaxWait + time.Minute)
	e.tick()
	if got := e.free(o); got[len(got)-1] != last {
		t.Error("the time stays taken")
	}
	if _, body := e.do(http.MethodGet, r.Link, "", ""); !strings.Contains(body, "Not confirmed") {
		t.Error(body)
	}
}

func TestACancelLinkOpensOneBookingAndNothingElse(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	o := open(false)
	free := e.free(o)
	r, other := e.book(o, free[0]), e.book(o, free[1])
	if len(r.Link) != len(origin+"/b/")+43+1 || r.Link == other.Link {
		t.Fatal(r.Link)
	}
	for _, bad := range []string{origin + "/b/", origin + "/b/" + strings.Repeat("a", 43) + "/", r.Link[:len(r.Link)-2] + "/", r.Link[:len(r.Link)-2] + "!/"} {
		if code, _ := e.do(http.MethodGet, bad, "", ""); code != 404 {
			t.Errorf("%s: %d", bad, code)
		}
		if code, _ := e.do(http.MethodPost, bad, "cancel", origin); code != 404 {
			t.Errorf("%s: %d", bad, code)
		}
	}
	if code, body := e.do(http.MethodGet, r.Link, "", ""); code != 200 || !strings.Contains(body, "The time is yours") || strings.Contains(body, "Ada") || strings.Contains(body, "ada@") {
		t.Fatalf("%d %s", code, body)
	}
	for _, x := range [][3]string{{http.MethodHead, "cancel/", ""}, {http.MethodPost, "", origin}, {http.MethodPost, "cancel", "https://evil.example"}, {http.MethodPost, "cancel", "null"}, {http.MethodGet, "../", ""}} {
		if code, _ := e.do(x[0], r.Link, x[1], x[2]); code != 404 {
			t.Errorf("%v: %d", x, code)
		}
	}
	if len(e.titles()) != 2 {
		t.Fatalf("%v", e.titles())
	}
	for range 2 {
		if code, _ := e.do(http.MethodPost, r.Link, "cancel", origin); code != http.StatusSeeOther {
			t.Fatal(code)
		}
	}
	if len(e.titles()) != 1 || len(e.told) != 3 || !strings.HasPrefix(e.told[2], "Cancelled: ") || e.free(o)[0] != free[0] {
		t.Errorf("%v %v", e.titles(), e.told)
	}
	if _, body := e.do(http.MethodGet, r.Link, "", ""); !strings.Contains(body, "Cancelled") || strings.Contains(body, "<form") {
		t.Error(body)
	}
}

func TestTheLinkFollowsWhatTheOwnerDoes(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	o := open(false)
	free := e.free(o)
	r := e.book(o, free[0])
	got, err := e.cal.Range(t.Context(), free[0], free[0]+60)
	if err != nil || len(got.Events) != 1 || !got.Events[0].Booked {
		t.Fatalf("%+v %v", got, err)
	}
	ev := got.Events[0]
	if _, err := e.cal.Update(t.Context(), ev.ID, calendar.CalendarChange{Title: "Private words", Start: ev.Start + 7200, End: ev.End + 7200}); err != nil {
		t.Fatal(err)
	}
	if _, body := e.do(http.MethodGet, r.Link, "", ""); !strings.Contains(body, "16:00 to 17:00") || strings.Contains(body, "Private") {
		t.Error(body)
	}
	e.now = time.Unix(ev.Start+7200, 0)
	if _, body := e.do(http.MethodGet, r.Link, "", ""); !strings.Contains(body, "Your time has begun") || strings.Contains(body, "<form") {
		t.Error("a booking that began can be cancelled")
	}
	_, _ = e.do(http.MethodPost, r.Link, "cancel", origin)
	if _, err := e.cal.Get(t.Context(), ev.ID); err != nil {
		t.Error("it was cancelled after it began")
	}
	if err := e.cal.Delete(t.Context(), ev.ID); err != nil {
		t.Fatal(err)
	}
	e.now = time.Unix(free[0], 0)
	if _, body := e.do(http.MethodGet, r.Link, "", ""); !strings.Contains(body, "Cancelled") {
		t.Error(body)
	}
	e.now = time.Unix(free[0]+3600, 0)
	if code, _ := e.do(http.MethodGet, r.Link, "", ""); code != 404 {
		t.Error("the link outlives its booking")
	}
}

func TestTimesThatCannotBeKnownAreNotOffered(t *testing.T) {
	t.Parallel()
	for name, x := range map[string]struct {
		breaks func(*env)
		says   string
	}{
		"an old phone":                 {func(e *env) { e.old = true }, "needs an update"},
		"a calendar not in full":       {func(e *env) { e.gap = calendar.GapOff }, "Calendar shows which one"},
		"a phone that does not answer": {func(e *env) { e.away = true; e.now = e.now.Add(2 * time.Hour) }, "cannot be read"},
	} {
		e := newEnv(t)
		o := open(false)
		at := e.free(o)[0]
		x.breaks(e)
		e.tick()
		for range 3 {
			if free := e.free(o); len(free) != 0 {
				t.Errorf("%s: %d free times", name, len(free))
			}
		}
		if r := e.book(o, at); r.Status != bookings.Taken || r.Link != "" {
			t.Errorf("%s: %+v", name, r)
		}
		if len(e.told) != 1 || !strings.HasPrefix(e.told[0], "No times can be booked: ") || !strings.Contains(e.told[0], x.says) {
			t.Errorf("%s: %q", name, e.told)
		}
		e.now = e.now.Add(25 * time.Hour)
		e.tick()
		e.free(o)
		if len(e.told) != 2 {
			t.Errorf("%s: the owner hears it once and never again", name)
		}
	}
}

func TestAPhoneThatIsAwayForAMomentChangesNothing(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	o := open(true)
	free := len(e.free(o))
	e.away = true
	e.now = e.now.Add(10 * time.Minute)
	e.tick()
	if got := len(e.free(o)); got != free || len(e.told) != 0 {
		t.Errorf("%d of %d times, told %v", got, free, e.told)
	}
	e.now = e.now.Add(10 * time.Minute)
	if got := len(e.free(o)); got != 0 || len(e.told) != 0 {
		t.Errorf("%d times from an old copy, told %v", got, e.told)
	}
}

func TestTheOwnersSecondYesStandsWhenACalendarCannotBeRead(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	o := open(true)
	e.book(o, e.free(o)[0])
	e.gap = calendar.GapUnread
	for range 2 {
		if err := e.svc.Answer(t.Context(), e.asked[0].ID, true); err != nil {
			t.Fatal(err)
		}
	}
	if len(e.titles()) != 1 || len(e.asked) != 2 || len(e.told) != 1 || !strings.Contains(e.told[0], "could not be read in full") {
		t.Fatalf("%+v %v", e.asked, e.told)
	}
}

func TestTheOwnerHearsThatTheCalendarsHoldTooMuch(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	o := open(false)
	at := e.free(o)[0]
	for i := range 1100 {
		start := e.now.Add(-48 * time.Hour)
		e.events = append(e.events, calendar.DeviceEvent{UID: "l:" + strconv.Itoa(i), Title: "x", Start: start, End: start.Add(time.Hour), RRule: "FREQ=YEARLY", LocalID: strconv.Itoa(i)})
	}
	e.tick()
	if _, err := e.svc.Book(t.Context(), owner, o, bookings.Input{Start: at, Name: "Ada"}); !errors.Is(err, calendar.ErrFull) {
		t.Fatal(err)
	}
	if _, err := e.svc.Free(t.Context(), owner, o); !errors.Is(err, calendar.ErrFull) {
		t.Fatal(err)
	}
	if len(e.told) != 1 || !strings.Contains(e.told[0], "more events than Popcan can read") {
		t.Errorf("%q", e.told)
	}
}
