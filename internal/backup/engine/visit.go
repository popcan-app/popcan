package engine

import (
	"context"
	"net/netip"
	"time"
)

// Visit is one run of somebody else on an area: the way in is open for it alone and lets it add but not delete.
type Visit struct {
	Run      string
	Password Secret
	Hint     string
	Tags     []string
	At       time.Time
	Snapshot string
}

// Visitor reads or writes the data itself, on this machine or another one.
type Visitor struct {
	// Address is where it comes from.
	Address netip.Addr
	Save    func(ctx context.Context, v Visit, said func(Progress)) (Snapshot, error)
	Bring   func(ctx context.Context, v Visit, said func(Progress)) error
}

// Visits is an Engine that can let a Visitor in.
type Visits interface {
	SaveBy(ctx context.Context, a Area, by Visitor, tags []string, said func(Progress)) (Snapshot, error)
	BringBy(ctx context.Context, a Area, snapshot string, by Visitor, said func(Progress)) error
}
