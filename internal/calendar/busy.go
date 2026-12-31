package calendar

import (
	"context"
	"errors"
	"maps"
	"slices"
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
		if e.End > e.Start && !e.Free {
			out = append(out, Busy{Start: e.Start, End: e.End, AllDay: e.AllDay})
		}
	}
	return out, nil
}

// Crowded remembers that who could not offer times because so many seconds ahead hold too much, or with 0 that they could.
func (s *Service) Crowded(who string, ahead int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ahead <= 0 {
		delete(s.crowded, who)
		return
	}
	s.crowded[who] = ahead
}

// stillCrowded looks again for each of those and forgets the ones that would get times now.
func (s *Service) stillCrowded(ctx context.Context) ([]string, error) {
	s.mu.Lock()
	all := maps.Clone(s.crowded)
	s.mu.Unlock()
	const edge = 2 * 24 * 3600
	now := s.now().Unix()
	out := []string{}
	for _, who := range slices.Sorted(maps.Keys(all)) {
		_, err := s.BusyIn(ctx, s.st.Q, now-edge, now+all[who])
		switch {
		case errors.Is(err, ErrFull):
			out = append(out, who)
		case err != nil:
			return nil, err
		default:
			s.Crowded(who, 0)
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
	r, err := s.room(ctx, q)
	if err != nil {
		return "", err
	}
	return s.add(ctx, q, in, bookedUID+booking, r)
}
