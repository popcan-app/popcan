package disks

import (
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/popcan-app/popcan/internal/machines/wire"
)

const (
	// File is where popcan-disks, a script of root, writes what it knows. Nobody else can.
	File = "/run/popcan-host/disks"
	// HealthDir has one file for each drive that answered, <print>.json, as smartctl wrote it.
	HealthDir = "/run/popcan-host/disk-health"

	maxReport = 256 << 10
	maxNumber = 1 << 60
)

var (
	token   = regexp.MustCompile(`^[a-z0-9-]{1,32}$`)
	escaped = regexp.MustCompile(`^([A-Za-z0-9._~-]|%[0-9A-F]{2})+$`)
	// In the path of a damaged file the folders stay apart.
	paths  = regexp.MustCompile(`^([A-Za-z0-9._~/-]|%[0-9A-F]{2})+$`)
	states = []wire.DiskState{wire.DiskHere, wire.DiskReadOnly, wire.DiskAway, wire.DiskBroken, wire.DiskOlder, wire.DiskDouble, wire.DiskClosed, wire.DiskHeld}
	buses  = []string{"sata", "nvme", "usb", "virtio"}
	fills  = []wire.DriveContents{wire.DriveSystem, wire.DriveOther, wire.DriveEmpty, wire.DriveFiles, wire.DriveLocked, wire.DriveMember, wire.DrivePopcan, wire.DriveUnfinished}
	orders = []wire.DiskDo{wire.DiskLook, wire.DiskUse, wire.DiskGuests, wire.DiskClose, wire.DiskForget, wire.DiskCheck, wire.DiskErase}
	kinds  = []string{"pc", "server", "mac"}
	codes  = []string{"ok", "changed", "used", "double", "busy", "working", "away", "broken", "older", "foreign", "unreadable", "old", "cut-off", "failed"}
)

// Read is what root says of the disks of this machine and what its drives say of themselves, nil while root says nothing.
func Read(file func(path string) ([]byte, error)) *wire.Disks {
	b, err := file(File)
	if err != nil {
		return nil
	}
	d := Parse(b)
	if d == nil {
		return nil
	}
	for i := range d.Drives {
		if b, err := file(HealthDir + "/" + d.Drives[i].Print + ".json"); err == nil {
			d.Drives[i].Health = ParseHealth(b)
		}
	}
	return d
}

// Parse passes over every line it does not know. It is nil when the file is no report.
func Parse(b []byte) *wire.Disks {
	if len(b) > maxReport || !strings.HasPrefix(string(b), "format 1\n") {
		return nil
	}
	p := parser{d: &wire.Disks{Drives: []wire.Drive{}, Disks: []wire.Disk{}, Works: []wire.DiskWork{}, Damaged: []wire.DamagedFile{}}, at: map[string]int{}}
	for line := range strings.Lines(string(b)) {
		p.line(strings.Split(strings.TrimSuffix(line, "\n"), " "))
	}
	if p.d.Boot == "" || p.d.At == 0 {
		return nil
	}
	return p.d
}

type parser struct {
	d *wire.Disks
	// at is where the drive with this number of the report is in the list.
	at map[string]int
}

// words is how many words follow the first one of a line.
var words = map[string]int{
	"boot": 1, "at": 1, "machine": 1, "wish": 2, "ended": 3, "drive": 9, "part": 6, "disk": 8, "work": 4, "damaged": 2, "guest": 5, "folder": 1,
}

func (p *parser) line(f []string) {
	if n, ok := words[f[0]]; !ok || len(f) != n+1 {
		return
	}
	d, r := p.d, &fields{f: f}
	switch f[0] {
	case "boot":
		d.Boot = r.text(1, wire.MaxDiskWord)
	case "at":
		d.At = r.number(1)
	case "machine":
		d.Kind = oneOf(r.word(1), kinds, "")
	case "wish":
		if do, n := oneOf(wire.DiskDo(r.word(1)), orders, ""), r.number(2); !r.bad && do != "" && n > 0 {
			d.Did, d.Number = do, n
		}
	case "ended":
		if code, at, made := oneOf(r.word(1), codes, "failed"), r.number(2), r.disk(3, true); !r.bad {
			d.Ended, d.EndedAt, d.Made = code, at, made
		}
	case "drive":
		v := wire.Drive{
			Print: r.print(2), Size: r.number(3), Bus: oneOf(r.word(4), buses, "other"), Turning: r.word(5) == "1", Contents: oneOf(wire.DriveContents(r.word(6)), fills, wire.DriveUnknown),
			Maker: r.text(7, wire.MaxDiskWord), Model: r.text(8, wire.MaxDiskWord), Serial: r.text(9, wire.MaxDiskWord), Parts: []wire.DrivePart{},
		}
		if _, twice := p.at[f[1]]; !r.bad && !twice && len(d.Drives) < wire.MaxDrives {
			p.at[f[1]] = len(d.Drives)
			d.Drives = append(d.Drives, v)
		}
	case "part":
		v := wire.DrivePart{Number: int(min(r.number(2), 1<<16)), Size: r.number(3), Type: r.text(4, wire.MaxDiskWord), Label: r.text(5, wire.MaxDiskWord), ID: r.text(6, wire.MaxDiskWord)}
		if i, ok := p.at[f[1]]; ok && !r.bad && len(d.Drives[i].Parts) < wire.MaxParts {
			d.Drives[i].Parts = append(d.Drives[i].Parts, v)
		}
	case "disk":
		v := wire.Disk{ID: r.disk(1, false), State: oneOf(wire.DiskState(r.word(2)), states, wire.DiskUnknown), Size: r.number(3), Free: -1, Errors: r.number(5), Damage: r.number(6), Checked: r.number(7), Changed: r.number(8)}
		if f[4] != "-" {
			v.Free = r.number(4)
		}
		if !r.bad && len(d.Disks) < wire.MaxDisks && !slices.ContainsFunc(d.Disks, func(x wire.Disk) bool { return x.ID == v.ID }) {
			d.Disks = append(d.Disks, v)
		}
	case "work":
		v := wire.DiskWork{Disk: r.disk(1, false), Do: oneOf(wire.DiskDo(r.word(2)), orders, ""), Percent: -1, Since: r.number(4)}
		if f[3] != "-" {
			v.Percent = int(min(r.number(3), 100))
		}
		if !r.bad && v.Do != "" && len(d.Works) < wire.MaxDisks {
			d.Works = append(d.Works, v)
		}
	case "damaged":
		v := wire.DamagedFile{Disk: r.disk(1, false), Path: r.in(paths, 2, wire.MaxDiskPath)}
		if !r.bad && v.Path != "" && len(d.Damaged) < wire.MaxDamaged {
			d.Damaged = append(d.Damaged, v)
		}
	case "guest":
		v := wire.Guest{Print: r.print(1), Type: r.text(2, wire.MaxDiskWord), Size: r.number(3), Used: r.number(4), Count: int(min(r.number(5), 1<<30)), Folders: []string{}}
		if !r.bad && d.Guest == nil {
			d.Guest = &v
		}
	case "folder":
		if name := r.text(1, wire.MaxDiskWord); !r.bad && name != "" && d.Guest != nil && len(d.Guest.Folders) < wire.MaxFolders {
			d.Guest.Folders = append(d.Guest.Folders, name)
		}
	}
}

// fields are the words of one line. bad says that one of them has the wrong form.
type fields struct {
	f   []string
	bad bool
}

func (r *fields) word(i int) string {
	if !token.MatchString(r.f[i]) {
		r.bad = true
	}
	return r.f[i]
}

func (r *fields) number(i int) int64 {
	if r.f[i] == "-" {
		return 0
	}
	n, err := strconv.ParseInt(r.f[i], 10, 64)
	if err != nil || n < 0 || n > maxNumber {
		r.bad = true
		return 0
	}
	return n
}

func (r *fields) print(i int) string {
	r.bad = r.bad || !wire.ValidPrint(r.f[i])
	return r.f[i]
}

func (r *fields) disk(i int, none bool) string {
	if none && r.f[i] == "-" {
		return ""
	}
	r.bad = r.bad || !wire.ValidDisk(r.f[i])
	return r.f[i]
}

// text is what a disk says of itself, in words of whoever had it before.
func (r *fields) text(i, most int) string { return r.in(escaped, i, most) }

func (r *fields) in(form *regexp.Regexp, i, most int) string {
	s := r.f[i]
	if s == "-" {
		return ""
	}
	if !form.MatchString(s) {
		r.bad = true
		return ""
	}
	s, err := url.PathUnescape(s)
	if err != nil || len(s) > most {
		r.bad = true
		return ""
	}
	return strings.TrimSpace(strings.Map(func(c rune) rune {
		if unicode.IsControl(c) || unicode.Is(unicode.Bidi_Control, c) {
			return ' '
		}
		return c
	}, strings.ToValidUTF8(s, "?")))
}

func oneOf[T comparable](v T, known []T, other T) T {
	if slices.Contains(known, v) {
		return v
	}
	return other
}
