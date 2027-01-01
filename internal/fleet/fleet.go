package fleet

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/sidecar"
	"github.com/popcan-app/popcan/internal/store/db"
)

var (
	ErrNotRunning = errors.New("fleet: device is not running")
	ErrBusy       = errors.New("fleet: too many connections")
)

const (
	PhoneID        = "phone"
	desiredRunning = "running"
	desiredStopped = "stopped"
)

type Device struct {
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	Kind      devices.Kind      `json:"kind" enum:"phone,tablet"`
	State     devices.State     `json:"state" enum:"stopped,starting,running,failed,missing"`
	Desired   string            `json:"desired" enum:"running,stopped"`
	Resources devices.Resources `json:"resources"`
	Identity  map[string]string `json:"identity"`
	Image     string            `json:"image,omitempty"`
	ImageID   string            `json:"imageId,omitempty" doc:"Content digest of the image the device runs"`
	Created   time.Time         `json:"created"`
	Connected bool              `json:"connected"`
	Ready     bool              `json:"ready"`
	Booting   bool              `json:"booting,omitempty" doc:"The phone runs since a moment ago and has not answered yet, as in every start"`
	Features  []string          `json:"features"`
	OffSince  int64             `json:"offSince,omitempty" doc:"Unix time the owner turned the phone off; absent while it is wanted on"`
	GaveUp    bool              `json:"gaveUp,omitempty" doc:"The phone kept stopping by itself, and Popcan no longer starts it"`
	Work      *PhoneWork        `json:"work,omitempty" doc:"What Popcan does with the phone now; it goes on without the page"`
	Away      *PhoneAway        `json:"away,omitempty" doc:"Only while the machine the phone is on cannot be asked or takes no orders. The phone itself goes on, and state is what was last known of it"`
	Download  *PhoneDownload    `json:"download,omitempty" doc:"Only while the phone's Android is not here yet, or while a newer one is downloaded for an update"`
	// Replacing is while the phone's sidecar makes room for a newer one: it takes no new connection, though the open one still lives.
	Replacing bool `json:"-"`
}

type Options struct {
	Provider devices.Provider
	Queries  *db.Queries
	Now      func() time.Time
	Rand     io.Reader
	Log      *slog.Logger
	Dial     func(endpoint, token string) (*sidecar.Client, error)
	Pool     PoolLimits
	// Free answers the free bytes of the disk the phone is on; nil skips the check before a copy.
	Free func() (int64, error)
	// Line answers whether the tunnel to the phone's machine is silent and when it was heard last. Its word counts at once, so
	// that phone and machine are away at the same time.
	Line func() (time.Time, bool)
	// GaveUp is told once when the phone stopped by itself too often to be started again.
	GaveUp func()
	// Keeps says that the owner keeps a copy, so an update of the image leaves it.
	Keeps func(ctx context.Context, snap string) bool
	// Updated is told after an update of the image ended and its copy may be listed.
	Updated func(ctx context.Context)
	// Copied is told of the copy an update made, with its size, before the end of the update is stored. It may be told twice.
	Copied func(ctx context.Context, snap devices.Snapshot)
	// Restored is told how a restore ended before that end is stored, so it may be told twice, but never not at all.
	Restored func(ctx context.Context, snap string, err error)
	// Coming says that the phone of another server is still to be put in the place of this one, which does not start until then.
	Coming func() bool
	// Flush brings what was stored to the disk, for work that a power cut must not make forgotten.
	Flush func(ctx context.Context) error
	// Orders is the file that holds an update the owner asked for until it ended; empty keeps none.
	Orders string
	// Swapped is told when a new image of the phone works, and with false when the one before it came back.
	Swapped func(ok bool)
}

type PoolLimits struct {
	Open      int
	Idle      int
	EventsBuf int
}

type Manager struct {
	p    devices.Provider
	q    *db.Queries
	now  func() time.Time
	rnd  io.Reader
	log  *slog.Logger
	dial func(endpoint, token string) (*sidecar.Client, error)
	lim  PoolLimits
	tick time.Duration
	// glance is glanceWait but in tests.
	glance time.Duration

	mu    sync.Mutex
	conns map[string]*conn
	cache map[string]devices.Device
	// read is when cache was last filled from the provider.
	read time.Time

	uploads atomic.Int32

	act      sync.Mutex
	activity map[string]activity
	watched  map[int]int
	updating sync.Map
	job      sync.Mutex
	sidecars sync.Map
	ops      sync.Map
	revived  map[string]revival
	swapping bool
	checked  map[string]revival
	finished revival
	downs    []time.Time
	gaveUp   bool
	up       time.Time
	onGaveUp func()
	keeps    func(ctx context.Context, snap string) bool
	updated  func(ctx context.Context)
	copied   func(ctx context.Context, snap devices.Snapshot)
	restored func(ctx context.Context, snap string, err error)
	coming   func() bool
	onSwap   func(ok bool)
	flush    func(ctx context.Context) error
	orders   string
	startErr error
	// leaving is since when a start is refused because the phone still goes down.
	leaving time.Time
	// stops counts the stops that ended, so that a look from before one is not believed.
	stops int
	// halts counts the stops that go on. Parts of the phone run until they end, which looks like a start.
	halts int
	// ending is true once the server ends; what fails then is not the end of an order.
	ending atomic.Bool
	// silent is since when the machine of the phone does not answer, silences how often one of its answers did not come.
	silent   time.Time
	silences int
	// line is Options.Line, gone what the last look found.
	line func() (time.Time, bool)
	gone bool
	// outdated is true when it answers and speaks another version.
	outdated bool
	// refusal is why it takes no orders, since when, and when one was given last.
	refusal           error
	refused, lastTold time.Time
	// owesStop is true after a stop the machine of the phone could not be told.
	owesStop atomic.Bool
	// goingOn is true while the update runs that another server or a machine that was away left.
	goingOn atomic.Bool
	// owed is the update of the owner the last server did not end, and ordering is true while one runs.
	owed      atomic.Int32
	ordering  atomic.Bool
	faultWait time.Duration
	reviving  sync.WaitGroup
	free      func() (int64, error)
	work      *PhoneWork
	download  *PhoneDownload
	// stopping counts the calls of Stop that wait for the phone's lock; no download starts meanwhile.
	stopping  int
	stopFetch context.CancelFunc
	// renewal is the download of an update, which the phone does not wait for.
	renewal    *PhoneDownload
	renewing   bool
	renewWait  time.Duration
	fetchTries int
	// fetchedAhead is true once there is nothing to download before the owner asks for the phone.
	fetchedAhead atomic.Bool
	wake         chan struct{}
	ensureMu     sync.Mutex
	resumed      atomic.Bool
	// unchecked is true after a failed check of the boot, which resume reads and writes under the phone's lock.
	unchecked bool
	// unmade is the same for a phone that could not be made.
	unmade bool
}

func New(o Options) *Manager {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Rand == nil {
		o.Rand = rand.Reader
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.Dial == nil {
		o.Dial = func(e, t string) (*sidecar.Client, error) {
			return sidecar.NewClient(e, t, dialer(o.Provider))
		}
	}
	if o.Pool.Open <= 0 {
		o.Pool.Open = 8
	}
	if o.Pool.Idle <= 0 {
		o.Pool.Idle = 4
	}
	if o.Pool.EventsBuf <= 0 {
		o.Pool.EventsBuf = 64
	}
	if o.Keeps == nil {
		o.Keeps = func(context.Context, string) bool { return false }
	}
	if o.Updated == nil {
		o.Updated = func(context.Context) {}
	}
	if o.Copied == nil {
		o.Copied = func(context.Context, devices.Snapshot) {}
	}
	if o.Restored == nil {
		o.Restored = func(context.Context, string, error) {}
	}
	if o.Line == nil {
		o.Line = func() (time.Time, bool) { return time.Time{}, false }
	}
	if o.Coming == nil {
		o.Coming = func() bool { return false }
	}
	if o.Flush == nil {
		o.Flush = func(context.Context) error { return nil }
	}
	return &Manager{wake: make(chan struct{}, 1), free: o.Free, line: o.Line, onGaveUp: o.GaveUp, keeps: o.Keeps, updated: o.Updated, copied: o.Copied, restored: o.Restored, coming: o.Coming, onSwap: o.Swapped, flush: o.Flush, orders: o.Orders, p: o.Provider, q: o.Queries, now: o.Now, rnd: o.Rand, log: o.Log, dial: o.Dial, lim: o.Pool, tick: 10 * time.Second, glance: glanceWait, faultWait: faultWait, renewWait: fetchAgain, conns: map[string]*conn{}, cache: map[string]devices.Device{}, activity: map[string]activity{}, watched: map[int]int{}, revived: map[string]revival{}, checked: map[string]revival{}}
}

func (m *Manager) newToken() (string, error) {
	b := make([]byte, 32)
	if _, err := io.ReadFull(m.rnd, b); err != nil {
		return "", err
	}
	return "pcs_" + hex.EncodeToString(b), nil
}

func (m *Manager) EnsurePhone(ctx context.Context) (db.Device, error) {
	r, err := m.q.GetDevice(ctx, PhoneID)
	if err == nil {
		return r, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return db.Device{}, err
	}
	m.ensureMu.Lock()
	defer m.ensureMu.Unlock()
	r, err = m.q.GetDevice(ctx, PhoneID)
	if err == nil {
		return r, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return db.Device{}, err
	}
	tok, err := m.newToken()
	if err != nil {
		return db.Device{}, err
	}
	now := m.now().Unix()
	if err := m.q.CreateDevice(ctx, db.CreateDeviceParams{
		ID: PhoneID, Name: "Phone", Kind: string(devices.Phone), State: desiredStopped,
		Identity: "{}", SidecarToken: tok, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		if r2, err2 := m.q.GetDevice(ctx, PhoneID); err2 == nil {
			return r2, nil
		}
		return db.Device{}, err
	}
	return m.q.GetDevice(ctx, PhoneID)
}

func (m *Manager) row(ctx context.Context) (db.Device, error) {
	return m.EnsurePhone(ctx)
}

func (m *Manager) ensureContainer(ctx context.Context) error {
	if r, err := m.row(ctx); err != nil {
		return err
	} else if err := m.kept(ctx, r); err != nil {
		return err
	}
	if _, err := m.p.Get(ctx, PhoneID); err == nil {
		return nil
	} else if !errors.Is(err, devices.ErrNotFound) {
		return err
	}
	m.drop(PhoneID)
	if err := m.fetch(ctx); err != nil {
		return m.started(err)
	}
	m.arrived()
	// What the owner changed while the image came counts.
	r, err := m.row(ctx)
	if err != nil {
		return err
	}
	ident := map[string]string{}
	_ = json.Unmarshal([]byte(r.Identity), &ident)
	spec := devices.Spec{
		ID:           PhoneID,
		Name:         r.Name,
		Kind:         devices.Phone,
		Resources:    devices.Resources{CPUMillis: int(r.CpuMillis), MemoryMiB: int(r.MemoryMib)},
		Identity:     ident,
		SidecarToken: r.SidecarToken,
	}
	_, err = m.p.Create(ctx, spec)
	return m.started(err)
}

// view joins the row with what was read of the phone after stops stops.
func (m *Manager) view(r db.Device, d *devices.Device, stops int) Device {
	away := m.away()
	state := devices.Stopped
	if r.State == desiredRunning && m.idle(r) && away == nil {
		state = devices.Missing
	}
	out := Device{
		ID: r.ID, Name: r.Name, Kind: devices.Phone, State: state, Desired: r.State,
		Resources: devices.Resources{CPUMillis: int(r.CpuMillis), MemoryMiB: int(r.MemoryMib)},
		Identity:  map[string]string{}, Created: time.Unix(r.CreatedAt, 0).UTC(), Features: []string{}, OffSince: r.OffAt,
	}
	_ = json.Unmarshal([]byte(r.Identity), &out.Identity)
	if d != nil {
		out.State, out.Image, out.ImageID = d.State, d.Image, d.ImageID
		if d.State == devices.Stopped && r.State == desiredRunning && m.resumed.Load() && m.idle(r) && away == nil {
			out.State = devices.Failed
		}
		if d.Resources != (devices.Resources{}) || out.Resources == (devices.Resources{}) {
			out.Resources = d.Resources
		}
	}
	m.mu.Lock()
	// The work that stopped it may be over since, and then nothing else here says that it is off.
	if m.stops != stops && d != nil && d.State != devices.Failed {
		out.State = devices.Stopped
	}
	if c, ok := m.conns[r.ID]; ok {
		out.Connected, out.Features = c.status()
		out.Ready = c.isReady()
	}
	if out.Away = away; away != nil {
		away.Machine = r.Machine
		out.Connected, out.Ready = false, false
	}
	out.Booting = out.State == devices.Running && !out.Connected && !m.gaveUp && m.justUp() && away == nil
	if m.isLeaving() && out.State == devices.Stopped && out.Desired == desiredRunning {
		out.State = devices.Starting
	}
	if m.halts > 0 && away == nil && (out.State == devices.Running || out.State == devices.Starting) {
		out.State, out.Booting = devices.Stopped, false
	}
	out.GaveUp, out.Work, out.Download, out.Replacing = m.gaveUp, m.work, m.download, m.swapping
	if out.Download == nil {
		out.Download = m.renewal
	}
	m.mu.Unlock()
	return out
}

func (m *Manager) Get(ctx context.Context) (Device, error) {
	r, err := m.row(ctx)
	if err != nil {
		return Device{}, err
	}
	stops := m.stopsSoFar()
	d, err := m.look(ctx)
	switch {
	case err == nil:
		return m.view(r, &d, stops), nil
	case errors.Is(err, devices.ErrNotFound):
		return m.view(r, nil, stops), nil
	case !later(err):
		return Device{}, err
	}
	return m.last(ctx)
}

// glanceWait is how long the panel waits for a machine that says nothing before it is told what was known last.
const glanceWait = 2 * time.Second

// Elsewhere says that the phone is on another machine.
func (m *Manager) Elsewhere(ctx context.Context) bool {
	v, err := m.volumes(ctx)
	return err == nil && v.DataVolume(PhoneID) == ""
}

// Glance is Get for the panel, which gets an answer also while the phone's machine is about to be called away.
func (m *Manager) Glance(ctx context.Context) (Device, error) {
	if !m.Elsewhere(ctx) {
		return m.Get(ctx)
	}
	short, stop := context.WithTimeout(ctx, m.glance)
	defer stop()
	d, err := m.Get(short)
	if err == nil || short.Err() == nil || ctx.Err() != nil {
		return d, err
	}
	return m.last(ctx)
}

// Seen is Get for whoever looks at the phone again and again: it takes what Run or the last start or stop read from
// the provider, and asks the provider only when that is older than two passes of Run.
func (m *Manager) Seen(ctx context.Context) (Device, error) {
	m.mu.Lock()
	age := m.now().Sub(m.read)
	// Run asks a machine that is silent on every tick, so nobody else waits for it.
	known := !m.read.IsZero() && age >= 0 && (age < 2*m.tick || !m.silent.IsZero())
	m.mu.Unlock()
	if !known {
		return m.Get(ctx)
	}
	return m.last(ctx)
}

// last is the phone as it was read last.
func (m *Manager) last(ctx context.Context) (Device, error) {
	r, err := m.row(ctx)
	if err != nil {
		return Device{}, err
	}
	m.mu.Lock()
	d, ok := m.cache[PhoneID]
	stops := m.stops
	m.mu.Unlock()
	if !ok {
		return m.view(r, nil, stops), nil
	}
	return m.view(r, &d, stops), nil
}

// Watched is the manager with Seen as its Get.
type Watched struct{ *Manager }

func (w Watched) Get(ctx context.Context) (Device, error) { return w.Seen(ctx) }

// MemoryMiB is the phone's memory limit as stored, 0 when it has none; it never asks the container engine.
func (m *Manager) MemoryMiB(ctx context.Context) int {
	r, err := m.q.GetDevice(ctx, PhoneID)
	if err != nil {
		return 0
	}
	return int(r.MemoryMib)
}

// Running is no for a phone whose machine is away, so that what needs the phone waits.
func (m *Manager) Running() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.cache[PhoneID]
	return ok && d.State == devices.Running && m.awayLocked() == nil
}

type UpdateInput struct {
	Name      *string
	Resources *devices.Resources
}

func (m *Manager) Update(ctx context.Context, in UpdateInput) (Device, error) {
	if _, err := m.row(ctx); err != nil {
		return Device{}, err
	}
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if !devices.ValidName(name) {
			return Device{}, devices.ErrInvalid
		}
		if err := m.q.RenameDevice(ctx, db.RenameDeviceParams{Name: name, UpdatedAt: m.now().Unix(), ID: PhoneID}); err != nil {
			return Device{}, err
		}
	}
	if in.Resources != nil {
		if !in.Resources.Valid() {
			return Device{}, devices.ErrInvalid
		}
		if err := m.p.Update(ctx, PhoneID, *in.Resources); err != nil && !errors.Is(err, devices.ErrNotFound) {
			return Device{}, err
		}
		if err := m.q.SetDeviceResources(ctx, db.SetDeviceResourcesParams{CpuMillis: int64(in.Resources.CPUMillis), MemoryMib: int64(in.Resources.MemoryMiB), UpdatedAt: m.now().Unix(), ID: PhoneID}); err != nil {
			return Device{}, err
		}
	}
	return m.Get(ctx)
}

func (m *Manager) setDesired(ctx context.Context, state string) error {
	return m.q.SetDeviceState(ctx, db.SetDeviceStateParams{State: state, UpdatedAt: m.now().Unix(), ID: PhoneID})
}

func (m *Manager) op(id string) *sync.Mutex {
	mu, _ := m.ops.LoadOrStore(id, &sync.Mutex{})
	return mu.(*sync.Mutex)
}

func (m *Manager) lock(id string) func() {
	mu := m.op(id)
	mu.Lock()
	return mu.Unlock
}

// Start answers at once when Android has to be downloaded first, and Run goes on with it.
func (m *Manager) Start(ctx context.Context) error {
	if m.coming() {
		return ErrComing
	}
	if m.downloading() {
		if err := m.setDesired(ctx, desiredRunning); err != nil {
			return err
		}
		m.resumed.Store(false)
		if m.downloading() {
			return nil
		}
	}
	if err := m.start(ctx); err != nil {
		return err
	}
	if !m.resumed.Load() {
		m.wakeUp()
	}
	return nil
}

func (m *Manager) start(ctx context.Context) error {
	defer m.lock(PhoneID)()
	r, err := m.row(ctx)
	if err != nil {
		return err
	}
	if c, _ := leftover(r); c.Held {
		return errors.Join(devices.ErrState, ErrHalf)
	}
	if err := m.kept(ctx, r); err != nil {
		return err
	}
	if !m.idle(r) {
		return m.setDesired(ctx, desiredRunning)
	}
	if m.needsFetch(ctx) {
		return m.later(ctx)
	}
	if err := m.ensureContainer(ctx); err != nil {
		if errors.Is(err, devices.ErrHost) {
			return errors.Join(err, m.later(ctx))
		}
		if later(err) {
			return m.later(ctx)
		}
		return err
	}
	m.fresh()
	if err := m.turnOn(ctx, r); err != nil {
		if m.goingDown() || later(err) {
			return m.later(ctx)
		}
		return err
	}
	if err := m.setDesired(ctx, desiredRunning); err != nil {
		return err
	}
	m.refresh(ctx, PhoneID)
	return nil
}

func (m *Manager) Stop(ctx context.Context) error {
	m.fetchedAhead.Store(true)
	defer m.endFetch()()
	if _, err := m.row(ctx); err != nil {
		return err
	}
	defer m.lock(PhoneID)()
	r, err := m.row(ctx)
	if err != nil {
		return err
	}
	if err := m.setDesired(ctx, desiredStopped); err != nil {
		return err
	}
	m.forgetDownload()
	m.fresh()
	if c, ok := leftover(r); ok && (c.Kind == choreUpdate || c.Kind == choreRollback) {
		return nil
	}
	m.drop(PhoneID)
	if err := m.told(m.stop(ctx)); err != nil && !errors.Is(err, devices.ErrNotFound) {
		if later(err) {
			m.owesStop.Store(true)
			m.resumed.Store(false)
			return nil
		}
		if rerr := m.setDesired(context.WithoutCancel(ctx), r.State); rerr != nil {
			m.log.Warn("device state not stored", "device", PhoneID)
		}
		return err
	}
	m.refresh(ctx, PhoneID)
	return nil
}

func (m *Manager) stop(ctx context.Context) error {
	count := func(n int) {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.halts += n
	}
	count(1)
	defer count(-1)
	err := m.p.Stop(ctx, PhoneID)
	if err == nil {
		// Until it is looked at again, what was read while its parts ended one after the other would look like a start.
		m.mu.Lock()
		m.stops++
		if d, ok := m.cache[PhoneID]; ok {
			d.State, d.Endpoint = devices.Stopped, ""
			m.cache[PhoneID] = d
		}
		m.mu.Unlock()
	}
	return err
}

func (m *Manager) stopsSoFar() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.stops
}

func (m *Manager) Restart(ctx context.Context) error {
	if m.Off(ctx) {
		return ErrOff
	}
	if m.coming() {
		return ErrComing
	}
	if m.downloading() {
		return devices.ErrState
	}
	release, err := m.claim(WorkRestart)
	if err != nil {
		return err
	}
	defer release()
	r, err := m.row(ctx)
	if err != nil {
		return err
	}
	if r.State != desiredRunning {
		return ErrOff
	}
	if err := m.halt(ctx); err != nil {
		return err
	}
	return m.powerWanted(context.WithoutCancel(ctx))
}

// Snapshots leaves out a copy that is not whole: one being made, or one a server that ended left behind.
func (m *Manager) Snapshots(ctx context.Context) ([]devices.Snapshot, error) {
	r, err := m.row(ctx)
	if err != nil {
		return nil, err
	}
	list, err := m.p.ListSnapshots(ctx, PhoneID)
	if errors.Is(err, devices.ErrNotFound) {
		return []devices.Snapshot{}, nil
	}
	if c, ok := leftover(r); ok && c.Kind == choreCopy {
		list = slices.DeleteFunc(list, func(s devices.Snapshot) bool { return !slices.Contains(c.Known, s.ID) })
	}
	if c, ok := leftover(r); ok {
		for i := range list {
			if list[i].ID == c.Snapshot && list[i].Size == 0 {
				list[i].Size = c.Size
			}
		}
	}
	return list, err
}

func (m *Manager) CreateSnapshot(ctx context.Context, name string) (devices.Snapshot, error) {
	name = strings.TrimSpace(name)
	if name == updateSnapshotName {
		return devices.Snapshot{}, devices.ErrInvalid
	}
	if _, err := m.row(ctx); err != nil {
		return devices.Snapshot{}, err
	}
	if err := m.ensureContainer(ctx); err != nil {
		return devices.Snapshot{}, err
	}
	return m.copyData(ctx, name, "")
}

// RestoreSnapshot puts a copy back, with the phone off for it. The order is stored before the phone stops, so a server
// that ends at any point after that leaves it to the next one, and so does ctx when it ends before the data is touched.
func (m *Manager) RestoreSnapshot(ctx context.Context, snap string) error {
	return m.Replace(ctx, snap, nil)
}

// Replace is RestoreSnapshot for a phone on this machine that hands the data to first before it goes. The phone stops once
// for both. An error of first leaves the phone as it was. Data that is not whole is no volume.
func (m *Manager) Replace(ctx context.Context, snap string, first func(PhoneData) error) error {
	if _, err := m.row(ctx); err != nil {
		return err
	}
	release, err := m.claim(WorkRestore)
	if err != nil {
		return err
	}
	defer release()
	bg := context.WithoutCancel(ctx)
	if first != nil {
		if err := m.hand(ctx, first); err != nil {
			return errors.Join(err, m.powerWanted(bg))
		}
	}
	m.job.Lock()
	defer m.job.Unlock()
	r, err := m.row(ctx)
	if err != nil {
		return err
	}
	last, _ := leftover(r)
	c := chore{Kind: choreRestore, Snapshot: snap, Half: last.Half}
	if err := m.note(ctx, c); err != nil {
		if first != nil {
			err = errors.Join(err, m.powerWanted(bg))
		}
		return err
	}
	if err = m.halt(ctx); err == nil {
		err = m.restoreData(bg, snap)
	}
	if uncertain(err) && ctx.Err() == nil {
		return err
	}
	if errors.Is(err, ErrHalf) {
		c.Half, c.Tries = true, 1
		m.resumed.Store(false)
		return errors.Join(err, m.write(bg, c))
	}
	if err != nil && ctx.Err() != nil {
		return errors.Join(ctx.Err(), err)
	}
	if err != nil && c.Half {
		return errors.Join(err, m.hold(bg, c, err))
	}
	m.conclude(bg, c, err)
	return errors.Join(err, m.powerWanted(bg))
}

// PhoneData is where the data of the phone lies while the phone is off, and what a copy of it has to remember.
type PhoneData struct {
	Volume string
	Peer   *uint32
	Image  string
	// Arch is the processor of the phone's machine in the words of Go, empty while it is not known.
	Arch string
}

// volumes are those of the phone on this machine; whoever reads or fills them does it here.
func (m *Manager) volumes(ctx context.Context) (devices.VolumeKeeper, error) {
	v, ok := m.p.(devices.VolumeKeeper)
	if at, placed := m.p.(interface {
		Volumes(ctx context.Context) (devices.VolumeKeeper, error)
	}); placed {
		var err error
		if v, err = at.Volumes(ctx); err != nil {
			return nil, err
		}
		ok = v != nil
	}
	if !ok {
		return nil, ErrUnsupported
	}
	return v, nil
}

// ReadData runs f with the phone off. On another machine it is off only for a copy there, which f reads and which goes after.
func (m *Manager) ReadData(ctx context.Context, f func(PhoneData) error) error {
	v, err := m.volumes(ctx)
	if err != nil {
		return err
	}
	d, err := m.p.Get(ctx, PhoneID)
	if err != nil {
		return err
	}
	if v.DataVolume(PhoneID) == "" {
		return m.readCopy(ctx, v, d.ImageID, f)
	}
	return m.Paused(ctx, WorkCopy, func() error { return m.give(ctx, v, d.ImageID, f) })
}

// give runs f on the data of a phone on this machine that is off.
func (m *Manager) give(ctx context.Context, v devices.VolumeKeeper, image string, f func(PhoneData) error) error {
	r, err := m.known(ctx)
	if err != nil {
		return err
	}
	if r.Maintenance != "" {
		return devices.ErrState
	}
	if c, ok := v.(devices.CopyMarker); ok {
		if mark, err := c.Mark(ctx, PhoneID); err != nil {
			return err
		} else if mark.Half {
			return devices.ErrUnfinished
		}
	}
	return f(PhoneData{Volume: v.DataVolume(PhoneID), Peer: peerOf(r), Image: image, Arch: m.arch()})
}

// hand stops the phone and gives its data to f.
func (m *Manager) hand(ctx context.Context, f func(PhoneData) error) error {
	v, err := m.volumes(ctx)
	if err != nil {
		return err
	}
	d, err := m.p.Get(ctx, PhoneID)
	if err != nil {
		return err
	}
	if v.DataVolume(PhoneID) == "" {
		return ErrUnsupported
	}
	if err := m.halt(ctx); err != nil {
		return err
	}
	if r, err := m.row(ctx); err != nil {
		return err
	} else if c, _ := leftover(r); c.Held {
		return f(PhoneData{})
	}
	if err := m.give(ctx, v, d.ImageID, f); !errors.Is(err, devices.ErrUnfinished) {
		return err
	}
	return f(PhoneData{})
}

func (m *Manager) arch() string {
	if at, ok := m.p.(interface{ Arch() string }); ok {
		return at.Arch()
	}
	return runtime.GOARCH
}

func (m *Manager) readCopy(ctx context.Context, v devices.VolumeKeeper, image string, f func(PhoneData) error) error {
	if err := m.Room(ctx); err != nil {
		return err
	}
	var s devices.Snapshot
	err := m.Paused(ctx, WorkCopy, func() error {
		r, err := m.known(ctx)
		if err != nil {
			return err
		}
		if r.Maintenance != "" {
			return devices.ErrState
		}
		s, err = m.copyData(ctx, savedSnapshotName, "")
		return err
	})
	if s.ID == "" {
		return err
	}
	defer func() {
		if err := m.DeleteSnapshot(context.WithoutCancel(ctx), s.ID); err != nil && !errors.Is(err, devices.ErrNotFound) {
			m.log.Warn("a copy of the phone on another machine stays for now", "copy", s.ID, "err", err)
		}
	}()
	// A phone that does not start is no reason to give up the copy.
	return errors.Join(f(PhoneData{Volume: v.SnapshotVolume(PhoneID, s.ID), Peer: s.Peer, Image: image, Arch: m.arch()}), err)
}

// RoomThere is for a phone on another machine: ErrNoSpace when its disk has no room for more. elsewhere is false for one here.
func (m *Manager) RoomThere(ctx context.Context, more int64) (elsewhere bool, err error) {
	v, err := m.volumes(ctx)
	if err != nil || v.DataVolume(PhoneID) != "" {
		return false, err
	}
	if m.free == nil || more <= 0 {
		return true, nil
	}
	if free, err := m.free(); err == nil && free < more+copySpare {
		return true, ErrNoSpace
	}
	return true, nil
}

// FreeThere is how many bytes are free on the disk of a phone on another machine. elsewhere is false for one here.
func (m *Manager) FreeThere(ctx context.Context) (free int64, elsewhere bool, err error) {
	if elsewhere, err = m.RoomThere(ctx, 0); err != nil || !elsewhere || m.free == nil {
		return 0, elsewhere, err
	}
	free, err = m.free()
	return free, true, err
}

// Make makes the phone's container and leaves it off. The download of its Android is left to Run.
func (m *Manager) Make(ctx context.Context) error {
	if m.needsFetch(ctx) {
		return devices.ErrState
	}
	defer m.lock(PhoneID)()
	return m.ensureContainer(ctx)
}

// Want is Start for a phone that cannot start yet: Run starts it once nothing is in the way.
func (m *Manager) Want(ctx context.Context) error {
	defer m.lock(PhoneID)()
	if err := m.setDesired(ctx, desiredRunning); err != nil {
		return err
	}
	m.resumed.Store(false)
	m.wakeUp()
	return nil
}

// EmptySnapshot makes a copy that something else fills, and answers its volume.
func (m *Manager) EmptySnapshot(ctx context.Context, name string, peer *uint32) (devices.Snapshot, string, error) {
	v, err := m.volumes(ctx)
	if err != nil {
		return devices.Snapshot{}, "", err
	}
	if err := m.ensureContainer(ctx); err != nil {
		return devices.Snapshot{}, "", err
	}
	s, err := v.EmptySnapshot(ctx, PhoneID, name, peer)
	return s, v.SnapshotVolume(PhoneID, s.ID), err
}

// OrderRestore leaves a restore to Run, unless it stands there already.
func (m *Manager) OrderRestore(ctx context.Context, snap string) error {
	r, err := m.row(ctx)
	if err != nil {
		return err
	}
	if c, ok := leftover(r); ok && c.Kind == choreRestore && c.Snapshot == snap {
		return nil
	}
	if err := m.note(ctx, chore{Kind: choreRestore, Snapshot: snap}); err != nil {
		return err
	}
	m.resumed.Store(false)
	m.wakeUp()
	return nil
}

// DeleteSnapshot leaves the copy that unfinished work may still have to put back.
func (m *Manager) DeleteSnapshot(ctx context.Context, snap string) error {
	r, err := m.row(ctx)
	if err != nil {
		return err
	}
	if c, ok := leftover(r); ok && c.Snapshot == snap {
		return devices.ErrState
	}
	return m.p.DeleteSnapshot(ctx, PhoneID, snap)
}

func (m *Manager) refresh(ctx context.Context, id string) {
	stops := m.stopsSoFar()
	d, err := m.look(ctx)
	m.mu.Lock()
	switch {
	case m.stops != stops:
		m.mu.Unlock()
		return
	case err == nil:
		m.rose(d)
		m.cache[id], m.read = d, m.now()
	case errors.Is(err, devices.ErrNotFound):
		delete(m.cache, id)
		m.read = m.now()
	}
	m.mu.Unlock()
	if err == nil {
		m.ensure(ctx, id, d)
	}
}

// bootTime is how long a phone that was started may take to answer before it counts as failed.
const bootTime = 3 * time.Minute

// justUp says that the phone began to run a moment ago. The caller holds m.mu.
func (m *Manager) justUp() bool { return m.now().Sub(m.up) < bootTime }

func (m *Manager) starting() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.justUp()
}

// rose notes when the phone began to run. The caller holds m.mu.
func (m *Manager) rose(d devices.Device) {
	if d.State == devices.Running {
		m.leaving = time.Time{}
	}
	if d.State == devices.Running && m.cache[PhoneID].State != devices.Running {
		m.up = m.now()
	}
}

func (m *Manager) ensure(ctx context.Context, id string, d devices.Device) {
	if d.State != devices.Running || d.Endpoint == "" {
		m.drop(id)
		return
	}
	m.mu.Lock()
	c, ok := m.conns[id]
	m.mu.Unlock()
	if ok && c.endpoint == d.Endpoint {
		return
	}
	if ok {
		m.drop(id)
	}
	if err := m.reach(ctx); err != nil {
		m.log.Warn("the server could not join the phone's network", "device", id)
	}
	r, err := m.known(ctx)
	if err != nil {
		m.log.Warn("could not tell which data the phone has; asking again", "device", id)
		return
	}
	cl, err := m.dial(d.Endpoint, r.SidecarToken)
	if err != nil {
		m.log.Warn("device endpoint refused", "device", id)
		return
	}
	if uid := peerOf(r); uid != nil {
		cl = cl.WithPeer(*uid)
	}
	nc := newConn(id, d.Endpoint, cl, m.lim, m.log)
	nc.reach = m.reach
	nc.starting = m.starting
	nc.pinned = func(uid uint32) {
		if err := m.q.SetDevicePeerUID(context.Background(), db.SetDevicePeerUIDParams{PeerUid: sql.NullInt64{Int64: int64(uid), Valid: true}, ID: id, DataID: r.DataID}); err != nil {
			m.log.Warn("device peer uid not stored", "device", id)
		}
	}
	m.mu.Lock()
	if _, ok := m.conns[id]; ok {
		m.mu.Unlock()
		nc.close()
		return
	}
	m.conns[id] = nc
	nc.start()
	m.mu.Unlock()
}

// reach joins the network of the phone, without which a connection only runs into its time-out.
func (m *Manager) reach(ctx context.Context) error {
	if p, ok := m.p.(devices.Reacher); ok {
		return p.Reach(ctx)
	}
	return nil
}

func (m *Manager) drop(id string) {
	m.mu.Lock()
	c, ok := m.conns[id]
	delete(m.conns, id)
	m.mu.Unlock()
	if ok {
		c.close()
	}
}

func (m *Manager) conn(ctx context.Context) (*conn, error) {
	r, err := m.row(ctx)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	c, ok := m.conns[PhoneID]
	m.mu.Unlock()
	if ok && m.away() == nil {
		return c, nil
	}
	m.refresh(ctx, PhoneID)
	m.mu.Lock()
	c, ok = m.conns[PhoneID]
	m.mu.Unlock()
	if !ok && r.State != desiredRunning {
		return nil, ErrOff
	}
	if m.away() != nil {
		return nil, ErrAway
	}
	if !ok {
		return nil, ErrNotRunning
	}
	return c, nil
}

func (m *Manager) Acquire(ctx context.Context) (*deviceapi.Client, func(), error) {
	c, err := m.conn(ctx)
	if err != nil {
		return nil, nil, err
	}
	return c.acquire(ctx)
}

func (m *Manager) Do(ctx context.Context, f func(*deviceapi.Client) error) error {
	c, release, err := m.Acquire(ctx)
	if err != nil {
		return err
	}
	defer release()
	return f(c)
}

// Apart runs f on a connection of its own, which ends with it: answers of one connection come in order, so a call that
// takes minutes would hold up everybody else's.
func (m *Manager) Apart(ctx context.Context, f func(*deviceapi.Client) error) error {
	c, err := m.conn(ctx)
	if err != nil {
		return err
	}
	return c.apart(ctx, f)
}

func (m *Manager) Upload(ctx context.Context, h deviceapi.UploadHeader, body io.Reader) (deviceapi.UploadResult, error) {
	c, err := m.conn(ctx)
	if err != nil {
		return deviceapi.UploadResult{}, err
	}
	m.uploads.Add(1)
	defer m.uploads.Add(-1)
	return c.sidecar().Upload(ctx, h, body)
}

func (m *Manager) NetClient(ctx context.Context) (netplan.Client, error) {
	c, err := m.conn(ctx)
	if err != nil {
		return nil, err
	}
	return c.sidecar(), nil
}

func (m *Manager) Socket(ctx context.Context, name string) (net.Conn, error) {
	c, err := m.conn(ctx)
	if err != nil {
		return nil, err
	}
	select {
	case c.side <- struct{}{}:
	default:
		return nil, sidecar.ErrBusy
	}
	conn, err := c.sidecar().Socket(ctx, name)
	if err != nil {
		<-c.side
		return nil, err
	}
	return &sideConn{Conn: conn, release: func() { <-c.side }}, nil
}

// Streaming says that a socket of the phone is open: its screen, sound, microphone, camera or files, or a call that waits.
func (m *Manager) Streaming() bool {
	m.mu.Lock()
	c, ok := m.conns[PhoneID]
	m.mu.Unlock()
	return m.uploads.Load() > 0 || ok && len(c.side)+len(c.long) > 0
}

type sideConn struct {
	net.Conn
	once    sync.Once
	release func()
}

func (s *sideConn) Close() error {
	err := s.Conn.Close()
	s.once.Do(s.release)
	return err
}

func (m *Manager) Subscribe(ctx context.Context) (<-chan deviceapi.Event, func(), error) {
	c, err := m.conn(ctx)
	if err != nil {
		return nil, nil, err
	}
	ch, cancel := c.subscribe()
	if err := c.waitConnected(ctx); err != nil {
		cancel()
		return nil, nil, err
	}
	return ch, cancel, nil
}

func (m *Manager) Run(ctx context.Context) {
	events, err := m.p.Events(ctx)
	if err != nil {
		events = nil
	}
	defer context.AfterFunc(ctx, func() { m.ending.Store(true) })()
	m.owed.Store(m.ordered())
	m.resume(ctx)
	m.fetchAhead(ctx)
	m.reconcile(ctx)
	m.goOn(ctx)
	t := time.NewTicker(m.tick)
	defer t.Stop()
	defer m.closeAll()
	defer m.reviving.Wait()
	for {
		select {
		case <-ctx.Done():
			// Whoever hears that Run is over may end an order right after, before AfterFunc had its turn.
			m.ending.Store(true)
			return
		case ev, ok := <-events:
			if !ok {
				events = nil
				continue
			}
			if ev.DeviceID == PhoneID {
				if m.goingDown() {
					m.takeUp(ctx)
				}
				m.refresh(ctx, PhoneID)
			}
		case <-m.wake:
			m.takeUp(ctx)
			m.fetchAhead(ctx)
			m.reconcile(ctx)
			m.goOn(ctx)
		case <-t.C:
			m.takeUp(ctx)
			m.fetchAhead(ctx)
			m.reconcile(ctx)
			m.goOn(ctx)
		}
	}
}

// takeUp resumes the phone until that worked, and again when work is left whose end could not be stored.
func (m *Manager) takeUp(ctx context.Context) {
	if m.downloading() || !m.fetchDue() || !m.mayOrder() {
		return
	}
	if m.resumed.Load() {
		if r, err := m.row(ctx); err != nil || r.Maintenance == "" {
			return
		}
	}
	m.resume(ctx)
}

// resume stores its result under the phone's lock, so that a start in between is not forgotten.
func (m *Manager) resume(ctx context.Context) bool {
	mu := m.op(PhoneID)
	if !mu.TryLock() {
		m.resumed.Store(false)
		return false
	}
	defer mu.Unlock()
	return m.resumeLocked(ctx)
}

func (m *Manager) resumeLocked(ctx context.Context) bool {
	ok := m.takenUp(ctx)
	m.resumed.Store(ok)
	return ok
}

func (m *Manager) takenUp(ctx context.Context) bool {
	r, err := m.EnsurePhone(ctx)
	if err != nil {
		return false
	}
	if !m.idle(r) {
		m.finishLater(ctx, r)
		return false
	}
	if r.State != desiredRunning {
		return m.stopLater(ctx, r)
	}
	if err := m.kept(ctx, r); err != nil {
		return false
	}
	m.owesStop.Store(false)
	d, err := m.look(ctx)
	if errors.Is(err, devices.ErrNotFound) {
		if err := m.ensureContainer(ctx); err != nil {
			if waits(err) {
				return false
			}
			if !m.unmade {
				m.log.Warn("device container not created; trying again", "device", PhoneID, "error", err)
			}
			m.unmade = true
			return false
		}
		m.unmade = false
		d, err = m.p.Get(ctx, PhoneID)
	}
	if err != nil {
		return false
	}
	stale := false
	if d.State != devices.Stopped && d.State != devices.Failed {
		if stale, err = m.stale(ctx); err != nil {
			if waits(err) {
				return false
			}
			if !m.unchecked {
				m.log.Warn("could not check whether the phone was made for this boot of the host; asking again", "device", PhoneID)
			}
			m.unchecked = true
			return false
		}
	}
	m.unchecked = false
	if stale {
		m.log.Info("the phone was made for another boot of the host and starts again", "device", PhoneID)
		if err := m.told(m.stop(ctx)); err != nil {
			m.log.Warn("device did not stop", "device", PhoneID)
			return false
		}
		d.State = devices.Stopped
	}
	if (d.State == devices.Stopped || d.State == devices.Failed) && !m.hasGivenUp() {
		if m.coming() {
			return false
		}
		if err := m.turnOn(ctx, r); err != nil {
			if uncertain(err) && !m.cutStart() {
				return true
			}
			if m.goingDown() || waits(err) {
				return false
			}
			m.log.Warn("device did not resume", "device", PhoneID)
		}
	}
	return true
}

// stopLater stops a phone the owner turned off while its machine was away. After a restart of the server only the row
// knows of it, so a phone on another machine is looked at then.
func (m *Manager) stopLater(ctx context.Context, r db.Device) bool {
	if !m.owesStop.Load() && r.Machine == "" {
		return true
	}
	d, err := m.look(ctx)
	if err == nil && d.State != devices.Stopped {
		err = m.told(m.stop(ctx))
	}
	if err != nil && !errors.Is(err, devices.ErrNotFound) {
		return false
	}
	m.owesStop.Store(false)
	return true
}

func (m *Manager) stale(ctx context.Context) (bool, error) {
	p, ok := m.p.(devices.StaleReader)
	if !ok {
		return false, nil
	}
	return p.Stale(ctx, PhoneID)
}

func (m *Manager) reconcile(ctx context.Context) {
	d, err := m.look(ctx)
	if errors.Is(err, devices.ErrNotFound) {
		m.mu.Lock()
		delete(m.cache, PhoneID)
		m.read = m.now()
		m.mu.Unlock()
		m.drop(PhoneID)
		return
	}
	if err != nil {
		return
	}
	m.mu.Lock()
	m.rose(d)
	m.cache, m.read = map[string]devices.Device{PhoneID: d}, m.now()
	m.mu.Unlock()
	m.ensure(ctx, PhoneID, d)
	if !m.mayOrder() {
		return
	}
	m.revive(ctx, PhoneID, d)
	m.updateSidecar(ctx, PhoneID, d)
}

func (m *Manager) closeAll() {
	m.mu.Lock()
	conns := m.conns
	m.conns = map[string]*conn{}
	m.mu.Unlock()
	for _, c := range conns {
		c.close()
	}
}

func (m *Manager) Close() error {
	m.ending.Store(true)
	m.closeAll()
	return nil
}
