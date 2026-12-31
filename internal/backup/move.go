package backup

import (
	"context"
	"errors"
	"io"
	"os"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/export"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/store/db"
)

// moveKeep is how long a file for another server stays that nobody reads.
const moveKeep = 24 * time.Hour

type BackupMove struct {
	State   string        `json:"state" enum:"none,making,ready,failed"`
	ID      string        `json:"id,omitempty"`
	Step    string        `json:"step,omitempty" enum:"backup,pack" doc:"backup: what is new is backed up first"`
	Backup  string        `json:"backup,omitempty"`
	Made    int64         `json:"made,omitempty" doc:"When that backup was made"`
	Name    string        `json:"name,omitempty" doc:"What the file is called"`
	Bytes   int64         `json:"bytes,omitempty"`
	Error   BackupTrouble `json:"error,omitempty"`
	Things  []string      `json:"things" doc:"What is or will be in the file: popcan, also phone and app:<id> for each app that has a copy"`
	Offered []string      `json:"offered" doc:"What can go into a file now"`
}

// move is the one file for another server. The area it is read from lies in a folder of its own.
type move struct {
	at      BackupMove
	file    *export.File
	readers int
	used    time.Time
	stop    context.CancelFunc
}

func (m *move) show() BackupMove {
	x := m.at
	if x.State == "" {
		x.State = "none"
	}
	x.Things = append([]string{}, slices.DeleteFunc(slices.Clone(x.Things), isBucket)...)
	return x
}

func (p *Popcan) Move(ctx context.Context) (BackupMove, error) {
	p.mu.Lock()
	x := p.move.show()
	p.mu.Unlock()
	x.Offered = []string{ThingPopcan}
	if p.hasPhone(ctx) {
		x.Offered = append(x.Offered, ThingPhone)
	}
	apps, err := p.copiedApps(ctx)
	x.Offered = append(x.Offered, slices.DeleteFunc(apps, isBucket)...)
	return x, err
}

// hasPhone says whether there is a phone to take along: one that was on once, or a backup of one.
func (p *Popcan) hasPhone(ctx context.Context) bool {
	if r, err := p.q.GetDevice(ctx, fleet.PhoneID); err == nil && r.PeerUid.Valid && p.phone() != nil {
		return true
	}
	rows, err := p.q.BackupItemsDone(ctx, db.BackupItemsDoneParams{Thing: ThingPhone, Limit: 1})
	return err == nil && len(rows) > 0
}

func (p *Popcan) StartMove(ctx context.Context, id string, phone bool) (BackupMove, error) {
	if id != "" {
		if it, _, err := p.sourceOf(ctx, id, ""); err != nil {
			return BackupMove{}, err
		} else if it.Thing != ThingPopcan {
			return BackupMove{}, ErrNotFound
		}
	}
	if phone && !p.hasPhone(ctx) {
		return BackupMove{}, ErrNotFound
	}
	inside := []string{ThingPopcan}
	if phone {
		inside = append(inside, ThingPhone)
	}
	apps, err := p.copiedApps(ctx)
	if err != nil {
		return BackupMove{}, err
	}
	inside = append(inside, apps...)
	if err := p.s.turn(ctx); err != nil {
		return BackupMove{}, err
	}
	err = p.able(ctx)
	if err == nil {
		err = os.RemoveAll(p.at(dirBackups, dirMove))
	}
	if err != nil {
		p.end()
		return BackupMove{}, err
	}
	p.mu.Lock()
	p.move = move{at: BackupMove{State: "making", ID: ids.New("mv_"), Step: "backup", Backup: id, Things: inside}}
	p.mu.Unlock()
	out, _ := p.Move(ctx)
	p.doing(ctx, BackupWork{Kind: "move", Backup: id})
	p.background(func(ctx context.Context) {
		ctx, stop := context.WithCancel(ctx)
		defer stop()
		p.moved(func(m *move) { m.stop = stop })
		err := p.pack(ctx, id, inside)
		if err == nil {
			return
		}
		if ctx.Err() != nil {
			_ = os.RemoveAll(p.at(dirBackups, dirMove))
			p.moved(func(m *move) { *m = move{} })
			return
		}
		p.o.Log.WarnContext(ctx, "the file for another server was not made", "err", err)
		_ = os.RemoveAll(p.at(dirBackups, dirMove))
		p.moved(func(m *move) { m.at.State, m.at.Error, m.file = "failed", TroubleOf(err), nil })
	})
	return out, nil
}

func (p *Popcan) moved(f func(*move)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	f(&p.move)
}

// newest is a new backup of a thing, since what changed after the last one would be missing on the other server. Only a
// phone that cannot be read goes with an earlier one.
func (p *Popcan) newest(ctx context.Context, thing string) (string, error) {
	if thing == ThingPhone && (p.phone() == nil || p.half()) {
		return p.earlier(ctx, ThingPhone)
	}
	id, err := p.record(ctx, thing, triggerManual, "")
	if err != nil {
		return "", err
	}
	if thing == ThingPopcan {
		return id, p.make(ctx, id, triggerManual, false)
	}
	err = p.makePhone(ctx, id, triggerManual, "")
	switch {
	case errors.Is(err, fleet.ErrNotRunning):
		err = nil
	case errors.Is(err, devices.ErrNotFound):
		return p.earlier(ctx, ThingPhone)
	}
	return id, err
}

// earlier is the newest whole backup of a thing but those of what a restore replaced.
func (p *Popcan) earlier(ctx context.Context, thing string) (string, error) {
	rows, err := p.q.BackupItemsDone(ctx, db.BackupItemsDoneParams{Thing: thing, Limit: maxRows})
	if err != nil {
		return "", err
	}
	whole, _, err := p.lies(ctx, rows)
	for _, r := range rows {
		if err == nil && whole[r.ID] && r.Trigger != triggerRestore {
			return r.ID, nil
		}
	}
	return "", errors.Join(err, ErrNotFound)
}

func (p *Popcan) pack(ctx context.Context, id string, inside []string) error {
	type part struct {
		thing string
		it    db.BackupItem
		spot  db.BackupSpotsOfRow
	}
	var parts []part
	need := int64(spare)
	// The phone comes first, so that a new backup of Popcan knows of its one.
	for _, thing := range slices.Backward(inside) {
		from, err := id, error(nil)
		switch {
		case isApp(thing):
			from, err = p.earlier(ctx, thing)
		case from == "" || thing == ThingPhone:
			from, err = p.newest(ctx, thing)
		}
		var it db.BackupItem
		var spot db.BackupSpotsOfRow
		if err == nil {
			it, spot, err = p.sourceOf(ctx, from, "")
		}
		if err != nil && p.stays(ctx, thing, err) {
			continue
		}
		if err != nil {
			return err
		}
		if thing == ThingPopcan {
			id = from
			p.moved(func(m *move) { m.at.Backup, m.at.Made = id, it.CreatedAt/1000 })
		}
		parts = append(parts, part{thing, it, spot})
		need += it.Size
	}
	p.doing(ctx, BackupWork{Kind: "move", Backup: id})
	p.moved(func(m *move) { m.at.Step = "pack" })
	if free := p.s.freeBytes(); free > 0 && free < need {
		return errNoRoom
	}
	keys, err := p.keys.read()
	if err != nil {
		return err
	}
	dir := p.at(dirBackups, dirMove)
	put := func(thing string, spot db.BackupSpotsOfRow) error {
		in, leave, err := p.claim(ctx, spot.Place)
		if err != nil {
			return err
		}
		defer leave()
		row, err := p.q.BackupAreaGet(in, spot.AreaID)
		if err != nil {
			return err
		}
		to := engine.Area{Name: nameOf(thing) + "-move", Reach: engine.Reach{Folder: p.at(dirBackups, dirMove, nameOf(thing))}, Key: keys.secret()}
		return p.with(in, &row, false, func(a engine.Area) error { return p.copyOne(in, a, to, spot.Snapshot) })
	}
	names := []string{}
	for _, x := range parts {
		err := put(x.thing, x.spot)
		if err != nil && p.stays(ctx, x.thing, err) {
			if err := os.RemoveAll(p.at(dirBackups, dirMove, nameOf(x.thing))); err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		names = append(names, nameOf(x.thing))
	}
	// Popcan is the first in the file.
	slices.Reverse(names)
	f, err := export.Pack(dir, names...)
	if err != nil {
		return err
	}
	now := p.s.now()
	p.moved(func(m *move) {
		m.file, m.used = f, now
		m.at.State, m.at.Step, m.at.Name, m.at.Bytes = "ready", "", export.NameOf(now), f.Size()
	})
	if p.o.Packed != nil {
		p.o.Packed()
	}
	return nil
}

// stays leaves an app whose copy cannot be read out of the file. The panel names what is not in it.
func (p *Popcan) stays(ctx context.Context, thing string, err error) bool {
	if !isApp(thing) || ctx.Err() != nil || TroubleOf(err) == TroubleNoSpace || errors.Is(err, engine.ErrInterrupted) || errors.Is(err, engine.ErrMemory) || errors.Is(err, ErrBusy) {
		return false
	}
	p.o.Log.WarnContext(ctx, "an app is not in the file for another server: its copy cannot be read", "app", thing, "err", err)
	p.moved(func(m *move) {
		m.at.Things = slices.DeleteFunc(slices.Clone(m.at.Things), func(x string) bool { return x == thing })
	})
	return true
}

// copyOne makes an area in a folder with one backup of another area.
func (p *Popcan) copyOne(ctx context.Context, from, to engine.Area, snapshot string) error {
	if err := os.MkdirAll(to.Reach.Folder, 0o700); err != nil {
		return err
	}
	if err := p.eng.Init(ctx, to, &from); err != nil {
		return err
	}
	return p.eng.Copy(ctx, from, to, []string{snapshot})
}

// MoveFile is the file for another server while it is read. It goes on anywhere after a line that broke.
type MoveFile struct {
	io.ReadSeeker
	Name string
	done func()
}

func (f MoveFile) Close() error {
	f.done()
	return nil
}

func (p *Popcan) OpenMove(id string) (MoveFile, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	m := &p.move
	if m.file == nil || m.at.ID != id {
		return MoveFile{}, ErrNotFound
	}
	m.readers++
	return MoveFile{io.NewSectionReader(m.file, 0, m.file.Size()), m.at.Name, func() {
		p.moved(func(now *move) {
			if now.at.ID == id {
				now.readers, now.used = now.readers-1, p.s.now()
			}
		})
	}}, nil
}

// DropMove deletes the file, or ends the making of one.
func (p *Popcan) DropMove(ctx context.Context) error {
	p.mu.Lock()
	stop := p.move.stop
	making := p.move.at.State == "making"
	p.mu.Unlock()
	if making {
		if stop != nil {
			stop()
		}
		return nil
	}
	if err := p.s.turn(ctx); err != nil {
		return err
	}
	defer p.end()
	p.moved(func(m *move) { *m = move{} })
	return os.RemoveAll(p.at(dirBackups, dirMove))
}

func (p *Popcan) dropOldMove() {
	p.mu.Lock()
	defer p.mu.Unlock()
	old := p.move.file != nil && p.move.readers == 0 && p.s.now().Sub(p.move.used) > moveKeep
	if old {
		p.move = move{}
		_ = os.RemoveAll(p.at(dirBackups, dirMove))
	}
}

// forgetMove drops the file when it no longer opens with the present key. The caller has the turn.
func (p *Popcan) forgetMove() {
	p.moved(func(m *move) { *m = move{} })
	if err := os.RemoveAll(p.at(dirBackups, dirMove)); err != nil {
		p.o.Log.Warn("the file for another server stays", "err", err)
	}
}

// about is how much room the backups of the two presets take, by what there is now. Backups grow by what changed.
func (p *Popcan) about(ctx context.Context) (light, full int64) {
	st, err := os.Stat(p.at(nameDB))
	if err != nil {
		return 0, 0
	}
	first, grows := st.Size()/3, max(st.Size()/20, 1<<20)
	if rows, err := p.q.BackupItemsDone(ctx, db.BackupItemsDoneParams{Thing: ThingPopcan, Limit: 8}); err == nil && len(rows) > 0 {
		first += max(rows[0].Size-st.Size(), 0)
		if later := rows[:len(rows)-1]; len(later) > 0 {
			grows = 0
			for _, r := range later {
				grows += r.Added / int64(len(later))
			}
		}
	}
	k := RulesFull.Keep
	return first + int64(RulesLight.Keep.Daily-1)*grows, first + int64(k.Daily+k.Weekly+k.Monthly-1)*grows
}
