package move

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/disks/rooms"
	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/desk"
	"github.com/popcan-app/popcan/internal/objects/gate"
	"github.com/popcan-app/popcan/internal/objects/objectstest"
	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/secrets/memory"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/runtest"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/store/storetest"
)

const (
	home  = "sto_home"
	cloud = "sto_cloud"
	files = "notes-files"
	big   = "0b1e7a52-3c4d-4e5f-8a9b-0c1d2e3f4a5b"
)

type engine struct{ *runtest.Fake }

func (engine) Flush(context.Context, string, int64) error          { return nil }
func (e engine) Apps(context.Context, string) (run.Runtime, error) { return e, nil }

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
	text := l.b.String()
	return text[max(0, len(text)-6000):]
}

var allYes = objects.Can{
	ListBuckets: objects.Yes, MakeBuckets: objects.Yes, IfNoneMatch: objects.Yes, IfMatch: objects.Yes,
	Parts: objects.Yes, CopyParts: objects.Yes, Tags: objects.Yes, RefusesHalf: objects.Yes,
}

// rig is a server with the real desk and gate over two storages. A stop of the server makes all three anew.
type rig struct {
	t     *testing.T
	st    *store.Store
	stash *memory.Store
	log   *logs
	dir   string
	times times
	apps  engine

	mu      sync.Mutex
	stores  map[string]*objectstest.Store
	clients map[string]objects.Client
	free    int64
	ahead   time.Duration
	wraps   func(objects.Desk) objects.Desk
	step    func(string) error
	single  int64
	real    bool
	part    int64

	// turn is held for reading by whoever uses the server, and for writing while it is started anew.
	turn  sync.RWMutex
	desk  *desk.Desk
	gate  objects.Gate
	mover *Mover
	end   func()
}

func newRig(t *testing.T) *rig {
	t.Helper()
	return newRigOf(t, nil)
}

// newRigOf uses these clients instead of storages in memory.
func newRigOf(t *testing.T, real map[string]objects.Client) *rig {
	t.Helper()
	st, err := store.Open(t.Context(), storetest.File(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	r := &rig{
		t: t, st: st, stash: memory.New(), log: &logs{}, dir: filepath.Join(t.TempDir(), "moves"), clients: map[string]objects.Client{}, free: 400 << 30, single: 1 << 10, part: 400,
		apps:   engine{runtest.NewFake(time.Now)},
		stores: map[string]*objectstest.Store{home: objectstest.NewStore(), cloud: objectstest.NewStore()},
		times: times{
			settle: 250 * time.Millisecond, quiet: 100 * time.Millisecond, hold: 3 * time.Second, now: 5 * time.Second, tick: 5 * time.Millisecond, again: 20 * time.Millisecond,
			late: 300 * time.Millisecond, keeps: 7 * 24 * time.Hour, plan: 24 * time.Hour, look: 10 * time.Millisecond,
		},
	}
	for id, s := range r.stores {
		r.clients[id] = s
	}
	if real != nil {
		r.real, r.clients, r.single, r.part = true, real, 6<<20, 5<<20
	}
	r.place(home, objects.Own, allYes, "")
	r.place(cloud, objects.Outside, allYes, "")
	r.begin()
	t.Cleanup(func() { r.end() })
	_, err = r.desk.Make(t.Context(), objects.Bucket{Name: files, App: "notes", Slot: "files", At: objects.Side{Storage: home}})
	r.must(err)
	return r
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
		r.t.Fatalf("got %v, want %v\n%s", err, want, r.log)
	}
}

// kind makes a storage one of the owner or one outside.
func (r *rig) kind(id string, kind objects.Kind) {
	r.t.Helper()
	_, err := r.st.DB.ExecContext(r.t.Context(), "UPDATE storage_places SET kind = ? WHERE id = ?", string(kind), id)
	r.must(err)
	r.again(false)
}

func (r *rig) place(id string, kind objects.Kind, can objects.Can, only string) {
	r.t.Helper()
	at, err := r.stash.Put(r.t.Context(), "", secrets.Secret{Kind: secrets.KindPassword, Name: id, Value: "root-secret"})
	r.must(err)
	raw := fmt.Sprintf(`{"listBuckets":%q,"makeBuckets":%q,"ifNoneMatch":%q,"ifMatch":%q,"parts":%q,"copyParts":%q,"tags":%q,"refusesHalf":%q}`,
		can.ListBuckets, can.MakeBuckets, can.IfNoneMatch, can.IfMatch, can.Parts, can.CopyParts, can.Tags, can.RefusesHalf)
	r.must(r.st.Q.StoragePlaceAdd(r.t.Context(), db.StoragePlaceAddParams{
		ID: id, Name: id, Kind: string(kind), State: "ready", Address: "https://" + id + ".example", Region: "us-east-1", AccessKey: "root", Secret: at, OnlyBucket: only, Can: raw, CreatedAt: 1,
	}))
}

func (r *rig) now() time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	return time.Now().Add(r.ahead)
}

func (r *rig) later(d time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ahead += d
}

func (r *rig) begin() {
	log := slog.New(slog.NewTextHandler(r.log, &slog.HandlerOptions{Level: slog.LevelInfo}))
	r.mu.Lock()
	clients, wraps, step := r.clients, r.wraps, r.step
	r.mu.Unlock()
	d := desk.New(desk.Options{
		Store: r.st, Secrets: r.stash, Runtimes: r.apps, Log: log, Now: r.now,
		Client: func(s objects.Storage, _ func(context.Context) (net.Conn, error)) objects.Client {
			r.mu.Lock()
			defer r.mu.Unlock()
			if clients[s.ID] == nil {
				r.stores[s.ID] = objectstest.NewStore()
				clients[s.ID] = r.stores[s.ID]
			}
			return clients[s.ID]
		},
		Room:  func(context.Context, string, string) (int64, int64, error) { return r.free, 500 << 30, nil },
		Disks: func(context.Context) ([]rooms.DiskRoom, error) { return []rooms.DiskRoom{{}, {Disk: big}}, nil },
		Moves: func() objects.MoveService { return r.mover },
	})
	r.desk = d
	r.gate = gate.New(gate.Options{Table: d, Storages: d, Dialer: d, Clients: d, Log: log})
	var to objects.Desk = d
	if wraps != nil {
		to = wraps(d)
	}
	r.mover = New(Options{
		Store: r.st, Gate: r.gate, Clients: d, Storages: d, Desk: to, Dir: r.dir, Changed: d.Reread, Flush: d.Flush, Now: r.now, Log: log,
		Free: func(context.Context, string) int64 {
			r.mu.Lock()
			defer r.mu.Unlock()
			return r.free
		},
	})
	r.mover.times, r.mover.step, r.mover.single, r.mover.part = r.times, step, r.single, r.part
	ctx, stop := context.WithCancel(context.Background())
	over, m := make(chan struct{}), r.mover
	go func() { defer close(over); m.Run(ctx) }()
	rows, err := r.st.Q.StorageMoves(context.Background())
	r.must(err)
	ready := func() bool {
		for _, row := range rows {
			if j := m.find(row.ID); j == nil || moves(objects.MoveStep(row.Step)) && j.watched() == nil {
				return false
			}
		}
		return m.runs()
	}
	for !ready() {
		time.Sleep(time.Millisecond)
	}
	r.end = sync.OnceFunc(func() { stop(); <-over })
}

// again stops the server, torn as if it was killed, and starts it.
func (r *rig) again(torn bool) {
	r.turn.Lock()
	defer r.turn.Unlock()
	r.mover.torn = torn
	r.end()
	r.begin()
}

func (r *rig) set(do func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	do()
}

func (r *rig) get() objects.BucketMove {
	r.t.Helper()
	r.turn.RLock()
	defer r.turn.RUnlock()
	m, err := r.mover.Get(r.t.Context(), files)
	r.must(err)
	return m
}

func (r *rig) wait(what string, is func(m objects.BucketMove) bool) objects.BucketMove {
	r.t.Helper()
	end := time.Now().Add(60 * time.Second)
	for {
		m := r.get()
		if is(m) && (m.Uses != sideTo || r.side().Storage == m.To.Storage) {
			return m
		}
		if time.Now().After(end) {
			r.t.Fatalf("%s did not come: %+v\n%s", what, m, r.log)
		}
		time.Sleep(3 * time.Millisecond)
	}
}

func (r *rig) until(step objects.MoveStep) objects.BucketMove {
	r.t.Helper()
	return r.wait(string(step), func(m objects.BucketMove) bool { return m.Step == step })
}

func (r *rig) planned(to string) objects.BucketMove {
	r.t.Helper()
	_, err := r.mover.Look(r.t.Context(), files, to)
	r.must(err)
	m := r.until(objects.MovePlanned)
	if m.Plan == nil {
		r.t.Fatalf("%+v", m)
	}
	return m
}

func (r *rig) start(to string) objects.BucketMove {
	r.t.Helper()
	m := r.planned(to)
	if m.Plan.No != "" {
		r.t.Fatalf("%+v\n%s", m.Plan, r.log)
	}
	m, err := r.mover.Start(r.t.Context(), files, m.ID)
	r.must(err)
	return m
}

func (r *rig) side() objects.Side {
	r.t.Helper()
	b, ok := r.desk.Bucket(files)
	if !ok {
		r.t.Fatal("the bucket is gone")
	}
	return b.At
}

func (r *rig) put(name, text string) {
	r.t.Helper()
	_, err := r.gate.Inside().Put(r.t.Context(), files, name, strings.NewReader(text), int64(len(text)), objects.Object{Type: "text/plain", Meta: map[string]string{"of": text[:min(len(text), 9)]}}, objects.Condition{})
	r.must(err)
}

func (r *rig) drop(name string) {
	r.t.Helper()
	left, err := r.gate.Inside().Delete(r.t.Context(), files, []string{name})
	r.must(err)
	if len(left) > 0 {
		r.t.Fatal(left)
	}
}

// here are the files of the side the bucket is on.
func (r *rig) here() map[string]string {
	at := r.side()
	if r.real {
		return shown(r.asked(at))
	}
	return shown(r.stores[at.Storage].Files(at.Bucket))
}

// asked reads every file of a real storage.
func (r *rig) asked(at objects.Side) map[string]string {
	r.t.Helper()
	out, next, c := map[string]string{}, "", r.clients[at.Storage]
	for {
		p, err := c.List(r.t.Context(), at.Bucket, "", "", next, 1000)
		r.must(err)
		for _, o := range p.Objects {
			if strings.HasPrefix(o.Key, objects.Mark) {
				continue
			}
			body, _, err := c.Get(r.t.Context(), at.Bucket, o.Key, objects.Range{})
			r.must(err)
			raw, err := io.ReadAll(body)
			r.must(errors.Join(err, body.Close()))
			out[o.Key] = string(raw)
		}
		if next = p.Next; next == "" {
			return out
		}
	}
}

func shown(all map[string]string) map[string]string {
	for name := range all {
		if strings.HasPrefix(name, objects.Mark) {
			delete(all, name)
		}
	}
	return all
}

func (r *rig) holds(want map[string]string) {
	r.t.Helper()
	got := r.here()
	for name, text := range want {
		if got[name] != text {
			r.t.Errorf("%s: %q, want %q", name, cutText(got[name]), cutText(text))
		}
	}
	for name := range got {
		if _, ok := want[name]; !ok {
			r.t.Errorf("%s is there and should not be", name)
		}
	}
	if r.t.Failed() {
		r.t.Log(r.log)
	}
}

func cutText(s string) string { return s[:min(len(s), 40)] }

// app writes, reads and deletes all the time and remembers what it was told. A name belongs to one of its hands.
type app struct {
	r    *rig
	stop chan struct{}
	all  sync.WaitGroup

	mu sync.Mutex
	// may are the contents a name can have: one, or more after a write nobody answered. An empty one is no file.
	may map[string][]string
	// late keeps what a write without an answer said, for a side where it can still come after the writes that followed it.
	late   map[string][]string
	writes int
	no     map[string]int
	bad    []string
}

const hands = 8

func (r *rig) app() *app {
	a := &app{r: r, stop: make(chan struct{}), may: map[string][]string{}, no: map[string]int{}}
	for h := range hands {
		a.all.Go(func() { a.hand(h) })
	}
	return a
}

func (a *app) hand(h int) {
	rnd := rand.New(rand.NewPCG(uint64(h), uint64(time.Now().UnixNano())))
	open := []objects.Upload{}
	for i := 0; ; i++ {
		select {
		case <-a.stop:
			return
		default:
		}
		folder := "f" + strconv.Itoa(rnd.IntN(3))
		name := fmt.Sprintf("h%d/%s/%d", h, folder, rnd.IntN(12))
		a.r.turn.RLock()
		open = a.abort(open)
		a.one(rnd, &open, name, fmt.Sprintf("%s-%d-%s", name, i, strings.Repeat("x", rnd.IntN(3)*rnd.IntN(900))))
		a.r.turn.RUnlock()
		time.Sleep(time.Duration(rnd.IntN(4)) * time.Millisecond)
	}
}

// abort ends the uploads that failed, as an app does that is told so.
func (a *app) abort(open []objects.Upload) []objects.Upload {
	return slices.DeleteFunc(open, func(u objects.Upload) bool {
		err := a.r.gate.Inside().Abort(context.Background(), u)
		return err == nil || errors.Is(err, objects.ErrNotFound)
	})
}

func (a *app) one(rnd *rand.Rand, open *[]objects.Upload, name, text string) {
	ctx, in := context.Background(), a.r.gate.Inside()
	a.mu.Lock()
	was := slices.Clone(a.may[name])
	a.mu.Unlock()
	if len(was) == 0 {
		was = []string{""}
	}
	o := objects.Object{Type: "text/plain", Meta: map[string]string{"of": name}, Tags: map[string]string{"for": strconv.Itoa(len(text))}}
	var err error
	next := text
	switch what := rnd.IntN(10); {
	case what < 4:
		_, err = in.Put(ctx, files, name, strings.NewReader(text), int64(len(text)), o, objects.Condition{})
	case what < 5:
		_, err = in.Put(ctx, files, name, strings.NewReader(text), int64(len(text)), o, objects.Condition{IfNone: true})
		if err == nil && !slices.Contains(was, "") || errors.Is(err, objects.ErrCondition) && len(was) == 1 && was[0] == "" {
			a.wrong("%s: only if there is none: %v over %q", name, err, cutText(was[0]))
		}
	case what < 6:
		err = a.parts(ctx, in, open, name, text, o)
	case what < 8:
		next = ""
		var left []string
		left, err = in.Delete(ctx, files, []string{name})
		if err == nil && len(left) > 0 {
			err = objects.ErrStorage
		}
	default:
		a.look(ctx, in, name, was)
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	switch {
	case err == nil:
		a.may[name] = append(slices.Clone(a.late[name]), next)
		a.writes++
	case errors.Is(err, objects.ErrUnclear):
		a.may[name] = append(was, next)
		if a.late != nil {
			a.late[name] = append(a.late[name], next)
		}
		a.no["unclear"]++
	default:
		a.no[err.Error()]++
	}
}

func (a *app) parts(ctx context.Context, in objects.Client, open *[]objects.Upload, name, text string, o objects.Object) (err error) {
	u, err := in.Upload(ctx, files, name, o)
	if err != nil {
		return errors.New("no upload")
	}
	defer func() {
		if err != nil {
			*open = append(*open, u)
		}
	}()
	half := len(text) / 2
	pieces := []string{text[:half], text[half:]}
	if a.r.real {
		// A real storage takes no small part but the last.
		pieces = []string{text}
	}
	parts := []objects.Part{}
	for i, piece := range pieces {
		p, err := in.PutPart(ctx, u, i+1, strings.NewReader(piece), int64(len(piece)))
		if err != nil {
			return errors.New("no part")
		}
		parts = append(parts, p)
	}
	_, err = in.Complete(ctx, u, parts, objects.Condition{})
	return err
}

func (a *app) look(ctx context.Context, in objects.Client, name string, was []string) {
	body, _, err := in.Get(ctx, files, name, objects.Range{})
	got := ""
	switch {
	case err == nil:
		raw, bad := io.ReadAll(body)
		_ = body.Close()
		if bad != nil {
			return
		}
		got = string(raw)
	case !errors.Is(err, objects.ErrNotFound):
		return
	}
	if !slices.Contains(was, got) {
		a.wrong("%s was read as %q, may be %q", name, cutText(got), was)
	}
}

func (a *app) wrong(form string, args ...any) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.bad = append(a.bad, fmt.Sprintf(form, args...))
}

func (a *app) end() {
	select {
	case <-a.stop:
	default:
		close(a.stop)
	}
	a.all.Wait()
}

// check compares every file of the side the bucket is on with what the app was told.
func (a *app) check() {
	a.r.t.Helper()
	a.end()
	a.same(a.r.here())
}

func (a *app) same(got map[string]string) {
	t := a.r.t
	t.Helper()
	for name, may := range a.may {
		if !slices.Contains(may, got[name]) {
			t.Errorf("%s has %q and may have %d others, the first %q", name, cutText(got[name]), len(may), cutText(may[0]))
		}
	}
	for name := range got {
		if a.may[name] == nil {
			t.Errorf("%s came from nowhere", name)
		}
	}
	for _, b := range a.bad {
		t.Error(b)
	}
	t.Logf("%d writes, refused: %v", a.writes, a.no)
	if a.writes == 0 {
		t.Error("nothing was written")
	}
	if t.Failed() {
		t.Log(a.r.log)
	}
}

func (r *rig) noLists() {
	r.t.Helper()
	left, err := os.ReadDir(r.dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		r.t.Fatal(err)
	}
	for _, f := range left {
		r.t.Error("a list was left:", f.Name())
	}
}
