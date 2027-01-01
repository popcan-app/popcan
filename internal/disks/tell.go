package disks

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	tellGone  = 2 * time.Minute
	tellComes = 14 * 24 * time.Hour
)

// What the owner is told of a disk.
const (
	saysGone     = "gone"
	saysDrops    = "drops"
	saysHeld     = "held"
	saysBroken   = "broken"
	saysReadOnly = "read-only"
	saysOlder    = "older"
	saysDouble   = "double"
	saysSoon     = "soon"
	saysDamaged  = "damaged"
	saysAlmost   = "almost"
	saysComes    = "comes"
)

// news is what holds of a disk now and is worth a word.
type news struct {
	what, title, body string
	push              bool
}

func (s *Service) newsOf(d Disk, where string, told map[string]int64) []news {
	name := textcap.Quote(d.Name, maxName) + where
	now := s.o.Now()
	var out []news
	add := func(what, title, body string, push bool) { out = append(out, news{what, title, body, push}) }
	drops := 0
	for _, w := range d.Why {
		if w.What == "drops" {
			drops = int(w.Count)
		}
	}
	away := now.Sub(time.Unix(d.Since, 0))
	switch wire.DiskState(d.State) {
	case wire.DiskAway:
		switch {
		case d.Comes && now.Sub(time.Unix(d.SeenAt, 0)) >= tellComes:
			add(saysComes, name+" was not connected for two weeks", "Connect it, so that new backups can be copied to it.", false)
		case d.Comes || drops >= manyDrops || away < tellGone && told[saysGone] == 0:
		default:
			add(saysGone, name+" is not connected", "Popcan erased nothing. Check the cable and the power of the disk. Once it is connected again, Popcan uses it by itself.", true)
		}
	case wire.DiskHeld:
		add(saysHeld, "Restart the server to use "+name+" again", "The disk was unplugged while it was in use. Connect it, then restart the server.", true)
	case wire.DiskBroken:
		add(saysBroken, name+" cannot be opened", "Popcan erased nothing. Check the cable, then restart the server once. If that does not help, look in Popcan at what can still be read.", true)
	case wire.DiskReadOnly:
		add(saysReadOnly, name+" takes no more changes", "This protects the files on it. Restart the server once. If it happens again, replace the disk.", true)
	case wire.DiskOlder:
		add(saysOlder, name+" has older files than last time", "Popcan did not open it. If you have a newer copy of this disk, connect that one instead.", true)
	case wire.DiskDouble:
		add(saysDouble, "Two connected disks are copies of each other", "Both are "+name+". Unplug one of them.", true)
	}
	if drops >= manyDrops {
		add(saysDrops, name+" keeps losing its connection", "It was gone "+strconv.Itoa(drops)+" times within a day. Try another cable or another socket.", true)
	}
	if d.Health == healthSoon && slices.ContainsFunc(d.Why, func(w DiskReason) bool { return w.What != "damage" && healthOf([]DiskReason{w}, "") == healthSoon }) {
		add(saysSoon, "Replace "+name+" soon", "The disk still works, but it reports faults. Make sure that everything on it has a backup on another disk.", true)
	}
	if slices.ContainsFunc(d.Why, func(w DiskReason) bool { return w.What == "damage" }) {
		add(saysDamaged, "Files on "+name+" are damaged", "The page of the disk in Popcan names them as far as they are known. Bring them back from a backup.", true)
	}
	// It is said again only after there was clearly more room in between.
	if d.Low != "" || told[saysAlmost] > 0 && d.Free >= 0 && d.Free < min(d.Size/10, 50*gb)*11/10 {
		add(saysAlmost, name+" is almost full", sizeWords(d.Free)+" are free. Delete something, or connect another disk.", false)
	}
	return out
}

func (s *Service) tell(ctx context.Context, st *state) error {
	if s.o.Notice == nil {
		return nil
	}
	for _, m := range st.machines {
		if m.Away || m.Disks == nil {
			continue
		}
		where := ""
		if len(st.machines) > 1 {
			where = " on the server " + textcap.Quote(m.Name, maxName)
		}
		for i := range st.disks {
			d := &st.disks[i]
			if d.Machine != keyOf(m) {
				continue
			}
			v := st.view(s.o.Now(), d, m.Disks)
			n := d.notes
			n.Told = maps.Clone(n.Told)
			back := n.Told[saysGone] > 0 && open(wire.DiskState(v.State))
			err := s.say(ctx, n.Told, s.newsOf(v, where, n.Told))
			if err == nil && back {
				name := textcap.Quote(v.Name, maxName) + where
				if err = s.o.Notice(ctx, name+" is connected again", "Popcan uses it as before.", false); err != nil {
					n.Told[saysGone] = d.notes.Told[saysGone]
				}
			}
			if err := errors.Join(s.keep(ctx, d, n), err); err != nil {
				return err
			}
		}
		if err := errors.Join(s.tellMain(ctx, st, m, where), s.tellNew(ctx, st, m, where)); err != nil {
			return err
		}
	}
	return nil
}

// say tells what was not told yet, a failing disk once a week, and forgets what no longer holds.
func (s *Service) say(ctx context.Context, told map[string]int64, all []news) error {
	now := s.o.Now().Unix()
	maps.DeleteFunc(told, func(what string, _ int64) bool {
		return !slices.ContainsFunc(all, func(n news) bool { return n.what == what })
	})
	for _, n := range all {
		at, done := told[n.what]
		if done && (n.what != saysSoon || now-at < int64(week/time.Second)) {
			continue
		}
		if err := s.o.Notice(ctx, n.title, n.body, n.push); err != nil {
			return err
		}
		told[n.what] = now
	}
	return nil
}

func (s *Service) tellMain(ctx context.Context, st *state, m Machine, where string) error {
	drives := drivesOf(m.Disks, "")
	if len(drives) == 0 {
		return nil
	}
	key := mainKey + keyOf(m)
	r, err := s.o.Store.Q.DiskHealthGet(ctx, key)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	told := notesOf(r.Last).Told
	var all []news
	if st.main(m, m.Disks, drives).Health == healthSoon {
		all = append(all, news{saysSoon, "Replace the main disk" + where + " soon", "The server starts from it, and it reports faults. Make sure that your backups lie on another disk or outside of this server.", true})
	}
	err = s.say(ctx, told, all)
	b, err2 := json.Marshal(notes{Told: told})
	if err := errors.Join(err, err2); err != nil || string(b) == r.Last || r.Last == "" && len(told) == 0 {
		return err
	}
	return s.o.Store.Q.DiskHealthPut(ctx, db.DiskHealthPutParams{Drive: key, First: "{}", Week: "{}", Last: string(b), LastAt: s.o.Now().Unix()})
}

// tellNew names each drive once, and nothing that is written on it: those are words of a stranger.
func (s *Service) tellNew(ctx context.Context, st *state, m Machine, where string) error {
	for _, v := range m.Disks.Drives {
		if v.Contents == wire.DriveSystem || v.Contents == wire.DriveOther {
			continue
		}
		key := seenKey + sum(v.Maker, v.Model, v.Serial, strconv.FormatInt(v.Size, 10))
		switch _, err := s.o.Store.Q.DiskHealthGet(ctx, key); {
		case err == nil:
			continue
		case !errors.Is(err, sql.ErrNoRows):
			return err
		}
		if !slices.ContainsFunc(v.Parts, func(p wire.DrivePart) bool { return st.listed(p.ID) }) && m.Disks.Kind != "mac" {
			if err := s.o.Notice(ctx, "A disk was connected"+where+": "+sizeWords(v.Size), "Popcan changed nothing on it. Open the disks in the settings to use it.", false); err != nil {
				return err
			}
		}
		now := s.o.Now().Unix()
		if err := s.o.Store.Q.DiskHealthPut(ctx, db.DiskHealthPutParams{Drive: key, First: "{}", Week: "{}", WeekAt: now, Last: "{}", LastAt: now}); err != nil {
			return err
		}
	}
	return nil
}
