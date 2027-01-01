package disks

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	// takesUp is how long root may take to begin with an order before it counts as lost. It refuses one of two minutes, and
	// the report of another machine comes once a minute.
	takesUp    = 2*time.Minute + 15*time.Second
	takesUpFar = 5 * time.Minute

	seenEvery = 5 * time.Minute
	week      = 7 * 24 * time.Hour
	dropsIn   = 24 * time.Hour
	manyDrops = 3
	maxName   = 60

	// These rows of disk_health are no drives: which drives the owner heard of, and what was said of a main disk.
	seenKey = "seen:"
	mainKey = "main:"
)

// notes are what Popcan keeps of a disk besides its row.
type notes struct {
	// Told is when the owner was told of something that still holds.
	Told map[string]int64 `json:"told,omitempty"`
	// Errors is the last count, Days the first and the last day it grew.
	Errors int64   `json:"errors,omitempty"`
	Days   []int64 `json:"days,omitempty"`
	// Drops are when it went away while it was in use, Boot the start of the machine it was last seen in.
	Drops []int64 `json:"drops,omitempty"`
	Boot  string  `json:"boot,omitempty"`
}

func notesOf(text string) notes {
	var n notes
	if json.Unmarshal([]byte(text), &n) != nil {
		n = notes{}
	}
	if n.Told == nil {
		n.Told = map[string]int64{}
	}
	return n
}

type disk struct {
	db.Disk
	notes notes
}

// state is all machines with their reports and the rows that go with them.
type state struct {
	machines []Machine
	disks    []disk
	// health is by the key of a drive.
	health map[string]*told
}

func keyOf(m Machine) string {
	if m.Main {
		return ""
	}
	return m.ID
}

func (st *state) machine(id string) (Machine, bool) {
	i := slices.IndexFunc(st.machines, func(m Machine) bool { return m.ID == id || id == "" && m.Main })
	if i < 0 {
		return Machine{}, false
	}
	return st.machines[i], true
}

func (st *state) disk(id string) *disk {
	i := slices.IndexFunc(st.disks, func(d disk) bool { return d.ID == id })
	if i < 0 {
		return nil
	}
	return &st.disks[i]
}

// listed says whether the disk is one of those the owner uses on a machine that is still there.
func (st *state) listed(id string) bool {
	d := st.disk(id)
	if d == nil {
		return false
	}
	_, there := st.machine(d.Machine)
	return there
}

func (s *Service) machines(ctx context.Context) ([]Machine, error) {
	var all []Machine
	if s.o.Machines != nil {
		var err error
		if all, err = s.o.Machines(ctx); err != nil {
			return nil, err
		}
	}
	if len(all) == 0 {
		all = []Machine{{Main: true}}
	}
	for i := range all {
		if all[i].Main {
			all[i].Away, all[i].Disks = false, s.hereNow()
			if s.o.Room != nil {
				all[i].Free, all[i].Size = s.o.Room()
			}
		}
	}
	return all, nil
}

// hereNow is the report of this machine with what was filled since. Root may know of less room than the file system does.
func (s *Service) hereNow() *wire.Disks {
	r := s.o.Here()
	if r == nil || s.o.Left == nil {
		return r
	}
	now := *r
	now.Disks = slices.Clone(r.Disks)
	for i := range now.Disks {
		d := &now.Disks[i]
		if d.State != wire.DiskHere || d.Free < 0 {
			continue
		}
		if left := s.o.Left(filepath.Join(cmp.Or(s.o.Dir, Dir), d.ID)); left >= 0 {
			d.Free = min(d.Free, left)
		}
	}
	return &now
}

// drivesOf are the drives a disk consists of; an empty id is the main one.
func drivesOf(d *wire.Disks, id string) []wire.Drive {
	var out []wire.Drive
	if d == nil {
		return nil
	}
	for _, v := range d.Drives {
		if id == "" && v.Contents == wire.DriveSystem || id != "" && slices.ContainsFunc(v.Parts, func(p wire.DrivePart) bool { return strings.EqualFold(p.ID, id) }) {
			out = append(out, v)
		}
	}
	return out
}

func entryOf(d *wire.Disks, id string) *wire.Disk {
	if d == nil {
		return nil
	}
	i := slices.IndexFunc(d.Disks, func(v wire.Disk) bool { return v.ID == id })
	if i < 0 {
		return nil
	}
	return &d.Disks[i]
}

func open(st wire.DiskState) bool { return st == wire.DiskHere || st == wire.DiskReadOnly }

func gone(st wire.DiskState) bool { return st == wire.DiskAway || st == wire.DiskHeld }

// sync brings the rows up to what root says: orders that ended, disks that came, went or changed. Called with the lock.
func (s *Service) sync(ctx context.Context) (*state, error) {
	all, err := s.machines(ctx)
	if err != nil {
		return nil, err
	}
	st := &state{machines: all}
	if err := s.settle(ctx, st); err != nil {
		return nil, err
	}
	if st.health, err = s.heed(ctx, all); err != nil {
		return nil, err
	}
	if err := s.adopt(ctx, st); err != nil {
		return nil, err
	}
	for i := range st.disks {
		if err := s.observe(ctx, st, &st.disks[i]); err != nil {
			return nil, err
		}
	}
	return st, nil
}

// settle ends the orders root is done with.
func (s *Service) settle(ctx context.Context, st *state) error {
	orders, err := s.o.Store.Q.DiskOrdersOpen(ctx)
	if err != nil {
		return err
	}
	for _, o := range orders {
		m, there := st.machine(o.Machine)
		d, limit := m.Disks, takesUp
		if !m.Main {
			limit = takesUpFar
		}
		switch {
		case there && d != nil && d.Number == o.Number && d.Ended != "":
			err = s.end(ctx, st, o, d.Ended, d.EndedAt, d.Made)
		case there && (m.Away || d != nil && d.Number == o.Number):
		case s.o.Now().Sub(time.Unix(o.At, 0)) > limit:
			err = s.end(ctx, st, o, CodeLost, 0, "")
		}
		if err != nil {
			return err
		}
	}
	rows, err := s.o.Store.Q.Disks(ctx)
	if err != nil {
		return err
	}
	for _, r := range rows {
		st.disks = append(st.disks, disk{r, notesOf(r.Told)})
	}
	return nil
}

func (s *Service) end(ctx context.Context, st *state, o db.DiskOrder, code string, at int64, made string) error {
	now := s.o.Now().Unix()
	if at < o.At || at > now {
		at = max(now, o.At, 1)
	}
	err := s.o.Store.Tx(ctx, func(q *db.Queries) error {
		if _, err := q.DiskOrderEnd(ctx, db.DiskOrderEndParams{Code: code, EndedAt: at, Disk: made, Number: o.Number}); err != nil {
			return err
		}
		if code != "ok" {
			return nil
		}
		id := o.Disk
		switch wire.DiskDo(o.Word) {
		case wire.DiskErase:
			id = made
		case wire.DiskUse:
		case wire.DiskForget:
			_, err := q.DiskDelete(ctx, o.Disk)
			return err
		default:
			return nil
		}
		if id == "" {
			return nil
		}
		return s.put(ctx, q, id, o.Machine, o.Name, o.UsedFor)
	})
	if err != nil {
		return err
	}
	s.forgetLying()
	s.o.Log.Info("an order about a disk ended", "order", o.Word, "code", code, "machine", o.Machine)
	return nil
}

// put makes a row, or gives the one there is to this machine.
func (s *Service) put(ctx context.Context, q *db.Queries, id, machine, name, usedFor string) error {
	now := s.o.Now().Unix()
	p := db.DiskPutParams{ID: id, Machine: machine, Name: name, UsedFor: usedFor, Drives: "[]", State: string(wire.DiskHere), StateAt: now, SeenAt: now, AddedAt: now}
	was, err := q.DiskGet(ctx, id)
	switch {
	case err == nil:
		if p.Name == "" {
			p.Name = was.Name
		}
		if p.UsedFor == "" {
			p.UsedFor = was.UsedFor
		}
		p.Comes, p.Drives, p.AddedAt = was.Comes, was.Drives, was.AddedAt
	case !errors.Is(err, sql.ErrNoRows):
		return err
	}
	rows, err := q.Disks(ctx)
	if err != nil {
		return err
	}
	p.Name = freeName(rows, machine, id, p.Name)
	return q.DiskPut(ctx, p)
}

func named(rows []db.Disk, machine, except, name string) bool {
	return slices.ContainsFunc(rows, func(r db.Disk) bool {
		return r.Machine == machine && r.ID != except && strings.EqualFold(r.Name, name)
	})
}

// freeName is name, or the next one like it that no other disk of the machine has.
func freeName(rows []db.Disk, machine, except, name string) string {
	n, base := 2, name
	if name == "" {
		n, base = 1, "Disk"
	}
	if name != "" && !named(rows, machine, except, name) {
		return name
	}
	for {
		tail := " " + strconv.Itoa(n)
		if r := []rune(base); len(r)+len(tail) > maxName {
			base = string(r[:maxName-len(tail)])
		}
		if !named(rows, machine, except, base+tail) {
			return base + tail
		}
		n++
	}
}

// adopt takes the disks on the list of root that have no row, as after a reset of Popcan, and those that moved.
func (s *Service) adopt(ctx context.Context, st *state) error {
	changed := false
	for _, m := range st.machines {
		if m.Away || m.Disks == nil {
			continue
		}
		last, err := s.o.Store.Q.DiskOrderLast(ctx, keyOf(m))
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err == nil && last.EndedAt == 0 {
			continue
		}
		for _, v := range m.Disks.Disks {
			d, name, used := st.disk(v.ID), "", ""
			if d != nil {
				other, there := st.machine(d.Machine)
				if d.Machine == keyOf(m) || !open(v.State) || there && entryOf(other.Disks, v.ID) != nil && open(entryOf(other.Disks, v.ID).State) {
					continue
				}
				name, used = d.Name, d.UsedFor
			} else if last.Word == string(wire.DiskErase) && m.Disks.Made == v.ID && m.Disks.Number == last.Number {
				name, used = last.Name, last.UsedFor
			}
			if err := s.o.Store.Tx(ctx, func(q *db.Queries) error { return s.put(ctx, q, v.ID, keyOf(m), name, used) }); err != nil {
				return err
			}
			changed = true
		}
	}
	if !changed {
		return nil
	}
	rows, err := s.o.Store.Q.Disks(ctx)
	if err != nil {
		return err
	}
	st.disks = nil
	for _, r := range rows {
		st.disks = append(st.disks, disk{r, notesOf(r.Told)})
	}
	return nil
}

// observe writes down how a disk is now.
func (s *Service) observe(ctx context.Context, st *state, d *disk) error {
	m, there := st.machine(d.Machine)
	if !there || m.Away || m.Disks == nil {
		return nil
	}
	now, r := s.o.Now().Unix(), m.Disks
	next, connected, e := d.Disk, drivesOf(r, d.ID), entryOf(r, d.ID)
	switch {
	// The owner knows that a disk is away that was taken out.
	case e != nil && e.State == wire.DiskAway && d.State == string(wire.DiskClosed):
	case e != nil:
		next.State = string(e.State)
	// Root does not open a disk that is not on its list, as after this Popcan came here from a backup.
	case len(connected) == 1 && connected[0].Contents == wire.DrivePopcan:
		next.State = string(wire.DiskClosed)
	case len(connected) > 0:
		next.State = string(wire.DiskUnknown)
	default:
		next.State = string(wire.DiskAway)
	}
	if len(connected) > 0 {
		list := make([]DiskDrive, 0, len(connected))
		for _, v := range connected {
			x := st.drive(v)
			x.Print, x.Erase = "", DiskEraseAnswer{Refused: refusedListed}
			list = append(list, x)
		}
		b, err := json.Marshal(list)
		if err != nil {
			return err
		}
		next.Drives = string(b)
	}
	n := d.notes
	n.Told, n.Days, n.Drops = maps.Clone(n.Told), slices.Clone(n.Days), slices.Clone(n.Drops)
	was, is := wire.DiskState(d.State), wire.DiskState(next.State)
	if open(was) && gone(is) && n.Boot == r.Boot && d.Comes == 0 {
		n.Drops = append(n.Drops, now)
	}
	n.Drops = slices.DeleteFunc(n.Drops, func(at int64) bool { return now-at >= int64(dropsIn/time.Second) })
	if open(is) {
		n.Boot = r.Boot
	}
	if e != nil {
		if day := now / 86400; e.Errors > n.Errors && !slices.Contains(n.Days, day) {
			n.Days = append(n.Days[:min(len(n.Days), 1)], day)
		}
		n.Errors = e.Errors
	}
	stale := now - d.SeenAt
	if len(connected) > 0 && !gone(is) && (next.State != d.State || next.Drives != d.Drives || stale >= int64(seenEvery/time.Second)) ||
		gone(is) && !gone(was) && stale < int64(2*seenEvery/time.Second) {
		next.SeenAt = now
	}
	if next.State != d.State {
		next.StateAt = now
	}
	if next != d.Disk {
		if _, err := s.o.Store.Q.DiskSeen(ctx, db.DiskSeenParams{Drives: next.Drives, SeenAt: next.SeenAt, State: next.State, StateAt: next.StateAt, ID: d.ID}); err != nil {
			return err
		}
		if next.State != d.State {
			s.o.Log.Info("a disk changed", "disk", d.ID, "machine", d.Machine, "from", d.State, "to", next.State)
		}
		d.Disk = next
	}
	return s.keep(ctx, d, n)
}

func (s *Service) keep(ctx context.Context, d *disk, n notes) error {
	b, err := json.Marshal(n)
	if err != nil {
		return err
	}
	d.notes = n
	if string(b) == d.Told {
		return nil
	}
	d.Told = string(b)
	_, err = s.o.Store.Q.DiskTold(ctx, db.DiskToldParams{Told: d.Told, ID: d.ID})
	return err
}

// heed keeps what the drives say of themselves. Two with one name are not told apart, so nothing is kept of them.
func (s *Service) heed(ctx context.Context, all []Machine) (map[string]*told, error) {
	times, out := map[string]int{}, map[string]*told{}
	for _, m := range all {
		for _, v := range connected(m) {
			times[driveKey(v)]++
		}
	}
	for _, m := range all {
		for _, v := range connected(m) {
			key := driveKey(v)
			if key == "" || times[key] > 1 || v.Health == nil {
				continue
			}
			t, err := s.hear(ctx, key, *v.Health)
			if err != nil {
				return nil, err
			}
			out[key] = t
		}
	}
	return out, nil
}

func connected(m Machine) []wire.Drive {
	if m.Disks == nil {
		return nil
	}
	return m.Disks.Drives
}

func (s *Service) hear(ctx context.Context, key string, h wire.DriveHealth) (*told, error) {
	r, err := s.o.Store.Q.DiskHealthGet(ctx, key)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	now := s.o.Now().Unix()
	t := &told{}
	if err == nil && json.Unmarshal([]byte(r.First), &t.first) == nil && json.Unmarshal([]byte(r.Week), &t.week) == nil && json.Unmarshal([]byte(r.Last), &t.last) == nil {
		if h.At == r.LastAt {
			return t, nil
		}
		if now-r.WeekAt >= int64(week/time.Second) || r.WeekAt > now {
			t.week, r.WeekAt = t.last, now
		}
		t.last = h
	} else {
		t, r.WeekAt = &told{first: h, week: h, last: h}, now
	}
	first, err1 := json.Marshal(t.first)
	before, err2 := json.Marshal(t.week)
	last, err3 := json.Marshal(t.last)
	if err := errors.Join(err1, err2, err3); err != nil {
		return nil, err
	}
	return t, s.o.Store.Q.DiskHealthPut(ctx, db.DiskHealthPutParams{Drive: key, First: string(first), Week: string(before), WeekAt: r.WeekAt, Last: string(last), LastAt: h.At})
}
