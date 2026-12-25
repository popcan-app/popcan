package bookings_test

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func (e *env) reads(link, rest string, want ...string) string {
	e.t.Helper()
	code, body := e.do(http.MethodGet, link, rest, "")
	if code != http.StatusOK {
		e.t.Fatalf("%d", code)
	}
	for _, w := range want {
		if !strings.Contains(body, w) {
			e.t.Errorf("%q is missing in %s", w, body)
		}
	}
	if low := strings.ToLower(body); strings.Contains(low, "popcan") || strings.Contains(low, "<script") || strings.Contains(low, "zgotmplz") {
		e.t.Error(body)
	}
	return body
}

func TestThePageOfABookingInEachState(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	free := e.free(open(true))
	asked := e.book(open(true), free[0])
	body := e.reads(asked.Link, "", "Waiting for confirmation", "held for you until ", "Berlin time", ">Cancel request</a>")
	if strings.Contains(body, "booking.ics") || strings.Contains(body, "<form") {
		t.Error(body)
	}
	e.reads(asked.Link, "cancel", "Cancel your request?", `<form method="post" action="cancel">`, `href="./"`)
	if code, _ := e.do(http.MethodPost, asked.Link, "cancel", origin); code != http.StatusSeeOther {
		t.Fatal(code)
	}
	e.reads(asked.Link, "", "Request cancelled", "Nothing is booked")

	booked := e.book(open(false), free[1])
	e.reads(booked.Link, "", "<h1>Confirmed</h1>", "Add to calendar", ">Cancel booking</a>")
	e.reads(booked.Link, "cancel", "Cancel this booking?", "Yes, cancel it")
	e.reads(booked.Link, "booking.ics", "PRODID:-//Booking//EN\r\n")
	if len(e.titles()) != 1 {
		t.Fatal("looking at the question cancelled the booking")
	}
	if code, _ := e.do(http.MethodPost, booked.Link, "cancel", origin); code != http.StatusSeeOther {
		t.Fatal(code)
	}
	e.reads(booked.Link, "", "<h1>Cancelled</h1>", "remove it there")
	if code, _ := e.do(http.MethodGet, booked.Link, "cancel", ""); code != http.StatusSeeOther {
		t.Error("a cancelled booking asks again")
	}

	late := e.book(open(false), free[2])
	e.now = time.Unix(free[2]+60, 0)
	if body := e.reads(late.Link, "", "Your time has begun", "Add to calendar"); strings.Contains(body, `href="cancel"`) {
		t.Error(body)
	}
	if code, _ := e.do(http.MethodGet, late.Link, "cancel", ""); code != http.StatusSeeOther {
		t.Error("a booking that began asks whether to cancel it")
	}
}
