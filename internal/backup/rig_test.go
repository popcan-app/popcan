package backup

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup/clouds"
	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/enginetest"
	"github.com/popcan-app/popcan/internal/backup/places"
	"github.com/popcan-app/popcan/internal/store"
)

type told struct {
	mu   sync.Mutex
	list []Notice
	back int
}

func (x *told) keyBack() int {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.back
}

func (x *told) take() []Notice {
	x.mu.Lock()
	defer x.mu.Unlock()
	out := x.list
	x.list = nil
	return out
}

// rig is a server with backups on an engine in memory. The engine and the disks outlive the server.
type rig struct {
	*Popcan
	t     *testing.T
	svc   *Service
	st    *store.Store
	data  string
	disks *enginetest.Disks
	c     *clock
	fake  *enginetest.Fake
	// real is used instead of fake when it is set.
	real engine.Engine
	told *told
	step func(string)
	// space is what is free on each further disk, comes are those that come and go, and unplug takes one out.
	space  int64
	comes  map[string]bool
	unplug func(disk string) (bool, error)
	// open begins to use a disk of another server.
	open func(disk string) error
	// sky are the clouds this server knows.
	sky *sky
}

func rigged(t *testing.T) *rig {
	t.Helper()
	svc, st, data, c := setup(t)
	return onto(t, svc, st, data, c)
}

func onto(t *testing.T, svc *Service, st *store.Store, data string, c *clock) *rig {
	t.Helper()
	r := &rig{t: t, svc: svc, st: st, data: data, disks: &enginetest.Disks{Root: t.TempDir()}, c: c, fake: enginetest.NewFake(), told: &told{}}
	r.fake.Now = c.now
	r.wire()
	return r
}

func popcanOf(t *testing.T, svc *Service) *rig {
	t.Helper()
	return onto(t, svc, nil, svc.data, &clock{svc.now()})
}

func (r *rig) wire() {
	r.t.Helper()
	var book *places.Book
	var ways places.Doors
	var known map[clouds.Cloud]clouds.Provider
	if r.sky != nil {
		ways, r.real = r.sky.open(r.t, func(id string, was, now engine.Secret) error { return book.Renew(id, was, now) })
		known = r.sky.known
	}
	book, err := places.Open(places.Options{Keys: KeysDir(r.data), Areas: AreasDir(r.data), Disks: r.disks, Doors: ways, Free: func(string) (int64, error) { return r.space, nil }})
	if err != nil {
		r.t.Fatal(err)
	}
	var eng engine.Engine = r.fake
	if r.real != nil {
		eng = r.real
	}
	r.Popcan = r.svc.Own(Options{Log: slog.New(slog.NewTextHandler(r.t.Output(), nil)), Engine: eng, Places: book, Clouds: known, Clients: skyClients, Version: "test", Came: filepath.Join(r.data, "came"), Comes: func(_ context.Context, disk string) bool { return r.comes[disk] }, OpenDisk: func(_ context.Context, disk string) error {
		if r.open == nil {
			return engine.ErrPlaceGone
		}
		return r.open(disk)
	}, Unplug: func(_ context.Context, disk string) (bool, error) {
		if r.unplug == nil {
			return false, nil
		}
		return r.unplug(disk)
	}, Tell: func(_ context.Context, n Notice) {
		r.told.mu.Lock()
		defer r.told.mu.Unlock()
		r.told.list = append(r.told.list, n)
	}, KeyBack: func(context.Context) {
		r.told.mu.Lock()
		defer r.told.mu.Unlock()
		r.told.back++
	}})
	r.diskWait = 0
	if r.step != nil {
		r.Popcan.step = r.step
	}
	if err := r.EnsureKey(r.t.Context()); err != nil {
		r.t.Fatal(err)
	}
}

// restart is the next start of the server on the same data, beside one that was cut off.
func (r *rig) restart() {
	r.t.Helper()
	_ = r.st.Close()
	r.fake.Start()
	r.step = nil
	if _, err := ApplyPending(r.data); err != nil {
		r.t.Fatal(err)
	}
	r.st = reopen(r.t, r.data)
	r.svc = New(r.st.DB, r.st.Q, r.data, r.c.now)
	if err := r.svc.Recover(r.t.Context()); err != nil {
		r.t.Fatal(err)
	}
	r.wire()
}

// plug makes a disk of this server and answers the folder of its backups.
func (r *rig) plug(name string) string {
	r.t.Helper()
	at, err := r.disks.Add(name)
	if err != nil {
		r.t.Fatal(err)
	}
	return at
}

func onDisk(name string) BackupPlaceInput {
	return BackupPlaceInput{Kind: "disk", Name: name, Disk: enginetest.DiskID(name)}
}

func (r *rig) disk(name string) string {
	r.t.Helper()
	r.plug(name)
	x, err := r.SavePlace(r.t.Context(), "", onDisk(name))
	if err != nil || x.Place == nil {
		r.t.Fatalf("%+v %v", x, err)
	}
	return x.Place.ID
}

// slice is a disk on the drive of the main disk, so copies of apps are still made on this server first.
func (r *rig) slice(name string) string {
	r.disks.OnMain(name)
	return r.disk(name)
}

func (r *rig) made() OwnBackup {
	r.t.Helper()
	r.c.t = r.c.t.Add(24 * time.Hour)
	it, err := r.CreateNow(r.t.Context())
	if err != nil || it.Status != itemDone {
		r.t.Fatalf("%+v %v", it, err)
	}
	return it
}

// pump does the work of this server and of every place, one after the other, until none is left.
func (r *rig) pump(ctx context.Context) {
	n := 0
	for did := true; did; n++ {
		if n == 50 {
			r.t.Error("the work never ends")
			return
		}
		did = r.Popcan.pump(ctx, "")
		for _, p := range r.book.List() {
			if p.ID != places.Here {
				did = r.Popcan.pump(ctx, p.ID) || did
			}
		}
	}
}

func (r *rig) tick(ctx context.Context) {
	r.Popcan.tick(ctx)
	r.svc.Wait()
	r.pump(ctx)
}

// pumped does all work that waits, also what rests after a failure.
func (r *rig) pumped() {
	clear(r.rests)
	r.pump(r.t.Context())
}

func (r *rig) items() map[string]OwnBackup {
	r.t.Helper()
	l, err := r.List(r.t.Context(), "", 100)
	if err != nil {
		r.t.Fatal(err)
	}
	out := map[string]OwnBackup{}
	for _, it := range l.Items {
		out[it.ID] = it
	}
	return out
}

// back prepares a restore and answers how that ended.
func (r *rig) back(ctx context.Context, id string) (OwnRestore, error) {
	if _, err := r.Restore(ctx, id, ""); err != nil {
		return OwnRestore{}, err
	}
	r.svc.Wait()
	st, err := r.Status(ctx)
	if err != nil {
		return OwnRestore{}, err
	}
	if st.LastRestore == nil {
		return OwnRestore{}, errors.New("nothing is known of the restore")
	}
	if st.LastRestore.Error != "" {
		return *st.LastRestore, errors.New(string(st.LastRestore.Error))
	}
	return *st.LastRestore, nil
}

func (r *rig) state(id, place string) string {
	r.t.Helper()
	it, err := r.Get(r.t.Context(), id)
	if err != nil {
		return err.Error()
	}
	i := slices.IndexFunc(it.Places, func(s BackupSpot) bool { return s.Place == place })
	if i < 0 {
		return ""
	}
	return it.Places[i].State
}
