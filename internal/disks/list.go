package disks

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/machines/wire"
)

const (
	refusedUsed   = "used"
	refusedDouble = "double"
	refusedListed = "listed"

	backupOutside = "outside"
	backupDisk    = "disk"

	gb = 1_000_000_000

	goneLong = 7 * 24 * time.Hour
	lieFor   = 20 * time.Second
)

// room says how full a disk is. A further disk needs twice as much free, since its file system also needs room to delete.
func room(size, free int64, main bool) string {
	stops, full := int64(10<<30), int64(5<<30)
	if main {
		stops, full = 5<<30, 2<<30
	}
	switch {
	case free < 0 || size <= 0:
		return ""
	case free < full:
		return "full"
	case free < stops:
		return "stops"
	case free < min(size/10, 50*gb):
		return "almost"
	}
	return ""
}

// drive is one as the panel shows it, without what an erase of it needs.
func (st *state) drive(v wire.Drive) DiskDrive {
	d := DiskDrive{
		Print: v.Print, Maker: v.Maker, Model: v.Model, Serial: v.Serial, Size: v.Size, Bus: v.Bus, Turning: v.Turning, Contents: string(v.Contents), Parts: []DiskDrivePart{},
	}
	for _, p := range v.Parts {
		x := DiskDrivePart{Number: p.Number, Size: p.Size, Type: p.Type, Label: p.Label}
		if id := strings.ToLower(p.ID); v.Contents == wire.DrivePopcan && wire.ValidDisk(id) {
			x.Disk = id
		}
		d.Parts = append(d.Parts, x)
	}
	t := st.health[driveKey(v)]
	if t == nil && v.Health != nil {
		t = &told{first: *v.Health, week: *v.Health, last: *v.Health}
	}
	d.Health, d.Why = judge(t)
	if t != nil {
		d.LookedAt = t.last.At
	}
	return d
}

func alike(a, b wire.Drive) bool {
	if a.Serial != "" || b.Serial != "" {
		return a.Serial == b.Serial
	}
	return a.Maker == b.Maker && a.Model == b.Model && a.Size == b.Size
}

// erase is what an erase of a drive needs, or why there is none. Root looks at all of it again.
func (st *state) erase(d *wire.Disks, v wire.Drive) DiskEraseAnswer {
	if v.Contents == wire.DriveSystem || v.Contents == wire.DriveOther {
		return DiskEraseAnswer{Refused: refusedUsed}
	}
	if slices.ContainsFunc(v.Parts, func(p wire.DrivePart) bool {
		id := strings.ToLower(p.ID)
		return st.listed(id) || entryOf(d, id) != nil
	}) {
		return DiskEraseAnswer{Refused: refusedListed}
	}
	if v.Contents == wire.DriveEmpty {
		return DiskEraseAnswer{}
	}
	if slices.ContainsFunc(d.Drives, func(x wire.Drive) bool { return x.Print != v.Print && alike(x, v) }) {
		return DiskEraseAnswer{Refused: refusedDouble}
	}
	by, text := confirms(v.Serial, v.Size)
	if by == "size" {
		return DiskEraseAnswer{By: by, Size: text}
	}
	return DiskEraseAnswer{By: by}
}

func (s *Service) List(ctx context.Context) (DiskList, error) {
	s.mu.Lock()
	st, err := s.sync(ctx)
	s.mu.Unlock()
	if err != nil {
		return DiskList{}, err
	}
	out := DiskList{Servers: []DiskServer{}}
	for _, m := range st.machines {
		v, err := s.server(ctx, st, m)
		if err != nil {
			return DiskList{}, err
		}
		out.Servers = append(out.Servers, v)
	}
	return out, nil
}

func (s *Service) server(ctx context.Context, st *state, m Machine) (DiskServer, error) {
	v := DiskServer{Machine: keyOf(m), Name: m.Name, Main: m.Main, State: "works", Kind: "unknown", Disks: []Disk{}, New: []DiskDrive{}}
	r := m.Disks
	switch {
	case m.Away:
		v.State = "away"
	case r == nil:
		v.State = "unknown"
	}
	if r == nil {
		r = &wire.Disks{}
	} else {
		v.At = r.At
		if r.Kind != "" {
			v.Kind = r.Kind
		}
	}
	lying, clear := s.lying(ctx, keyOf(m))
	if main := drivesOf(r, ""); len(main) > 0 {
		v.Disks = append(v.Disks, st.main(m, r, main))
	}
	for i := range st.disks {
		if d := &st.disks[i]; d.Machine == keyOf(m) {
			v.Disks = append(v.Disks, st.view(s.o.Now(), d, r))
		}
	}
	for i := range v.Disks {
		v.Disks[i].Things, v.Disks[i].Unclear = on(lying, v.Disks[i].ID), !clear
	}
	backed := slices.ContainsFunc(lying, func(l Lying) bool { return l.Backup == backupDisk })
	for _, x := range r.Drives {
		if x.Contents == wire.DriveSystem || slices.ContainsFunc(x.Parts, func(p wire.DrivePart) bool {
			d := st.disk(strings.ToLower(p.ID))
			return d != nil && d.Machine == keyOf(m)
		}) {
			continue
		}
		n := st.drive(x)
		n.Erase = st.erase(r, x)
		if n.Erase.Refused == "" && v.State == "works" && v.Kind != "mac" {
			n.Advice = advise(s.o.Now(), n, v.Disks, backed)
		}
		v.New = append(v.New, n)
	}
	if g := r.Guest; g != nil && v.State == "works" {
		v.Guest = &DiskGuest{Print: g.Print, Type: g.Type, Size: g.Size, Used: g.Used, Folders: slices.Concat([]string{}, g.Folders), Count: g.Count}
	}
	last, err := s.o.Store.Q.DiskOrderLast(ctx, keyOf(m))
	if errors.Is(err, sql.ErrNoRows) {
		return v, nil
	}
	if err != nil {
		return v, err
	}
	o := orderOf(last)
	v.Order = &o
	return v, nil
}

// main is the disk the machine starts from, which has no row.
func (st *state) main(m Machine, r *wire.Disks, drives []wire.Drive) Disk {
	d := Disk{Main: true, State: string(wire.DiskHere), SeenAt: r.At, Size: m.Size, Free: m.Free, Drives: []DiskDrive{}, Damaged: []string{}}
	if d.Size <= 0 {
		d.Free = -1
		for _, v := range drives {
			d.Size += v.Size
		}
	}
	d.Low = room(d.Size, d.Free, true)
	for _, v := range drives {
		x := st.drive(v)
		x.Erase = DiskEraseAnswer{Refused: refusedUsed}
		d.Drives = append(d.Drives, x)
	}
	d.Health, d.Why = together(d.Drives, nil)
	return d
}

func (st *state) view(now time.Time, d *disk, r *wire.Disks) Disk {
	v := Disk{
		ID: d.ID, Name: d.Name, State: d.State, Since: d.StateAt, SeenAt: d.SeenAt, Free: -1, UsedFor: d.UsedFor, Comes: d.Comes == 1, Drives: []DiskDrive{}, Damaged: []string{},
	}
	for _, x := range drivesOf(r, d.ID) {
		y := st.drive(x)
		y.Erase = DiskEraseAnswer{Refused: refusedListed}
		v.Drives = append(v.Drives, y)
	}
	if len(v.Drives) == 0 && (json.Unmarshal([]byte(d.Drives), &v.Drives) != nil || v.Drives == nil) {
		v.Drives = []DiskDrive{}
	}
	why := []DiskReason{}
	if e := entryOf(r, d.ID); e != nil {
		v.Size, v.Checked, v.Changed = e.Size, e.Checked, e.Changed
		if open(wire.DiskState(d.State)) {
			v.Free, v.SeenAt = e.Free, max(r.At, d.SeenAt)
			v.Low = room(v.Size, v.Free, false)
		}
		for _, f := range r.Damaged {
			if f.Disk == d.ID {
				v.Damaged = append(v.Damaged, f.Path)
			}
		}
		if n := max(e.Damage, int64(len(v.Damaged))); n > 0 {
			why = append(why, DiskReason{What: "damage", Count: n})
		}
	}
	if len(d.notes.Days) > 1 {
		why = append(why, DiskReason{What: "errors", Count: d.notes.Errors})
	}
	if n := recent(now, d.notes.Drops); n >= manyDrops {
		why = append(why, DiskReason{What: "drops", Count: int64(n)})
	}
	v.Health, v.Why = together(v.Drives, why)
	if v.Size == 0 {
		for _, x := range v.Drives {
			v.Size = max(v.Size, x.Size)
		}
	}
	for _, w := range r.Works {
		if w.Disk == d.ID && w.Do == wire.DiskCheck {
			v.Work = &DiskWork{Do: string(w.Do), Percent: w.Percent, Since: w.Since}
		}
	}
	return v
}

func recent(now time.Time, at []int64) int {
	n := 0
	for _, t := range at {
		if now.Unix()-t < int64(dropsIn/time.Second) {
			n++
		}
	}
	return n
}

// together is the health of a disk: what its drives say of themselves and what was seen of it here.
func together(drives []DiskDrive, why []DiskReason) (string, []DiskReason) {
	none, all := healthSilent, slices.Concat([]DiskReason{}, why)
	for _, d := range drives {
		if d.Health != healthSilent {
			none = healthFine
		}
		all = append(all, d.Why...)
	}
	return healthOf(all, none), all
}

// advise is what a new drive is best used for. A USB drive takes the place of another one on USB alone.
func advise(now time.Time, v DiskDrive, disks []Disk, backed bool) *DiskAdvice {
	usb := func(x DiskDrive) bool { return x.Bus == "usb" }
	for _, d := range disks {
		dead := d.State == string(wire.DiskBroken) || d.State == string(wire.DiskAway) && !d.Comes && now.Sub(time.Unix(d.Since, 0)) >= goneLong
		if d.Main || d.Health != healthSoon && !dead || v.Bus == "usb" && !slices.ContainsFunc(d.Drives, usb) {
			continue
		}
		need := d.Size
		if d.Free >= 0 {
			need -= d.Free
		}
		if v.Size > need {
			return &DiskAdvice{Do: "replace", Disk: d.ID}
		}
	}
	if !backed || v.Bus == "usb" {
		return &DiskAdvice{Do: "backups"}
	}
	return &DiskAdvice{Do: "large"}
}

// lie is what lies on the disks of one machine, as last asked.
type lie struct {
	at    time.Time
	all   []Lying
	clear bool
}

type lies struct {
	mu   sync.Mutex
	by   map[string]lie
	turn int
}

func (s *Service) forgetLying() {
	s.lies.mu.Lock()
	clear(s.lies.by)
	s.lies.turn++
	s.lies.mu.Unlock()
}

func (s *Service) lying(ctx context.Context, machine string) ([]Lying, bool) {
	s.lies.mu.Lock()
	l, ok := s.lies.by[machine]
	turn := s.lies.turn
	s.lies.mu.Unlock()
	if ok && s.o.Now().Sub(l.at) < lieFor {
		return l.all, l.clear
	}
	all, err := s.ask(ctx, machine)
	if err != nil {
		s.o.Log.Warn("not everything on the disks is known", "machine", machine, "err", err)
	}
	if ctx.Err() == nil {
		s.lies.mu.Lock()
		if s.lies.turn == turn {
			s.lies.by[machine] = lie{s.o.Now(), all, err == nil}
		}
		s.lies.mu.Unlock()
	}
	return all, err == nil
}

// on are the things on one disk, the largest first.
func on(all []Lying, id string) []DiskThing {
	out := []DiskThing{}
	for _, l := range all {
		if l.Disk == id {
			out = append(out, l.DiskThing)
		}
	}
	slices.SortStableFunc(out, func(a, b DiskThing) int {
		switch {
		case a.Bytes > b.Bytes:
			return -1
		case a.Bytes < b.Bytes:
			return 1
		}
		return strings.Compare(a.Title, b.Title)
	})
	return out
}
