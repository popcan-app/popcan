package devices

import (
	"context"
	"net"
	"time"
)

// Side is what a machine does in a copy between two of them, in the words of package carry.
type Side string

const (
	Give Side = "give"
	Take Side = "take"
)

// Carry is one side of a copy between machines. Deep are the folders with databases, relative to the one that is copied:
// their contents are compared at the end. They are arguments of the container, so no connection names a path.
type Carry struct {
	Job  string   `json:"job"`
	Side Side     `json:"side"`
	Deep []string `json:"deep"`
	// Part is which folder of an app, in the order of run.Parts. The phone has one.
	Part int `json:"part"`
	// Drop are the shared folders of an app the end of a copy deletes, none for the phone.
	Drop []string `json:"drop"`
}

type Dial func(ctx context.Context) (net.Conn, error)

// DataCarrier copies the data of a device from or to another machine. A provider without it cannot move its device.
type DataCarrier interface {
	// StartCarry makes the container of one side, or finds it, and answers what opens a connection to its socket. The phone is
	// there and off at the side that takes.
	StartCarry(ctx context.Context, id string, c Carry) (Dial, error)
	// EndCarry removes the container. One that is not there is no error.
	EndCarry(ctx context.Context, id, job string) error
}

// Mark is what lies beside the data of a device since a copy between machines, nothing for data that was never copied.
type Mark struct {
	// Job is the last copy into the data, and Half says that it did not come to its end.
	Job  string `json:"job"`
	Half bool   `json:"half"`
	// Number is the placement under which the data was last taken into use here, 0 while it was not since that copy.
	Number int64 `json:"number"`
}

// CopyMarker knows data that a copy did not finish. StartCarry of the side that takes marks it on that machine before the
// first byte. Until Whole, a restored copy or Delete takes the mark off, whatever would use the data is ErrUnfinished.
type CopyMarker interface {
	Mark(ctx context.Context, id string) (Mark, error)
	// Whole is for a copy that was compared. A mark that is gone is no error, and one of another job is ErrState.
	Whole(ctx context.Context, id, job string) error
	// Used says that the device is in use here from now on under this placement. A lower number changes nothing.
	Used(ctx context.Context, id string, number int64) error
	// DropCarry removes the container of a copy whatever its job is.
	DropCarry(ctx context.Context, id string) error
}

// Trier starts a device that stops by itself after a time unless ConfirmTrial comes. The deadline is on the disk before the
// start and goes on while the machine sleeps.
type Trier interface {
	StartOnTrial(ctx context.Context, id string, trial time.Duration) error
	ConfirmTrial(ctx context.Context, id string) error
}
