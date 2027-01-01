package desk

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/disks/rooms"
	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/objectstest"
	"github.com/popcan-app/popcan/internal/objects/own"
	"github.com/popcan-app/popcan/internal/secrets/memory"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/runtest"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store"
)

const (
	away = "https://s3.example.com"
	big  = "0b1e7a52-3c4d-4e5f-8a9b-0c1d2e3f4a5b"
)

type engine struct {
	*runtest.Fake
	mu      sync.Mutex
	flushes int
}

func (e *engine) Flush(context.Context, string, int64) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.flushes++
	return nil
}

func (e *engine) Apps(context.Context, string) (run.Runtime, error) { return e, nil }

type logs struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logs) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logs) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// rig is a server with one engine, whose storages are in memory by their address.
type rig struct {
	t       *testing.T
	st      *store.Store
	stash   *memory.Store
	engine  *engine
	log     *logs
	mu      sync.Mutex
	stores  map[string]objects.Client
	free    int64
	backups map[string]bool
	ahead   time.Duration
	change  func(*Options)
	// why is what the list of disks has against the further one.
	why string
	*Desk
}

// listed are the disks of the engine, as the list for the panel has them.
func (r *rig) listed(ctx context.Context) ([]rooms.DiskRoom, error) {
	all, err := r.engine.Rooms(ctx)
	out := []rooms.DiskRoom{{Machine: "m_attic", Disk: "attic"}}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, x := range all {
		d := rooms.DiskRoom{Disk: x.Seat, Free: x.Free, Size: x.All}
		if x.Seat != "" {
			d.Name, d.UsedFor, d.Why = "Big", "large", r.why
			if !x.Ready {
				d.Why = rooms.WhyAway
			}
		}
		out = append(out, d)
	}
	return out, err
}

func newRig(t *testing.T) *rig {
	t.Helper()
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "popcan.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	r := &rig{
		t: t, st: st, stash: memory.New(), engine: &engine{Fake: runtest.NewFake(time.Now)}, log: &logs{}, stores: map[string]objects.Client{}, free: 400 << 30, backups: map[string]bool{},
	}
	r.again()
	return r
}

func (r *rig) again() {
	o := Options{
		Store: r.st, Secrets: r.stash, Runtimes: r.engine, Log: slog.New(slog.NewTextHandler(r.log, nil)),
		Client: func(s objects.Storage, _ func(context.Context) (net.Conn, error)) objects.Client { return r.store(s) },
		Title:  func(_ context.Context, app string) string { return strings.ToUpper(app) },
		Room: func(ctx context.Context, _, disk string) (int64, int64, error) {
			r.mu.Lock()
			defer r.mu.Unlock()
			if disk == "" {
				return r.free, 500 << 30, nil
			}
			x, err := run.RoomOf(ctx, r.engine, disk)
			return x.Free, x.All, err
		},
		Disks: r.listed,
		DiskName: func(_ context.Context, disk string) string {
			return map[string]string{big: "Big"}[disk]
		},
		Now: func() time.Time {
			r.mu.Lock()
			defer r.mu.Unlock()
			return time.Now().Add(r.ahead)
		},
		Allow:     func(a netip.Addr) bool { return !a.IsLoopback() },
		InBackups: func(address, bucket string) bool { return r.backups[address+" "+bucket] },
	}
	if r.change != nil {
		r.change(&o)
	}
	r.Desk = New(o)
}

func (r *rig) store(s objects.Storage) objects.Client {
	at := s.Address
	if s.Kind == objects.Own {
		at = s.ID
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stores[at] == nil {
		r.stores[at] = objectstest.NewStore()
	}
	return r.stores[at]
}

func (r *rig) fake(at string) *objectstest.Store {
	return r.store(objects.Storage{Kind: objects.Outside, Address: at}).(*objectstest.Store)
}

func (r *rig) put(at string, c objects.Client) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stores[at] = c
}

func (r *rig) later(d time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ahead += d
}

// run lets the desk work until the test ends.
func (r *rig) run() (stop func()) {
	ctx, end := context.WithCancel(context.Background())
	gone, d := make(chan struct{}), r.Desk
	go func() { defer close(gone); d.Run(ctx) }()
	stop = sync.OnceFunc(func() { end(); <-gone })
	r.t.Cleanup(stop)
	return stop
}

// once is one round of Run.
func (r *rig) once() {
	var all sync.WaitGroup
	r.round(r.t.Context(), &all)
	all.Wait()
}

func (r *rig) wait(what string, is func() bool) {
	r.t.Helper()
	end := time.Now().Add(20 * time.Second)
	for !is() {
		if time.Now().After(end) {
			r.t.Fatalf("%s did not come\n%s", what, r.log)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (r *rig) must(err error) {
	r.t.Helper()
	if err != nil {
		r.t.Fatalf("%v\n%s", err, r.log)
	}
}

func (r *rig) is(err, want error) {
	r.t.Helper()
	if !errors.Is(err, want) {
		r.t.Fatalf("%v, want %v", err, want)
	}
}

// home makes a storage on the server.
func (r *rig) home(name string) string {
	r.t.Helper()
	c, err := r.Add(r.t.Context(), objects.StorageAdd{Name: name, Usual: true})
	r.must(err)
	r.once()
	c, err = r.Card(r.t.Context(), c.ID)
	r.must(err)
	if c.State != objects.Works {
		r.t.Fatalf("%+v %+v\n%s", c, c.Making, r.log)
	}
	return c.ID
}

func (r *rig) ask() objects.StorageAsk {
	return objects.StorageAsk{Kind: objects.Outside, Address: away, Key: "AKIDOUTSIDE", Secret: "very-secret-outside"}
}

func (r *rig) try(in objects.StorageAsk) objects.StorageTry {
	r.t.Helper()
	t, err := r.Try(r.t.Context(), in)
	r.must(err)
	r.wait("the end of the test", func() bool {
		t, err = r.Tried(r.t.Context(), t.ID)
		return err != nil || t.Status != running
	})
	r.must(err)
	return t
}

func (r *rig) provider(name string) string {
	r.t.Helper()
	t := r.try(r.ask())
	if t.Status != passed {
		r.t.Fatalf("%+v\n%s", t, r.log)
	}
	c, err := r.Add(r.t.Context(), objects.StorageAdd{Try: t.ID, Name: name})
	r.must(err)
	return c.ID
}

func want(slots ...string) []spec.Storage {
	out := []spec.Storage{}
	for _, s := range slots {
		out = append(out, spec.Storage{Name: s, Ask: "Notes and " + s, Use: true})
	}
	return out
}

func (r *rig) real(id string) *objectstest.Store {
	s, _ := r.Storage(id)
	return r.store(s).(*objectstest.Store)
}

func (r *rig) hidden(id string) *run.AppState {
	r.t.Helper()
	all, err := r.engine.State(r.t.Context())
	r.must(err)
	for _, a := range all {
		if a.App == own.App(id) {
			return &a
		}
	}
	return nil
}

func write(t *testing.T, c objects.Client, bucket, name, text string) {
	t.Helper()
	if _, err := c.Put(t.Context(), bucket, name, strings.NewReader(text), int64(len(text)), objects.Object{}, objects.Condition{}); err != nil {
		t.Fatal(err)
	}
}
