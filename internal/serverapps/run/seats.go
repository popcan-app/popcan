package run

import (
	"context"
	"regexp"
)

var seat = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)

// ValidSeat says whether s can name a disk of an app: empty for the main one, else the id of its file system.
func ValidSeat(s string) bool { return s == "" || seat.MatchString(s) }

// Seats is what a Runtime can do beside its contract when its machine has more disks than the main one.
type Seats interface {
	// Rooms answers the main disk first, then every other one it knows, also those that are not connected.
	Rooms(ctx context.Context) ([]Room, error)
}

// Room is a disk as the apps see it. Free is what Popcan may still use, -1 while the disk is not ready.
type Room struct {
	Seat string `json:"seat"`
	Free int64  `json:"free"`
	All  int64  `json:"all"`
	// Low takes no downloads, copies or new apps any more. Full stops what grows most there.
	Low  bool `json:"low"`
	Full bool `json:"full"`
	// Ready says that the disk is connected, takes changes and is the one its id names.
	Ready bool `json:"ready"`
}

// SeatsOf answers errors.ErrUnsupported for a runtime that knows only the main disk.
func SeatsOf(r Runtime) (Seats, error) { return part[Seats](r) }

// RoomOf is the disk of a seat, or ErrAway when it is not there or not ready.
func RoomOf(ctx context.Context, r Runtime, seat string) (Room, error) {
	s, err := SeatsOf(r)
	if err != nil {
		return Room{}, err
	}
	all, err := s.Rooms(ctx)
	if err != nil {
		return Room{}, err
	}
	for _, x := range all {
		if x.Seat == seat && x.Ready {
			return x, nil
		}
	}
	return Room{}, ErrAway
}
