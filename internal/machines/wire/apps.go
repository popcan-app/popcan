package wire

import (
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

const (
	AppPull    Kind = "app.pull"
	AppPrepare Kind = "app.prepare"
	// AppFile brings one of the owner's own files.
	AppFile    Kind = "app.file"
	AppStart   Kind = "app.start"
	AppConfirm Kind = "app.confirm"
	AppStop    Kind = "app.stop"
	AppRemove  Kind = "app.remove"
	AppDump    Kind = "app.dump"
	AppSweep   Kind = "app.sweep"
	AppErase   Kind = "app.erase"
	// AppCarry and AppCarryEnd are run.Carries, the others run.Copies. AppBring fills folders beside, AppSwap puts them in
	// place or back, AppDrop deletes them.
	AppCarry    Kind = "app.carry"
	AppCarryEnd Kind = "app.carry-end"
	AppSave     Kind = "app.save"
	AppBring    Kind = "app.bring"
	AppSwap     Kind = "app.swap"
	AppDrop     Kind = "app.drop"
	// AppSettle is run.Shares.
	AppSettle Kind = "app.settle"
	// AppData is run.Data. Its parts are at most MaxAppPart.
	AppData Kind = "app.data"
	// AppDo runs a program in a container. It is the one order about an app that is not given again when nobody knows its end.
	AppDo Kind = "app.do"

	AskApps    Kind = "app.state"
	AskAppLogs Kind = "app.logs"
	// AskAppFiles answers which of the files are not there.
	AskAppFiles Kind = "app.files"
)

const (
	needSlot need = 1 << iota
	needApp
	needImages
	needDatabase
	// needPlace is an order for one placement of an app. Its number is that of the order.
	needPlace
	needAppCarry
	needAppSave
	needAppBring
	needJob
	needSettling
	needFile
	needData
	needCommand
	// orShared is an order that takes the shared folders of a machine for an app too.
	orShared
)

const (
	maxImages = 1024
	// MaxAppPart still fits into an order when it is written as text.
	MaxAppPart = 4 << 20
)

var appOrders = map[Kind]need{
	AppPull: needImages, AppPrepare: needSlot | needPlace, AppFile: needApp | needFile, AppStart: needApp | needPlace, AppConfirm: needApp | needPlace, AppStop: needApp | needPlace,
	AppRemove: needApp | needPlace, AppDump: needApp | needPlace | needDatabase, AppSweep: 0, AppErase: 0,
	AppCarry: needApp | needPlace | needAppCarry, AppCarryEnd: needApp | needPlace | needAppCarry, AppSave: needApp | needPlace | needAppSave | orShared,
	AppBring: needApp | needPlace | needAppBring | needJob | orShared, AppSwap: needApp | needPlace | needJob, AppDrop: needApp | needPlace | needJob | orShared,
	AppSettle: needApp | needPlace | needJob | needSettling | orShared, AppData: needApp | needPlace | needData,
	AppDo: needApp | needPlace | needCommand,
}

// App says that the kind is an order about server apps.
func (k Kind) App() bool {
	_, ok := appOrders[k]
	return ok
}

// App is what the orders about server apps carry. What a kind has no use for is empty.
type App struct {
	// Slot has the secrets of its own app and of no other.
	Slot *run.Slot `json:"slot"`
	App  string    `json:"app"`
	// Images are those AppPull brings and those AppSweep leaves.
	Images   []spec.Image   `json:"images"`
	Trial    time.Duration  `json:"trial"`
	Data     bool           `json:"data"`
	Database *spec.Database `json:"database"`
	Carry    *Carry         `json:"carry"`
	Backup   *Backup        `json:"backup"`
	// Job names what lies beside the folders of the app. Back is for AppSwap: the other way round.
	Job  string `json:"job"`
	Back bool   `json:"back"`
	// Settle is for AppSettle.
	Settle *run.Settling `json:"settle"`
	// Sum and Content are for AppFile.
	Sum     string `json:"sum,omitempty"`
	Content []byte `json:"content,omitempty"`
	// Order is for AppData.
	Order *run.DataOrder `json:"order,omitempty"`
	// Command is for AppDo.
	Command *run.Command `json:"command,omitempty"`
}

func validName(app string, n need) bool {
	if _, shared := spec.SharedIn(app); shared {
		return n&orShared != 0
	}
	return n&needSettling == 0 && spec.ValidApp(app)
}

func readApp(o Order, n need) (any, error) {
	var a App
	if err := strict(o.Args, &a); err != nil {
		return nil, err
	}
	has := func(want need, there bool) bool { return (n&want != 0) == there }
	if !has(needSlot, a.Slot != nil) || !has(needApp, a.App != "") || !has(needDatabase, a.Database != nil) || !has(needPlace, o.Placement > 0) ||
		!has(needAppCarry, a.Carry != nil) || !a.Carry.ok() || !has(needJob, a.Job != "") || a.Job != "" && !ids.Valid(a.Job, JobID) || a.Back && o.Kind != AppSwap || !vault(a.Backup, n) ||
		!has(needSettling, a.Settle != nil) || a.App != "" && !validName(a.App, n) || a.Trial < 0 || a.Trial > run.MaxTrial || len(a.Images) > maxImages {
		return nil, ErrMessage
	}
	if !has(needFile, a.Sum != "") || a.Sum != "" && !spec.ValidSum(a.Sum) || a.Sum == "" && len(a.Content) > 0 || len(a.Content) > spec.MaxFile {
		return nil, ErrMessage
	}
	if !has(needData, a.Order != nil) || a.Order != nil && (a.Order.Check() != nil || len(a.Order.Part) > MaxAppPart) {
		return nil, ErrMessage
	}
	if !has(needCommand, a.Command != nil) || a.Command != nil && a.Command.Check() != nil {
		return nil, ErrMessage
	}
	if s := a.Slot; s != nil && (s.Placement != o.Placement || s.Check() != nil || spec.Check(s.Plan) != nil) {
		return nil, ErrMessage
	}
	if d := a.Database; d != nil && (!spec.ValidService(d.Service) || !word(d.Kind, 64)) {
		return nil, ErrMessage
	}
	for _, i := range a.Images {
		if !i.Fixed() {
			return nil, ErrMessage
		}
	}
	return a, nil
}

// AppLogs is what AskAppLogs asks for. An empty service is all of them, a zero since everything.
type AppLogs struct {
	App     string    `json:"app"`
	Service string    `json:"service"`
	Since   time.Time `json:"since"`
	Most    int       `json:"most"`
}

func (l *AppLogs) check(k Kind) error {
	if l == nil && k == AskApps {
		return nil
	}
	if l == nil || k != AskAppLogs || !spec.ValidApp(l.App) || l.Service != "" && !spec.ValidService(l.Service) || l.Most < 0 || l.Most > run.MaxLines {
		return ErrMessage
	}
	return nil
}

// AppsRoom is what all server apps of a machine may take together and what the disk has for them. It is zero where the
// engine for them is not there.
type AppsRoom struct {
	Memory int64 `json:"memory"`
	Disk   int64 `json:"disk"`
}

// Line names the port on a connection to PortApps: app/service:port.
func (a AppPort) Line() string { return a.App + "/" + a.Service + ":" + strconv.Itoa(a.Port) }

func ParseAppPort(line string) (AppPort, error) {
	app, rest, _ := strings.Cut(line, "/")
	service, port, _ := strings.Cut(rest, ":")
	n, err := strconv.Atoi(port)
	a := AppPort{App: app, Service: service, Port: n}
	if err != nil || a.Check() != nil || a.Line() != line {
		return AppPort{}, ErrMessage
	}
	return a, nil
}

func (a AppPort) Check() error {
	if !spec.ValidApp(a.App) || !spec.ValidService(a.Service) || a.Port < 1 || a.Port > 65535 {
		return ErrMessage
	}
	return nil
}
