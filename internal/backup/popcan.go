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

	"github.com/popcan-app/popcan/internal/backup/clouds"
	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/places"
	"github.com/popcan-app/popcan/internal/devices"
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
	// Unplug says that all is done on a disk that comes and goes, Unseen that it got no backup for long.
	Unplug, Unseen bool
	// Phone says that the phone of another server is not brought back yet, or, with Half, that the phone's data is not whole.
	Phone, Half bool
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
	Opens func(ctx context.Context, conn *sql.DB, keyFile string) error
	Tell  func(context.Context, Notice)
	// KeyBack hears that the key can be read, at each start and when the owner mended it.
	KeyBack func(context.Context)
	// Late hears of everything without a new backup for too long, of none when that is over. again says that the owner may
	// be called for it, else only what stands in the Inbox changes.
	Late     func(ctx context.Context, late []LateThing, again bool) error
	Failed   func(ctx context.Context, id, code string)
	Finished func(ctx context.Context, id string)
	// Coming is told when more is known of the apps another server left.
	Coming func(ctx context.Context)
	// Phone says whether the owner is asked about the phone's backups with each new place.
	Phone func(ctx context.Context) bool
	// Came is a file that is there after Popcan moved to this server, until the backups here are known anew.
	Came string
	// Packed is told that the file for another server is ready, Dropped that a restore which waited for the restart was cancelled.
	Packed  func()
	Dropped func()
	// Settled says that the phone is up or is not to be, so that the first backup takes nothing from its start.
	Settled func(ctx context.Context) bool
	// Comes says that the owner plugs a disk in now and then.
	Comes func(ctx context.Context, disk string) bool
	// Unplug takes a disk out. It answers false when more than backups lies there, and leaves it alone.
	Unplug func(ctx context.Context, disk string) (bool, error)
	// OpenDisk begins to use a connected disk of another Popcan and waits until it is open. It erases nothing.
	OpenDisk func(ctx context.Context, disk string) error
	// Clouds are where the owner can sign in, Clients the registrations of this build there.
	Clouds  map[clouds.Cloud]clouds.Provider
	Clients map[clouds.Cloud]clouds.Client
	Log     *slog.Logger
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
	asking sync.Mutex
	source Source
	parted partsState
	step   func(string)

	mu       sync.Mutex
	unlocked map[string]bool
	looked   map[string]bool
	unsized  map[string]bool
	// suspect are areas another place or another machine found damage in while it read them.
	suspect map[string]bool
	// limited are areas whose long limit the owner heard of.
	limited map[string]bool
	found   bool

	anew   bool
	ready  bool
	cannot bool
	work   *BackupWork
	// waiting is the backup of Popcan by hand that begins after the work going on.
	waiting   string
	restoring *OwnRestoring
	last      *ownLast
	rests     map[string]rest
	plugs     map[string]*plug
	ph        phoneState
	move      move
	arrival   arrival
	accepting map[string]accepting
	signs     []*signIn
	wish      func(ctx context.Context, app string) AppWish
	appsMu    sync.Mutex
	kept      func(ctx context.Context) (map[string]KeptThing, error)
	lateMu    sync.Mutex
	// glance is how long the panel waits for the machine of a phone elsewhere.
	glance time.Duration
	// diskWait is how long root may take to see that a disk was unplugged.
	diskWait time.Duration
	// reachWait is how long a restore waits for that machine before it begins.
	reachWait time.Duration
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
		s: s, o: o, q: s.q, book: o.Places, eng: o.Engine, lim: DefaultLimits, began: s.now(), wake: make(chan struct{}, 1), step: func(string) {}, glance: 2 * time.Second, reachWait: 30 * time.Second, diskWait: 5 * time.Second,
		keys:     &keyring{dir: KeysDir(s.data), rand: rand.Reader, now: s.now},
		unlocked: map[string]bool{}, looked: map[string]bool{}, unsized: map[string]bool{}, suspect: map[string]bool{}, limited: map[string]bool{}, rests: map[string]rest{}, plugs: map[string]*plug{},
	}
	if p.pendingID() == "" {
		if err := p.keys.giveBack(); err != nil {
			o.Log.Error("the key typed for a restore that did not come stays", "err", err)
		}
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

// anewHere drops what the list says of this server after a move: it is about the disk of the server before. What lies here
// from an earlier time is found by the first look. The backups in other places stay in the list.
func (p *Popcan) anewHere(ctx context.Context) error {
	if _, err := os.Stat(p.o.Came); p.o.Came == "" || errors.Is(err, os.ErrNotExist) {
		return nil
	}
	all, err := p.areas(ctx)
	if err != nil {
		return err
	}
	for _, a := range all {
		if a.Place != places.Here {
			continue
		}
		if err := p.drop(ctx, &a); err != nil {
			return err
		}
		p.step("dropped here")
	}
	return os.Remove(p.o.Came)
}

// EnsureKey makes the key of a new server. One that has backups and no key gets none by itself.
func (p *Popcan) EnsureKey(ctx context.Context) error {
	if err := p.anewHere(ctx); err != nil {
		return err
	}
	if _, err := p.keys.read(); err == nil {
		p.keyBack(ctx)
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
	} else {
		p.keyBack(ctx)
	}
	return nil
}

func (p *Popcan) keyBack(ctx context.Context) {
	if p.o.KeyBack != nil {
		p.o.KeyBack(context.WithoutCancel(ctx))
	}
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

// MustEnd says that work goes on here which a stop of the server would waste or leave half done. What goes on in a place
// elsewhere only begins again.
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
	if p.isReady() {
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

func (p *Popcan) isReady() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.ready
}

func (p *Popcan) doing(ctx context.Context, w BackupWork) func(engine.Progress) {
	if isApp(w.Thing) {
		w.Thing = "app"
	}
	if place := heldBy(ctx).lane; place != "" {
		return p.laneDoing(place, w)
	}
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
	var beside sync.WaitGroup
	defer beside.Wait()
	defer cancel()
	defer context.AfterFunc(p.s.life, cancel)()
	beside.Go(func() { p.watch(ctx, every) })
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
	if err := errors.Join(p.dropReadable(ctx), p.s.dropPrevious(previousKeep)); err != nil {
		p.o.Log.WarnContext(ctx, "the data from before the last restore stays", "err", err)
	}
	if err := p.seeDisks(ctx); err != nil && ctx.Err() == nil {
		p.o.Log.WarnContext(ctx, "it is not known what waits for a disk", "err", err)
	}
	if err := p.planned(ctx); err != nil && !errors.Is(err, ErrBusy) && ctx.Err() == nil {
		p.o.Log.WarnContext(ctx, "the planned backup was not made", "err", err)
	}
	if p.s.shortTurn() {
		err, said := p.prepare(ctx), "the backups cannot begin yet"
		if err == nil {
			err, said = p.tidyPhone(ctx), "copies of the phone that nothing needs stay"
		}
		parts := p.tidyParts(ctx)
		p.end()
		if err != nil && !errors.Is(err, devices.ErrUnavailable) && ctx.Err() == nil {
			p.o.Log.WarnContext(ctx, said, "err", err)
		}
		if parts != nil && ctx.Err() == nil {
			p.o.Log.WarnContext(ctx, "parts of backups that were put back are not tidy", "err", parts)
		}
	}
	p.dropOldMove()
	p.round(ctx)
	p.bringArriving(ctx)
}

// piece is some work the tables ask for. It can be cut anywhere and done again.
type piece struct {
	key string
	do  func(context.Context) error
	// alone says that no place may work meanwhile, claims that the turn of that place is needed too.
	alone  bool
	claims string
	// first is what says which copies of apps there are. It goes before all that may take long.
	first bool
}

// lookFirst reads what is not known yet of the copies of apps, here and in the place whose turn the caller has.
func (p *Popcan) lookFirst(ctx context.Context, place string) {
	for _, at := range []string{"", place} {
		if at == places.Here {
			continue
		}
		for more, done := true, map[string]bool{}; more; {
			more, _ = p.next(ctx, at, done, true)
		}
	}
}

func (p *Popcan) next(ctx context.Context, place string, done map[string]bool, first bool) (more, did bool) {
	all, err := p.pieces(ctx, place)
	if err != nil {
		if ctx.Err() == nil {
			p.o.Log.WarnContext(ctx, "the work on the backups is not known", "err", err)
		}
		return false, false
	}
	for _, x := range all {
		if first && !x.first || done[x.key] || p.resting(x.key) {
			continue
		}
		done[x.key] = true
		err := p.do(ctx, x)
		if ctx.Err() != nil {
			return false, false
		}
		if errors.Is(err, errLater) {
			continue
		}
		if erased(err) {
			err = nil
		}
		p.rested(x.key, err)
		if x.first && place != "" && slices.Contains([]BackupTrouble{TroubleAway, TroubleSlow, TroubleInterrupted}, TroubleOf(err)) {
			// The place does not answer. An app that waits for its data does not wait for that once per area.
			for _, other := range all {
				if other.first && other.key != x.key && !p.resting(other.key) {
					p.rested(other.key, err)
				}
			}
		}
		if err != nil {
			p.o.Log.WarnContext(ctx, "work on the backups was not done and is tried again later", "work", x.key, "err", err)
		}
		return true, true
	}
	return false, false
}

func (p *Popcan) do(ctx context.Context, x piece) error {
	if x.alone {
		if err := p.s.stand(ctx); err != nil {
			return errLater
		}
	}
	if x.claims != "" {
		in, leave, err := p.claim(ctx, x.claims)
		if err != nil {
			return errLater
		}
		defer leave()
		ctx = in
	}
	return x.do(ctx)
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

// pieces are what the tables ask for in a place elsewhere, or on this server and everywhere at once for an empty one.
func (p *Popcan) pieces(ctx context.Context, at string) ([]piece, error) {
	key, err := p.keys.read()
	if err != nil {
		return nil, nil //nolint:nilerr // without the key there is nothing to do; Status says so
	}
	var out []piece
	add := func(place, k string, do func(context.Context) error) {
		if place == at || place == places.Here && at == "" {
			out = append(out, piece{key: k, do: do})
		}
	}
	if !p.known() {
		add("", "find", p.find)
		if len(out) > 0 {
			out[0].first = true
		}
	}
	if key.Over && at == "" {
		out = append(out, piece{key: "start-over", do: p.startOver, alone: true})
	}
	areas, err := p.counted(ctx)
	if err != nil {
		return nil, err
	}
	for _, a := range areas {
		row := func(do func(context.Context, *db.BackupArea) error) func(context.Context) error {
			return func(ctx context.Context) error {
				row, err := p.q.BackupAreaGet(ctx, a.ID)
				if err != nil {
					return err
				}
				return do(ctx, &row)
			}
		}
		on := func(k string, do func(context.Context, *db.BackupArea) error) { add(a.Place, k+" "+a.ID, row(do)) }
		if a.Old == areaLeft {
			if !key.Over {
				on("leave", p.leave)
			}
			continue
		}
		if a.Old == areaParted && !key.Over && at == "" && p.renewed(areas, a, key.Stolen) {
			out = append(out, piece{key: "part " + a.ID, do: p.part, alone: true})
		}
		if a.OpensWith != key.id() && !key.Over && a.Old != areaParted {
			on("key", p.rekey)
		}
		if !p.marked(p.looked, a.ID) {
			n := len(out)
			on("look", p.look)
			if len(out) > n {
				out[n].first = isApp(a.Thing) && !key.Over
			}
		} else if p.marked(p.unsized, a.ID) {
			on("size", p.size)
		}
		if p.marked(p.suspect, a.ID) {
			on("suspect", p.recheck)
		}
		if a.Error == string(TroubleDamaged) && a.Old == 0 {
			if straight, err := p.straight(ctx, a.Thing, a.Place); err != nil {
				return nil, err
			} else if !straight || a.Place == places.Here {
				on("mend", p.mendAll)
			} else if at == "" {
				// What it lacks is backed up anew, which needs the turn of this server.
				out = append(out, piece{key: "mend " + a.ID, claims: a.Place, do: row(p.mendAll)})
			}
		}
		full := a.Error == string(TroubleNoSpace)
		if a.Waiting > 0 && a.Old == 0 && !full {
			on("copy", p.copyTo)
		}
		going, err := p.q.BackupItemsGoing(ctx, a.ID)
		if err != nil {
			return nil, err
		}
		if len(going) > 0 {
			on("delete", p.delete)
		} else if a.PrunedAt == 0 {
			on("clean", p.prune)
		}
		if a.Waiting > 0 && a.Old == 0 && full {
			on("copy", p.copyTo)
		}
	}
	things, err := p.things(ctx)
	if err != nil {
		return nil, err
	}
	for _, thing := range things {
		plan, err := p.planOf(ctx, thing)
		if err != nil {
			return nil, err
		}
		good := slices.ContainsFunc(areas, func(a db.BackupAreasRow) bool { return a.Thing == thing && a.Old == 0 && a.Good > 0 })
		for _, place := range plan.Places {
			if good && !key.Over && (thing == ThingPopcan || place != places.Here) && !slices.ContainsFunc(areas, func(a db.BackupAreasRow) bool { return a.Thing == thing && a.Place == place && a.Old == 0 }) {
				add(place, "begin "+thing+" "+place, func(ctx context.Context) error {
					if _, err := p.areaIn(ctx, thing, place); err != nil {
						p.tellOnce(ctx, place, err)
						return err
					}
					return p.bringNewest(ctx, thing, place)
				})
			}
		}
	}
	slices.SortStableFunc(out, func(a, b piece) int {
		switch {
		case a.first == b.first:
			return 0
		case a.first:
			return -1
		}
		return 1
	})
	return out, nil
}
