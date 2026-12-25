package backup

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/places"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	dirBackups = "backups"
	dirAreas   = "areas"
	dirStage   = "stage"
	dirTrial   = "trial"
	dirPart    = "restore.part"
	dirMove    = "move"
	dirArrival = "arrival"

	restFirst = 5 * time.Minute
	restMost  = 6 * time.Hour
)

// AreasDir is where the areas on this server lie, KeysDir what opens them and the places.
func AreasDir(dataDir string) string { return filepath.Join(dataDir, dirBackups, dirAreas) }
func KeysDir(dataDir string) string  { return filepath.Join(dataDir, dirKeys) }

// Notice is something about Popcan's own backup the owner has to hear of.
type Notice struct {
	// Backup is set when a backup failed, else the trouble is with Place, or with the key when that is empty too.
	Backup string
	Place  string
	Name   string
	Why    BackupTrouble
	// Mended says that a key file somebody took from the place is back.
	Mended bool
	// Whole says that damage told before is repaired.
	Whole bool
	// Kept says that the place did not let earlier backups go, so they stay there for good.
	Kept bool
}

type Options struct {
	Engine engine.Engine
	// Sweep removes the runs an earlier server left. Nothing is touched before it did.
	Sweep   func(context.Context) error
	Places  *places.Book
	Version string
	// About answers the name of the owner and the address of this server, for its backups.
	About func(context.Context) (owner, address string)
	// Opens says whether a Stash key opens what is in a database.
	Opens    func(ctx context.Context, conn *sql.DB, keyFile string) error
	Tell     func(context.Context, Notice)
	Failed   func(ctx context.Context, id, code string)
	Finished func(ctx context.Context, id string)
	Log      *slog.Logger
}

// Popcan is Popcan's own backup. It shares the turn for work with the copies of the phone.
type Popcan struct {
	s      *Service
	o      Options
	q      *db.Queries
	book   *places.Book
	eng    engine.Engine
	keys   *keyring
	lim    Limits
	began  time.Time
	wake   chan struct{}
	plans  sync.Mutex
	source Source
	step   func(string)

	mu       sync.Mutex
	unlocked map[string]bool
	looked   map[string]bool
	found    bool

	anew      bool
	ready     bool
	cannot    bool
	work      *BackupWork
	restoring *OwnRestoring
	last      *ownLast
	rests     map[string]rest
	ph        phoneState
	move      move
	arrival   arrival
}

type rest struct {
	till time.Time
	next time.Duration
}

var _ Own = (*Popcan)(nil)

// Own makes Popcan's own backup beside the copies of the phone.
func (s *Service) Own(o Options) *Popcan {
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	p := &Popcan{
		s: s, o: o, q: s.q, book: o.Places, eng: o.Engine, lim: DefaultLimits, began: s.now(), wake: make(chan struct{}, 1), step: func(string) {},
		keys:     &keyring{dir: KeysDir(s.data), rand: rand.Reader, now: s.now},
		unlocked: map[string]bool{}, looked: map[string]bool{}, rests: map[string]rest{},
	}
	p.recall()
	p.recallPhone()
	return p
}

// SetSource says where the files come from that skills declared.
func (p *Popcan) SetSource(src Source) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.source = src
}

func (p *Popcan) at(name ...string) string {
	return filepath.Join(append([]string{p.s.data}, name...)...)
}

// EnsureKey makes the key of a new server. One that has backups and no key gets none by itself.
func (p *Popcan) EnsureKey(ctx context.Context) error {
	if _, err := p.keys.read(); err == nil {
		return nil
	}
	areas, err := p.areas(ctx)
	if err != nil {
		return err
	}
	there, err := os.ReadDir(AreasDir(p.s.data))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if len(areas) == 0 && len(there) == 0 && len(p.book.List()) == 1 {
		if err := p.keys.first(); err != nil {
			return err
		}
	}
	if _, err := p.keys.read(); err != nil {
		p.tell(ctx, Notice{Why: TroubleKey})
	}
	return nil
}

func (p *Popcan) tell(ctx context.Context, n Notice) {
	if n.Place != "" {
		if pl, err := p.book.Get(n.Place); err == nil {
			n.Name = pl.Name
		}
	}
	if p.o.Tell != nil {
		p.o.Tell(context.WithoutCancel(ctx), n)
	}
}

func (p *Popcan) kick() {
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

// background runs f with the turn the caller took, and gives it back.
func (p *Popcan) background(f func(context.Context)) {
	p.s.bg.Go(func() {
		defer p.kick()
		defer p.end()
		f(p.s.life)
	})
}

// MustEnd says that work goes on which a stop of the server would waste or leave half done. A copy to a place and a look
// at what lies there only begin again.
func (p *Popcan) MustEnd() bool {
	p.s.mu.Lock()
	running := p.s.running && !p.s.short
	p.s.mu.Unlock()
	p.mu.Lock()
	defer p.mu.Unlock()
	return running && (p.work == nil || !slices.Contains([]string{"copy", "check", "trial"}, p.work.Kind))
}

func (p *Popcan) end() {
	p.mu.Lock()
	p.work = nil
	p.mu.Unlock()
	p.s.end()
}

// prepare brings a server that has just started to where work can begin: first the runs of the last one go, then what
// they wrote into. The caller has the turn.
func (p *Popcan) prepare(ctx context.Context) error {
	p.mu.Lock()
	ready := p.ready
	p.mu.Unlock()
	if ready {
		return nil
	}
	if p.o.Sweep != nil {
		if err := p.o.Sweep(ctx); err != nil {
			p.o.Log.WarnContext(ctx, "runs of the last server may still be there; no backup until they are gone", "err", err)
			p.engine(engine.ErrCannotRun)
			return errors.Join(engine.ErrCannotRun, err)
		}
	}
	p.step("swept")
	if err := p.sweepMoves(ctx); err != nil {
		return err
	}
	if err := errors.Join(os.RemoveAll(p.at(dirBackups, dirStage)), os.RemoveAll(p.at(dirBackups, dirTrial)), os.RemoveAll(p.at(dirPart))); err != nil {
		return err
	}
	p.mu.Lock()
	p.ready = true
	p.mu.Unlock()
	return nil
}

// known says that every area on this server is in the list. Before that no key may be forgotten.
func (p *Popcan) known() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.anew {
		p.anew, p.found = false, false
		clear(p.looked)
	}
	return p.found
}

func (p *Popcan) setFound(v bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.found = v
}

func (p *Popcan) mark(set map[string]bool, id string, v bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if set[id] = v; !v {
		delete(set, id)
	}
}

func (p *Popcan) marked(set map[string]bool, id string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return set[id]
}

// Forget drops what is known of the backups when Popcan is reset, also a restore that waits. The backups and their key stay.
func (p *Popcan) Forget() error {
	p.mu.Lock()
	p.anew, p.last, p.ph.last = true, nil, nil
	p.mu.Unlock()
	p.arrived()
	p.again()
	return errors.Join(p.clearStaging(), os.RemoveAll(p.at(waitingApps)))
}

// engine notes whether the program can run at all.
func (p *Popcan) engine(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.cannot = errors.Is(err, engine.ErrCannotRun)
}

func (p *Popcan) doing(w BackupWork) func(engine.Progress) {
	p.mu.Lock()
	p.work = &w
	p.mu.Unlock()
	p.s.named()
	return func(x engine.Progress) {
		pct := percent(x)
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.work != nil {
			p.work.Progress = &pct
		}
	}
}

func percent(x engine.Progress) int {
	if x.TotalBytes <= 0 {
		return 0
	}
	return int(min(max(x.Bytes*100/x.TotalBytes, 0), 99))
}

func (p *Popcan) tx(ctx context.Context, f func(*db.Queries) error) error {
	tx, err := p.s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := f(p.q.WithTx(tx)); err != nil {
		return err
	}
	return tx.Commit()
}

// Run makes the planned backups and does whatever the tables say is still to do, until ctx ends.
func (p *Popcan) Run(ctx context.Context, every time.Duration) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(p.s.life, cancel)()
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		p.tick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-p.wake:
		}
	}
}

func (p *Popcan) tick(ctx context.Context) {
	if err := p.s.dropPrevious(previousKeep); err != nil {
		p.o.Log.WarnContext(ctx, "the data from before the last restore stays", "err", err)
	}
	if err := p.planned(ctx); err != nil && !errors.Is(err, ErrBusy) && ctx.Err() == nil {
		p.o.Log.WarnContext(ctx, "the planned backup was not made", "err", err)
	}
	if p.s.shortTurn() {
		err := p.prepare(ctx)
		if err == nil {
			err = p.tidyPhone(ctx)
		}
		p.end()
		if err != nil && ctx.Err() == nil {
			p.o.Log.WarnContext(ctx, "copies of the phone that nothing needs stay", "err", err)
		}
	}
	p.dropOldMove()
	p.pump(ctx)
	p.bringArriving(ctx)
}

// piece is some work the tables ask for. It can be cut anywhere and done again.
type piece struct {
	key string
	do  func(context.Context) error
	// yields says that it may take hours and gives way to a backup of the phone.
	yields bool
}

// pump does the pieces one by one and gives the turn away between them.
func (p *Popcan) pump(ctx context.Context) {
	done := map[string]bool{}
	for ctx.Err() == nil {
		if !p.s.shortTurn() {
			return
		}
		more := p.prepare(ctx) == nil && p.next(ctx, done)
		p.end()
		if !more {
			return
		}
	}
}

func (p *Popcan) next(ctx context.Context, done map[string]bool) bool {
	all, err := p.pieces(ctx)
	if err != nil {
		p.o.Log.WarnContext(ctx, "the work on the backups is not known", "err", err)
		return false
	}
	for _, x := range all {
		if done[x.key] || p.resting(x.key) {
			continue
		}
		done[x.key] = true
		mine, cut := context.WithCancel(ctx)
		if x.yields {
			p.s.cuttable(cut)
		}
		err := x.do(mine)
		gone := mine.Err() != nil
		if cut(); gone {
			return false
		}
		p.rested(x.key, err)
		if err != nil {
			p.o.Log.WarnContext(ctx, "work on the backups was not done and is tried again later", "work", x.key, "err", err)
		}
		return true
	}
	return false
}

func (p *Popcan) resting(key string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.s.now().Before(p.rests[key].till)
}

func (p *Popcan) rested(key string, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err == nil {
		delete(p.rests, key)
		return
	}
	r := p.rests[key]
	r.next = min(max(r.next*2, restFirst), restMost)
	r.till = p.s.now().Add(r.next)
	p.rests[key] = r
}

// again lets work that rests after a failure begin at once.
func (p *Popcan) again() {
	p.mu.Lock()
	clear(p.rests)
	p.mu.Unlock()
	p.kick()
}

func (p *Popcan) pieces(ctx context.Context) ([]piece, error) {
	key, err := p.keys.read()
	if err != nil {
		return nil, nil //nolint:nilerr // without the key there is nothing to do; Status says so
	}
	var out []piece
	add := func(k string, do func(context.Context) error) { out = append(out, piece{key: k, do: do}) }
	if !p.known() {
		add("find", p.find)
	}
	if key.Over {
		add("start-over", p.startOver)
	}
	areas, err := p.counted(ctx)
	if err != nil {
		return nil, err
	}
	for _, a := range areas {
		slow := func(k string, do func(context.Context) error) {
			out = append(out, piece{key: k, do: do, yields: a.Place != places.Here})
		}
		at := func(do func(context.Context, *db.BackupArea) error) func(context.Context) error {
			return func(ctx context.Context) error {
				row, err := p.q.BackupAreaGet(ctx, a.ID)
				if err != nil {
					return err
				}
				return do(ctx, &row)
			}
		}
		if a.Old == areaLeft {
			if !key.Over {
				add("leave "+a.ID, at(p.leave))
			}
			continue
		}
		if a.Old == areaParted && !key.Over && p.renewed(areas, a, key.Stolen) {
			add("part "+a.ID, p.part)
		}
		if a.OpensWith != key.id() && !key.Over && a.Old != areaParted {
			add("key "+a.ID, at(p.rekey))
		}
		if !p.marked(p.looked, a.ID) {
			slow("look "+a.ID, at(p.look))
		}
		if a.Error == string(TroubleDamaged) && a.Old == 0 {
			add("mend "+a.ID, at(p.mendAll))
		}
		full := a.Error == string(TroubleNoSpace)
		if a.Waiting > 0 && a.Old == 0 && !full {
			slow("copy "+a.ID, at(p.copyTo))
		}
		going, err := p.q.BackupItemsGoing(ctx, a.ID)
		if err != nil {
			return nil, err
		}
		if len(going) > 0 {
			slow("delete "+a.ID, at(p.delete))
		} else if a.PrunedAt == 0 {
			slow("clean "+a.ID, at(p.prune))
		}
		if a.Waiting > 0 && a.Old == 0 && full {
			slow("copy "+a.ID, at(p.copyTo))
		}
	}
	for _, thing := range things {
		plan, err := p.planOf(ctx, thing)
		if err != nil {
			return nil, err
		}
		good := slices.ContainsFunc(areas, func(a db.BackupAreasRow) bool { return a.Thing == thing && a.Old == 0 && a.Good > 0 })
		for _, place := range plan.Places {
			if good && !key.Over && !slices.ContainsFunc(areas, func(a db.BackupAreasRow) bool { return a.Thing == thing && a.Place == place && a.Old == 0 }) {
				add("begin "+thing+" "+place, func(ctx context.Context) error {
					if _, err := p.areaIn(ctx, thing, place); err != nil {
						return err
					}
					return p.bringNewest(ctx, thing, place)
				})
			}
		}
	}
	return out, nil
}
