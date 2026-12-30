package engine

import "context"

// Looker says what is in a folder of a snapshot, for a restore of one part of it. An Engine may be one.
type Looker interface {
	// Look answers what is directly in folder, ErrNotFound without it and ErrTooLarge above limit entries.
	Look(ctx context.Context, a Area, snapshot, folder string, limit int) ([]Entry, error)
}

type Entry struct {
	Name string
	Dir  bool
	Size int64
	UID  int
}
