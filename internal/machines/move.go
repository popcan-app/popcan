package machines

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/popcan-app/popcan/internal/devices"
)

var (
	// ErrNotBuilt: this version of Popcan cannot do it yet. Nothing was changed.
	ErrNotBuilt = errors.New("machines: this version of Popcan cannot do this yet")
	// ErrNoWay: there is no way back, or nothing to stop.
	ErrNoWay = errors.New("machines: there is nothing to go back to or to stop")
	// ErrNoPhone: there is no phone with data that could move.
	ErrNoPhone = errors.New("machines: there is no phone to move")
	// ErrMoving: the phone moves now.
	ErrMoving = fmt.Errorf("%w: the phone moves", ErrState)
	// ErrKept: an older phone that a move left is in the way until the owner goes back to it or deletes it.
	ErrKept = errors.New("machines: a move left an older phone there")
	// ErrTaken: a phone lies there that no move of this one may write over.
	ErrTaken = errors.New("machines: another phone lies there")
	// ErrNewer: the phone there was in use after it was left, so nothing is copied over it.
	ErrNewer = errors.New("machines: the phone there is newer than the one that was left")
	// ErrFile: the file is not this app for that processor with the same signer.
	ErrFile = errors.New("machines: this file does not take the place of the app")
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
	// StepFit is only there when the other machine has another type of processor.
	StepFit     PhoneStep = "fit"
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
	// PhoneTakes starts what the same phone left at a machine it ran on, in place of the one in use.
	PhoneTakes PhoneMoveKind = "take"
)

// PhoneMoveSteps are the steps of each kind in their order. StepSwitch changes the truth.
var PhoneMoveSteps = map[PhoneMoveKind][]PhoneStep{
	PhoneMoves:    {StepCheck, StepPull, StepPrepare, StepWarm, StepStop, StepLast, StepCompare, StepFit, StepTrial, StepSwitch, StepConfirm, StepSweep},
	PhoneReclaims: {StepCheck, StepPrepare, StepStart, StepSwitch, StepSweep},
	PhoneTakes:    {StepCheck, StepStop, StepStart, StepSwitch, StepConfirm, StepSweep},
}

// PhoneTarget is a machine the phone can move to.
type PhoneTarget struct {
	Machine string `json:"machine"`
	Name    string `json:"name" doc:"The owner's word for it"`
	Main    bool   `json:"main" doc:"Popcan runs on this one"`
	Here    bool   `json:"here" doc:"The phone is on this one"`
	Arch    string `json:"arch" enum:",amd64,arm64" doc:"Empty while it is not known"`
	// Crosses is a move to another type of processor, for which phone-move-apps has what happens to each app.
	Crosses  bool      `json:"crosses" doc:"It has another type of processor than the machine the phone is on, so some apps change"`
	Problems []Problem `json:"problems" doc:"What speaks against the phone there"`
	Way      bool      `json:"way" doc:"The way back leads there. A move writes over what it needs, so one that is undone leaves no way back"`
	// Moves says that the engine there can copy a phone and start one on trial. It is true while that is not known.
	Moves   bool  `json:"-"`
	Bytes   int64 `json:"bytes" doc:"What has to go over, 0 when that is not known"`
	Seconds int64 `json:"seconds" doc:"How long the copy takes while the phone runs, 0 when the line was never measured"`
	Pause   int64 `json:"pause" doc:"How long the phone is off, in seconds, 0 when that is not known"`
}

// PhoneMove is a move of the phone that runs, or the last one.
type PhoneMove struct {
	ID       string        `json:"id"`
	Kind     PhoneMoveKind `json:"kind" enum:"move,reclaim,take" doc:"reclaim goes back because the machine of the phone is gone, take starts what the same phone left on a machine it ran on"`
	Step     PhoneStep     `json:"step" enum:"check,pull,prepare,warm,stop,last,compare,fit,trial,switch,confirm,start,sweep"`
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
	Until   int64  `json:"until" doc:"When what is there is deleted; 0 when that waits for the phone in use to be well"`
	// Loses is a way back from a machine that is gone.
	Loses bool `json:"loses" doc:"What the phone wrote since then is lost, because the machine it is on is gone"`
}

// PhoneOther is a phone that lies on a machine where this server does not have it. It is kept off and never deleted
// without the owner's word.
type PhoneOther struct {
	Machine string `json:"machine"`
	Known   bool   `json:"known" doc:"It is what the phone left behind in a move, and goes by itself after a week"`
	Same    bool   `json:"same" doc:"It is the same phone as the one that is in use. One that is not known ran there after the other one was left, so it may be the newer one, and phone-move-take starts it"`
	Half    bool   `json:"half" doc:"It is a copy that was not finished. It can only be deleted"`
	State   string `json:"state" enum:"stopped,starting,running,failed,missing"`
	Copies  int    `json:"copies" doc:"The owner's copies of the phone beside it, which go with it. While there are any, it does not go by itself. -1 when they cannot be counted now"`
}

// AppFate is what a move to another type of processor does to an app.
type AppFate string

const (
	AppRuns  AppFate = "runs"
	AppStore AppFate = "store"
	AppFile  AppFate = "file"
	AppKept  AppFate = "kept"
	AppOff   AppFate = "off"
)

type PhoneApp struct {
	Package string   `json:"package"`
	Name    string   `json:"name,omitempty" doc:"The version, as the app writes it"`
	ABIs    []string `json:"abis" doc:"What its files have code for, empty for an app without any"`
	Fate    AppFate  `json:"fate" enum:"runs,store,file,kept,off" doc:"runs needs nothing, store gets the same version from the catalogue, file gets the owner's file, kept gets the file it had there before, off is switched off and keeps its data until a fitting file is installed over it"`
}

type PhoneMoveState struct {
	Targets []PhoneTarget `json:"targets"`
	Others  []PhoneOther  `json:"others" doc:"Phones that lie on machines where the phone in use is not"`
	Job     *PhoneMove    `json:"job,omitempty" doc:"The move that runs, else the last one"`
	Back    *PhoneBack    `json:"back,omitempty" doc:"The way back that is open now"`
	Asks    []string      `json:"asks" doc:"Machines that do not answer while one of them may have a newer phone than this server remembers. The phone waits for them, or for phone-move-off"`
}

// PhoneMover moves the phone. internal/fleet implements it.
type PhoneMover interface {
	State(ctx context.Context) (PhoneMoveState, error)
	// Move and Back answer as soon as the job is written down.
	Move(ctx context.Context, machine string) (PhoneMove, error)
	Back(ctx context.Context) (PhoneMove, error)
	// Take starts what the phone left at a machine that was given up, with what it wrote there since. The one in use stays
	// off as a way back.
	Take(ctx context.Context, machine string) (PhoneMove, error)
	Stop(ctx context.Context) (PhoneMove, error)
	// Off is the owner's word that the machine the move, or the phone at the start, waits for is turned off and stays so. It is
	// ErrNoWay when none waits.
	Off(ctx context.Context) (PhoneMove, error)
	// Apps says what a move there would do to each app, and File takes the owner's file for one that would be switched off.
	Apps(ctx context.Context, machine string) ([]PhoneApp, error)
	File(ctx context.Context, machine, pkg string, size int64, body io.Reader) error
	// Discard deletes the phone that lies on a machine where the one in use is not.
	Discard(ctx context.Context, machine string) error
}

// PhoneGround is what a PhoneMover needs of the machines. The service implements it. A machine is named here as in the
// rows: empty for that of the server.
type PhoneGround interface {
	// KeyOf answers how the rows name a machine of the list, and IDOf the other way round.
	KeyOf(ctx context.Context, id string) (string, error)
	IDOf(ctx context.Context, key string) (string, error)
	// PhoneAt is the provider of a machine for one placement, wherever the phone is now. close lets go of it.
	PhoneAt(ctx context.Context, key string, placement int64) (p devices.Provider, free func() error, err error)
	// Targets are all machines with what speaks against the phone there.
	Targets(ctx context.Context) ([]PhoneTarget, error)
	// PhoneMoved reads the place again after a switch wrote it down.
	PhoneMoved(ctx context.Context) error
}
