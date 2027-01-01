// Package serverapps is the contract of the apps that run on the owner's server beside the phone.
package serverapps

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/popcan-app/popcan/internal/disks/rooms"
	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/serverapps/compose"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// Setting is the key of the switch for server apps, the people the owner invites and the door. Off, no part of it runs.
const Setting = "serverapps.enabled"

const (
	MaxText    = 256 << 10
	MaxAnswers = 100
	MaxSecrets = 100
	// MaxDrafts and MaxDraftsAnHour hold everybody but the owner: apps that never ran, and files kept.
	MaxDrafts       = 10
	MaxDraftsAnHour = 60
	// MaxChecksAnHour holds them too: a check asks registries.
	MaxChecksAnHour = 120
)

var (
	ErrNotFound = errors.New("serverapps: no such app, plan or job")
	ErrInvalid  = errors.New("serverapps: this cannot be used")
	// ErrBusy: a job of the app is running.
	ErrBusy = errors.New("serverapps: the app is being worked on")
	// ErrState: not possible in the state the app is in.
	ErrState = errors.New("serverapps: not possible in this state")
	// ErrTaken: a removed app of this name still has data or secrets here.
	ErrTaken = errors.New("serverapps: a removed app still has this name")
	// ErrChanged: the plan is not the newest draft.
	ErrChanged = errors.New("serverapps: the draft changed meanwhile")
	// ErrYes: the plan wants something the owner has not said yes to.
	ErrYes = errors.New("serverapps: the owner has to agree first")
	// ErrValue: a password the file asks the owner for is missing.
	ErrValue = errors.New("serverapps: a value is missing")
	// ErrFull: MaxDrafts apps wait to be installed.
	ErrFull = errors.New("serverapps: too many apps wait to be installed; the owner has to install or remove one first")
	// ErrOften: MaxDraftsAnHour files were kept, or MaxChecksAnHour checked.
	ErrOften = errors.New("serverapps: too many files were kept or checked in the last hour; go on later")
	// ErrNoPage: the app has no page, or not where it was looked for.
	ErrNoPage = errors.New("serverapps: the app has no such page")
	// ErrUnavailable: the machine or its engine does not answer.
	ErrUnavailable = errors.New("serverapps: the machine of the app does not answer")
)

// By is who asks. Key is "owner" or "token:<id>".
type By struct {
	Key   string
	Label string
	Owner bool
	// Setup is the agent of a setup, which installs nothing without a yes to the plan, whatever agents may do alone.
	Setup bool
}

type State string

const (
	// Draft has a file and never ran.
	Draft      State = "draft"
	Installing State = "installing"
	// Starting should run, and its pages do not answer yet.
	Starting State = "starting"
	Running  State = "running"
	Stopped  State = "stopped"
	Failing  State = "failing"
	// Updating stands still for a job that changes, updates, moves or restores it. No row has it.
	Updating State = "updating"
	// Removed keeps its name, data and secrets until they are deleted too.
	Removed State = "removed"
)

type JobKind string

const (
	Install JobKind = "install"
	Change  JobKind = "change"
	Start   JobKind = "start"
	Stop    JobKind = "stop"
	Restart JobKind = "restart"
	Remove  JobKind = "remove"
	// Copy, Restore, Update, Downgrade, Move and Reclaim are the parts of parts.go. Downgrade goes back from an update, and
	// Reclaim from a move to a machine that is lost.
	Copy      JobKind = "copy"
	Restore   JobKind = "restore"
	Update    JobKind = "update"
	Downgrade JobKind = "downgrade"
	Move      JobKind = "move"
	Reclaim   JobKind = "reclaim"
	// PutAway makes a last copy and takes the app away. A Restore brings it back.
	PutAway JobKind = "putaway"
	// Arrange sets up the sign-in with Popcan and the first settings in the app, which goes on meanwhile.
	Arrange JobKind = "arrange"
)

type Step string

const (
	StepCheck   Step = "check"
	StepPull    Step = "pull"
	StepPrepare Step = "prepare"
	StepStop    Step = "stop"
	StepStart   Step = "start"
	StepSwitch  Step = "switch"
	StepSweep   Step = "sweep"
	StepRemove  Step = "remove"
	// StepWarm copies while the app runs, StepCopy and StepLast when it stands still, StepCompare holds both sides against each other.
	StepWarm    Step = "warm"
	StepCopy    Step = "copy"
	StepLast    Step = "last"
	StepCompare Step = "compare"
	// StepBring fills folders beside those of the app, StepSwap puts them in place.
	StepBring Step = "bring"
	StepSwap  Step = "swap"
	// StepTrial starts at the other side for TrialTime, StepConfirm lets it go on.
	StepTrial   Step = "trial"
	StepConfirm Step = "confirm"
	// StepProve puts the last copy back beside the app once, before the app goes.
	StepProve Step = "prove"
	// StepAccount finds or makes the owner's account, StepSignIn connects the app with Popcan, StepPeople joins the accounts
	// of members, StepSettings makes the first settings.
	StepAccount  Step = "account"
	StepSignIn   Step = "signin"
	StepPeople   Step = "people"
	StepSettings Step = "settings"
)

// Steps are the steps of each kind in their order. StepCopy of an Update stops the app itself, once the copy has its turn.
var Steps = map[JobKind][]Step{
	Install: {StepCheck, StepPull, StepPrepare, StepStart, StepSwitch, StepSweep},
	Change:  {StepCheck, StepPull, StepPrepare, StepStop, StepStart, StepSwitch, StepSweep},
	Start:   {StepStart},
	Stop:    {StepStop},
	Restart: {StepStop, StepStart},
	Remove:  {StepStop, StepRemove},

	Copy:      {StepCopy, StepSweep},
	Restore:   {StepCheck, StepPull, StepBring, StepStop, StepCopy, StepSwap, StepStart, StepSwitch, StepSweep},
	Update:    {StepCheck, StepPull, StepWarm, StepPrepare, StepCopy, StepStart, StepSwitch, StepSweep},
	Downgrade: {StepCheck, StepPull, StepBring, StepStop, StepSwap, StepStart, StepSwitch, StepSweep},
	Move:      {StepCheck, StepPull, StepPrepare, StepWarm, StepStop, StepLast, StepCompare, StepTrial, StepSwitch, StepConfirm, StepSweep},
	Reclaim:   {StepCheck, StepPrepare, StepStart, StepSwitch, StepSweep},
	PutAway:   {StepCheck, StepWarm, StepCopy, StepProve, StepSwitch, StepRemove, StepSweep},
	Arrange:   {StepAccount, StepSignIn, StepPeople, StepSettings},
}

type JobStatus string

const (
	JobRunning JobStatus = "running"
	JobDone    JobStatus = "done"
	JobFailed  JobStatus = "failed"
	// JobBack undid what it had begun.
	JobBack JobStatus = "back"
)

type ServerJob struct {
	ID     string    `json:"id"`
	App    string    `json:"app"`
	Kind   JobKind   `json:"kind" enum:"install,change,start,stop,restart,remove,copy,restore,update,downgrade,move,reclaim,putaway,arrange"`
	Step   Step      `json:"step" enum:"check,pull,prepare,stop,start,switch,sweep,remove,warm,copy,last,compare,bring,swap,trial,confirm,prove,account,signin,people,settings"`
	Steps  []Step    `json:"steps" doc:"All steps of this kind in their order"`
	Status JobStatus `json:"status" enum:"running,done,failed,back" doc:"back undid what it had begun"`
	Code   string    `json:"code" doc:"Why it failed or went back; while it runs, what it waits for or why it goes back"`
	// WaitsSince goes with a code that says what it waits for.
	WaitsSince int64 `json:"waitsSince,omitempty" doc:"Since when it waits for what code says; absent while it does not wait"`
	// Missing goes with the code memory.
	Missing  int64  `json:"missing" doc:"How many bytes of memory are missing, 0 when that is not known"`
	Stopping bool   `json:"stopping"`
	By       string `json:"by" doc:"owner, token:<id>, or popcan for an update the owner lets happen by itself"`
	Started  int64  `json:"started"`
	Ended    int64  `json:"ended"`
	// Bytes and Total are of the images that are fetched now, or of the data that is copied. They stay when the job ended.
	Bytes int64 `json:"bytes"`
	Total int64 `json:"total"`
	// From and To are there for a move, To alone for a reclaim.
	From *string `json:"from,omitempty" doc:"The machine a move leaves; empty is the one of the server"`
	To   *string `json:"to,omitempty" doc:"The machine a move goes to; empty is the one of the server"`
}

type ServerApp struct {
	ID         string          `json:"id" doc:"The name in the file, and in the address"`
	Title      string          `json:"title"`
	Icon       string          `json:"icon"`
	IconPath   string          `json:"iconPath,omitempty" doc:"Its icon as WebP, a path of this server; absent when the shop has none for this name"`
	Machine    string          `json:"machine" doc:"Empty is the machine of the server"`
	Server     string          `json:"server,omitempty" doc:"The owner's word for the machine; absent while all apps are on the one of the server"`
	Seat       string          `json:"seat,omitempty" doc:"The id of the disk its data is on; absent for the one its server starts from"`
	SeatName   string          `json:"seatName,omitempty" doc:"The owner's word for that disk. The code disk-away says that it is not connected, disk-trouble that it is and cannot be used"`
	State      State           `json:"state" enum:"draft,installing,starting,running,stopped,failing,updating,removed" doc:"updating stands still while a job changes, updates, moves or restores it"`
	Code       string          `json:"code" doc:"Why it is in this state, when there is more to say"`
	Since      int64           `json:"since"`
	Page       bool            `json:"page" doc:"The app has a page to open"`
	Address    string          `json:"address" doc:"Where its page opens; empty without a page or an address for apps"`
	Opens      string          `json:"opens,omitempty" doc:"The address with the path of its first page, for a link to press"`
	First      bool            `json:"first,omitempty" doc:"The owner has not seen yet how to sign in to it for the first time; only for the owner"`
	Checked    Checked         `json:"checked,omitempty" enum:"checked,changed" doc:"checked: its file is one Popcan tested. changed: that file with changes beside it. Absent for every other file"`
	Asks       bool            `json:"asks" doc:"A plan waits for the owner's yes"`
	Newer      bool            `json:"newer" doc:"The last look found a newer version of a service"`
	Disk       int64           `json:"disk" doc:"What it takes on the disk, in bytes; 0 when that is not known yet"`
	Pages      []ServerAppPage `json:"pages" doc:"The pages of the parts that are on, the main one last; empty for an app with one page"`
	NoAccounts bool            `json:"noAccounts,omitempty" doc:"It has no accounts of its own: whoever gets to it, by its page or from an app connected to it, can change everything in it"`
	// OwnAccounts and AllShared are what the owner has to know before letting somebody in.
	OwnAccounts bool `json:"ownAccounts,omitempty" doc:"Everybody the owner lets in has an account of their own in it by itself"`
	AllShared   bool `json:"allShared,omitempty" doc:"It shows all shared folders of this server to whoever opens it"`
	// Job is the one that runs, else the last one.
	Job *ServerJob `json:"job,omitempty"`
}

type ServerAppService struct {
	Name   string    `json:"name"`
	Image  string    `json:"image"`
	State  run.State `json:"state" enum:"prepared,starting,healthy,failing,stopped,unknown"`
	Since  int64     `json:"since"`
	Exit   int       `json:"exit"`
	Memory int64     `json:"memory" doc:"The most it may take, in bytes"`
	// MemoryFrom is where that limit comes from.
	MemoryFrom spec.MemoryFrom `json:"memoryFrom" enum:"limit,hint,default" doc:"default is a guess of Popcan: the file names no limit"`
	// OutOfMemory says that the engine ended it for that.
	OutOfMemory bool `json:"outOfMemory"`
}

type ServerAppSecret struct {
	Name string `json:"name"`
	// Ask is what the file asks the owner for; empty when Popcan makes the value.
	Ask   string `json:"ask"`
	Given bool   `json:"given"`
	Gone  bool   `json:"gone,omitempty" doc:"It was there and is no longer in the Stash. Only the owner can give it again"`
}

type ServerAppFiles struct {
	Compose  string            `json:"compose" maxLength:"262144"`
	Override string            `json:"override,omitempty" maxLength:"262144"`
	Answers  map[string]string `json:"answers,omitempty" doc:"Values of variables the file leaves open. They are plain text"`
	// Own are the owner's files beside them by their names below files/, all of them. Nil in what somebody sends means those
	// of the newest version. No answer has them: ServerAppOwnFiles lists them.
	Own map[string]OwnFile `json:"-"`
	// Wish switches parts in what somebody sends. It is written into Override and kept nowhere else.
	Wish map[string]bool `json:"-"`
}

// ServerAppDraft is a file somebody sends.
type ServerAppDraft struct {
	ServerAppFiles
	Parts map[string]bool `json:"parts,omitempty" maxProperties:"8" doc:"Parts of the file to switch on or off, by their ids in include. It is written into the override. One that is not here stays as it is"`
}

func (d ServerAppDraft) files() ServerAppFiles {
	d.Wish = d.Parts
	return d.ServerAppFiles
}

// OwnFile is one of the owner's own files. Blob names what is kept already, Data is what is new.
type OwnFile struct {
	compose.Own
	Blob string
	Data []byte
}

type ServerAppPlan struct {
	Hash     string `json:"hash"`
	Created  int64  `json:"created"`
	Approved int64  `json:"approved"`
	// Asked is when somebody else asked the owner for this plan, By who.
	Asked int64  `json:"asked"`
	By    string `json:"by"`
	// Wishes are what the owner says yes to when the app is new, Changes what differs from the plan that runs.
	Wishes  []spec.Wish   `json:"wishes"`
	Changes []spec.Change `json:"changes"`
	NeedsMe bool          `json:"needsOwner" doc:"Only the owner can apply it"`
	Memory  int64         `json:"memory" doc:"The room it needs beside the other apps, in bytes. A guessed limit counts for less than it allows"`
}

type ServerAppDetail struct {
	ServerApp
	Created  int64              `json:"created"`
	Plan     string             `json:"plan" doc:"The hash of the plan that runs"`
	Services []ServerAppService `json:"services"`
	Web      *spec.Web          `json:"web,omitempty"`
	Login    string             `json:"login" doc:"The name of the first sign-in of the app"`
	Card     *ServerAppCard     `json:"card,omitempty" doc:"How somebody gets in for the first time; only for the owner, absent when there is nothing to say"`
	Known    *ServerAppKnown    `json:"known,omitempty" doc:"The app still has the first password everybody knows. It is not opened to everybody before that is changed; only for the owner"`
	QR       []string           `json:"qr,omitempty" doc:"Opens as a QR code, a row of 0 and 1 for each line; absent when another device cannot open it"`
	Secrets  []ServerAppSecret  `json:"secrets"`
	Shared   []string           `json:"shared" doc:"The shared folders it uses, . for all of them. What lies there is in no copy"`
	// SharedDisk is measured with the app, for all of Shared together.
	SharedDisk int64          `json:"sharedDisk" doc:"What lies in them, in bytes; 0 when that is not known"`
	Files      ServerAppFiles `json:"files" doc:"The newest draft"`
	// Draft is there when the newest plan is not the one that runs.
	Draft     *ServerAppPlan      `json:"draft,omitempty"`
	Places    []ServerAppPlace    `json:"places" doc:"The machines the draft can go to; empty while there is only one, for an app that has data on one, and for everybody but the owner"`
	Seats     []rooms.DiskRoom    `json:"seats,omitempty" doc:"The disks the draft can go to, as in a check"`
	Back      *ServerAppBack      `json:"back,omitempty" doc:"The way back that is open now; only for the owner"`
	OneSignIn *ServerAppOneSignIn `json:"oneSignIn,omitempty" doc:"The sign-in with Popcan and the first settings; only for the owner, absent when the file has neither"`
	Buckets   []ServerAppBucket   `json:"buckets,omitempty" doc:"Where files of the app lie that are not in its folders; only for the owner"`
	Include   []ServerAppInclude  `json:"include" doc:"What can be switched on and off, as it runs now; empty for most apps"`
	Steps     []string            `json:"steps" doc:"What its pack says to do first, in order"`
	StepsSeen bool                `json:"stepsSeen" doc:"The owner has closed them"`
	Know      []string            `json:"know" doc:"What its pack says is good to know"`
	GoesWith  []ServerAppGoesWith `json:"goesWith"`
}

// ServerAppCheck is what became of a file. Without a plan either a line was refused or a value is missing.
type ServerAppCheck struct {
	App        string             `json:"app"`
	Title      string             `json:"title"`
	Lines      []spec.Line        `json:"lines"`
	Unanswered []string           `json:"unanswered" doc:"Variables that need a value"`
	Secrets    []ServerAppSecret  `json:"secrets"`
	Plan       *ServerAppPlan     `json:"plan,omitempty"`
	Known      *ServerAppKnown    `json:"known,omitempty" doc:"The app starts with a password everybody knows"`
	Parts      []ServerAppPart    `json:"parts" doc:"The services of the plan; empty without one"`
	Include    []ServerAppInclude `json:"include" doc:"What can be switched on and off, as in the plan; empty without one"`
	Web        *spec.Web          `json:"web,omitempty" doc:"The page the plan opens"`
	Checked    Checked            `json:"checked,omitempty" enum:"checked,changed" doc:"As for an app"`
	Says       string             `json:"says,omitempty" doc:"What the file says to whoever installs it, plain text of a stranger; only for the owner"`
	Storage    *ServerAppStorage  `json:"storage,omitempty" doc:"The files the app can keep in buckets; only for the owner, absent when there are none"`
	Room       ServerAppRoom      `json:"room"`
	Places     []ServerAppPlace   `json:"places" doc:"The machines a new app can go to; empty while there is only one, and for everybody but the owner"`
	Seats      []rooms.DiskRoom   `json:"seats,omitempty" doc:"The disks of all servers a new app can go to. Absent while no server has more than the disk it starts from, for an app that has data on one, and for everybody but the owner. What speaks against a server is in places alone"`
}

// ServerAppStorage asks where files of an app go: a folder of the app, or a bucket in one of the storages.
type ServerAppStorage struct {
	Asks   []ServerAppStorageAsk  `json:"asks"`
	Offers []objects.StorageOffer `json:"offers" doc:"The usual one first; empty while there is no storage"`
}

type ServerAppStorageAsk struct {
	Slot   string `json:"slot"`
	Ask    string `json:"ask" doc:"Which files these are, plain text of a stranger"`
	Needed bool   `json:"needed" doc:"The app cannot do without a bucket"`
	Folder bool   `json:"folder" doc:"They lie in a folder of the app now, and the bucket would begin empty"`
}

// ServerAppBucket is a bucket of an app, by the name it has in the list of buckets.
type ServerAppBucket struct {
	Slot        string          `json:"slot"`
	Ask         string          `json:"ask"`
	Bucket      string          `json:"bucket"`
	Storage     string          `json:"storage"`
	StorageName string          `json:"storageName"`
	Kind        objects.Kind    `json:"kind" enum:"own,outside"`
	Bytes       int64           `json:"bytes" doc:"As last measured"`
	Measured    int64           `json:"measured" doc:"When, 0 when never"`
	Warning     objects.Warning `json:"warning,omitempty" enum:"no-backup,same-disk,same-account"`
}

type ServerAppPart struct {
	Name       string          `json:"name"`
	Image      string          `json:"image"`
	Memory     int64           `json:"memory" doc:"The most it may take, in bytes"`
	MemoryFrom spec.MemoryFrom `json:"memoryFrom" enum:"limit,hint,default" doc:"default is a guess of Popcan: the file names no limit"`
	Ports      []spec.Port     `json:"ports" doc:"What exists inside; one of them can be the page"`
}

// ServerAppRoom is what the machine has left for apps, 0 when it is not known. No memory left is 1.
type ServerAppRoom struct {
	Memory int64 `json:"memory"`
	Disk   int64 `json:"disk"`
}

type ServerAppApply struct {
	Plan    string            `json:"plan" minLength:"64" maxLength:"64" doc:"The hash of the plan that was looked at"`
	Yes     bool              `json:"yes,omitempty" doc:"The owner agrees to what the plan wishes and changes"`
	Secrets map[string]string `json:"secrets,omitempty" doc:"Passwords the file asks for, or that are gone; only from the owner. With them the plan that runs can be sent again: the app is then started with them"`
	Again   bool              `json:"again,omitempty" doc:"Bring back a removed app with its data; only from the owner"`
	Machine string            `json:"machine,omitempty" maxLength:"40" doc:"Where a new app goes, one of the places of the check; only from the owner. Without it an app stays where it is, and a new one goes to the machine of the server"`
	Seat    string            `json:"seat,omitempty" maxLength:"36" doc:"The disk a new app goes to on that machine, one of the seats of the check; only from the owner. Without it an app stays on its disk, and a new one goes to the disk the server starts from"`
	Storage map[string]string `json:"storage,omitempty" doc:"For each slot of the check the id of a storage, or empty for a folder of the app; only from the owner"`
}

// ServerAppApplied has a job, or says that the owner is asked.
type ServerAppApplied struct {
	Job  *ServerJob `json:"job,omitempty"`
	Asks bool       `json:"asks"`
}

type ServerAppLog struct {
	Lines []run.Line `json:"lines" doc:"The app's own words"`
}

type ServerAppLogQuery struct {
	Service string
	Since   time.Time
	Most    int
}

// Service is all the API asks for. Whatever changes something answers as soon as its job is written down.
type Service interface {
	List(ctx context.Context) ([]ServerApp, error)
	Get(ctx context.Context, app string) (ServerAppDetail, error)
	Logs(ctx context.Context, app string, q ServerAppLogQuery) ([]run.Line, error)
	// Check reads a file and keeps nothing.
	Check(ctx context.Context, app string, f ServerAppFiles, by By) (ServerAppCheck, error)
	// PutDraft keeps the file, and its plan when there is one. A name nobody has yet becomes an app that is a draft.
	PutDraft(ctx context.Context, app string, f ServerAppFiles, by By) (ServerAppCheck, error)
	// RefuseDraft makes the plan that runs the newest one again, with its files.
	RefuseDraft(ctx context.Context, app string, by By) (ServerAppDetail, error)
	Apply(ctx context.Context, app string, in ServerAppApply, by By) (ServerAppApplied, error)
	Start(ctx context.Context, app string, by By) (ServerJob, error)
	// StartEmpty is Start for an app whose data is missing, without that data.
	StartEmpty(ctx context.Context, app string, by By) (ServerJob, error)
	Stop(ctx context.Context, app string, by By) (ServerJob, error)
	Restart(ctx context.Context, app string, by By) (ServerJob, error)
	Remove(ctx context.Context, app string, data bool, by By) (ServerJob, error)
	// RemoveAll is Remove with the data and also the buckets of the app that lie outside.
	RemoveAll(ctx context.Context, app string, by By) (ServerJob, error)
	ShowSecret(ctx context.Context, app, name string) (string, error)
	Job(ctx context.Context, id string) (ServerJob, error)
	// StopJob asks a job to go back. It answers before that is done.
	StopJob(ctx context.Context, id string) (ServerJob, error)
	CopyService
	AwayService
	SharedService
	UpdateService
	MoveService
	ShelfService
	SignInService
	ArrangeService
	SetupService
	FileService
	// Events tells an open panel to read again.
	Events(w http.ResponseWriter, r *http.Request)
}

// Runtimes leads to what runs the apps of a machine; empty is the machine of the server.
type Runtimes interface {
	Apps(ctx context.Context, machine string) (run.Runtime, error)
}

// Volumes says which places an image declares as volumes. Digests may be it too.
type Volumes interface {
	Volumes(ctx context.Context, i spec.Image) ([]string, error)
}

// Digests finds what a tag of an image means now. It fetches no image.
type Digests interface {
	Digest(ctx context.Context, i spec.Image) (string, error)
}

// Files keeps the files of the apps with their history. A tree names one version and is never empty.
type Files interface {
	Put(ctx context.Context, app string, f ServerAppFiles, by By) (tree string, err error)
	// Get answers the newest version for an empty tree, and ErrNotFound for one that is not there.
	Get(ctx context.Context, app, tree string) (ServerAppFiles, error)
	// Data is what is in one of the own files of a version.
	Data(ctx context.Context, app, tree, name string) ([]byte, error)
	Remove(ctx context.Context, app string) error
	// Newest answers the newest tree of every app that has files.
	Newest(ctx context.Context) (map[string]string, error)
	// History lists the versions of an app, the newest first, below the version before. Get takes one of them as a tree.
	History(ctx context.Context, app, before string, most int) (all []FileVersion, more string, err error)
	// Differences compares two versions, an empty from being the one before to.
	Differences(ctx context.Context, app, from, to string) ([]ServerAppFileDiff, error)
	Guide(ctx context.Context, app string) (string, error)
}

// FileVersion is a version of the files with the tree that names what is in them.
type FileVersion struct {
	ServerAppVersionOf
	Tree string
}
