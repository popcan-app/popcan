package bookings_test

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/bookings"
	"github.com/popcan-app/popcan/internal/calendar"
)

func TestASecondQuestionAboutABooking(t *testing.T) {
	t.Parallel()
	for name, x := range map[string]struct {
		then func(*env, bookings.Result)
		yes  bool
		want string
	}{
		"no":                          {func(*env, bookings.Result) {}, false, "Not confirmed"},
		"the time was taken after it": {func(e *env, _ bookings.Result) { e.away = false; e.phone(e.now.Unix() + 7*3600) }, true, "Not confirmed"},
		"the phone is back":           {func(e *env, _ bookings.Result) { e.away = false }, true, "The time is yours"},
		"the visitor cancelled": {func(e *env, r bookings.Result) {
			if code, _ := e.do(http.MethodPost, r.Link, "cancel", origin); code != http.StatusSeeOther || len(e.gone) != 1 || e.gone[0] != "inb_"+e.asked[1].ID {
				e.t.Errorf("%d %v", code, e.gone)
			}
		}, true, "cancelled"},
	} {
		e := newEnv(t)
		o := open(true)
		at := e.free(o)[0]
		r := e.book(o, at)
		e.away = true
		if err := e.svc.Answer(t.Context(), e.asked[0].ID, true); err != nil || len(e.asked) != 2 {
			t.Fatalf("%s: %v %+v", name, err, e.asked)
		}
		if free := e.free(o); len(free) > 0 && free[0] == at {
			t.Errorf("%s: the time is free while the owner is asked again", name)
		}
		x.then(e, r)
		if err := e.svc.Answer(t.Context(), e.asked[1].ID, x.yes); err != nil && !errors.Is(err, bookings.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
		if _, body := e.do(http.MethodGet, r.Link, "", ""); !strings.Contains(body, x.want) {
			t.Errorf("%s: %s", name, body)
		}
	}
}

func TestAQuestionThatCannotBeAskedAgainBooksNothing(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	o := open(true)
	r := e.book(o, e.free(o)[0])
	e.away, e.full = true, true
	if err := e.svc.Answer(t.Context(), e.asked[0].ID, true); err != nil || len(e.titles()) != 0 || len(e.told) != 1 || !strings.HasPrefix(e.told[0], "Not booked, ") {
		t.Fatalf("%v %v", err, e.told)
	}
	if _, body := e.do(http.MethodGet, r.Link, "", ""); !strings.Contains(body, "Not confirmed") {
		t.Error(body)
	}
}

func TestAPageWithTooFullDaysIsNamed(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	o := open(false)
	for i := range 2100 {
		at := e.now.Add(20 * 24 * time.Hour)
		e.events = append(e.events, calendar.DeviceEvent{UID: "l:" + strconv.Itoa(i), Title: "x", Start: at, End: at.Add(time.Hour), LocalID: strconv.Itoa(i)})
	}
	e.tick()
	far := o
	far.AheadDays = 30
	if _, err := e.svc.Free(t.Context(), owner, far); !errors.Is(err, calendar.ErrFull) {
		t.Fatal(err)
	}
	if free, err := e.svc.Free(t.Context(), "page:other", o); err != nil || len(free) == 0 {
		t.Fatalf("%v %v", free, err)
	}
	if v, err := e.cal.PhoneCalendars(t.Context()); err != nil || v.Gap != calendar.GapFull || len(v.Crowded) != 1 || v.Crowded[0] != owner {
		t.Fatalf("%q %v %v", v.Gap, v.Crowded, err)
	}
	e.free(o)
	if v, err := e.cal.PhoneCalendars(t.Context()); err != nil || v.Gap != "" {
		t.Fatalf("%q %v %v", v.Gap, v.Crowded, err)
	}
}
