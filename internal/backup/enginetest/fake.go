package enginetest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
)

// Op names a call of the engine for the switches of Fake; Any is all of them.
type Op string

const (
	Any       Op = ""
	Init      Op = "init"
	Keys      Op = "keys"
	AddKey    Op = "add-key"
	RemoveKey Op = "remove-key"
	Backup    Op = "backup"
	List      Op = "list"
	Read      Op = "read"
	Look      Op = "look"
	Restore   Op = "restore"
	Forget    Op = "forget"
	Prune     Op = "prune"
	Size      Op = "size"
	Check     Op = "check"
	Repair    Op = "repair"
	Copy      Op = "copy"
	Unlock    Op = "unlock"
)

type lock int

const (
	free lock = iota
	shared
	exclusive
)

var locks = map[Op]lock{
	AddKey: shared, Backup: shared, Copy: shared,
	RemoveKey: exclusive, Forget: exclusive, Prune: exclusive, Repair: exclusive,
}

// Call is one call the fake got, by the name of its area.
type Call struct {
	Area string
	Op   Op
}

// Fake keeps areas in memory. It reads and writes the folders of sources and targets for real.
type Fake struct {
	Now func() time.Time

	mu      sync.Mutex
	areas   map[string]*area
	volumes map[string]string
	// Volumes holds the folder of every volume that Volume did not name.
	Volumes string
	fails   map[Call]error
	held    map[string]chan struct{}
	waiting atomic.Int32
	calls   []Call
	before  int
	after   int
	down    bool
	ids     int
}

type area struct {
	keys  []key
	snaps []snapshot
	blobs map[string]blob
	index map[string]bool
	lock  lock
}

type key struct {
	engine.Key
	text engine.Secret
}

type snapshot struct {
	engine.Snapshot
	first  string
	tree   []node
	spoilt bool
}

type blob struct {
	data   []byte
	broken bool
}

type node struct {
	name string
	mode fs.FileMode
	at   time.Time
	link string
	blob string
}

var _ engine.Engine = (*Fake)(nil)

func NewFake() *Fake {
	return &Fake{Now: time.Now, areas: map[string]*area{}, volumes: map[string]string{}, fails: map[Call]error{}, held: map[string]chan struct{}{}}
}

// Volume lets a folder stand for a volume of the container engine.
func (f *Fake) Volume(name, folder string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.volumes[name] = folder
}

// Moved says that somebody renamed the folder of an area.
func (f *Fake) Moved(from, to string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if ar := f.areas[from]; ar != nil {
		f.areas[to] = ar
		delete(f.areas, from)
	}
}

// Fail makes a call on an area answer err until err is nil; an empty name is every area.
// ErrPartly of Backup comes with its snapshot, every other error before anything is done.
func (f *Fake) Fail(name string, op Op, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fails[Call{name, op}] = err
}

// Hold keeps every call on the area waiting until release or the end of its context.
func (f *Fake) Hold(name string) (release func()) {
	ch := make(chan struct{})
	f.mu.Lock()
	defer f.mu.Unlock()
	f.held[name] = ch
	return sync.OnceFunc(func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.held[name] == ch {
			delete(f.held, name)
		}
		close(ch)
	})
}

// Waiting says that a held call has begun.
func (f *Fake) Waiting() bool { return f.waiting.Load() > 0 }

// StopBefore cuts the nth call from now, the first being 1: a restore or a removal is half done and the lock stays.
// Every later call is interrupted too, until Start.
func (f *Fake) StopBefore(n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.before = n
}

// StopAfter is StopBefore for a call that did its work and could not say so.
func (f *Fake) StopAfter(n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.after = n
}

func (f *Fake) Start() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.before, f.after, f.down = 0, 0, false
}

func (f *Fake) Calls() []Call {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

// LoseKey takes a key file away; back puts it there again.
func (f *Fake) LoseKey(a engine.Area, id string) (back func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ar := f.areas[where(a)]
	if ar == nil {
		return func() {}
	}
	i := slices.IndexFunc(ar.keys, func(k key) bool { return k.ID == id })
	if i < 0 {
		return func() {}
	}
	lost := ar.keys[i]
	ar.keys = slices.Delete(ar.keys, i, i+1)
	return func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		ar.keys = append(ar.keys, lost)
	}
}

// Damage loses the largest file of data; every check finds that.
func (f *Fake) Damage(a engine.Area) { f.harm(a, func(ar *area, id string) { delete(ar.blobs, id) }) }

// Rot changes a byte in the largest file of data; only a check that reads its part finds that.
func (f *Fake) Rot(a engine.Area) {
	f.harm(a, func(ar *area, id string) { ar.blobs[id] = blob{ar.blobs[id].data, true} })
}

// Spoil breaks what names a snapshot; its data stays.
func (f *Fake) Spoil(a engine.Area, id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if ar := f.areas[where(a)]; ar != nil {
		for i := range ar.snaps {
			ar.snaps[i].spoilt = ar.snaps[i].spoilt || ar.snaps[i].ID == id
		}
	}
}

func (f *Fake) harm(a engine.Area, do func(*area, string)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ar := f.areas[where(a)]
	if ar == nil {
		return
	}
	if id := largest(ar.blobs); id != "" {
		do(ar, id)
	}
}

func where(a engine.Area) string { return a.Reach.Folder + a.Reach.URL }

func (f *Fake) id() string {
	f.ids++
	return hash(fmt.Appendf(nil, "id %d", f.ids))
}

func hash(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func cut(ctx context.Context) error {
	return fmt.Errorf("%w: %w", engine.ErrInterrupted, context.Cause(ctx))
}

func (f *Fake) wait(ctx context.Context, name string) error {
	f.mu.Lock()
	ch := f.held[name]
	f.mu.Unlock()
	if ch != nil {
		f.waiting.Add(1)
		select {
		case <-ch:
		case <-ctx.Done():
		}
		f.waiting.Add(-1)
	}
	if ctx.Err() != nil {
		return cut(ctx)
	}
	return nil
}

func (f *Fake) failure(name string, op Op) error {
	for _, c := range []Call{{name, op}, {name, Any}, {"", op}, {"", Any}} {
		if err := f.fails[c]; err != nil {
			return err
		}
	}
	return nil
}

func (f *Fake) open(a engine.Area) (*area, error) {
	ar := f.areas[where(a)]
	if ar == nil {
		return nil, engine.ErrNoArea
	}
	if ar.opened(a) < 0 {
		return nil, engine.ErrKey
	}
	return ar, nil
}

func (ar *area) opened(a engine.Area) int {
	return slices.IndexFunc(ar.keys, func(k key) bool { return k.text.Equal(a.Key) })
}

// do runs one call; half is what a stop in the middle of it leaves.
func (f *Fake) do(ctx context.Context, op Op, a engine.Area, half, work func(*area) error) error {
	if err := a.Check(); err != nil {
		return err
	}
	if err := f.wait(ctx, a.Name); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, Call{a.Name, op})
	if f.down {
		return engine.ErrInterrupted
	}
	f.before, f.after = f.before-1, f.after-1
	stop, late := f.before == 0, f.after == 0
	f.down = stop || late
	err := f.failure(a.Name, op)
	if err != nil && (op != Backup || !errors.Is(err, engine.ErrPartly)) {
		return err
	}
	var ar *area
	if op != Init {
		if ar, err = f.open(a); err != nil {
			return err
		}
		if op != Unlock {
			if need := locks[op]; need == exclusive && ar.lock != free || need == shared && ar.lock == exclusive {
				return engine.ErrLocked
			}
		}
	}
	if stop {
		if ar != nil {
			ar.lock = max(ar.lock, locks[op])
			if half != nil {
				_ = half(ar)
			}
		}
		return engine.ErrInterrupted
	}
	err = work(ar)
	if late {
		return engine.ErrInterrupted
	}
	return err
}

func (f *Fake) Init(ctx context.Context, a engine.Area, like *engine.Area) error {
	if like != nil {
		if err := engine.CheckPair(a, *like); err != nil {
			return err
		}
	}
	return f.do(ctx, Init, a, nil, func(*area) error {
		if f.areas[where(a)] != nil {
			return engine.ErrExists
		}
		if like != nil {
			if _, err := f.open(*like); err != nil {
				return err
			}
		}
		ar := &area{blobs: map[string]blob{}, index: map[string]bool{}}
		ar.keys = []key{{engine.Key{ID: f.id(), At: f.Now()}, a.Key}}
		f.areas[where(a)] = ar
		return nil
	})
}

func (f *Fake) Keys(ctx context.Context, a engine.Area) (out []engine.Key, err error) {
	err = f.do(ctx, Keys, a, nil, func(ar *area) error {
		for i, k := range ar.keys {
			k.Current = i == ar.opened(a)
			out = append(out, k.Key)
		}
		return nil
	})
	return out, err
}

func (f *Fake) AddKey(ctx context.Context, a engine.Area, add engine.Secret, name string) (id string, err error) {
	if add.Empty() {
		return "", engine.ErrInvalid
	}
	err = f.do(ctx, AddKey, a, nil, func(ar *area) error {
		id = f.id()
		ar.keys = append(ar.keys, key{engine.Key{ID: id, Name: name, At: f.Now()}, add})
		return nil
	})
	if err != nil {
		return "", err
	}
	return id, nil
}

func (f *Fake) RemoveKey(ctx context.Context, a engine.Area, id string) error {
	if err := engine.CheckIDs(id); err != nil {
		return err
	}
	return f.do(ctx, RemoveKey, a, nil, func(ar *area) error {
		if ar.keys[ar.opened(a)].ID == id {
			return engine.ErrRefused
		}
		ar.keys = slices.DeleteFunc(ar.keys, func(k key) bool { return k.ID == id })
		return nil
	})
}
