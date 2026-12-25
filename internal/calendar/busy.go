package calendar

import (
	"context"
	"time"

	"github.com/popcan-app/popcan/internal/store/db"
)

// Busy is a time that is taken, without a word about what takes it. An all-day one runs from midnight to midnight UTC.
type Busy struct {
	Start, End int64
	AllDay     bool
}

// Zone is the time zone of a name such as Europe/Berlin.
func (s *Service) Zone(name string) (*time.Location, error) {
	if name == "" || name == "Local" || s.zones == nil {
		return nil, ErrInvalid
	}
	z, err := s.zones(name)
	if err != nil {
		return nil, ErrInvalid
	}
	return z, nil
}

// BusyIn reads what is taken between two moments inside the caller's transaction, and fails rather than leave something out.
func (s *Service) BusyIn(ctx context.Context, q *db.Queries, from, to int64) ([]Busy, error) {
	r, err := s.rangeOf(ctx, q, from, to)
	if err != nil {
		return nil, err
	}
	if r.Truncated {
		return nil, ErrFull
	}
	out := make([]Busy, 0, len(r.Events))
	for _, e := range r.Events {
		if e.End > e.Start {
			out = append(out, Busy{Start: e.Start, End: e.End, AllDay: e.AllDay})
		}
	}
	return out, nil
}

// AddBooked writes the event of a booking inside the caller's transaction.
func (s *Service) AddBooked(ctx context.Context, q *db.Queries, booking string, in CalendarInput) (string, error) {
	in, err := s.clean(in)
	if err != nil {
		return "", err
	}
	return s.insert(ctx, q, in, bookedUID+booking, "local", "")
}
