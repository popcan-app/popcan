package backup

import (
	"context"
	"io"
	"os"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/export"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	// moveFresh is how old the newest backup may be to go into a file as it is.
	moveFresh = time.Hour
	// moveKeep is how long a file that nobody reads stays.
	moveKeep = 24 * time.Hour
)

type BackupMove struct {
	State   string        `json:"state" enum:"none,making,ready,failed"`
	ID      string        `json:"id,omitempty"`
	Step    string        `json:"step,omitempty" enum:"backup,pack" doc:"backup: what is new is backed up first"`
	Backup  string        `json:"backup,omitempty"`
	Made    int64         `json:"made,omitempty" doc:"When that backup was made"`
	Name    string        `json:"name,omitempty" doc:"What the file is called"`
	Bytes   int64         `json:"bytes,omitempty"`
	Error   BackupTrouble `json:"error,omitempty"`
	Things  []string      `json:"things" doc:"What is in the file: popcan, later also phone"`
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
	if x.Things == nil {
		x.Things = []string{}
	}
	x.Offered = []string{ThingPopcan}
	return x
}

func (p *Popcan) Move(context.Context) (BackupMove, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.move.show(), nil
}

func (p *Popcan) StartMove(ctx context.Context, id string) (BackupMove, error) {
	if id != "" {
		if _, _, err := p.sourceOf(ctx, id, ""); err != nil {
			return BackupMove{}, err
		}
	}
	if err := p.s.turn(ctx); err != nil {
		return BackupMove{}, err
	}
	err := p.able(ctx)
	if err == nil {
		err = os.RemoveAll(p.at(dirBackups, dirMove))
	}
	if err != nil {
		p.end()
		return BackupMove{}, err
	}
	p.mu.Lock()
	p.move = move{at: BackupMove{State: "making", ID: ids.New("mv_"), Step: "backup", Backup: id}}
	out := p.move.show()
	p.mu.Unlock()
	p.doing(BackupWork{Kind: "move", Backup: id})
	p.background(func(ctx context.Context) {
		ctx, stop := context.WithCancel(ctx)
		defer stop()
		p.moved(func(m *move) { m.stop = stop })
		err := p.pack(ctx, id)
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

func (p *Popcan) pack(ctx context.Context, id string) error {
	if id == "" {
		newest, err := p.q.BackupItemsDone(ctx, db.BackupItemsDoneParams{Thing: ThingPopcan, Limit: 1})
		if err != nil {
			return err
		}
		if len(newest) == 1 && p.s.now().Sub(time.UnixMilli(newest[0].CreatedAt)) < moveFresh {
			id = newest[0].ID
		} else {
			if id, err = p.record(ctx, ThingPopcan, triggerManual, ""); err != nil {
				return err
			}
			if err := p.make(ctx, id, triggerManual, false); err != nil {
				return err
			}
		}
	}
	it, spot, err := p.sourceOf(ctx, id, "")
	if err != nil {
		return err
	}
	p.doing(BackupWork{Kind: "move", Backup: id, Place: spot.Place})
	p.moved(func(m *move) { m.at.Step, m.at.Backup, m.at.Made = "pack", id, it.CreatedAt/1000 })
	if free := p.s.freeBytes(); free > 0 && free < it.Size+spare {
		return errNoRoom
	}
	row, err := p.q.BackupAreaGet(ctx, spot.AreaID)
	if err != nil {
		return err
	}
	keys, err := p.keys.read()
	if err != nil {
		return err
	}
	dir := p.at(dirBackups, dirMove)
	to := engine.Area{Name: "popcan-move", Reach: engine.Reach{Folder: p.at(dirBackups, dirMove, ThingPopcan)}, Key: keys.secret()}
	if err := os.MkdirAll(to.Reach.Folder, 0o700); err != nil {
		return err
	}
	if err := p.with(ctx, &row, false, func(a engine.Area) error {
		if err := p.eng.Init(ctx, to, &a); err != nil {
			return err
		}
		return p.eng.Copy(ctx, a, to, []string{spot.Snapshot})
	}); err != nil {
		return err
	}
	f, err := export.Pack(dir, ThingPopcan)
	if err != nil {
		return err
	}
	now := p.s.now()
	p.moved(func(m *move) {
		m.file, m.used = f, now
		m.at.State, m.at.Step, m.at.Name, m.at.Bytes, m.at.Things = "ready", "", export.NameOf(now), f.Size(), []string{ThingPopcan}
	})
	return nil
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
