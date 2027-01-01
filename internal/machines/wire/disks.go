package wire

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	MaxDrives  = 32
	MaxParts   = 8
	MaxDisks   = 32
	MaxDamaged = 20
	MaxFolders = 50
	// MaxDiskWord is the longest word a disk says of itself, and MaxDiskPath the longest path on one, in bytes.
	MaxDiskWord = 64
	MaxDiskPath = 512
)

var (
	diskID    = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)
	diskPrint = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// ValidDisk says whether id can be that of a disk, ValidPrint whether p can be that of a drive.
func ValidDisk(id string) bool { return diskID.MatchString(id) }

func ValidPrint(p string) bool { return diskPrint.MatchString(p) }

type DiskDo string

const (
	DiskLook   DiskDo = "look"
	DiskUse    DiskDo = "use"
	DiskGuests DiskDo = "guest"
	DiskClose  DiskDo = "close"
	DiskForget DiskDo = "forget"
	DiskCheck  DiskDo = "check"
	DiskErase  DiskDo = "erase"
)

// What the owner saw on the disk, or accepts of it.
const (
	ExpectEmpty = "empty"
	ExpectFiles = "files"
	AcceptOlder = "older"
)

// DiskWish is an order for root and a number it does once. Root finds the disk or the drive by itself.
type DiskWish struct {
	Do     DiskDo `json:"do"`
	Number int64  `json:"number"`
	Disk   string `json:"disk,omitempty"`
	Print  string `json:"print,omitempty"`
	// Expect is ExpectEmpty or ExpectFiles for an erase, and AcceptOlder or nothing for a use.
	Expect string `json:"expect,omitempty"`
}

func (w DiskWish) Check() error {
	disk, drive, expect := w.Disk == "", w.Print == "", w.Expect == ""
	switch w.Do {
	case DiskLook:
	case DiskUse:
		disk, expect = ValidDisk(w.Disk), expect || w.Expect == AcceptOlder
	case DiskGuests:
		drive = drive || ValidPrint(w.Print)
	case DiskClose, DiskForget, DiskCheck:
		disk = ValidDisk(w.Disk)
	case DiskErase:
		drive, expect = ValidPrint(w.Print), w.Expect == ExpectEmpty || w.Expect == ExpectFiles
	default:
		return ErrMessage
	}
	if w.Number <= 0 || w.Number >= 1e16 || !disk || !drive || !expect {
		return ErrMessage
	}
	return nil
}

// Line is the wish as root reads it.
func (w DiskWish) Line() string {
	words := []string{string(w.Do), strconv.FormatInt(w.Number, 10), w.Disk, w.Print, w.Expect}
	return strings.Join(slices.DeleteFunc(words, func(s string) bool { return s == "" }), " ")
}

type DiskState string

const (
	DiskHere     DiskState = "here"
	DiskReadOnly DiskState = "read-only"
	DiskAway     DiskState = "away"
	DiskBroken   DiskState = "broken"
	DiskOlder    DiskState = "older"
	DiskDouble   DiskState = "double"
	DiskClosed   DiskState = "closed"
	DiskHeld     DiskState = "held"
	// DiskUnknown is every word this version does not know.
	DiskUnknown DiskState = "unknown"
)

type DriveContents string

const (
	DriveSystem     DriveContents = "system"
	DriveOther      DriveContents = "other"
	DriveEmpty      DriveContents = "empty"
	DriveFiles      DriveContents = "files"
	DriveUnknown    DriveContents = "unknown"
	DriveLocked     DriveContents = "locked"
	DriveMember     DriveContents = "member"
	DrivePopcan     DriveContents = "popcan"
	DriveUnfinished DriveContents = "unfinished"
)

// Disks is what root of a machine says of its disks. Words of the disks themselves are those of strangers.
type Disks struct {
	// Boot is another one after each start of the machine.
	Boot string `json:"boot"`
	At   int64  `json:"at"`
	// Kind is what the machine is: pc, server or mac.
	Kind    string `json:"kind,omitempty"`
	Did     DiskDo `json:"did,omitempty"`
	Number  int64  `json:"number,omitempty"`
	Ended   string `json:"ended,omitempty"`
	EndedAt int64  `json:"endedAt,omitempty"`
	// Made is the disk an erase made.
	Made    string        `json:"made,omitempty"`
	Drives  []Drive       `json:"drives"`
	Disks   []Disk        `json:"disks"`
	Works   []DiskWork    `json:"works"`
	Damaged []DamagedFile `json:"damaged"`
	Guest   *Guest        `json:"guest,omitempty"`
}

type Drive struct {
	Print string `json:"print"`
	Size  int64  `json:"size"`
	// Bus is sata, nvme, usb, virtio or other.
	Bus      string        `json:"bus"`
	Turning  bool          `json:"turning"`
	Contents DriveContents `json:"contents"`
	Maker    string        `json:"maker"`
	Model    string        `json:"model"`
	Serial   string        `json:"serial"`
	Parts    []DrivePart   `json:"parts"`
	// Health is nil while the drive was not asked or did not answer.
	Health *DriveHealth `json:"health,omitempty"`
}

// DrivePart is a file system or the like. ID is that of a Disk when Popcan made it. Number is 0 for a drive without parts.
type DrivePart struct {
	Number int    `json:"number"`
	Size   int64  `json:"size"`
	Type   string `json:"type"`
	Label  string `json:"label"`
	ID     string `json:"id"`
}

type DriveHealth struct {
	At int64 `json:"at"`
	// Fails is the drive's own word that it is about to fail.
	Fails bool `json:"fails,omitempty"`
	// These four are the counters 5, 187, 197 and 198 of the drive, Cable is 199.
	Moved      int64 `json:"moved,omitempty"`
	Reported   int64 `json:"reported,omitempty"`
	Waiting    int64 `json:"waiting,omitempty"`
	Unreadable int64 `json:"unreadable,omitempty"`
	Cable      int64 `json:"cable,omitempty"`
	// Critical, Spare and SpareLimit are there for NVMe alone.
	Critical   int64 `json:"critical,omitempty"`
	Spare      int64 `json:"spare,omitempty"`
	SpareLimit int64 `json:"spareLimit,omitempty"`
}

// Disk is one on root's list. What is not known is 0.
type Disk struct {
	ID    string    `json:"id"`
	State DiskState `json:"state"`
	Size  int64     `json:"size"`
	// Free is -1 while the disk is not open.
	Free int64 `json:"free"`
	// Errors counts reads and writes that failed since the disk is on the list, Damage the blocks whose contents were wrong.
	Errors int64 `json:"errors"`
	Damage int64 `json:"damage"`
	// Checked is when all of it was read through, Changed when something was written last.
	Checked int64 `json:"checked,omitempty"`
	Changed int64 `json:"changed,omitempty"`
}

// DiskWork goes on beside the orders. Percent is -1 while nobody knows.
type DiskWork struct {
	Disk    string `json:"disk"`
	Do      DiskDo `json:"do"`
	Percent int    `json:"percent"`
	Since   int64  `json:"since"`
}

type DamagedFile struct {
	Disk string `json:"disk"`
	Path string `json:"path"`
}

// Guest is the one disk that is open to look at. Count is how many folders and files lie at its top, Folders the first of them.
type Guest struct {
	Print   string   `json:"print"`
	Type    string   `json:"type"`
	Size    int64    `json:"size"`
	Used    int64    `json:"used"`
	Count   int      `json:"count"`
	Folders []string `json:"folders"`
}

func (d *Disks) ok() bool {
	if d == nil {
		return true
	}
	short := func(all ...string) bool {
		return !slices.ContainsFunc(all, func(s string) bool { return !word(s, MaxDiskWord) })
	}
	positive := func(all ...int64) bool { return !slices.ContainsFunc(all, func(n int64) bool { return n < 0 }) }
	if d.Boot == "" || !short(d.Boot, d.Kind, string(d.Did), d.Ended) || d.Made != "" && !ValidDisk(d.Made) || !positive(d.At, d.Number, d.EndedAt) ||
		len(d.Drives) > MaxDrives || len(d.Disks) > MaxDisks || len(d.Works) > MaxDisks || len(d.Damaged) > MaxDamaged {
		return false
	}
	for _, v := range d.Drives {
		if !ValidPrint(v.Print) || !short(v.Bus, string(v.Contents), v.Maker, v.Model, v.Serial) || v.Size < 0 || len(v.Parts) > MaxParts {
			return false
		}
		for _, p := range v.Parts {
			if p.Number < 0 || p.Size < 0 || !short(p.Type, p.Label, p.ID) {
				return false
			}
		}
		if h := v.Health; h != nil && !positive(h.At, h.Moved, h.Reported, h.Waiting, h.Unreadable, h.Cable, h.Critical, h.Spare, h.SpareLimit) {
			return false
		}
	}
	for _, v := range d.Disks {
		if !ValidDisk(v.ID) || !short(string(v.State)) || v.Free < -1 || !positive(v.Size, v.Errors, v.Damage, v.Checked, v.Changed) {
			return false
		}
	}
	for _, v := range d.Works {
		if !ValidDisk(v.Disk) || !short(string(v.Do)) || v.Percent < -1 || v.Percent > 100 || v.Since < 0 {
			return false
		}
	}
	for _, v := range d.Damaged {
		if !ValidDisk(v.Disk) || v.Path == "" || !word(v.Path, MaxDiskPath) {
			return false
		}
	}
	if g := d.Guest; g != nil {
		return ValidPrint(g.Print) && short(g.Type) && short(g.Folders...) && positive(g.Size, g.Used) && g.Count >= 0 && len(g.Folders) <= MaxFolders
	}
	return true
}

// Fit is the report, or nil when it does not pass the check of Facts.
func (d *Disks) Fit() *Disks {
	if !d.ok() {
		return nil
	}
	return d
}
