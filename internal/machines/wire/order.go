package wire

import (
	"encoding/json"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/phonefit"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

const (
	// MaxOrders is how many of the last orders a machine can answer again.
	MaxOrders = 200
	// MaxWait is the longest a call waits for an order to end.
	MaxWait = 30 * time.Second
)

// Kind is one line of a closed list. Those of a Question read, all others are an Order.
type Kind string

const (
	PhoneCreate      Kind = "phone.create"
	PhoneStart       Kind = "phone.start"
	PhoneStop        Kind = "phone.stop"
	PhoneDelete      Kind = "phone.delete"
	PhoneResources   Kind = "phone.resources"
	PhoneFetch       Kind = "phone.fetch"
	PhonePull        Kind = "phone.pull"
	PhoneImage       Kind = "phone.image"
	PhoneImageRemove Kind = "phone.image-remove"
	PhoneSidecarPull Kind = "phone.sidecar-pull"
	PhoneSidecar     Kind = "phone.sidecar"
	PhoneToken       Kind = "phone.token"
	PhoneCopy        Kind = "phone.copy"
	PhoneCopyRemove  Kind = "phone.copy-remove"
	PhoneRestore     Kind = "phone.restore"
	// PhoneCopyEmpty makes a copy PhoneBring fills, PhoneSave writes a copy into the backups of the main machine.
	PhoneCopyEmpty Kind = "phone.copy-empty"
	PhoneSave      Kind = "phone.save"
	PhoneBring     Kind = "phone.bring"
	// PhoneConfirm lets a phone go on that PhoneStart started on trial.
	PhoneConfirm  Kind = "phone.confirm"
	PhoneCarry    Kind = "phone.carry"
	PhoneCarryEnd Kind = "phone.carry-end"
	// PhoneWhole says that the copy of a job was compared, PhoneCarryDrop ends one whose job nobody knows any more.
	PhoneWhole     Kind = "phone.whole"
	PhoneCarryDrop Kind = "phone.carry-drop"
	// PhoneUsed says that the phone is in use there from now on, under the placement of the order.
	PhoneUsed Kind = "phone.used"
	// PhoneFit makes the data of a phone that is off fit another type of processor. A look changes nothing.
	PhoneFit Kind = "phone.fit"

	MachineAddresses Kind = "machine.addresses"
	MachineWants     Kind = "machine.wants"
	MachineUpdate    Kind = "machine.update"
	MachineLeave     Kind = "machine.leave"
	MachineSystem    Kind = "machine.system"
	MachineDisks     Kind = "machine.disks"

	AskPhone    Kind = "phone.get"
	AskPhones   Kind = "phone.list"
	AskData     Kind = "phone.data"
	AskMark     Kind = "phone.mark"
	AskCopies   Kind = "phone.copies"
	AskHasImage Kind = "phone.has-image"
	AskStale    Kind = "phone.stale"
	AskFault    Kind = "phone.fault"
	AskSize     Kind = "phone.size"
	AskDisk     Kind = "phone.disk"
	AskEgress   Kind = "phone.egress"
)

type need int

const (
	needID need = 1 << iota
	needSpec
	needResources
	needImage
	needToken
	needName
	needSnapshot
	needSave
	needBring
	needCarry
	needFit
	mayTrial
)

var phoneOrders = map[Kind]need{
	PhoneCreate: needSpec, PhoneStart: needID | mayTrial, PhoneStop: needID, PhoneDelete: needID, PhoneResources: needID | needResources,
	PhoneFetch: 0, PhonePull: needID, PhoneImage: needID, PhoneImageRemove: needImage, PhoneSidecarPull: 0, PhoneSidecar: needID,
	PhoneToken: needID | needToken, PhoneCopy: needID | needName, PhoneCopyRemove: needID | needSnapshot, PhoneRestore: needID | needSnapshot,
	PhoneCopyEmpty: needID | needName, PhoneSave: needID | needSnapshot | needSave, PhoneBring: needID | needSnapshot | needBring,
	PhoneConfirm: needID, PhoneCarry: needID | needCarry, PhoneCarryEnd: needID | needCarry,
	PhoneWhole: needID | needCarry, PhoneCarryDrop: needID, PhoneUsed: needID,
	PhoneFit: needID | needFit,
}

var phoneQuestions = map[Kind]need{
	AskPhone: needID, AskPhones: 0, AskData: needID, AskMark: needID, AskCopies: needID, AskHasImage: 0, AskStale: needID, AskFault: needID,
	AskSize: needID, AskDisk: 0, AskEgress: 0,
}

// Phone is what the orders and questions about a phone carry. What a kind has no use for is empty.
type Phone struct {
	Settings  PhoneSettings      `json:"settings"`
	ID        string             `json:"id"`
	Spec      *devices.Spec      `json:"spec"`
	Resources *devices.Resources `json:"resources"`
	// Image is the one PhoneImage puts the phone on, the one of the settings when it is empty.
	Image    string  `json:"image"`
	Token    string  `json:"token"`
	Name     string  `json:"name"`
	Snapshot string  `json:"snapshot"`
	Peer     *uint32 `json:"peer"`
	Backup   *Backup `json:"backup"`
	// Keep is the phone AskDisk always lists.
	Keep string `json:"keep"`
	// Trial is there for PhoneStart alone: the phone stops by itself after it unless PhoneConfirm comes.
	Trial time.Duration `json:"trial"`
	// Carry is one side of a copy between machines, for PhoneCarry, PhoneCarryEnd and PhoneWhole.
	Carry *Carry `json:"carry"`
	// Fit is there for PhoneFit alone.
	Fit *phonefit.Job `json:"fit"`
}

// Backup is one run on the backups of the phone at the main machine: where they are open for it, for how long, and with what.
type Backup struct {
	// Run is the first part of every path at PortBackups. It is over when the main machine says so.
	Run      string `json:"run"`
	Password string `json:"password"`
	Hint     string `json:"hint"`
	// Tags and At are those of a new snapshot: the clock of this machine may be wrong.
	Tags []string  `json:"tags"`
	At   time.Time `json:"at"`
	// Snapshot is the one PhoneBring reads.
	Snapshot string `json:"snapshot"`
	// Dumped and Size are for apps: the databases were written out before, and how much AppBring needs.
	Dumped bool  `json:"dumped"`
	Size   int64 `json:"size"`
}

// Saved is what PhoneSave answers. The main machine looks for itself whether it is there.
type Saved struct {
	Snapshot string `json:"snapshot"`
	Files    int64  `json:"files"`
	Size     int64  `json:"size"`
	Unread   int    `json:"unread"`
}

func (b *Backup) check(n need) bool {
	if b == nil {
		return n&(needSave|needBring) == 0
	}
	ok := ids.Valid(b.Run, RunID) && len(b.Password) >= 32 && word(b.Password, 128) && hashed(b.Hint) && len(b.Tags) <= 16 && b.Size >= 0
	for _, t := range b.Tags {
		ok = ok && word(t, 512)
	}
	return ok && engine.CheckTags(b.Tags) == nil && (n&needSave == 0 || !b.At.IsZero() && len(b.Tags) > 0) && (n&needBring == 0 || hashed(b.Snapshot))
}

func hashed(id string) bool { return engine.CheckIDs(id) == nil }

// PhoneSettings are those of the main machine a provider reads by itself, so every order and question has them.
type PhoneSettings struct {
	Image string `json:"image"`
	// CA is the certificate, never its key.
	CA string `json:"ca"`
}

func (p Phone) check(n need) error {
	has := func(want need, ok bool) bool { return n&want == 0 || ok }
	if !word(p.Settings.Image, 512) || len(p.Settings.CA) > 16<<10 || strings.Contains(p.Settings.CA, "PRIVATE KEY") ||
		!word(p.Image, 512) || !word(p.Token, 512) || !word(p.Snapshot, 64) || !word(p.Keep, 64) || p.Name != "" && !devices.ValidSnapshotName(p.Name) ||
		p.ID != "" && !devices.ValidID(p.ID) ||
		!has(needID, p.ID != "") || !has(needSpec, p.Spec != nil && p.Spec.Validate() == nil) || !has(needResources, p.Resources != nil && p.Resources.Valid()) ||
		!has(needImage, p.Image != "") || !has(needToken, len(p.Token) >= devices.MinTokenLen) || !has(needName, p.Name != "") || !has(needSnapshot, p.Snapshot != "") || !p.Backup.check(n) ||
		(p.Fit != nil) != (n&needFit != 0) || p.Fit != nil && p.Fit.Check() != nil || (p.Carry != nil) != (n&needCarry != 0) || !p.Carry.ok() || p.Trial < 0 || p.Trial > run.MaxTrial || p.Trial > 0 && n&mayTrial == 0 {
		return ErrMessage
	}
	return nil
}

// Addresses replaces where the machine looks for the main one.
type Addresses struct {
	UDP   []string `json:"udp"`
	Panel string   `json:"panel"`
}

func (a Addresses) Check() error {
	if !addresses(a.UDP) || !word(a.Panel, 512) {
		return ErrMessage
	}
	return nil
}

// Wants is what the machine asks of its own root, as a whole.
type Wants struct {
	Apps bool `json:"apps"`
	// Public are the machine's own addresses its apps must not reach.
	Public []netip.Addr `json:"public"`
}

func (w Wants) Check() error {
	if len(w.Public) > MaxAddresses {
		return ErrMessage
	}
	for _, a := range w.Public {
		if !a.IsValid() || a.Zone() != "" {
			return ErrMessage
		}
	}
	return nil
}

// Update names the image of Popcan by its digest alone. Where it comes from is not for the main machine to say.
type Update struct {
	Digest string `json:"digest"`
}

func (u Update) Check() error {
	hex, ok := strings.CutPrefix(u.Digest, "sha256:")
	if !ok || len(hex) != 64 || strings.Trim(hex, "0123456789abcdef") != "" {
		return ErrMessage
	}
	return nil
}

// Leave ends the bond. With Data what lies there for the main machine goes too.
type Leave struct {
	Data bool `json:"data"`
}

func (Leave) Check() error { return nil }

// Order is work a machine does to its end, whether or not the line holds. The same id is never done twice.
type Order struct {
	Protocol  int             `json:"protocol"`
	ID        string          `json:"id"`
	Term      Term            `json:"term"`
	Kind      Kind            `json:"kind"`
	Placement int64           `json:"placement"`
	Args      json.RawMessage `json:"args"`
}

func (o Order) Check() error {
	if o.Protocol <= 0 || !ids.Valid(o.ID, OrderID) || o.Term.Check() != nil || o.Placement < 0 {
		return ErrMessage
	}
	if _, phone := phoneOrders[o.Kind]; !o.Kind.App() && phone != (o.Placement > 0) {
		return ErrMessage
	}
	_, err := o.Read()
	return err
}

// Read answers Phone, App, Addresses, Wants, Update, Leave, SystemWish, DiskWish or one of those of the main machine, checked for the kind.
func (o Order) Read() (any, error) {
	if n, ok := phoneOrders[o.Kind]; ok {
		return readPhone(o.Args, n)
	}
	if n, ok := appOrders[o.Kind]; ok {
		return readApp(o, n)
	}
	switch o.Kind {
	case MachineAddresses:
		return read[Addresses](o.Args)
	case MachineWants:
		return read[Wants](o.Args)
	case MachineUpdate:
		return read[Update](o.Args)
	case MachineLeave:
		return read[Leave](o.Args)
	case MachineSystem:
		return read[SystemWish](o.Args)
	case MachineDisks:
		return read[DiskWish](o.Args)
	case MainGround:
		return read[MainGrounds](o.Args)
	case MainFetch:
		return read[MainFetches](o.Args)
	case MainDrop:
		return read[MainDrops](o.Args)
	case MainBegin:
		return read[MainBegins](o.Args)
	case MainClear:
		return read[MainClears](o.Args)
	}
	return nil, ErrMessage
}

// Kept is the order as a machine may write it down: args hold tokens and the secrets of apps.
func (o Order) Kept() Order {
	o.Args = nil
	return o
}

func readPhone(b []byte, n need) (any, error) {
	var p Phone
	if err := strict(b, &p); err != nil {
		return nil, err
	}
	if err := p.check(n); err != nil {
		return nil, err
	}
	return p, nil
}

func read[T Message](b []byte) (any, error) {
	var v T
	if err := strict(b, &v); err != nil {
		return nil, err
	}
	if err := v.Check(); err != nil {
		return nil, err
	}
	return v, nil
}

// Question reads and changes nothing, so it has no id and can be asked again.
type Question struct {
	Protocol int   `json:"protocol"`
	Kind     Kind  `json:"kind"`
	Phone    Phone `json:"phone"`
	// Logs is there for AskAppLogs alone.
	Logs *AppLogs `json:"logs"`
	// App is there for AskAppPlan and AskAppFiles.
	App string `json:"app"`
	// Sums are there for AskAppFiles alone, which has App too.
	Sums []string `json:"sums,omitempty"`
}

func (q Question) Check() error {
	if q.Protocol <= 0 {
		return ErrMessage
	}
	if q.Kind == AskAppFiles {
		if q.checkPlan() != nil || len(q.Sums) > spec.MaxFiles || slices.ContainsFunc(q.Sums, func(s string) bool { return !spec.ValidSum(s) }) {
			return ErrMessage
		}
		return nil
	}
	if len(q.Sums) > 0 {
		return ErrMessage
	}
	if q.Kind == AskAppPlan {
		return q.checkPlan()
	}
	if q.App != "" {
		return ErrMessage
	}
	if q.Kind == AskApps || q.Kind == AskAppLogs {
		return q.Logs.check(q.Kind)
	}
	n, ok := phoneQuestions[q.Kind]
	if !ok || q.Logs != nil {
		return ErrMessage
	}
	return q.Phone.check(n)
}

type State string

const (
	Running State = "running"
	Done    State = "done"
	// Cut is an order the machine began and did not end. Its Answer is the refusal of ErrUnknown.
	Cut State = "cut"
)

// Report is how far an order is. While it is Running its Answer is empty and says nothing.
type Report struct {
	ID       string           `json:"id"`
	State    State            `json:"state"`
	Progress *devices.Fetched `json:"progress"`
	Answer   Answer           `json:"answer"`
}

func (r Report) Check() error {
	if !ids.Valid(r.ID, OrderID) || r.State != Running && r.State != Done && r.State != Cut {
		return ErrMessage
	}
	if p := r.Progress; p != nil && (p.Bytes < 0 || p.Total < 0) {
		return ErrMessage
	}
	if err := r.Answer.Check(); err != nil {
		return err
	}
	refused := r.Answer.Refusal
	if r.State == Running && (refused != nil || !r.Answer.empty()) || r.State == Cut && (refused == nil || refused.Code != Refuse(ErrUnknown).Code) {
		return ErrMessage
	}
	return nil
}

// Answer is a result or a refusal. An order without a result has neither.
type Answer struct {
	Result  json.RawMessage `json:"result"`
	Refusal *Refusal        `json:"refusal"`
}

func (a Answer) empty() bool { return len(a.Result) == 0 || string(a.Result) == "null" }

func (a Answer) Check() error {
	if a.Refusal == nil {
		return nil
	}
	if !a.empty() {
		return ErrMessage
	}
	return a.Refusal.Check()
}

// Say makes the answer of a call that returned v and err. v is nil for a call that returns an error alone.
func Say(v any, err error) Answer {
	if err != nil {
		r := Refuse(err)
		return Answer{Refusal: &r}
	}
	if v == nil {
		return Answer{}
	}
	b, err := json.Marshal(v)
	if err != nil {
		return Answer{Refusal: &Refusal{Code: "unavailable"}}
	}
	return Answer{Result: b}
}

// Hear is the other end of Say. Without a result it answers the zero value. What is in the result comes from another machine and has to be checked by who uses it.
func Hear[T any](a Answer) (T, error) {
	var v T
	if a.Refusal != nil {
		return v, a.Refusal.Err()
	}
	if a.empty() {
		return v, nil
	}
	if err := strict(a.Result, &v); err != nil {
		var none T
		return none, err
	}
	return v, nil
}

// Event is one line of EventsPath: a hint to look, never the truth.
type Event struct {
	Phone *devices.Event `json:"phone"`
}

func (e Event) Check() error {
	if e.Phone == nil || !devices.ValidID(e.Phone.DeviceID) {
		return ErrMessage
	}
	return nil
}
