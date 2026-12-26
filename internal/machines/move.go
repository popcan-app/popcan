package machines

import (
	"context"
	"errors"

	"github.com/popcan-app/popcan/internal/devices"
)

var (
	// ErrNotBuilt: this version of Popcan cannot do it yet. Nothing was changed.
	ErrNotBuilt = errors.New("machines: this version of Popcan cannot do this yet")
	// ErrNoWay: there is no way back, or nothing to stop.
	ErrNoWay = errors.New("machines: there is nothing to go back to or to stop")
	// ErrNoPhone: there is no phone with data that could move.
	ErrNoPhone = errors.New("machines: there is no phone to move")
)

type PhoneStep string

const (
	StepCheck PhoneStep = "check"
	// StepPull fetches the image at the other side, StepPrepare makes room for the data there.
	StepPull    PhoneStep = "pull"
	StepPrepare PhoneStep = "prepare"
	StepWarm    PhoneStep = "warm"
	StepStop    PhoneStep = "stop"
	StepLast    PhoneStep = "last"
	StepCompare PhoneStep = "compare"
	StepTrial   PhoneStep = "trial"
	StepSwitch  PhoneStep = "switch"
	StepConfirm PhoneStep = "confirm"
	StepStart   PhoneStep = "start"
	StepSweep   PhoneStep = "sweep"
)

type PhoneMoveKind string

const (
	PhoneMoves PhoneMoveKind = "move"
	// PhoneReclaims goes back to the old side because the machine of the phone is lost.
	PhoneReclaims PhoneMoveKind = "reclaim"
)

// PhoneMoveSteps are the steps of each kind in their order. StepSwitch changes the truth.
var PhoneMoveSteps = map[PhoneMoveKind][]PhoneStep{
	PhoneMoves:    {StepCheck, StepPull, StepPrepare, StepWarm, StepStop, StepLast, StepCompare, StepTrial, StepSwitch, StepConfirm, StepSweep},
	PhoneReclaims: {StepCheck, StepPrepare, StepStart, StepSwitch, StepSweep},
}

// PhoneTarget is a machine the phone can move to.
type PhoneTarget struct {
	Machine  string    `json:"machine"`
	Name     string    `json:"name" doc:"The owner's word for it"`
	Main     bool      `json:"main" doc:"Popcan runs on this one"`
	Here     bool      `json:"here" doc:"The phone is on this one"`
	Problems []Problem `json:"problems" doc:"What speaks against the phone there"`
	Bytes    int64     `json:"bytes" doc:"What has to go over, 0 when that is not known"`
	Seconds  int64     `json:"seconds" doc:"How long the copy takes while the phone runs, 0 when the line was never measured"`
	Pause    int64     `json:"pause" doc:"How long the phone is off, in seconds, 0 when that is not known"`
}

// PhoneMove is a move of the phone that runs, or the last one.
type PhoneMove struct {
	ID       string        `json:"id"`
	Kind     PhoneMoveKind `json:"kind" enum:"move,reclaim" doc:"reclaim goes back because the machine of the phone is gone"`
	Step     PhoneStep     `json:"step" enum:"check,pull,prepare,warm,stop,last,compare,trial,switch,confirm,start,sweep"`
	Steps    []PhoneStep   `json:"steps" doc:"All steps of this kind in their order"`
	Status   string        `json:"status" enum:"running,done,failed,back" doc:"back undid what it had begun"`
	Code     string        `json:"code" doc:"Why it failed or went back; while it runs, what it waits for or why it goes back"`
	Stopping bool          `json:"stopping"`
	From     string        `json:"from"`
	To       string        `json:"to"`
	Started  int64         `json:"started"`
	Ended    int64         `json:"ended"`
	Bytes    int64         `json:"bytes" doc:"What went over"`
	Total    int64         `json:"total" doc:"What has to go over, 0 when that is not known"`
}

// PhoneBack is the way back of the last move, which is open for a week.
type PhoneBack struct {
	Machine string `json:"machine"`
	Since   int64  `json:"since" doc:"When the phone left it"`
	Until   int64  `json:"until" doc:"When what is there is deleted"`
	// Loses is a way back from a machine that is gone.
	Loses bool `json:"loses" doc:"What the phone wrote since then is lost, because the machine it is on is gone"`
}

type PhoneMoveState struct {
	Targets []PhoneTarget `json:"targets"`
	Job     *PhoneMove    `json:"job,omitempty" doc:"The move that runs, else the last one"`
	Back    *PhoneBack    `json:"back,omitempty" doc:"The way back that is open now"`
}

// PhoneMover moves the phone. internal/fleet implements it.
type PhoneMover interface {
	State(ctx context.Context) (PhoneMoveState, error)
	// Move and Back answer as soon as the job is written down.
	Move(ctx context.Context, machine string) (PhoneMove, error)
	Back(ctx context.Context) (PhoneMove, error)
	Stop(ctx context.Context) (PhoneMove, error)
}

// PhoneGround is what a PhoneMover needs of the machines. The service implements it. A machine is named here as in the
// rows: empty for that of the server.
type PhoneGround interface {
	// KeyOf answers how the rows name a machine of the list, and IDOf the other way round.
	KeyOf(ctx context.Context, id string) (string, error)
	IDOf(ctx context.Context, key string) (string, error)
	// PhoneAt is the provider of a machine for one placement, wherever the phone is now. close lets go of it.
	PhoneAt(ctx context.Context, key string, placement int64) (p devices.Provider, free func() error, err error)
	// PhoneMoved reads the place again after a switch wrote it down.
	PhoneMoved(ctx context.Context) error
}
