// Package disks is the disks of the machines Popcan runs on: which there are, how they are, what lies on them, and the
// owner's orders about them.
package disks

import (
	"context"
	"errors"

	"github.com/popcan-app/popcan/internal/machines/wire"
)

// Dir is where root opens the disks, each as a folder with the name of its id that is there only while the disk is.
const Dir = "/var/lib/popcan-disks"

// ScopeRead lets an agent read which disks there are.
const ScopeRead = "server.read"

// CodeLost is the code of an order nobody on the machine took up. All others are those of root.
const CodeLost = "lost"

var (
	ErrNoMachine = errors.New("disks: there is no such machine")
	ErrNotFound  = errors.New("disks: there is no such disk")
	ErrNoRoot    = errors.New("disks: nothing on this machine takes care of its disks")
	ErrAway      = errors.New("disks: the machine is away")
	ErrNotReady  = errors.New("disks: the disk cannot be used now")
	ErrDoing     = errors.New("disks: the machine is at another order")
	ErrWorking   = errors.New("disks: work goes on on this disk")
	ErrUsedBy    = errors.New("disks: something lies on this disk")
	ErrUnclear   = errors.New("disks: what lies on this disk cannot be read now")
	ErrName      = errors.New("disks: another disk has this name")
	// These are what root would answer too, said before it is asked.
	ErrChanged = errors.New("disks: this is not the disk that was shown")
	ErrUsed    = errors.New("disks: this disk is in use")
	ErrDouble  = errors.New("disks: two disks cannot be told apart")
	// ErrTyped is a yes to an erase with the wrong characters.
	ErrTyped = errors.New("disks: what was typed does not fit the disk")
)

type DiskList struct {
	Servers []DiskServer `json:"servers"`
}

type DiskServer struct {
	Machine string      `json:"machine" doc:"Its id among the servers; empty for the one Popcan runs on"`
	Name    string      `json:"name" doc:"The owner's word for it; empty for the only one"`
	Main    bool        `json:"main" doc:"Popcan runs on this one"`
	State   string      `json:"state" enum:"works,away,unknown" doc:"away: the disks are those it had last; unknown: nothing on the machine tells about its disks"`
	Kind    string      `json:"kind" enum:"pc,server,mac,unknown" doc:"server: a rented or virtual one, where disks are added at the provider; mac: a virtual machine that has one disk"`
	At      int64       `json:"at" doc:"When the disks were looked at last, in Unix seconds; 0 for never"`
	Disks   []Disk      `json:"disks" doc:"The main disk first, then those the owner uses, also while they are not connected"`
	New     []DiskDrive `json:"new" doc:"Connected drives that are none of these"`
	Guest   *DiskGuest  `json:"guest,omitempty" doc:"The drive that is open to look at. Only the owner's own session gets it"`
	Order   *DiskOrder  `json:"order,omitempty" doc:"The last order about a disk here. While its code is absent it goes on and no other is taken"`
}

type Disk struct {
	ID      string       `json:"id" doc:"Empty for the main disk"`
	Name    string       `json:"name" doc:"Empty for the main disk"`
	Main    bool         `json:"main" doc:"The server starts from it"`
	State   string       `json:"state" enum:"here,read-only,away,broken,older,double,closed,held,unknown" doc:"read-only: it takes no more changes; broken: it is connected and cannot be opened; older: it has older files than it had last time and was not opened; double: two connected disks are copies of each other; closed: Popcan does not use it, since it was taken out or belongs to this Popcan and was not opened here yet. While its drive has no print it is unplugged already; held: it was unplugged while in use, and the server has to be restarted to use it again"`
	Since   int64        `json:"since" doc:"Since when it is in this state, in Unix seconds"`
	SeenAt  int64        `json:"seenAt" doc:"When it was connected last, in Unix seconds"`
	Size    int64        `json:"size"`
	Free    int64        `json:"free" doc:"What can still be written; -1 while the disk is not open"`
	Low     string       `json:"low,omitempty" enum:"almost,stops,full" doc:"almost: a word to the owner; stops: no downloads, copies or backups go there any more; full: what grows most there is stopped"`
	UsedFor string       `json:"usedFor,omitempty" enum:"large,backups" doc:"What the owner wants it for. It decides only what is suggested"`
	Comes   bool         `json:"comes" doc:"The owner plugs it in now and then, so being away is nothing to tell"`
	Drives  []DiskDrive  `json:"drives" doc:"What it consists of; while it is away what it had last"`
	Health  string       `json:"health" enum:"fine,cable,soon,silent" doc:"fine: no signs of trouble, which is no promise; cable: check the cable; soon: replace it soon; silent: it does not tell"`
	Why     []DiskReason `json:"why" doc:"What the health rests on, the gravest first"`
	Damaged []string     `json:"damaged" doc:"Files whose contents are wrong, at most 20. Only the owner's own session gets them"`
	Checked int64        `json:"checked,omitempty" doc:"When all of it was read through last, in Unix seconds"`
	Changed int64        `json:"changed,omitempty" doc:"Of when its files are, in Unix seconds"`
	Things  []DiskThing  `json:"things" doc:"What lies there, the largest first"`
	Unclear bool         `json:"unclear" doc:"Not everything that lies there could be read, so the list may be short and the disk is not taken out"`
	Work    *DiskWork    `json:"work,omitempty" doc:"What goes on beside the orders"`
}

type DiskDrive struct {
	Print    string          `json:"print,omitempty" doc:"Names this drive as it is now, for the orders. It changes when the drive is unplugged or written to, and when the server restarts. Only the owner's own session gets it"`
	Maker    string          `json:"maker" doc:"The words of the drive itself. Only the owner's own session gets them"`
	Model    string          `json:"model" doc:"As maker"`
	Serial   string          `json:"serial" doc:"Only the owner's own session gets it"`
	Size     int64           `json:"size" doc:"In bytes"`
	Bus      string          `json:"bus" enum:"sata,nvme,usb,virtio,other" doc:"How it is connected; virtio is a virtual one"`
	Turning  bool            `json:"turning" doc:"A hard disk and no SSD"`
	Contents string          `json:"contents" enum:"system,other,empty,files,unknown,locked,member,popcan,unfinished" doc:"other: something on the server uses it; unknown: nothing that can be read, which does not mean empty; locked: encrypted; member: it belongs to a group of disks of another system, whose other disks may need it; popcan: a disk of a Popcan; unfinished: erasing it was cut off"`
	Parts    []DiskDrivePart `json:"parts"`
	Health   string          `json:"health" enum:"fine,cable,soon,silent"`
	Why      []DiskReason    `json:"why"`
	LookedAt int64           `json:"lookedAt,omitempty" doc:"When the drive was asked for its health and answered last, in Unix seconds"`
	Erase    DiskEraseAnswer `json:"erase"`
	Advice   *DiskAdvice     `json:"advice,omitempty" doc:"What a new drive is best used for"`
}

type DiskDrivePart struct {
	Number int    `json:"number" doc:"0 for a drive that is not divided"`
	Size   int64  `json:"size"`
	Type   string `json:"type" doc:"As ntfs or ext4"`
	Label  string `json:"label" doc:"The name somebody gave it. Only the owner's own session gets it"`
	Disk   string `json:"disk,omitempty" doc:"The id of the disk of a Popcan it is"`
}

// DiskEraseAnswer is what an erase of this drive needs, or why there is none.
type DiskEraseAnswer struct {
	Refused string `json:"refused,omitempty" enum:"used,double,listed" doc:"used: the server needs it; double: another drive looks the same; listed: it is one of the disks the owner uses and has to be taken out and forgotten first"`
	By      string `json:"by,omitempty" enum:"serial,size" doc:"What is typed: the last four characters of the serial number, or the size. Absent for an empty drive, which needs no typing, and when it is refused"`
	Size    string `json:"size,omitempty" doc:"The size to type, as 4 TB"`
}

type DiskReason struct {
	What  string `json:"what" enum:"fails,places,worn,errors,damage,cable,drops" doc:"fails: the drive says that it is about to fail; places: damaged places; worn: an SSD near its end; errors: reading or writing failed; damage: files whose contents are wrong; cable: errors on the way to the drive; drops: it lost its connection today"`
	Count int64  `json:"count,omitempty"`
	More  int64  `json:"more,omitempty" doc:"How many more than a week ago"`
}

type DiskThing struct {
	Kind     string `json:"kind" enum:"popcan,phone,app,shared,storage,backups"`
	ID       string `json:"id,omitempty" doc:"Of the app or the storage, or the name of the shared folder"`
	Title    string `json:"title"`
	Bytes    int64  `json:"bytes" doc:"-1 while nobody counted"`
	Backup   string `json:"backup" enum:"outside,disk,same,none" doc:"Where its best backup lies: outside of this server, on another disk here, or only on the same disk. Backups themselves have none"`
	BackupAt int64  `json:"backupAt,omitempty" doc:"Of when that backup is, in Unix seconds"`
	BackupOn string `json:"backupOn,omitempty" doc:"The name of its place"`
}

type DiskWork struct {
	Do      string `json:"do" enum:"check"`
	Percent int    `json:"percent" doc:"-1 while nobody knows"`
	Since   int64  `json:"since" doc:"In Unix seconds"`
}

type DiskAdvice struct {
	Do   string `json:"do" enum:"replace,backups,large" doc:"replace: use it instead of a disk that fails or is gone"`
	Disk string `json:"disk,omitempty" doc:"With replace, the id of that disk"`
}

type DiskGuest struct {
	Print   string   `json:"print"`
	Type    string   `json:"type" doc:"As ntfs or ext4"`
	Size    int64    `json:"size"`
	Used    int64    `json:"used"`
	Folders []string `json:"folders" doc:"The names at the top, folders first, at most 50"`
	Count   int      `json:"count" doc:"How many there are"`
}

type DiskOrder struct {
	Number  int64      `json:"number"`
	Machine string     `json:"machine"`
	Do      string     `json:"do" enum:"look,use,guest,close,forget,check,erase"`
	Disk    string     `json:"disk,omitempty" doc:"Its id, for an erase the one that was made"`
	Name    string     `json:"name,omitempty" doc:"The name of the disk at that time"`
	Drive   *DiskDrive `json:"drive,omitempty" doc:"What the owner saw of the drive"`
	At      int64      `json:"at" doc:"In Unix seconds"`
	Code    string     `json:"code,omitempty" enum:"ok,changed,used,double,busy,working,away,broken,older,foreign,unreadable,old,cut-off,failed,lost" doc:"Absent while it goes on. changed: it is another drive than the one shown; used: something uses it; double: two drives cannot be told apart; busy: something still holds the disk, so it must not be unplugged; working: a check goes on; broken: it cannot be opened; older: it has older files than last time; foreign: it is no disk of a Popcan; unreadable: nothing on it can be opened; old: the order came too late; cut-off: the server was restarted in the middle; lost: nobody on the server took it up"`
	EndedAt int64      `json:"endedAt,omitempty" doc:"In Unix seconds"`
}

type DiskWhich struct {
	Machine string `json:"machine,omitempty" maxLength:"64" doc:"The id of the server; empty for the one Popcan runs on"`
}

type DiskChange struct {
	Name    string `json:"name" minLength:"1" maxLength:"60"`
	UsedFor string `json:"usedFor,omitempty" enum:"large,backups"`
	Comes   bool   `json:"comes,omitempty"`
}

type DiskUseInput struct {
	DiskWhich
	Name    string `json:"name,omitempty" maxLength:"60" doc:"Empty keeps the name of a disk that is in the list already"`
	UsedFor string `json:"usedFor,omitempty" enum:"large,backups"`
	Accept  string `json:"accept,omitempty" enum:"older" doc:"older: use it although it has older files than last time"`
}

type DiskCloseInput struct {
	Anyway bool `json:"anyway,omitempty" doc:"Stop what lies there and take it out"`
}

type DiskGuestInput struct {
	DiskWhich
	Print string `json:"print" pattern:"^[0-9a-f]{64}$"`
}

type DiskEraseInput struct {
	DiskWhich
	Name    string `json:"name" minLength:"1" maxLength:"60"`
	UsedFor string `json:"usedFor,omitempty" enum:"large,backups"`
	Print   string `json:"print" pattern:"^[0-9a-f]{64}$" doc:"Of the drive the owner saw"`
	Expect  string `json:"expect" enum:"empty,files" doc:"empty only when the drive was shown as empty"`
	Typed   string `json:"typed,omitempty" maxLength:"32" doc:"What the owner typed to confirm; an empty drive needs none"`
}

// Lying is a thing and the disk it lies on, empty for the main one.
type Lying struct {
	Disk string
	DiskThing
}

// Holder tells what one part of Popcan keeps on the disks of a machine. With an error no disk there is taken out.
type Holder interface {
	Lying(ctx context.Context, machine string) ([]Lying, error)
}

type HolderFunc func(ctx context.Context, machine string) ([]Lying, error)

func (f HolderFunc) Lying(ctx context.Context, machine string) ([]Lying, error) {
	return f(ctx, machine)
}

// Machine is one Popcan runs on. Disks is nil while its root said nothing. Size and Free are those of its main disk, 0 when
// nobody knows.
type Machine struct {
	ID, Name   string
	Main       bool
	Away       bool
	Size, Free int64
	Disks      *wire.Disks
}
