// Package machines is the contract of the machines one Popcan runs on.
package machines

import (
	"context"
	"errors"
	"net"
	"net/http"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/serverapps/run"
)

// Setting is the key of the switch for everything here. Off, no part of it is made.
const Setting = "machines.enabled"

// Machine is what the server can do on one machine. The code that talks to an engine always runs on the machine that
// has it; what is far away answers wire.ErrAway.
type Machine interface {
	ID() string
	// Phone has every optional interface of devices that the fleet asks a provider for.
	Phone() devices.Provider
	Apps() run.Runtime
	Facts(ctx context.Context) (wire.Facts, error)
	Dial(ctx context.Context, end wire.End) (net.Conn, error)
}

const MaxName = 40

var (
	ErrNotFound = errors.New("machines: no such machine or code")
	ErrName     = errors.New("machines: this cannot be a name")
	// ErrMain: the machine Popcan runs on can be neither removed nor updated as one that helps.
	ErrMain = errors.New("machines: Popcan runs on this machine")
	// ErrUsed: the phone or an app is there.
	ErrUsed = errors.New("machines: something still runs there")
	// ErrFull: there are wire.MaxMachines already.
	ErrFull = errors.New("machines: there cannot be more machines")
	// ErrAddress: Popcan has no address another machine could reach.
	ErrAddress = errors.New("machines: Popcan has no address for other machines")
	// ErrPhone: there is a phone already, and it cannot be moved yet.
	ErrPhone = errors.New("machines: there is a phone already")
	// ErrExits: one more exit, and none of them would work.
	ErrExits = errors.New("machines: there cannot be more ways out")
	// ErrFit: the machine has a hard Problem.
	ErrFit = errors.New("machines: it cannot run there")
	// ErrState: not possible while the machine is leaving or updating.
	ErrState = errors.New("machines: not possible in this state")
)

// Service is the machines as the panel sees them. What is far away and does not answer is wire.ErrAway.
type Service interface {
	List(ctx context.Context) ([]Server, error)
	Get(ctx context.Context, id string) (ServerDetail, error)
	// Uses is all that stands on the machine or needs it.
	Uses(ctx context.Context, id string) ([]Use, error)
	Rename(ctx context.Context, id, name string) (Server, error)
	SetExit(ctx context.Context, id string, on bool) (Server, error)
	// Check asks the machine now and measures the line.
	Check(ctx context.Context, id string) (ServerDetail, error)
	Update(ctx context.Context, id string) (Server, error)
	// Remove answers with a machine that is leaving. lost does not ask it and lets it in never again, whatever is on it.
	Remove(ctx context.Context, id string, lost bool) (Server, error)

	NewCode(ctx context.Context) (NewCode, error)
	Code(ctx context.Context, id string) (Code, error)
	DropCode(ctx context.Context, id string) error
	// Hello is wire.ErrClosed while no code is open.
	Hello(ctx context.Context) (wire.Hello, error)

	Phone(ctx context.Context) (PhonePlace, error)
	// PlacePhone says where the phone will be made. It moves none.
	PlacePhone(ctx context.Context, id string) (PhonePlace, error)
	// DeletePhone deletes the phone with its data and the copies on its machine.
	DeletePhone(ctx context.Context) (PhonePlace, error)
	Logins(ctx context.Context) (PhoneLogins, error)
	// AllowLogins goes on after too many logins were asked for, or stops them.
	AllowLogins(ctx context.Context, on bool) (PhoneLogins, error)

	// ServeLink is the tunnel at wire.LinkPath. It asks for no session.
	ServeLink(w http.ResponseWriter, r *http.Request)
	// ServeRemoved answers at wire.RemovedPath only a machine that was removed and proves its key.
	ServeRemoved(w http.ResponseWriter, r *http.Request)
}

type State string

const (
	Works State = "works"
	Away  State = "away"
	// Outdated speaks another version. Nothing new is placed there.
	Outdated State = "outdated"
	Updating State = "updating"
	Leaving  State = "leaving"
)

type Way string

const (
	WayHere   Way = "here"
	WayDirect Way = "direct"
	WayPanel  Way = "panel"
	WayNone   Way = "none"
)

// Server is a machine in the words of the panel.
type Server struct {
	ID       string   `json:"id"`
	Name     string   `json:"name" doc:"The owner's word for it"`
	Main     bool     `json:"main" doc:"Popcan runs on this one"`
	State    State    `json:"state" enum:"works,away,outdated,updating,leaving"`
	Since    int64    `json:"since,omitempty" doc:"Since when it is away, in Unix seconds; absent while it is not"`
	SeenAt   int64    `json:"seenAt" doc:"When it answered last, in Unix seconds"`
	JoinedAt int64    `json:"joinedAt" doc:"In Unix seconds"`
	From     string   `json:"from,omitempty" doc:"The address it joined from (owner only)"`
	Way      Way      `json:"way" enum:"here,direct,panel,none" doc:"How it is reached: it is this one, directly over UDP, through the panel's address, which is slower, or not at all"`
	Version  string   `json:"version" doc:"Its version of Popcan"`
	Arch     string   `json:"arch" doc:"amd64 or arm64, empty while it is not known"`
	CPUs     int      `json:"cpus"`
	Room     Room     `json:"room"`
	Tight    []string `json:"tight" enum:"memory,disk" doc:"What is nearly full"`
	Phone    bool     `json:"phone" doc:"The phone is on it"`
	Apps     []App    `json:"apps" doc:"The server apps on it"`
	Exit     bool     `json:"exit" doc:"Apps of the phone may use the internet from here"`
}

// Room is what the machine said last, also when it is away.
type Room struct {
	Memory     int64 `json:"memory" doc:"In bytes; 0 while it is not known, as all of these"`
	MemoryFree int64 `json:"memoryFree"`
	Disk       int64 `json:"disk"`
	DiskFree   int64 `json:"diskFree"`
}

type App struct {
	ID    string `json:"id"`
	Title string `json:"title" doc:"Display text"`
}

type ServerDetail struct {
	Server
	CheckedAt int64     `json:"checkedAt" doc:"When the checks were made, in Unix seconds; 0 for never"`
	Checks    []Check   `json:"checks"`
	Speed     int64     `json:"speed" doc:"What the line carried when it was measured last, in bits per second; 0 for never"`
	Problems  []Problem `json:"problems" doc:"What speaks against the phone on this machine"`
}

// Check is one check of the machine. Its id is a word of internal/doctor, or line for the way to it.
type Check struct {
	ID     string `json:"id"`
	Status string `json:"status" enum:"ok,warn,fail"`
	Detail string `json:"detail,omitempty" doc:"The machine's own words, untrusted display text (owner only)"`
}

type ProblemCode string

const (
	ProblemAway      ProblemCode = "away"
	ProblemOutdated  ProblemCode = "outdated"
	ProblemLeaving   ProblemCode = "leaving"
	ProblemProcessor ProblemCode = "processor"
	ProblemBinder    ProblemCode = "binder"
	ProblemMemory    ProblemCode = "memory"
	ProblemDisk      ProblemCode = "disk"
	ProblemLine      ProblemCode = "line"
	// ProblemCopying is a backup that is made or brought back now, for a move of Popcan itself.
	ProblemCopying ProblemCode = "copying"
	// ProblemMove: Popcan cannot copy a phone from or to it yet.
	ProblemMove ProblemCode = "move"
	// ProblemTaken: a phone lies there that no move may write over.
	ProblemTaken ProblemCode = "taken"
	// ProblemEngine: the part that runs server apps is not there, or the machine is too small for it.
	ProblemEngine ProblemCode = "engine"
	// ProblemStarting is that part while it is still made ready, as right after the machine joined.
	ProblemStarting ProblemCode = "starting"
	// ProblemShared and ProblemConnected: what the app wants to use is with an app on another machine.
	ProblemShared    ProblemCode = "shared"
	ProblemConnected ProblemCode = "connected"
	// ProblemStorage: only apps on the machine of the server get a bucket.
	ProblemStorage ProblemCode = "storage"
	// ProblemSignIn: people get into the app with their Popcan, which only apps on the machine of the server can ask.
	ProblemSignIn ProblemCode = "signin"
)

// Problem speaks against placing something on a machine. A hard one forbids it, any other is said first.
type Problem struct {
	Code ProblemCode `json:"code" enum:"away,outdated,leaving,processor,binder,memory,disk,line,move,taken,engine,starting,shared,connected,storage,signin" doc:"line is a slow one, move that this version cannot move a phone from or to it, taken that a phone lies there which only the owner may delete or take, engine that nothing there runs server apps, starting that this is still made ready and works in a moment; shared and connected are about an app on another machine, storage is an app with files in a bucket, which only the server of Popcan gives, signin is an app people get into with their Popcan, which works only on that server"`
	Hard bool        `json:"hard" doc:"It cannot be placed there"`
	Need int64       `json:"need,omitempty" doc:"What memory or disk it needs, in bytes"`
	Have int64       `json:"have,omitempty" doc:"What is there, in bytes"`
	// Subject goes with shared and connected.
	Subject string `json:"subject,omitempty" doc:"The shared folder or the other app"`
}

type UseKind string

const (
	// UsePhone and UseApp are on the machine, and it cannot be removed while one is.
	UsePhone UseKind = "phone"
	UseApp   UseKind = "app"
	// UseExit is an app of the phone that uses the internet from there.
	UseExit UseKind = "exit"
	// UseRouted is an app of the phone that leaves through a VPN or another machine, while the phone is on this one.
	UseRouted UseKind = "routed"
	// UseTask needs the phone, while the phone is on this one.
	UseTask UseKind = "task"
	// UseKept is what an app or the phone left there for its way back. It keeps no machine from being removed.
	UseKept UseKind = "kept"
)

// Use is one thing that a machine takes along when it is away or removed.
type Use struct {
	Kind   UseKind `json:"kind" enum:"phone,app,exit,routed,task,kept" doc:"kept is what an app or the phone left there for its way back, and goes with the machine. While the machine is away: the phone and an app go on there and cannot be reached, exit and routed are apps of the phone without internet, and a task waits"`
	ID     string  `json:"id" doc:"The id of the app or the task, or the package of the phone's app. Empty for exit and routed: every app without an exit of its own"`
	Title  string  `json:"title,omitempty" doc:"Display text; empty when only the id is known"`
	Copies int     `json:"copies,omitempty" doc:"Copies of the phone beside a kept one, which go too; -1 when they cannot be counted now"`
}

type NewCode struct {
	ID        string `json:"id"`
	Command   string `json:"command" doc:"The line to type on the other machine, with the code in it. It is shown this once"`
	ExpiresAt int64  `json:"expiresAt" doc:"In Unix seconds"`
}

type CodeState string

const (
	CodeOpen    CodeState = "open"
	CodeUsed    CodeState = "used"
	CodeExpired CodeState = "expired"
)

type Code struct {
	ID        string    `json:"id"`
	State     CodeState `json:"state" enum:"open,used,expired"`
	ExpiresAt int64     `json:"expiresAt" doc:"In Unix seconds"`
	UsedAt    int64     `json:"usedAt,omitempty" doc:"In Unix seconds"`
	Machine   *Server   `json:"machine,omitempty" doc:"The machine that joined with it, unless it is gone"`
}

type PhonePlace struct {
	Machine string  `json:"machine" doc:"Where the phone is, or will be made"`
	Made    bool    `json:"made" doc:"There is a phone, so it stays where it is"`
	Places  []Place `json:"places" doc:"All machines, this one too"`
}

type Place struct {
	Machine  string    `json:"machine"`
	Name     string    `json:"name"`
	Main     bool      `json:"main"`
	Problems []Problem `json:"problems"`
}

// PhoneLogins is what the phone on another machine got out of Stash. On the main machine nothing is noted.
type PhoneLogins struct {
	Machine   string       `json:"machine" doc:"The machine the phone is on; empty for the one Popcan runs on, where logins are not held back"`
	StoppedAt int64        `json:"stoppedAt,omitempty" doc:"Since when no login goes there, in Unix seconds"`
	Asked     []PhoneLogin `json:"asked" doc:"What was asked for in the last hour, or in the hour before it stopped, the newest first"`
}

type PhoneLogin struct {
	Entry    string `json:"entry" doc:"The id of the login in Stash"`
	Title    string `json:"title"`
	Target   string `json:"target" doc:"The app or site it is for"`
	AskedAt  int64  `json:"askedAt" doc:"In Unix seconds"`
	SentAt   int64  `json:"sentAt,omitempty" doc:"When it went there, in Unix seconds; absent when it did not"`
	FilledAt int64  `json:"filledAt,omitempty" doc:"When the phone said that it is filled in, in Unix seconds"`
}
