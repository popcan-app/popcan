// Package run is the contract of what runs server apps on one machine.
package run

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

const (
	MaxLines = 2000
	// MaxTrial is the longest an app runs without a Confirm.
	MaxTrial = time.Hour
)

var (
	ErrUnavailable = errors.New("run: the apps' engine is not available")
	ErrInvalid     = errors.New("run: not a slot")
	ErrNotFound    = errors.New("run: no such app or service")
	ErrState       = errors.New("run: not allowed in this state")
	// ErrPlacement is a call for a placement that is not the newest one here.
	ErrPlacement = errors.New("run: the app is placed elsewhere or anew")
	// ErrMissing is a Prepare without the images, which only Pull brings.
	ErrMissing = errors.New("run: an image is not here")
	// ErrFiles is a Prepare without the owner's own files, which only PutFile brings.
	ErrFiles = errors.New("run: a file of the owner is not here")
	// ErrThere and ErrPart are answers of Data: the name is taken, and not where the upload goes on.
	ErrThere  = errors.New("run: something of this name is there")
	ErrPart   = errors.New("run: not the next part of the file")
	ErrMemory = errors.New("run: not enough memory for all apps together")
	ErrDisk   = errors.New("run: not enough room on the disk")
	// ErrFolder is a folder that cannot be used: a link is in its way, or its user is not in the image.
	ErrFolder = errors.New("run: a folder of the app cannot be used")
	// ErrGone: the disk of the app is there, and the folders of the app are no longer on it.
	ErrGone = errors.New("run: the files of the app are not on its disk any more")
	// ErrLeft: the disk has files of an app of this name that this machine knows nothing of.
	ErrLeft = errors.New("run: the disk has files of an app of this name already")
	// ErrBefore is an app of this name from before the machine joined. Only Remove with its data makes room for a new one.
	ErrBefore = errors.New("run: an app of this name from before is still here")
	// ErrNeeds is a Start that gave up on a service others wait for. The machine may only be busy.
	ErrNeeds = errors.New("run: a service others wait for did not become ready")
	// ErrDatabase is a database that did not write or read its dump.
	ErrDatabase = errors.New("run: a database of the app did not do it")
	// ErrEngine is an engine that answers and refuses to run anything. Only its restart helps.
	ErrEngine = errors.New("run: the apps' engine refuses to run anything")
	// ErrRefused is an engine or a helper that answered and did not do it. It may be busy, so a few more tries are fair.
	ErrRefused = fmt.Errorf("%w: it refused", ErrUnavailable)
	// ErrHost is a machine without something its setup brings. No waiting helps, only the setup.
	ErrHost = errors.New("run: the machine lacks what its setup brings")
	// ErrRegistry is a registry that did not give an image, ErrRegistryLimit one that gives no more for a while.
	ErrRegistry      = errors.New("run: the registry of an image did not answer as it should")
	ErrRegistryLimit = errors.New("run: the registry gives no more images for a while")
	// ErrLate is a program in a container that did not end in time. It may still run.
	ErrLate = errors.New("run: a program of the app did not end in time")
	// ErrAway is an app whose disk is not connected. Nothing was written anywhere else instead.
	ErrAway = errors.New("run: the disk of the app is not connected")
)

// Short is ErrMemory with the bytes that are missing.
type Short struct{ Missing int64 }

func (s Short) Error() string     { return ErrMemory.Error() }
func (s Short) Is(err error) bool { return err == ErrMemory }

// Slot is one app on one machine. Placement grows with every move of the app.
type Slot struct {
	Plan      spec.Plan `json:"plan"`
	Placement int64     `json:"placement"`
	// Secrets are the values behind the references in the plan. They are in no log, state or error.
	Secrets map[string]string `json:"secrets"`
	// Address is where the page of the app opens, scheme, host and port, or nothing while it has none. Containers depend on
	// it only when Plan.HoldsAddress.
	Address string `json:"address,omitzero"`
	// Given are the values Popcan gives the app, by the names in Plan.Given. They are handled as secrets.
	Given map[string]string `json:"given,omitempty"`
	// Came says that the folders came from another machine or a copy, so they can have places that no image here names.
	Came bool `json:"came,omitempty"`
	// Seat is the disk its folders lie on, empty for the main one. It belongs to the placement: another one needs a higher
	// placement.
	Seat string `json:"seat,omitempty"`
}

// Fill writes the secrets and the address into a text.
func (s Slot) Fill(t spec.Text) string {
	var b strings.Builder
	for _, p := range t {
		b.WriteString(p.Text)
		b.WriteString(s.Secrets[p.Secret])
		b.WriteString(s.Given[p.Given])
		switch p.Address {
		case spec.AddressWhole:
			b.WriteString(s.Address)
		case spec.AddressHost:
			if u, err := url.Parse(s.Address); err == nil {
				b.WriteString(u.Hostname())
			}
		}
	}
	return b.String()
}

func validAddress(at string) bool {
	u, err := url.Parse(at)
	return err == nil && len(at) <= 300 && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && at == u.Scheme+"://"+u.Host
}

// Check says whether the slot has what its plan names. A runtime checks more before it runs anything.
func (s Slot) Check() error {
	if s.Plan.App == "" || s.Placement <= 0 || len(s.Plan.Services) == 0 || len(s.Secrets) != len(s.Plan.Secrets) || !ValidSeat(s.Seat) {
		return ErrInvalid
	}
	if s.Address != "" && !validAddress(s.Address) || s.Address == "" && s.Plan.HoldsAddress() {
		return ErrInvalid
	}
	for _, x := range s.Plan.Secrets {
		if s.Secrets[x.Ref] == "" {
			return ErrInvalid
		}
	}
	for _, name := range s.Plan.Given() {
		if s.Given[name] == "" {
			return ErrInvalid
		}
	}
	for _, x := range s.Plan.Services {
		if x.Image.Digest == "" {
			return ErrInvalid
		}
	}
	return nil
}

type State string

const (
	Prepared State = "prepared"
	Starting State = "starting"
	Healthy  State = "healthy"
	// Failing runs without being healthy, or stopped after it ended too often.
	Failing State = "failing"
	Stopped State = "stopped"
)

// Why is empty for an app that nobody ended, or that ended too often.
type Why string

const (
	// WhyDisk: the disk was nearly full and the app had grown.
	WhyDisk Why = "disk"
	// WhyRoom: after a restart of the machine the limits of all apps were more than there is.
	WhyRoom Why = "memory"
	// WhyEnded: a service ended by itself and is left off.
	WhyEnded Why = "ended"
	// WhyPlan: what is kept of its plan here cannot be read. A new Prepare mends it.
	WhyPlan Why = "plan"
	// WhyEngine: the engine refuses to run anything, whatever the app.
	WhyEngine Why = "engine"
	// WhyHost: the machine lacks what its setup brings.
	WhyHost Why = "host"
	// WhyAway: the disk of the app is not connected. An app that should run starts by itself when it is back.
	WhyAway Why = "disk-away"
	// WhyGone: the disk is there without the folders of the app. It does not start empty by itself.
	WhyGone Why = "files-gone"
)

// Whys are all reasons there are.
var Whys = []Why{"", WhyDisk, WhyRoom, WhyEnded, WhyPlan, WhyEngine, WhyHost, WhyAway}

type AppState struct {
	App       string `json:"app"`
	Placement int64  `json:"placement"`
	// Plan is the spec.Hash of what was started last, or prepared when nothing was. Next is what the next Start runs,
	// when that is another plan, or the same one with folders this machine added since.
	Plan string `json:"plan"`
	Next string `json:"next"`
	// State is Healthy while the page is, also when a service at its side ended or fails: that one says so in Services. An
	// app without a page is as well as the worst of them.
	State State `json:"state"`
	// Why says what ended the app when the runtime did it itself.
	Why Why `json:"why"`
	// Trial says that the app stops by itself unless Confirm comes.
	Trial bool `json:"trial"`
	// Before says that it is from before the machine joined: it does not run, and its placement means nothing.
	Before bool `json:"before"`
	// Seat is the disk its folders lie on, empty for the main one.
	Seat string `json:"seat,omitempty"`
	// Disk is what its data and containers took when they were last measured, 0 when they were not.
	Disk int64 `json:"disk"`
	// Shared is what the shared folders it uses took then, Images its images. A move needs room for both too.
	Shared int64 `json:"shared"`
	Images int64 `json:"images"`
	// AllShared is what all shared folders of the machine took then, whichever app uses them.
	AllShared int64 `json:"allShared"`
	// Memory is the room it takes beside the other apps now, 0 while it should not run.
	Memory   int64          `json:"memory"`
	Services []ServiceState `json:"services"`
	// Host is the inner host the page takes when it refuses the address its visitors use: localhost, with or without a port.
	// Empty is not known or not needed.
	Host string `json:"host,omitzero"`
	// Kept are the places, by service, that an image declares as volumes and the file does not name. The machine gave each a
	// folder of the app, see spec.Plan.Keeping.
	Kept map[string][]string `json:"kept,omitempty"`
}

type ServiceState struct {
	Service string `json:"service"`
	State   State  `json:"state"`
	Exit    int    `json:"exit"`
	// Memory: it, or a process in it, was ended because the limit was reached. It may go on all the same.
	Memory bool      `json:"memory"`
	Since  time.Time `json:"since"`
}

// Line is one line of a log: the app's own words, cut and cleaned.
type Line struct {
	Service string    `json:"service"`
	At      time.Time `json:"at"`
	Error   bool      `json:"error"`
	Text    string    `json:"text"`
}

// Runtime runs the apps of one machine. Every call but Do can be repeated and ends in the same state. A placement lower than
// the newest one that was ever here is ErrPlacement in every call that has one, also after Remove.
type Runtime interface {
	Pull(ctx context.Context, images []spec.Image, said func(devices.Fetched)) error
	// MissingFiles are those of the sums whose files are not here for the app. PutFile brings one; what is not what its sum
	// says is ErrInvalid. What no plan here needs goes with the next Prepare.
	MissingFiles(ctx context.Context, app string, sums []string) ([]string, error)
	PutFile(ctx context.Context, app, sum string, data []byte) error
	// Prepare makes folders, owners, networks and containers. Nothing runs. What runs of an older plan goes on.
	Prepare(ctx context.Context, s Slot) error
	// Start runs what was prepared and answers when every service runs, not when it is healthy. With trial > 0 it is
	// stopped again after that time unless Confirm came. When ctx ends the app stays as far as it came, still wanted: the
	// same Start goes on with it, and Stop ends it.
	Start(ctx context.Context, app string, placement int64, trial time.Duration) error
	Confirm(ctx context.Context, app string, placement int64) error
	Stop(ctx context.Context, app string, placement int64) error
	// Remove leaves the folders unless data is set. With data it refuses an app that runs.
	Remove(ctx context.Context, app string, placement int64, data bool) error
	// State answers everything that is found, known or not, in the order of the names.
	State(ctx context.Context) ([]AppState, error)
	// Logs answers the last most lines, the oldest first. An empty service is all of them.
	Logs(ctx context.Context, app, service string, since time.Time, most int) ([]Line, error)
	// Sweep removes every image but those of keep and of what is prepared or runs here. While an image is fetched or
	// containers are made it does nothing.
	Sweep(ctx context.Context, keep []spec.Image) error
	// Erase removes all apps, known or not, with their data, the shared folders and the images, and forgets the placements.
	Erase(ctx context.Context) error
	// Dump writes the database of a service beside the app's folders, for a copy. The command is fixed for each kind.
	Dump(ctx context.Context, app string, placement int64, d spec.Database) error
	// Do runs a program in a service that runs, one at a time for each app. Unlike all other calls it is not the same when
	// repeated, and an error does not say that nothing was done. A program whose caller left or that is late goes on, and the
	// next one waits for it.
	Do(ctx context.Context, app string, placement int64, c Command) (Result, error)
}
