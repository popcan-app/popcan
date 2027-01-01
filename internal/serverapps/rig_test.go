package serverapps_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/appposts"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/disks/rooms"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/oidc"
	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/secrets/memory"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/carry"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/runtest"
	"github.com/popcan-app/popcan/internal/serverapps/serverappstest"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/storepics"
)

var (
	owner = serverapps.By{Key: "owner", Owner: true}
	agent = serverapps.By{Key: "token:t1", Label: "Claude"}
)

const app = "notes"

// machine is the fake with plans that do not get well and calls that fail.
type machine struct {
	*runtest.Fake
	mu    sync.Mutex
	sick  map[string]run.ServiceState
	fails map[string]error
	lines []run.Line
	calls []string
	// leaves is what a plan makes of the data when it starts.
	leaves map[string]string
	why    run.Why
	// takes is what every app here takes on the disk.
	takes run.AppState
	// says changes what the machine answers about an app.
	says func(*run.AppState)
	// during is told of a call that begins.
	during func(name string)
	// slow answers how long a download goes on: until the channel closes or the caller gives up.
	slow chan struct{}
	busy int
	most int
	// slot is what was prepared last.
	slot run.Slot
}

func (m *machine) downloads() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.busy
}

func (m *machine) called(name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls = append(m.calls, name)
	if m.during != nil {
		m.during(name)
	}
	return m.fails[name]
}

func (m *machine) fail(name string, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.fails[name] = err
}

func (m *machine) ill(hash string, s run.ServiceState) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sick[hash] = s
}

func (m *machine) well(hash string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.sick, hash)
}

func (m *machine) Pull(ctx context.Context, i []spec.Image, said func(devices.Fetched)) error {
	if err := m.called("pull"); err != nil {
		return err
	}
	if m.slow != nil {
		m.mu.Lock()
		m.busy++
		m.most = max(m.most, m.busy)
		m.mu.Unlock()
		said(devices.Fetched{Bytes: 1, Total: 2})
		select {
		case <-m.slow:
		case <-ctx.Done():
		}
		m.mu.Lock()
		m.busy--
		m.mu.Unlock()
	}
	return m.Fake.Pull(ctx, i, said)
}

func (m *machine) Prepare(ctx context.Context, s run.Slot) error {
	if err := m.called("prepare"); err != nil {
		return err
	}
	m.mu.Lock()
	m.slot = s
	m.mu.Unlock()
	return m.Fake.Prepare(ctx, s)
}

func (m *machine) Start(ctx context.Context, app string, placement int64, trial time.Duration) error {
	if err := m.called("start"); err != nil {
		return err
	}
	if err := m.Fake.Start(ctx, app, placement, trial); err != nil {
		return err
	}
	all, err := m.Fake.State(ctx)
	for _, a := range all {
		if text, ok := m.leaves[a.Plan]; ok && a.App == app {
			m.Write(app, text)
		}
	}
	return err
}

func (m *machine) Stop(ctx context.Context, app string, placement int64) error {
	if err := m.called("stop"); err != nil {
		return err
	}
	return m.Fake.Stop(ctx, app, placement)
}

func (m *machine) Dump(ctx context.Context, app string, placement int64, d spec.Database) error {
	if err := m.called("dump"); err != nil {
		return err
	}
	return m.Fake.Dump(ctx, app, placement, d)
}

func (m *machine) Swap(ctx context.Context, app string, placement int64, job string, back bool) error {
	if err := m.called("swap"); err != nil {
		return err
	}
	return m.Fake.Swap(ctx, app, placement, job, back)
}

func (m *machine) DropBeside(ctx context.Context, app string, placement int64, job string) error {
	if err := m.called("drop"); err != nil {
		return err
	}
	return m.Fake.DropBeside(ctx, app, placement, job)
}

func (m *machine) State(ctx context.Context) ([]run.AppState, error) {
	all, err := m.Fake.State(ctx)
	m.mu.Lock()
	defer m.mu.Unlock()
	if bad := m.fails["state"]; bad != nil {
		return nil, bad
	}
	for i := range all {
		all[i].Disk, all[i].Shared, all[i].Images = m.takes.Disk, m.takes.Shared, m.takes.Images
		if m.says != nil {
			m.says(&all[i])
		}
		s, bad := m.sick[all[i].Plan]
		if !bad || all[i].State != run.Healthy {
			continue
		}
		all[i].State, all[i].Why = s.State, m.why
		if m.why == run.WhyRoom {
			all[i].Memory = 0
		}
		for j := range all[i].Services {
			s.Service = all[i].Services[j].Service
			all[i].Services[j] = s
		}
	}
	return all, err
}

func (m *machine) Logs(ctx context.Context, app, service string, since time.Time, most int) ([]run.Line, error) {
	if m.lines != nil {
		return slices.DeleteFunc(slices.Clone(m.lines), func(l run.Line) bool { return service != "" && l.Service != service }), nil
	}
	return m.Fake.Logs(ctx, app, service, since, most)
}

type rig struct {
	kept    keptFiles
	notice  *bool
	fetched []string
	chats   serverapps.SetupChats
	log     io.Writer
	returns func(ctx context.Context, app string) error
	t       *testing.T
	st      *store.Store
	box     *machine
	digests *serverappstest.Digests
	files   *serverappstest.Files
	copier  *serverappstest.Copier
	saver   serverapps.Copier
	// storage gives buckets, offers and buckets say where they are.
	storage objects.ForApps
	offers  func(context.Context, string, spec.Copies, int) ([]objects.StorageOffer, error)
	buckets objects.BucketService
	stored  serverapps.BucketKeeper
	// posting is nil where no app writes to Popcan.
	posting appposts.Ways
	stash   *memory.Store
	room    serverapps.ServerAppRoom
	// copier and tags are nil until a test needs them, server gives them to the manager.
	tags serverapps.Tags
	// far are other machines by their id, with an engine each.
	far  serverappstest.Runtimes
	list []machines.AppMachine
	// seats are the disks of all machines, nil while there is only the main one.
	seats []rooms.DiskRoom
	// readies is called before an order for a machine that still gets ready.
	readies func(ctx context.Context, machine string) error
	// line copies between them.
	line carry.Opener
	// address is where every app opens, nothing while it is empty.
	address string
	// pageAddress are those of further pages, by their keys.
	pageAddress map[string]string
	shelf       *shelf.Shelf
	// packs are those of the binary, source stands in for them.
	packs  []shelf.Packed
	source serverapps.Packs
	secure bool
	// memory is all of this machine, dial leads to its apps.
	memory int64
	dial   func(ctx context.Context, app, service string, port int) (net.Conn, error)
	// refused are the apps that were ready and did not take their sign-in.
	refused []string
	// rooming is called when somebody asks for the room.
	rooming func()

	mu   sync.Mutex
	now  time.Time
	off  bool
	told []serverapps.Notice
	// ready are the apps the owner was told to open.
	ready []string
	// decided are the apps the owner chose something for.
	decided []string
	// restarts are the machines whose engine was restarted.
	restarts []string
	// held is an app nobody decided about after a restore.
	held bool
	// waits is an app whose copy is still to come, emptied those the owner started without.
	waits   bool
	emptied []string

	// arranger is that of every manager, nil for the one it comes with. asked is what it gives apps for the sign-in.
	arranger *serverapps.FakeArranger
	asked    oidc.Service
	// unfollowed is a server that arranges nothing by itself.
	unfollowed bool

	m    *serverapps.Manager
	stop func()
}

func (r *rig) clock() time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.now
}

func (r *rig) advance(d time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.now = r.now.Add(d)
}

func (r *rig) turn(on bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.off = !on
}

func (r *rig) notices() []serverapps.Notice {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.told)
}

func (r *rig) readied() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.ready)
}

func newRig(t *testing.T) *rig {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	r := &rig{
		t: t, st: st, now: time.Unix(1_800_000_000, 0), digests: &serverappstest.Digests{}, files: &serverappstest.Files{}, copier: &serverappstest.Copier{}, stash: memory.New(),
	}
	r.box = &machine{Fake: runtest.NewFake(r.clock), sick: map[string]run.ServiceState{}, fails: map[string]error{}}
	r.stop = func() {}
	t.Cleanup(func() {
		r.stop()
		_ = st.Close()
	})
	return r
}

func (r *rig) agreed(context.Context) bool { return r.notice == nil || *r.notice }

func (r *rig) picture(_ context.Context, address, sum string) ([]byte, string, error) {
	r.fetched = append(r.fetched, address)
	if strings.HasPrefix(sum, "4") {
		return nil, "", storepics.ErrRefused
	}
	return []byte("a-picture"), "image/jpeg", nil
}

// server is a new server on the same database and machine, which does nothing before serve.
func (r *rig) server() {
	r.stop()
	if r.source == nil || r.packs != nil {
		r.source = newFirstPacks(r, r.packs)
	}
	boxes := serverappstest.Runtimes{"": r.box}
	maps.Copy(boxes, r.far)
	r.m = serverapps.New(serverapps.Options{
		Machines: func(context.Context) ([]machines.AppMachine, error) { return r.list, nil }, Ready: r.readies,
		Seats: func(context.Context) ([]rooms.DiskRoom, error) { return r.seats, nil },
		Store: r.st, Runtimes: boxes, Secrets: r.stash, Digests: r.digests, Files: r.files, Copier: r.keeper(), Carry: r.line, Chats: r.chats,
		OneSignIn: r.asked, Ways: r.posting, Storage: r.storage, Offers: r.offers, Buckets: r.buckets, Keeper: r.stored,
		On: func(context.Context) bool {
			r.mu.Lock()
			defer r.mu.Unlock()
			return !r.off
		},
		Room: func(context.Context, string) serverapps.ServerAppRoom {
			if r.rooming != nil {
				r.rooming()
			}
			return r.room
		},
		Tell: func(_ context.Context, n serverapps.Notice) {
			r.mu.Lock()
			defer r.mu.Unlock()
			if n.Kind == serverapps.NoticeReady {
				r.ready = append(r.ready, n.App)
				if n.Refused {
					r.refused = append(r.refused, n.App)
				}
				return
			}
			r.told = append(r.told, n)
		},
		Decided: func(_ context.Context, app string) {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.decided = append(r.decided, app)
		},
		Held:  func(context.Context, string) bool { return r.held },
		Waits: func(context.Context, string) bool { return r.waits },
		Returns: func(ctx context.Context, app string) error {
			if r.returns != nil {
				return r.returns(ctx, app)
			}
			return nil
		},
		Empty: func(_ context.Context, app string) { r.emptied = append(r.emptied, app) },
		Now:   r.clock, Log: r.logger(), Tags: r.tags, Shelf: r.shelf, Packs: r.source,
		Agreed: r.agreed, Picture: r.picture,
		Address: func(_ context.Context, key string) string {
			r.mu.Lock()
			defer r.mu.Unlock()
			if at, ok := r.pageAddress[key]; ok {
				return at
			}
			return r.address
		},
		Secure: func(context.Context) bool { return r.secure },
		Memory: func(context.Context) int64 { return r.memory },
		Dial:   r.dial,
		EngineAgain: func(_ context.Context, machine string) error {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.restarts = append(r.restarts, machine)
			return nil
		},
	})
	if r.unfollowed {
		r.m.Unfollowed()
	}
	if r.arranger != nil {
		r.m.ArrangedBy(r.arranger)
	}
	r.m.Wait(func(ctx context.Context, d time.Duration) error {
		r.advance(d)
		return ctx.Err()
	})
}

func (r *rig) serve() {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func(m *serverapps.Manager) {
		defer close(done)
		m.Run(ctx)
	}(r.m)
	r.stop = func() {
		cancel()
		<-done
	}
}

func started(t *testing.T) *rig {
	t.Helper()
	r := newRig(t)
	r.server()
	r.serve()
	return r
}

func (r *rig) until(what string, ok func() bool) {
	r.t.Helper()
	for end := time.Now().Add(20 * time.Second); !ok(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			r.t.Fatalf("no end of waiting for %s", what)
		}
	}
}

func (r *rig) ended(id string) serverapps.ServerJob {
	r.t.Helper()
	var j serverapps.ServerJob
	r.until("a job", func() bool {
		j = did[serverapps.ServerJob](r.t)(r.m.Job(r.t.Context(), id))
		return j.Status != serverapps.JobRunning
	})
	return j
}

func (r *rig) job() serverapps.ServerJob {
	r.t.Helper()
	row := did[db.ServerJob](r.t)(r.st.Q.ServerJobLast(r.t.Context(), "app:"+app))
	return did[serverapps.ServerJob](r.t)(r.m.Job(r.t.Context(), row.ID))
}

func did[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

const file = `name: notes
services:
  web:
    image: example.org/notes:%s
    environment:
      KEY: $KEY
    deploy: {resources: {limits: {memory: 256M}}}
x-popcan:
  version: 1
  web: {service: web, port: 80%s}
  secrets:
    KEY: {make: password}
%s`

func version(v string) string { return fmt.Sprintf(file, v, "", "") }

func (r *rig) draft(compose string) serverapps.ServerAppCheck {
	r.t.Helper()
	c := did[serverapps.ServerAppCheck](r.t)(r.m.PutDraft(r.t.Context(), app, serverapps.ServerAppFiles{Compose: compose}, owner))
	if c.Plan == nil {
		r.t.Fatalf("no plan: %+v", c)
	}
	return c
}

func (r *rig) apply(compose string) serverapps.ServerJob {
	r.t.Helper()
	c := r.draft(compose)
	a := did[serverapps.ServerAppApplied](r.t)(r.m.Apply(r.t.Context(), app, serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true}, owner))
	return *a.Job
}

func (r *rig) installed(compose string) {
	r.t.Helper()
	if j := r.ended(r.apply(compose).ID); j.Status != serverapps.JobDone {
		r.t.Fatalf("%+v", j)
	}
}

func (r *rig) row() db.ServerApp {
	r.t.Helper()
	return did[db.ServerApp](r.t)(r.st.Q.ServerAppGet(r.t.Context(), app))
}

func (r *rig) onMachine() *run.AppState {
	r.t.Helper()
	var box run.Runtime = r.box
	if row, err := r.st.Q.ServerAppGet(r.t.Context(), app); err == nil && row.Machine != "" && r.far[row.Machine] != nil {
		box = r.far[row.Machine]
	}
	all := did[[]run.AppState](r.t)(box.State(r.t.Context()))
	if len(all) > 1 {
		r.t.Fatalf("more than one app: %+v", all)
	}
	if len(all) == 0 {
		return nil
	}
	return &all[0]
}

// sound is what holds after every job: the machine does what the rows say, and nothing is half done.
func (r *rig) sound() {
	r.t.Helper()
	if left := did[[]db.ServerJob](r.t)(r.st.Q.ServerJobsRunning(r.t.Context())); len(left) > 0 {
		r.t.Fatalf("a job is left: %+v", left)
	}
	st := r.onMachine()
	row, err := r.st.Q.ServerAppGet(r.t.Context(), app)
	if err != nil {
		if st != nil || r.box.HasData(app) || r.stash.Len() != r.awaySecrets() || len(r.files.Apps()) > 0 {
			r.t.Fatalf("something is left of an app that is gone: %+v", st)
		}
		return
	}
	switch serverapps.State(row.State) {
	case serverapps.Running:
		if st == nil || st.State != run.Healthy || st.Plan != row.Plan || st.Next != "" || st.Trial || st.Placement != row.Placement || row.Wanted != 1 || row.Code != "" {
			r.t.Fatalf("%+v does not run as it should: %+v", row, st)
		}
	case serverapps.Stopped:
		if st == nil || st.State == run.Healthy || st.Next != "" && st.Next != row.Plan || row.Wanted != 0 {
			r.t.Fatalf("%+v is not stopped: %+v", row, st)
		}
	case serverapps.Draft, serverapps.Removed:
		if st != nil || row.Wanted != 0 {
			r.t.Fatalf("%+v is still there: %+v", row, st)
		}
		if serverapps.State(row.State) == serverapps.Draft && r.box.HasData(app) {
			r.t.Fatalf("an app that never ran left data: %+v", row)
		}
	default:
		r.t.Fatalf("%+v", row)
	}
}

func (r *rig) secret(name string) string {
	r.t.Helper()
	return did[string](r.t)(r.m.ShowSecret(r.t.Context(), app, name))
}

var _ secrets.Store = (*memory.Store)(nil)

func (r *rig) keeper() serverapps.Copier {
	switch {
	case r.saver != nil:
		return r.saver
	case r.copier == nil:
		return nil
	}
	return r.copier
}

// uncopied is a server whose apps have no copies, so that another image is a plain change.
func uncopied(t *testing.T) *rig {
	t.Helper()
	r := newRig(t)
	r.copier = nil
	r.server()
	r.serve()
	return r
}

func (r *rig) logger() *slog.Logger {
	if r.log == nil {
		return store.NopLogger()
	}
	return slog.New(slog.NewTextHandler(r.log, nil))
}
