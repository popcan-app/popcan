package app

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/bookings"
	"github.com/popcan-app/popcan/internal/calendar"
	"github.com/popcan-app/popcan/internal/inbox"
)

// movingPhone is one whose calendars hold nothing, and which is away at times.
type movingPhone struct{ away atomic.Bool }

func (p *movingPhone) Read(context.Context, map[string]bool) ([]calendar.DeviceCalendar, error) {
	if p.away.Load() {
		return nil, calendar.ErrAsleep
	}
	return []calendar.DeviceCalendar{}, nil
}

func TestABookingIsAskedAboutAgainWhileThePhoneIsAway(t *testing.T) {
	t.Parallel()
	a := buildWithSkills(t)
	ctx := t.Context()
	phone := &movingPhone{}
	a.Surfaces.Calendar.SetSync(phone)
	if err := a.Surfaces.Calendar.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	o := bookings.Options{Zone: "Europe/Berlin", Days: []string{"mon", "tue", "wed", "thu", "fri", "sat", "sun"}, From: "09:00", To: "17:00", Minutes: 60}
	free, err := a.Surfaces.Bookings.Free(ctx, "page:call", o)
	if err != nil || len(free) < 20 {
		t.Fatalf("%d %v", len(free), err)
	}
	if _, err := a.Surfaces.Bookings.Book(ctx, "page:call", o, bookings.Input{Start: free[15], Name: "Ada"}); err != nil {
		t.Fatal(err)
	}
	phone.away.Store(true)
	yes := func(title string) {
		t.Helper()
		items, _, err := a.Surfaces.Inbox.List(ctx, inbox.FilterNeeds, "", 50)
		if err != nil || len(items) != 1 || !strings.HasPrefix(items[0].Title, title) {
			t.Fatalf("%+v %v", items, err)
		}
		if err := a.Surfaces.Inbox.Decide(ctx, items[0].ID, items[0].Nonce, inbox.AllowOnce); err != nil {
			t.Fatal(err)
		}
	}
	booked := func() int {
		t.Helper()
		r, err := a.Surfaces.Calendar.Range(ctx, time.Now().Unix(), time.Now().Unix()+30*86400)
		if err != nil {
			t.Fatal(err)
		}
		return len(r.Events)
	}
	yes("Confirm a booking: ")
	if n := booked(); n != 0 {
		t.Fatalf("%d booked without the phone's calendars", n)
	}
	yes("The phone's calendars cannot be read")
	if n := booked(); n != 1 {
		t.Fatalf("%d booked after the second yes", n)
	}
}
