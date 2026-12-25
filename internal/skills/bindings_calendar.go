package skills

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/bookings"
	"github.com/popcan-app/popcan/internal/calendar"
	"github.com/popcan-app/popcan/internal/errtext"
	"github.com/popcan-app/popcan/internal/scripthost"
)

// Calendar is the owner's calendar for code (bookings.Service). owner is the skill or page a booking belongs to.
type Calendar interface {
	Events(ctx context.Context, from, to int64) (calendar.CalendarRange, error)
	Free(ctx context.Context, owner string, o bookings.Options) ([]int64, error)
	Book(ctx context.Context, owner string, o bookings.Options, in bookings.Input) (bookings.Result, error)
}

func calendarErr(err error) error {
	for _, known := range []error{bookings.ErrInvalid, calendar.ErrInvalid, calendar.ErrFull} {
		if errors.Is(err, known) {
			return fmt.Errorf("%w: %s", scripthost.ErrScript, errtext.Of(err))
		}
	}
	return toolErr(err)
}

func bookingOptions(a []any) (bookings.Options, error) {
	var raw json.RawMessage
	if err := into(a, 0, &raw); err != nil {
		return bookings.Options{}, err
	}
	o, err := bookings.ParseOptions(raw)
	return o, calendarErr(err)
}

func bookingInput(a []any) (bookings.Options, bookings.Input, error) {
	var in bookings.Input
	o, err := bookingOptions(a)
	if err == nil {
		err = into(a, 1, &in)
	}
	return o, in, err
}

type calendarSpan struct {
	From int64 `json:"from"`
	To   int64 `json:"to"`
}

type calendarView struct {
	ID       string `json:"id"`
	Calendar string `json:"calendar"`
	Title    string `json:"title"`
	Location string `json:"location,omitempty"`
	Note     string `json:"note,omitempty"`
	Start    int64  `json:"start"`
	End      int64  `json:"end"`
	AllDay   bool   `json:"allDay"`
	Repeats  bool   `json:"repeats"`
	Booked   bool   `json:"booked"`
}

func calendarViews(events []calendar.CalendarEventItem) []calendarView {
	out := make([]calendarView, 0, len(events))
	for _, e := range events {
		out = append(out, calendarView{ID: e.ID, Calendar: e.Calendar, Title: e.Title, Location: e.Location, Note: e.Note, Start: e.Start, End: e.End, AllDay: e.AllDay, Repeats: e.RRule != "", Booked: e.Booked})
	}
	return out
}

func calendarModule(c Calendar, owner string) scripthost.Module {
	return scripthost.Module{
		"events": {Need: "calendar.read", Call: func(ctx context.Context, a []any) (any, error) {
			var span calendarSpan
			if err := into(a, 0, &span); err != nil {
				return nil, err
			}
			if c == nil {
				return nil, toolErr(agenttools.ErrUnavailable)
			}
			r, err := c.Events(ctx, span.From, span.To)
			if err != nil {
				return nil, calendarErr(err)
			}
			return map[string]any{"events": calendarViews(r.Events), "truncated": r.Truncated}, nil
		}},
		"free": {Need: "calendar.free", Call: func(ctx context.Context, a []any) (any, error) {
			o, err := bookingOptions(a)
			if err != nil {
				return nil, err
			}
			if c == nil {
				return nil, toolErr(agenttools.ErrUnavailable)
			}
			free, err := c.Free(ctx, owner, o)
			if err != nil {
				return nil, calendarErr(err)
			}
			return free, nil
		}},
		"book": {Need: "calendar.book", Mutates: true, Call: func(ctx context.Context, a []any) (any, error) {
			o, in, err := bookingInput(a)
			if err != nil {
				return nil, err
			}
			if c == nil {
				return nil, toolErr(agenttools.ErrUnavailable)
			}
			res, err := c.Book(ctx, owner, o, in)
			if err != nil {
				return nil, calendarErr(err)
			}
			return res, nil
		}},
	}
}

// testCalendarModule books in a calendar of its own, which holds the events of fixtures/calendar.json.
func testCalendarModule(files scripthost.Files) scripthost.Module {
	var mu sync.Mutex
	events := []calendarView{}
	if raw, ok := files["fixtures/calendar.json"]; ok {
		_ = json.Unmarshal([]byte(raw), &events)
	}
	free := func(o bookings.Options) ([]int64, error) {
		busy := make([]calendar.Busy, 0, len(events))
		for _, e := range events {
			busy = append(busy, calendar.Busy{Start: e.Start, End: e.End, AllDay: e.AllDay})
		}
		out, err := o.Free(fixedTestClock(), busy)
		return out, calendarErr(err)
	}
	return scripthost.Module{
		"events": {Call: func(_ context.Context, a []any) (any, error) {
			var span calendarSpan
			if err := into(a, 0, &span); err != nil {
				return nil, err
			}
			mu.Lock()
			defer mu.Unlock()
			out := slices.DeleteFunc(slices.Clone(events), func(e calendarView) bool { return e.End <= span.From || e.Start >= span.To })
			return map[string]any{"events": out, "truncated": false}, nil
		}},
		"free": {Call: func(_ context.Context, a []any) (any, error) {
			o, err := bookingOptions(a)
			if err != nil {
				return nil, err
			}
			mu.Lock()
			defer mu.Unlock()
			return free(o)
		}},
		"book": {Call: func(_ context.Context, a []any) (any, error) {
			o, in, err := bookingInput(a)
			if err != nil {
				return nil, err
			}
			mu.Lock()
			defer mu.Unlock()
			starts, err := free(o)
			if err != nil {
				return nil, err
			}
			if !slices.Contains(starts, in.Start) {
				return bookings.Result{Status: bookings.Taken}, nil
			}
			events = append(events, calendarView{ID: "ev_test", Calendar: "Bookings", Title: in.Name, Start: in.Start, End: in.Start + int64(o.Minutes)*60, Booked: true})
			status := bookings.Requested
			if o.Confirm != nil && !*o.Confirm {
				status = bookings.Booked
			}
			return bookings.Result{Status: status, Link: "https://pages.example/b/test/"}, nil
		}},
	}
}
